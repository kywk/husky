package server

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

// compressMinBytes 以下的回應壓縮效益不足。工作階段回應（含 CSRF 權杖）也因此維持原樣。
const compressMinBytes = 1024

var gzipWriters = sync.Pool{New: func() any {
	writer, _ := gzip.NewWriterLevel(io.Discard, 5)
	return writer
}}

// Compress 以 gzip 壓縮 JSON 與文字回應。附件下載、部分內容、已編碼的回應維持原樣。
// 它只處理傳輸編碼，快取政策與安全標頭由各 handler 與 SecurityHeaders 決定。
func Compress(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead || r.Header.Get("Range") != "" {
			next.ServeHTTP(w, r)
			return
		}
		writer := &compressWriter{ResponseWriter: w, accepted: acceptsGzip(r.Header.Values("Accept-Encoding"))}
		next.ServeHTTP(writer, r)
		// handler panic 時不收尾，讓 net/http 中斷連線而非送出看似完整的內容。
		writer.close()
	})
}

func acceptsGzip(values []string) bool {
	for _, value := range values {
		for item := range strings.SplitSeq(value, ",") {
			coding, params, _ := strings.Cut(item, ";")
			if !strings.EqualFold(strings.TrimSpace(coding), "gzip") {
				continue
			}
			quality, found := strings.CutPrefix(strings.TrimSpace(params), "q=")
			if !found {
				return true
			}
			weight, err := strconv.ParseFloat(quality, 64)
			return err == nil && weight > 0
		}
	}
	return false
}

// compressWriter 先暫存回應開頭，確定類型與大小後才決定是否壓縮並送出標頭。
type compressWriter struct {
	http.ResponseWriter
	accepted bool
	status   int
	pending  []byte
	started  bool
	gzip     *gzip.Writer
}

func (w *compressWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *compressWriter) WriteHeader(status int) {
	if status < http.StatusOK {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status != 0 {
		return
	}
	w.status = status
	if !w.eligible() {
		_ = w.start(false)
	}
}

func (w *compressWriter) eligible() bool {
	header := w.Header()
	if w.status == http.StatusNoContent || w.status == http.StatusNotModified || w.status == http.StatusPartialContent ||
		header.Get("Content-Encoding") != "" || header.Get("Content-Disposition") != "" {
		return false
	}
	media, _, err := mime.ParseMediaType(header.Get("Content-Type"))
	return err == nil && (strings.HasPrefix(media, "text/") || media == "application/json" ||
		media == "application/javascript" || media == "image/svg+xml")
}

func (w *compressWriter) Write(data []byte) (int, error) {
	w.WriteHeader(http.StatusOK)
	if !w.started {
		w.pending = append(w.pending, data...)
		if len(w.pending) < compressMinBytes {
			return len(data), nil
		}
		return len(data), w.start(true)
	}
	if w.gzip != nil {
		return w.gzip.Write(data)
	}
	return w.ResponseWriter.Write(data)
}

// start 送出標頭與暫存內容。large 表示內容已達壓縮門檻。
func (w *compressWriter) start(large bool) error {
	w.started = true
	header := w.Header()
	if w.eligible() {
		header.Add("Vary", "Accept-Encoding")
		if large && w.accepted {
			header.Set("Content-Encoding", "gzip")
			header.Del("Content-Length")
			header.Del("Accept-Ranges")
			w.gzip = gzipWriters.Get().(*gzip.Writer)
			w.gzip.Reset(w.ResponseWriter)
		}
	}
	w.ResponseWriter.WriteHeader(w.status)
	pending := w.pending
	w.pending = nil
	if len(pending) == 0 {
		return nil
	}
	var err error
	if w.gzip != nil {
		_, err = w.gzip.Write(pending)
	} else {
		_, err = w.ResponseWriter.Write(pending)
	}
	return err
}

func (w *compressWriter) close() {
	if w.status == 0 {
		return
	}
	if !w.started {
		if err := w.start(false); err != nil {
			slog.Debug("write response", "error", err)
		}
	}
	if w.gzip != nil {
		if err := w.gzip.Close(); err != nil {
			slog.Debug("finish compressed response", "error", err)
		}
		w.gzip.Reset(io.Discard)
		gzipWriters.Put(w.gzip)
		w.gzip = nil
	}
}

// WriteJSONWithETag 回應 200 JSON 並支援 If-None-Match。呼叫前須完成身分與資源授權。
// 它只省傳輸；Cache-Control 沿用呼叫端的設定（業務路由為 no-store），
// 因此私人回應不進任何快取，由用戶端在記憶體中保存內容與標籤。
func WriteJSONWithETag(w http.ResponseWriter, r *http.Request, value any) {
	body, err := json.Marshal(value)
	if err != nil {
		WriteError(w, err)
		return
	}
	body = append(body, '\n')
	sum := sha256.Sum256(body)
	// 弱標籤：同一內容的壓縮與未壓縮表示共用。
	opaque := `"` + base64.RawURLEncoding.EncodeToString(sum[:18]) + `"`
	w.Header().Set("ETag", "W/"+opaque)
	for _, header := range r.Header.Values("If-None-Match") {
		for candidate := range strings.SplitSeq(header, ",") {
			if strings.TrimPrefix(strings.TrimSpace(candidate), "W/") == opaque {
				w.WriteHeader(http.StatusNotModified)
				return
			}
		}
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if _, err := w.Write(body); err != nil {
		slog.Error("write JSON response", "error", err)
	}
}
