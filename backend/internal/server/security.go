package server

import (
	"encoding/json"
	"net"
	"net/http"
	"strings"
)

// isLoopback reports whether the request originates from the local machine.
// This is the server-side gate for all teacher-only endpoints; the frontend
// hiding buttons is never relied upon.
func isLoopback(r *http.Request) bool {
	host := r.RemoteAddr
	if h, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	ip := net.ParseIP(host)
	if ip == nil {
		return strings.EqualFold(host, "localhost")
	}
	return ip.IsLoopback()
}

// requireLoopback wraps a handler so non-loopback clients get 403.
func (s *Server) requireLoopback(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !isLoopback(r) {
			writeJSON(w, http.StatusForbidden, map[string]any{
				"ok":    false,
				"error": "teacher endpoint is loopback-only",
				"code":  "forbidden",
			})
			return
		}
		next(w, r)
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func errorResponse(code, message string) map[string]any {
	return map[string]any{"ok": false, "error": message, "code": code}
}

// Native execution is available to the local teacher page. Checking the HTTP
// host and the browser origin also protects the loopback listener from web pages.
func (s *Server) handleTeacherExecutor(w http.ResponseWriter, r *http.Request) {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	ip := net.ParseIP(strings.Trim(host, "[]"))
	origin := r.Header.Get("Origin")
	localHost := strings.EqualFold(host, "localhost") || ip.IsLoopback()
	sameOrigin := origin == "http://"+r.Host
	upgrade := strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
	authorized := r.Header.Get("X-Dadu-Session") == "teacher" && (r.Method == http.MethodGet || sameOrigin)
	if upgrade {
		authorized = sameOrigin && r.Header.Get("Sec-WebSocket-Protocol") == "dadu.teacher"
	}
	if !localHost || (origin != "" && !sameOrigin) || !authorized {
		http.Error(w, "invalid teacher executor request", http.StatusForbidden)
		return
	}
	s.teacherExecutor.ServeHTTP(w, r)
}
