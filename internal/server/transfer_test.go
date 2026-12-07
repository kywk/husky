package server

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func serve(handler http.Handler, header http.Header) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodGet, "/", nil)
	request.Header = header
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestCompress(t *testing.T) {
	large := strings.Repeat("husky ", 1000)
	for name, test := range map[string]struct {
		accept, contentType, disposition, body string
		compressed                             bool
	}{
		"json":             {"gzip, br", "application/json; charset=utf-8", "", large, true},
		"refused":          {"gzip;q=0", "application/json", "", large, false},
		"not accepted":     {"", "application/json", "", large, false},
		"small":            {"gzip", "application/json", "", "{}", false},
		"binary":           {"gzip", "application/octet-stream", "", large, false},
		"attachment":       {"gzip", "text/plain", "attachment", large, false},
		"unknown type":     {"gzip", "", "", large, false},
		"javascript asset": {"gzip", "text/javascript; charset=utf-8", "", large, true},
	} {
		t.Run(name, func(t *testing.T) {
			handler := Compress(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", test.contentType)
				if test.disposition != "" {
					w.Header().Set("Content-Disposition", test.disposition)
				}
				w.Header().Set("Cache-Control", "no-store")
				w.WriteHeader(http.StatusCreated)
				// 分段寫入跨過門檻。
				middle := len(test.body) / 10
				_, _ = io.WriteString(w, test.body[:middle])
				_, _ = io.WriteString(w, test.body[middle:])
			}))
			response := serve(handler, http.Header{"Accept-Encoding": {test.accept}})
			if response.Code != http.StatusCreated || response.Header().Get("Cache-Control") != "no-store" {
				t.Fatalf("status=%d headers=%v", response.Code, response.Header())
			}
			body := io.Reader(response.Body)
			if got := response.Header().Get("Content-Encoding") == "gzip"; got != test.compressed {
				t.Fatalf("compressed=%v headers=%v", got, response.Header())
			}
			if test.compressed {
				if response.Header().Get("Vary") != "Accept-Encoding" || response.Body.Len() >= len(test.body) {
					t.Fatalf("headers=%v bytes=%d", response.Header(), response.Body.Len())
				}
				reader, err := gzip.NewReader(response.Body)
				if err != nil {
					t.Fatal(err)
				}
				body = reader
			}
			got, err := io.ReadAll(body)
			if err != nil || string(got) != test.body {
				t.Fatalf("body %d bytes, %v", len(got), err)
			}
		})
	}
}

func TestWriteJSONWithETag(t *testing.T) {
	value := map[string]string{"name": strings.Repeat("a", 2000)}
	handler := Compress(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		WriteJSONWithETag(w, r, value)
	}))
	first := serve(handler, http.Header{"Accept-Encoding": {"gzip"}})
	tag := first.Header().Get("ETag")
	if first.Code != http.StatusOK || !strings.HasPrefix(tag, `W/"`) || first.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("status=%d headers=%v", first.Code, first.Header())
	}
	if plain := serve(handler, http.Header{}); plain.Header().Get("ETag") != tag {
		t.Fatal("encodings must share the weak tag")
	}
	same := serve(handler, http.Header{"Accept-Encoding": {"gzip"}, "If-None-Match": {`"other", ` + tag}})
	if same.Code != http.StatusNotModified || same.Body.Len() != 0 || same.Header().Get("ETag") != tag ||
		same.Header().Get("Cache-Control") != "no-store" || same.Header().Get("Content-Encoding") != "" {
		t.Fatalf("status=%d headers=%v", same.Code, same.Header())
	}
	value["name"] = "changed"
	if changed := serve(handler, http.Header{"If-None-Match": {tag}}); changed.Code != http.StatusOK || changed.Header().Get("ETag") == tag {
		t.Fatalf("status=%d headers=%v", changed.Code, changed.Header())
	}
}
