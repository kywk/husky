package server

import "net/http"

// contentSecurityPolicy 對應 Vite 建置產物：腳本、樣式與 API 同源，小型圖示以 data: 內嵌。
// 附件下載由 blob: 連結的 download 屬性觸發，不受此政策限制。
const contentSecurityPolicy = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
	"connect-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'"

// SecurityHeaders 為 API 與內建靜態網頁加上瀏覽器防護標頭。
// 個別 handler 可再收緊，例如登入端點使用 no-referrer。
func (s *Server) SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		header := w.Header()
		header.Set("Content-Security-Policy", contentSecurityPolicy)
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Referrer-Policy", "same-origin")
		if s.httpsDeployment || r.TLS != nil {
			header.Set("Strict-Transport-Security", "max-age=31536000")
		}
		next.ServeHTTP(w, r)
	})
}
