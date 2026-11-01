package server

import (
	"net/http"
	"net/url"
	"strings"
)

// zaloCORS lets the Zalo Mini App call this API from Zalo's domain.
func zaloCORS(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if zaloOrigin(origin) {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", origin)
			h.Set("Vary", "Origin")
			h.Set("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Tenant-ID, X-Client")
			h.Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
			h.Set("Access-Control-Max-Age", "600")
			if r.Method == http.MethodOptions {
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func zaloOrigin(origin string) bool {
	u, err := url.Parse(origin)
	// Zalo's iOS webview sends its own scheme (zbrowser://h5.zdn.vn); Android sends https.
	if err != nil || u.Host == "" || (u.Scheme != "https" && u.Scheme != "http" && u.Scheme != "zbrowser") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "h5.zdn.vn" || strings.HasSuffix(host, ".zdn.vn") || host == "zalo.me" || strings.HasSuffix(host, ".zalo.me")
}
