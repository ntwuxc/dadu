// Package student hosts the embedded desktop student UI and its local runners.
package student

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const sessionHeader = "X-Dadu-Session"
const sessionProtocol = "dadu."
const defaultStartupTimeout = 20 * time.Second

var loopbackTransport = &http.Transport{
	DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
	ResponseHeaderTimeout: 5 * time.Second,
	IdleConnTimeout:       60 * time.Second,
}

type Desktop struct {
	URL    string
	host   string
	secret string
	server *http.Server
	jobs   sync.WaitGroup
	close  sync.Once
	index  []byte
	assets http.Handler
	room   *httputil.ReverseProxy

	*Executor
	drafts *draftStore
}

func Start(classroom string, files fs.FS, logger *log.Logger, config JupyterConfig) (*Desktop, error) {
	settings, _ := os.UserConfigDir()
	return start(classroom, files, logger, settings, defaultStartupTimeout, config)
}

func start(classroom string, files fs.FS, logger *log.Logger, settings string, startupTimeout time.Duration, config JupyterConfig) (*Desktop, error) {
	room, err := url.Parse(strings.TrimSpace(classroom))
	if err != nil || room.Hostname() == "" || room.User != nil ||
		(room.Scheme != "http" && room.Scheme != "https") ||
		strings.TrimRight(room.Path, "/") != "" || room.RawQuery != "" || room.Fragment != "" {
		return nil, errors.New("老师机地址应为 http://主机:端口 或 https://主机:端口")
	}
	room.Path, room.RawPath = "", ""
	index, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, err
	}
	secret, err := randomToken()
	if err != nil {
		return nil, err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	d := &Desktop{
		host: ln.Addr().String(), secret: secret, Executor: startExecutor(logger, startupTimeout, config),
		index: index, assets: http.FileServer(http.FS(files)), room: classroomProxy(room, logger),
	}
	d.URL = "http://" + d.host + "/student#" + secret
	d.drafts = newDraftStore(settings, room.String())
	d.server = &http.Server{
		Handler: d, BaseContext: func(net.Listener) context.Context { return d.ctx },
		ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 60 * time.Second,
		ErrorLog: logger,
	}
	d.jobs.Add(1)
	go func() {
		defer d.jobs.Done()
		_ = d.server.Serve(ln)
	}()
	return d, nil
}

func (d *Desktop) Close() {
	d.close.Do(func() {
		d.cancel()
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		if err := d.server.Shutdown(ctx); err != nil {
			_ = d.server.Close()
		}
		d.Executor.Close()
		d.jobs.Wait()
	})
}

func randomToken() (string, error) {
	var raw [32]byte
	_, err := rand.Read(raw[:])
	return hex.EncodeToString(raw[:]), err
}

func (d *Desktop) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Host != d.host {
		http.Error(w, "invalid host", http.StatusForbidden)
		return
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	// Keep classroom resources inert in the trusted origin. Only our embedded
	// index and scripts can execute there.
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	path := r.URL.Path
	switch {
	case path == "/student" && r.Method == http.MethodGet:
		// Include ws: on the exact local host for WebKit versions where 'self'
		// does not match the corresponding WebSocket origin.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; connect-src 'self' ws://"+
			d.host+"; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Frame-Options", "DENY")
		_, _ = w.Write(d.index)
	case strings.HasPrefix(path, "/assets/") && !strings.HasPrefix(path, "/assets/brython/") &&
		(r.Method == http.MethodGet || r.Method == http.MethodHead):
		d.assets.ServeHTTP(w, r)
	case (path == "/api/publish" || strings.HasPrefix(path, "/api/assets/") || path == "/ws") && r.Method == http.MethodGet:
		if path == "/ws" && r.Header.Get("Origin") != "http://"+d.host {
			http.Error(w, "invalid origin", http.StatusForbidden)
			return
		}
		d.room.ServeHTTP(w, r)
	case path == "/api/capabilities" && r.Method == http.MethodPost:
		if !d.authorized(r) {
			http.Error(w, "invalid session", http.StatusForbidden)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		d.room.ServeHTTP(w, r)
	case strings.HasPrefix(path, "/desktop/"):
		if !d.authorized(r) {
			http.Error(w, "invalid session", http.StatusForbidden)
			return
		}
		if path == "/desktop/drafts" {
			w.Header().Set("Cache-Control", "no-store")
			d.drafts.serve(w, r)
		} else {
			d.Executor.ServeHTTP(w, r)
		}
	default:
		http.NotFound(w, r)
	}
}

func (d *Desktop) authorized(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin != "" && origin != "http://"+d.host {
		return false
	}
	if r.Method != http.MethodGet && origin == "" {
		return false
	}
	if strings.EqualFold(r.Header.Get("Upgrade"), "websocket") {
		return origin != "" && subtle.ConstantTimeCompare(
			[]byte(r.Header.Get("Sec-WebSocket-Protocol")), []byte(sessionProtocol+d.secret)) == 1
	}
	return subtle.ConstantTimeCompare([]byte(r.Header.Get(sessionHeader)), []byte(d.secret)) == 1
}

func newProxy(target *url.URL, logger *log.Logger) *httputil.ReverseProxy {
	return &httputil.ReverseProxy{Transport: loopbackTransport, ErrorLog: logger,
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			removeClientHeaders(pr.Out)
		}}
}

func classroomProxy(target *url.URL, logger *log.Logger) *httputil.ReverseProxy {
	proxy := newProxy(target, logger)
	proxy.ModifyResponse = func(resp *http.Response) error {
		clearResponseHeaders(resp)
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			return errors.New("unexpected classroom redirect")
		}
		if resp.Request.URL.Path == "/ws" {
			return nil
		}
		if strings.HasPrefix(resp.Request.URL.Path, "/api/assets/") {
			if !strings.HasPrefix(strings.ToLower(resp.Header.Get("Content-Type")), "image/") {
				return errors.New("classroom asset is not an image")
			}
			return nil
		}
		resp.Header.Set("Content-Type", "application/json; charset=utf-8")
		return nil
	}
	return proxy
}

func removeClientHeaders(r *http.Request) {
	for _, name := range []string{"Origin", "Cookie", "Authorization", sessionHeader, "Sec-WebSocket-Protocol",
		"Referer", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "Forwarded"} {
		r.Header.Del(name)
	}
}

func clearResponseHeaders(resp *http.Response) {
	// Pass only the headers required for asset caching or upgrading a socket.
	for name := range resp.Header {
		switch http.CanonicalHeaderKey(name) {
		case "Connection", "Upgrade", "Sec-Websocket-Accept", "Content-Type", "Content-Length",
			"Content-Encoding", "Cache-Control", "Etag", "Last-Modified":
		default:
			resp.Header.Del(name)
		}
	}
}

func sendJSON(w http.ResponseWriter, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(value)
}

type draftStore struct {
	mu       sync.Mutex
	path     string
	sequence map[string]uint64
}

func newDraftStore(settings, classroom string) *draftStore {
	store := &draftStore{sequence: make(map[string]uint64)}
	if settings != "" {
		name := sha256.Sum256([]byte(classroom))
		store.path = filepath.Join(settings, "Dadu", "practice", hex.EncodeToString(name[:])+".json")
	}
	return store
}

const maxDraftStore = 16 << 20

func (s *draftStore) serve(w http.ResponseWriter, r *http.Request) {
	if s.path == "" {
		http.Error(w, "练习保存目录不可用", http.StatusServiceUnavailable)
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	saved, err := s.load()
	if err != nil {
		http.Error(w, "读取练习失败", http.StatusInternalServerError)
		return
	}
	if r.Method == http.MethodGet {
		sendJSON(w, saved)
		return
	}
	if r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var change struct {
		LessonID string
		Sequence uint64
		Drafts   json.RawMessage
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDraftStore))
	if err := decoder.Decode(&change); err != nil || len(change.LessonID) > 1024 ||
		change.Sequence == 0 || !bytes.HasPrefix(change.Drafts, []byte("{")) {
		http.Error(w, "练习数据无效或过大", http.StatusBadRequest)
		return
	}
	if change.Sequence <= s.sequence[change.LessonID] {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if bytes.Equal(change.Drafts, []byte("{}")) {
		delete(saved, change.LessonID)
	} else {
		saved[change.LessonID] = change.Drafts
	}
	if err := s.save(saved); err != nil {
		http.Error(w, "保存练习失败", http.StatusInternalServerError)
		return
	}
	s.sequence[change.LessonID] = change.Sequence
	w.WriteHeader(http.StatusNoContent)
}

func (s *draftStore) load() (map[string]json.RawMessage, error) {
	saved := make(map[string]json.RawMessage)
	file, err := os.Open(s.path)
	if os.IsNotExist(err) {
		return saved, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()
	err = json.NewDecoder(io.LimitReader(file, maxDraftStore+1)).Decode(&saved)
	if err == nil && saved == nil {
		err = errors.New("invalid practice file")
	}
	return saved, err
}

func (s *draftStore) save(saved map[string]json.RawMessage) error {
	content, err := json.Marshal(saved)
	if err != nil {
		return err
	}
	if len(content) > maxDraftStore {
		return errors.New("practice file exceeds size limit")
	}
	dir := filepath.Dir(s.path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "practice-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(temp.Name())
	_, err = temp.Write(content)
	closeErr := temp.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(temp.Name(), s.path)
}
