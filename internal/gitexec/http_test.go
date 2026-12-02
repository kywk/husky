package gitexec

import (
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGitHTTPSVerificationIsPerRepository(t *testing.T) {
	const sha = "1234567890123456789012345678901234567890"
	const ref = "refs/heads/main"
	const token = "git-tls-fixture-token"
	remote := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/library.git/info/refs" {
			http.NotFound(w, r)
			return
		}
		if user, password, ok := r.BasicAuth(); !ok || user != "oauth2" || password != token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		fmt.Fprintf(w, "%s\t%s\n", sha, ref)
	}))
	remote.Config.ErrorLog = log.New(io.Discard, "", 0)
	remote.StartTLS()
	t.Cleanup(remote.Close)
	t.Setenv("GIT_SSL_NO_VERIFY", "true")

	for _, skip := range []bool{true, false} {
		repo := Repository{Remote: remote.URL + "/library.git", HTTPToken: token, SkipTLSVerify: skip}
		work, err := newCheckout(t.Context(), repo, len(sha))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(work.close)
		refs, err := work.remoteGit(t.Context(), "ls-remote", "--refs", "--", repo.Remote, ref)
		if skip {
			if err != nil || strings.TrimSpace(refs) != sha+"\t"+ref {
				t.Fatalf("opted-in Git HTTPS lookup failed: %v", err)
			}
		} else if err == nil || !strings.Contains(strings.ToLower(err.Error()), "certificate") {
			t.Fatalf("default Git HTTPS lookup did not reject the self-signed certificate: %v", err)
		}
	}
}
