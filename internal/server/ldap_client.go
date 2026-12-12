package server

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/go-ldap/ldap/v3"

	"husky/internal/domain"
)

var errInvalidCredentials = errors.New("invalid credentials")
var errDirectory = errors.New("directory unavailable")

type LDAPClient struct {
	config         LDAPConfig
	base           *url.URL
	addr, password string
	tls            *tls.Config
	groups         []*ldap.DN
}

// 限制整段連線、TLS 握手及查詢時間，請求取消時中斷底層連線。
func (c *LDAPClient) withDirectory(ctx context.Context, run func(*ldap.Conn) error) error {
	ctx, cancel := context.WithTimeout(ctx, c.config.Timeout)
	defer cancel()
	raw, err := new(net.Dialer).DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return errDirectory
	}
	defer raw.Close()
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	defer stop()
	deadline, _ := ctx.Deadline()
	if raw.SetDeadline(deadline) != nil {
		return errDirectory
	}
	var transport net.Conn = raw
	if !c.config.StartTLS {
		secure := tls.Client(raw, c.tls)
		if secure.HandshakeContext(ctx) != nil {
			return errDirectory
		}
		transport = secure
	}
	conn := ldap.NewConn(transport, !c.config.StartTLS)
	conn.Start()
	defer conn.Close()
	conn.SetTimeout(c.config.Timeout)
	if c.config.StartTLS && conn.StartTLS(c.tls) != nil {
		return errDirectory
	}
	if c.config.BindDN != "" && conn.Bind(c.config.BindDN, c.password) != nil {
		return errDirectory
	}
	return run(conn)
}

// Check 供 husky-config 驗證加密連線與查詢帳號，不回傳目錄原始錯誤。
func (c *LDAPClient) Check(ctx context.Context) error {
	return c.withDirectory(ctx, func(*ldap.Conn) error { return nil })
}

func (c *LDAPClient) Authenticate(ctx context.Context, user, password string) (domain.ExternalIdentity, error) {
	var id domain.ExternalIdentity
	if strings.TrimSpace(user) == "" || password == "" || strings.ContainsAny(user, "*()\\\x00") {
		return id, errInvalidCredentials
	}
	err := c.withDirectory(ctx, func(conn *ldap.Conn) error {
		var err error
		id, err = c.verify(conn, user, password)
		return err
	})
	return id, err
}

func directoryFilter(pattern, value string) string {
	return strings.Replace(pattern, "%s", ldap.EscapeFilter(value), 1)
}

func (c *LDAPClient) verify(conn *ldap.Conn, user, password string) (domain.ExternalIdentity, error) {
	var empty domain.ExternalIdentity
	cfg := c.config
	attrs := []string{cfg.UserIDAttr, cfg.DisplayNameAttr, "cn", cfg.EmailAttr, cfg.GroupAttr}
	result, err := conn.Search(ldap.NewSearchRequest(cfg.BaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 2, 0, false, directoryFilter(cfg.UserFilter, user), attrs, nil))
	if ldap.IsErrorWithCode(err, ldap.LDAPResultSizeLimitExceeded) {
		return empty, errInvalidCredentials
	}
	if err != nil {
		return empty, errDirectory
	}
	if len(result.Entries) != 1 || result.Entries[0].DN == "" {
		return empty, errInvalidCredentials
	}
	entry := result.Entries[0]
	if err := conn.Bind(entry.DN, password); err != nil {
		if ldap.IsErrorAnyOf(err, ldap.LDAPResultInvalidCredentials, ldap.LDAPResultInappropriateAuthentication,
			ldap.LDAPResultUnwillingToPerform, ldap.LDAPResultConstraintViolation, ldap.LDAPResultNoSuchObject, ldap.LDAPResultInsufficientAccessRights) {
			return empty, errInvalidCredentials
		}
		return empty, errDirectory
	}
	ids := entry.GetEqualFoldRawAttributeValues(cfg.UserIDAttr)
	if len(ids) != 1 || len(ids[0]) == 0 {
		return empty, errInvalidCredentials
	}
	subject := string(ids[0])
	if strings.EqualFold(cfg.UserIDAttr, "objectGUID") {
		b := ids[0]
		if len(b) != 16 {
			return empty, errInvalidCredentials
		}
		// AD 的前三段 GUID 使用 little-endian。
		subject = fmt.Sprintf("%x-%x-%x-%x-%x", []byte{b[3], b[2], b[1], b[0]}, []byte{b[5], b[4]}, []byte{b[7], b[6]}, b[8:10], b[10:])
	}
	if strings.TrimSpace(subject) == "" {
		return empty, errInvalidCredentials
	}
	if err := c.admit(conn, entry); err != nil {
		return empty, err
	}
	name := entry.GetEqualFoldAttributeValue(cfg.DisplayNameAttr)
	if name == "" {
		name = entry.GetEqualFoldAttributeValue("cn")
	}
	if name == "" {
		name = user
	}
	return domain.ExternalIdentity{Issuer: cfg.Issuer, Subject: subject, DisplayName: name, Email: entry.GetEqualFoldAttributeValue(cfg.EmailAttr)}, nil
}

func (c *LDAPClient) matches(raw string) bool {
	dn, err := ldap.ParseDN(raw)
	if err != nil {
		return false
	}
	for _, allowed := range c.groups {
		if allowed.EqualFold(dn) {
			return true
		}
	}
	return false
}

func (c *LDAPClient) admit(conn *ldap.Conn, entry *ldap.Entry) error {
	cfg := c.config
	if len(c.groups) == 0 && cfg.AllowAnyUser {
		return nil
	}
	for _, dn := range entry.GetEqualFoldAttributeValues(cfg.GroupAttr) {
		if c.matches(dn) {
			return nil
		}
	}
	if cfg.GroupBaseDN != "" {
		// 驗密後恢復查詢帳號，避免受使用者本身的目錄讀取權限影響。
		if cfg.BindDN != "" && conn.Bind(cfg.BindDN, c.password) != nil {
			return errDirectory
		}
		groups, err := conn.Search(ldap.NewSearchRequest(cfg.GroupBaseDN, ldap.ScopeWholeSubtree, ldap.NeverDerefAliases, 0, 0, false, directoryFilter(cfg.GroupFilter, entry.DN), []string{"1.1"}, nil))
		if err != nil {
			return errDirectory
		}
		for _, group := range groups.Entries {
			if c.matches(group.DN) {
				return nil
			}
		}
	}
	return ErrForbidden
}
