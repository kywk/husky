package server

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/go-ldap/ldap/v3"
)

const maxSessionTTL = time.Hour

func (config LDAPConfig) publicBase() (*url.URL, error) {
	base, err := httpsURL(config.PublicBaseURL)
	if err != nil || base.RawQuery != "" || base.ForceQuery || base.RawPath != "" {
		return nil, errors.New("HUSKY_PUBLIC_BASE_URL must be an HTTPS URL with a deployment path")
	}
	if base.Path == "" {
		base.Path = "/"
	}
	if !cleanBrowserPath(base.Path) || strings.ContainsAny(base.Path, ",; ") {
		return nil, errors.New("HUSKY_PUBLIC_BASE_URL has an invalid deployment path")
	}
	if !strings.HasSuffix(base.Path, "/") {
		base.Path += "/"
	}
	base.Host = strings.ToLower(base.Host)
	if base.Port() == "443" {
		base.Host = strings.TrimSuffix(base.Host, ":443")
	}
	return base, nil
}

func httpsURL(raw string) (*url.URL, error) {
	address, err := url.Parse(raw)
	if err != nil || address.Scheme != "https" || address.Hostname() == "" || address.User != nil ||
		address.Opaque != "" || strings.Contains(raw, "#") {
		return nil, errors.New("expected an HTTPS URL without credentials or a fragment")
	}
	return address, nil
}

func cleanBrowserPath(value string) bool {
	if !strings.HasPrefix(value, "/") || strings.Contains(value, "//") ||
		strings.ContainsAny(value, "\\%") || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	return path.Clean(value) == strings.TrimSuffix(value, "/") || value == "/"
}

type LDAPConfig struct {
	PublicBaseURL, URL, CAFile, Issuer                            string
	BindDN, BindPasswordFile, BaseDN                              string
	UserFilter, UserIDAttr, DisplayNameAttr, EmailAttr, GroupAttr string
	GroupBaseDN, GroupFilter, RequiredGroupDN                     string
	StartTLS, AllowAnyUser                                        bool
	Timeout, SessionTTL                                           time.Duration
	// TrustedProxies may supply X-Forwarded-For (HUSKY_TRUSTED_PROXIES).
	TrustedProxies []netip.Prefix
}

// ParseTrustedProxies reads a comma-separated list of CIDRs or addresses.
func ParseTrustedProxies(raw string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, item := range strings.Split(raw, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		if !strings.Contains(item, "/") {
			addr, err := netip.ParseAddr(item)
			if err != nil {
				return nil, fmt.Errorf("HUSKY_TRUSTED_PROXIES: invalid address %q", item)
			}
			out = append(out, netip.PrefixFrom(addr.Unmap(), addr.Unmap().BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(item)
		if err != nil || p.Bits() == 0 {
			return nil, fmt.Errorf("HUSKY_TRUSTED_PROXIES: invalid or catch-all range %q", item)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

func ReadLDAPConfig(getenv func(string) string) (*LDAPConfig, error) {
	get := func(key string) string { return strings.TrimSpace(getenv("HUSKY_LDAP_" + key)) }
	c := &LDAPConfig{
		PublicBaseURL: getenv("HUSKY_PUBLIC_BASE_URL"), URL: get("URL"), CAFile: get("CA_FILE"), Issuer: get("ISSUER"),
		BindDN: get("BIND_DN"), BindPasswordFile: get("BIND_PASSWORD_FILE"), BaseDN: get("BASE_DN"),
		UserFilter: get("USER_FILTER"), UserIDAttr: get("USER_ID_ATTR"), DisplayNameAttr: get("DISPLAY_NAME_ATTR"), EmailAttr: get("EMAIL_ATTR"),
		GroupAttr: get("GROUP_ATTR"), GroupBaseDN: get("GROUP_BASE_DN"), GroupFilter: get("GROUP_FILTER"), RequiredGroupDN: get("REQUIRED_GROUP_DN"),
		Timeout: 10 * time.Second, SessionTTL: time.Hour,
	}
	for key, dst := range map[string]*bool{"STARTTLS": &c.StartTLS, "ALLOW_ANY_USER": &c.AllowAnyUser} {
		switch get(key) {
		case "true":
			*dst = true
		case "", "false":
		default:
			return nil, fmt.Errorf("HUSKY_LDAP_%s must be true or false", key)
		}
	}
	for key, dst := range map[string]*time.Duration{"HUSKY_LDAP_TIMEOUT": &c.Timeout, "HUSKY_SESSION_TTL": &c.SessionTTL} {
		if v := getenv(key); v != "" {
			d, err := time.ParseDuration(v)
			if err != nil || d <= 0 {
				return nil, fmt.Errorf("%s must be a positive duration", key)
			}
			*dst = d
		}
	}
	proxies, err := ParseTrustedProxies(getenv("HUSKY_TRUSTED_PROXIES"))
	if err != nil {
		return nil, err
	}
	c.TrustedProxies = proxies
	c.defaults()
	return c, nil
}

func (c *LDAPConfig) defaults() {
	if c.UserFilter == "" {
		c.UserFilter = "(&(objectClass=person)(uid=%s))"
	}
	if c.UserIDAttr == "" {
		c.UserIDAttr = "entryUUID"
	}
	if c.DisplayNameAttr == "" {
		c.DisplayNameAttr = "displayName"
	}
	if c.EmailAttr == "" {
		c.EmailAttr = "mail"
	}
	if c.GroupAttr == "" {
		c.GroupAttr = "memberOf"
	}
	if c.Timeout == 0 {
		c.Timeout = 10 * time.Second
	}
}

func NewLDAPClient(c LDAPConfig) (*LDAPClient, error) {
	c.defaults()
	base, err := c.publicBase()
	if err != nil {
		return nil, err
	}
	if c.SessionTTL < time.Microsecond || c.SessionTTL > maxSessionTTL {
		return nil, errors.New("HUSKY_SESSION_TTL must be between 1us and 1h")
	}
	if c.Timeout <= 0 {
		return nil, errors.New("HUSKY_LDAP_TIMEOUT must be positive")
	}
	host, addr, err := c.normalizeEndpoint()
	if err != nil {
		return nil, err
	}
	if err := c.validateSearch(); err != nil {
		return nil, err
	}
	client := &LDAPClient{config: c, base: base, addr: addr, tls: &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}}
	if err := client.configureGroups(); err != nil {
		return nil, err
	}
	if err := client.loadBindPassword(); err != nil {
		return nil, err
	}
	if err := client.loadDirectoryCA(); err != nil {
		return nil, err
	}
	return client, nil
}

func (c *LDAPConfig) normalizeEndpoint() (string, string, error) {
	u, err := url.Parse(c.URL)
	if err != nil || u.Hostname() == "" || u.User != nil || (u.Path != "" && u.Path != "/") || strings.ContainsAny(c.URL, "?#") || (u.Scheme != "ldap" && u.Scheme != "ldaps") {
		return "", "", errors.New("invalid HUSKY_LDAP_URL")
	}
	if (u.Scheme == "ldap") != c.StartTLS {
		return "", "", errors.New("HUSKY_LDAP_STARTTLS must be true for ldap:// and false for ldaps://")
	}
	port := u.Port()
	if port == "" {
		port = "636"
		if c.StartTLS {
			port = "389"
		}
	}
	n, err := strconv.ParseUint(port, 10, 16)
	if err != nil || n == 0 {
		return "", "", errors.New("invalid HUSKY_LDAP_URL port")
	}
	host := strings.ToLower(u.Hostname())
	addr := net.JoinHostPort(host, strconv.Itoa(int(n)))
	if c.Issuer == "" {
		c.Issuer = u.Scheme + "://" + addr + "/" + c.BaseDN
	}
	return host, addr, nil
}

func (c LDAPConfig) validateSearch() error {
	if dn, err := ldap.ParseDN(c.BaseDN); err != nil || len(dn.RDNs) == 0 {
		return errors.New("invalid HUSKY_LDAP_BASE_DN")
	}
	if (c.GroupBaseDN == "") != (c.GroupFilter == "") {
		return errors.New("set HUSKY_LDAP_GROUP_BASE_DN and HUSKY_LDAP_GROUP_FILTER together")
	}
	if c.GroupBaseDN != "" {
		if _, err := ldap.ParseDN(c.GroupBaseDN); err != nil {
			return errors.New("invalid HUSKY_LDAP_GROUP_BASE_DN")
		}
	}
	for key, f := range map[string]string{"USER_FILTER": c.UserFilter, "GROUP_FILTER": c.GroupFilter} {
		if f == "" {
			continue
		}
		if _, err := ldap.CompileFilter(f); err != nil || strings.Count(f, "%s") != 1 {
			return fmt.Errorf("invalid HUSKY_LDAP_%s: expected one %%s", key)
		}
	}
	return nil
}

func (client *LDAPClient) configureGroups() error {
	c := client.config
	if c.RequiredGroupDN == "" && !c.AllowAnyUser {
		return errors.New("set HUSKY_LDAP_REQUIRED_GROUP_DN or HUSKY_LDAP_ALLOW_ANY_USER=true")
	}
	if c.RequiredGroupDN != "" {
		dn, err := ldap.ParseDN(c.RequiredGroupDN)
		if err != nil || len(dn.RDNs) == 0 {
			return errors.New("invalid HUSKY_LDAP_REQUIRED_GROUP_DN")
		}
		// 多個完整 DN 以逗號串接時，在網域 DC 尾段後切分，保留 RDN 中跳脫的逗號。
		start := 0
		for i, r := range dn.RDNs {
			if i > 0 && strings.EqualFold(dn.RDNs[i-1].Attributes[0].Type, "dc") && !strings.EqualFold(r.Attributes[0].Type, "dc") {
				client.groups = append(client.groups, &ldap.DN{RDNs: dn.RDNs[start:i]})
				start = i
			}
		}
		client.groups = append(client.groups, &ldap.DN{RDNs: dn.RDNs[start:]})
	}
	return nil
}

func (client *LDAPClient) loadBindPassword() error {
	c := client.config
	if (c.BindDN == "") != (c.BindPasswordFile == "") {
		return errors.New("set HUSKY_LDAP_BIND_DN and HUSKY_LDAP_BIND_PASSWORD_FILE together")
	}
	if c.BindDN != "" {
		data, err := os.ReadFile(c.BindPasswordFile)
		if err != nil {
			return errors.New("cannot read HUSKY_LDAP_BIND_PASSWORD_FILE")
		}
		client.password = strings.TrimRight(string(data), "\r\n")
		if client.password == "" {
			return errors.New("empty HUSKY_LDAP_BIND_PASSWORD_FILE")
		}
	}
	return nil
}

func (client *LDAPClient) loadDirectoryCA() error {
	c := client.config
	if c.CAFile != "" {
		pem, err := os.ReadFile(c.CAFile)
		if err != nil {
			return errors.New("cannot read HUSKY_LDAP_CA_FILE")
		}
		roots, err := x509.SystemCertPool()
		if err != nil || !roots.AppendCertsFromPEM(pem) {
			return errors.New("cannot load HUSKY_LDAP_CA_FILE")
		}
		client.tls.RootCAs = roots
	}
	return nil
}
