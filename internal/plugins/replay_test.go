package plugins

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestImageReplay(t *testing.T) {
	f := setup(t)
	t.Setenv("HUSKY_PLUGINS_REGISTRIES", "registry.example")
	other, err := f.db.CreateWorkspace(t.Context(), "second")
	if err != nil {
		t.Fatal(err)
	}
	path2 := "/api/v1/workspaces/" + other.ID + "/plugins/"
	body := `{"reference":"registry.example/tools/scan@sha256:` + strings.Repeat("a", 64) + `"}`
	post := func(path, key, data string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path+"images", strings.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Authorization", "Bearer plugin-test-only")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		f.srv.ServeHTTP(w, r)
		return w
	}
	counts := func(path string, n int) {
		t.Helper()
		var a, b, c int
		err := f.db.Pool().QueryRow(t.Context(), `SELECT
 (SELECT count(*) FROM plugin_documents WHERE workspace_id=$1 AND kind='image'),
 (SELECT count(*) FROM plugin_requests WHERE workspace_id=$1),
 (SELECT count(*) FROM plugin_audit WHERE workspace_id=$1)`, strings.Split(path, "/")[4]).Scan(&a, &b, &c)
		if err != nil || a != n || b != n || c != n {
			t.Fatalf("want %d each, images=%d requests=%d audits=%d err=%v", n, a, b, c, err)
		}
	}
	check := func(w *httptest.ResponseRecorder, status int) string {
		t.Helper()
		if w.Code != status {
			t.Fatalf("want %d got %d %s", status, w.Code, w.Body)
		}
		return w.Body.String()
	}
	for _, key := range []string{"", strings.Repeat("x", 201)} {
		check(post(f.w, key, body), 422)
		counts(f.w, 0)
	}
	start := make(chan struct{})
	results := make(chan *httptest.ResponseRecorder, 2)
	for range 2 {
		go func() { <-start; results <- post(f.w, "same", body) }()
	}
	close(start)
	first := check(<-results, 201)
	second := check(<-results, 201)
	if first != second || first != check(post(f.w, "same", " "+body), 201) {
		t.Fatalf("replay changed %s / %s", first, second)
	}
	counts(f.w, 1)
	if !strings.Contains(check(post(f.w, "same", "{}"), 409), "idempotency_conflict") {
		t.Fatal("wrong conflict")
	}
	counts(f.w, 1)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "")
	check(post(f.w, "same", body), 403)
	counts(f.w, 1)
	t.Setenv("HUSKY_PLUGINS_PLATFORM_SUBJECTS", "development-admin")
	var a, b object
	if json.Unmarshal([]byte(first), &a) != nil || json.Unmarshal([]byte(check(post(path2, "same", body), 201)), &b) != nil || len(text(a["id"])) != 32 || len(text(b["id"])) != 32 || a["id"] == b["id"] {
		t.Fatal("workspace image IDs", a, b)
	}
	counts(path2, 1)
	// Fail the last write, after the image and replay row were inserted.
	if _, err = f.db.Pool().Exec(t.Context(), `ALTER TABLE plugin_audit ADD CONSTRAINT inject_failure CHECK(false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	check(post(f.w, "rollback", body), 500)
	counts(f.w, 1)
	counts(path2, 1)
}

func TestUploadErrors(t *testing.T) {
	f := setup(t)
	for _, tc := range []struct{ contentType, body, want string }{
		{"multipart/form-data", "", "{\"code\":\"invalid_upload\"}"},
		{"multipart/form-data; boundary=test", "--test--\r\n", `{"code":"missing_file"}`},
		{"multipart/form-data; boundary=test", "--test\r\nContent-Disposition: form-data; name=\"file\"; filename=\"test.tar\"\r\n\r\nbad\r\n--test--\r\n", `{"code":"invalid_archive","message":"invalid_archive"}`},
	} {
		r := httptest.NewRequest("POST", f.w+"images", strings.NewReader(tc.body))
		r.Header.Set("Content-Type", tc.contentType)
		r.Header.Set("Authorization", "Bearer plugin-test-only")
		r.Header.Set("Idempotency-Key", "upload")
		w := httptest.NewRecorder()
		f.srv.ServeHTTP(w, r)
		if w.Code != 422 || strings.TrimSpace(w.Body.String()) != tc.want {
			t.Fatalf("want 422 %s, got %d %s", tc.want, w.Code, w.Body)
		}
	}
}
