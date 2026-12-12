package main

import (
	"crypto/tls"
	"encoding/pem"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	ber "github.com/go-asn1-ber/asn1-ber"
	"github.com/go-ldap/ldap/v3"

	"husky/internal/store"
)

func TestReportListsNamesAndHostsWithoutValues(t *testing.T) {
	t.Setenv("LISTED_TOKEN", "listed-secret-value")
	t.Setenv("MISSING_HOOK", "missing-secret-value")
	t.Setenv("HUSKY_DEV_ADMIN_TOKEN", "admin-secret-value")
	t.Setenv("HUSKY_RUNNER_TOKEN_REFS", "")
	t.Setenv("HUSKY_ALLOWED_SECRET_REFS", "LISTED_TOKEN")
	t.Setenv("HUSKY_GITLAB_ALLOWED_HOSTS", "gitlab.example")
	references := []store.ConnectionReference{
		{BaseURL: "https://gitlab.example", CredentialRef: "env:LISTED_TOKEN", WebhookSecretRef: "env:MISSING_HOOK"},
		{BaseURL: "https://other.example:8443/gitlab", CredentialRef: "env:HUSKY_DEV_ADMIN_TOKEN"},
	}
	var output strings.Builder
	if err := report(references, &output); !errors.Is(err, errIncomplete) {
		t.Fatalf("report error = %v", err)
	}
	for _, line := range []string{
		"已列入\tLISTED_TOKEN", "缺漏\tMISSING_HOOK", "保留名稱\tHUSKY_DEV_ADMIN_TOKEN",
		"已列入\tgitlab.example", "缺漏\tother.example:8443",
	} {
		if !strings.Contains(output.String(), line) {
			t.Errorf("missing %q in:\n%s", line, output.String())
		}
	}
	if strings.Contains(output.String(), "secret-value") {
		t.Fatal("report printed a secret value")
	}
	output.Reset()
	if err := report(references[:0], &output); err != nil {
		t.Fatalf("empty database: %v", err)
	}
}

func ldapEnv() map[string]string {
	return map[string]string{
		"HUSKY_AUTH_MODE":              "ldap",
		"HUSKY_PUBLIC_BASE_URL":        "https://husky.example/",
		"HUSKY_LDAP_URL":               "ldaps://127.0.0.1:1",
		"HUSKY_LDAP_BASE_DN":           "dc=example",
		"HUSKY_LDAP_REQUIRED_GROUP_DN": "cn=husky,dc=example",
	}
}

func TestLDAPSettings(t *testing.T) {
	for _, tc := range []struct{ key, value, want string }{
		{"HUSKY_PUBLIC_BASE_URL", "", "HUSKY_PUBLIC_BASE_URL"},
		{"HUSKY_LDAP_URL", "", "HUSKY_LDAP_URL"},
		{"HUSKY_LDAP_BASE_DN", "", "HUSKY_LDAP_BASE_DN"},
		{"HUSKY_LDAP_REQUIRED_GROUP_DN", "", "HUSKY_LDAP_REQUIRED_GROUP_DN"},
		{"HUSKY_LDAP_URL", "ldap://127.0.0.1:1", "HUSKY_LDAP_STARTTLS"},
		{"HUSKY_LDAP_BIND_DN", "cn=reader,dc=example", "HUSKY_LDAP_BIND_PASSWORD_FILE"},
		{"HUSKY_AUTH_MODE", "development", ""},
	} {
		env := ldapEnv()
		env[tc.key] = tc.value
		var out strings.Builder
		err := checkLDAP(t.Context(), func(k string) string { return env[k] }, &out)
		if out.Len() != 0 || (tc.want == "" && err != nil) || (tc.want != "" && (err == nil || !strings.Contains(err.Error(), tc.want))) {
			t.Errorf("%s: expected %q, got %v, %q", tc.key, tc.want, err, out.String())
		}
	}
}

func TestLDAPPasswordFile(t *testing.T) {
	for _, tc := range []struct {
		name, content string
		mode          os.FileMode
	}{
		{"missing", "", 0}, {"blank", " \t\n", 0400}, {"shared", "private-value", 0644},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env := ldapEnv()
			path := filepath.Join(t.TempDir(), "password")
			if tc.mode != 0 {
				if err := os.WriteFile(path, []byte(tc.content), tc.mode); err != nil {
					t.Fatal(err)
				}
				if err := os.Chmod(path, tc.mode); err != nil {
					t.Fatal(err)
				}
			}
			env["HUSKY_LDAP_BIND_DN"] = "cn=reader,dc=example"
			env["HUSKY_LDAP_BIND_PASSWORD_FILE"] = path
			var out strings.Builder
			err := checkLDAP(t.Context(), func(k string) string { return env[k] }, &out)
			if err == nil || !strings.Contains(err.Error(), "HUSKY_LDAP_BIND_PASSWORD_FILE") || strings.Contains(err.Error(), "private-value") || out.Len() != 0 {
				t.Fatal("expected a sanitized password file error")
			}
		})
	}
}

func TestLDAPSServiceBind(t *testing.T) {
	const password = "private-value"
	for _, code := range []int{ldap.LDAPResultSuccess, ldap.LDAPResultInvalidCredentials} {
		env := ldapEnv()
		cert := httptest.NewTLSServer(nil)
		cert.Close()
		listener, err := tls.Listen("tcp", "127.0.0.1:0", cert.TLS)
		if err != nil {
			t.Fatal(err)
		}
		env["HUSKY_LDAP_URL"] = "ldaps://" + listener.Addr().String()
		env["HUSKY_LDAP_BIND_DN"] = "cn=reader,dc=example"
		env["HUSKY_LDAP_BIND_PASSWORD_FILE"] = filepath.Join(t.TempDir(), "password")
		env["HUSKY_LDAP_CA_FILE"] = filepath.Join(t.TempDir(), "ca.pem")
		if err := os.WriteFile(env["HUSKY_LDAP_BIND_PASSWORD_FILE"], []byte(password+"\n"), 0400); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(env["HUSKY_LDAP_CA_FILE"], pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Certificate().Raw}), 0600); err != nil {
			t.Fatal(err)
		}
		done := make(chan struct{})
		go func() {
			defer close(done)
			conn, err := listener.Accept()
			if err != nil {
				t.Error(err)
				return
			}
			defer conn.Close()
			conn.SetDeadline(time.Now().Add(4 * time.Second))
			msg, err := ber.ReadPacket(conn)
			if err != nil || len(msg.Children) != 2 {
				t.Error("missing LDAP message")
				return
			}
			op := msg.Children[1]
			if op.Tag != ldap.ApplicationBindRequest || len(op.Children) != 3 || op.Children[1].Data.String() != env["HUSKY_LDAP_BIND_DN"] || op.Children[2].Data.String() != password {
				t.Error("invalid service bind")
				return
			}
			reply := ber.NewSequence("")
			reply.AppendChild(msg.Children[0])
			result := ber.Encode(ber.ClassApplication, ber.TypeConstructed, ldap.ApplicationBindResponse, nil, "")
			result.AppendChild(ber.NewInteger(ber.ClassUniversal, ber.TypePrimitive, ber.TagEnumerated, code, ""))
			result.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, "", ""))
			// 刻意讓目錄診斷訊息含有密碼，確認 CLI 不會轉印。
			result.AppendChild(ber.NewString(ber.ClassUniversal, ber.TypePrimitive, ber.TagOctetString, password, ""))
			reply.AppendChild(result)
			if _, err := conn.Write(reply.Bytes()); err != nil {
				t.Error(err)
			}
		}()
		var out strings.Builder
		err = checkLDAP(t.Context(), func(k string) string { return env[k] }, &out)
		listener.Close()
		<-done
		if (err == nil) != (code == ldap.LDAPResultSuccess) || (out.Len() > 0) != (err == nil) || strings.Contains(out.String(), password) || (err != nil && strings.Contains(err.Error(), password)) {
			t.Fatalf("unexpected Bind result or leaked password for code %d", code)
		}
	}
}
