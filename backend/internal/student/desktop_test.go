package student

import (
	"context"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os/exec"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/gorilla/websocket"
)

func TestDesktopRoutesIsolateLocalExecution(t *testing.T) {
	t.Setenv("PATH", "")
	teacher := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(sessionHeader) != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("classroom received local credentials")
		}
		w.Header().Set("Set-Cookie", "room=bad")
		w.Header().Set("Content-Security-Policy", "script-src *")
		switch r.URL.Path {
		case "/api/publish":
			w.Header().Set("Content-Type", "text/html")
			_, _ = io.WriteString(w, "<script>unsafe()</script>")
		case "/api/assets/test":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = io.WriteString(w, "<svg/>")
		case "/api/capabilities":
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Errorf("unexpected classroom route %s %s", r.Method, r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer teacher.Close()
	d := testDesktop(t, teacher.URL)

	headers := make(http.Header)
	headers.Set(sessionHeader, d.secret)
	for _, path := range []string{"/desktop/status", "/desktop/python", "/desktop/drafts", "/desktop/jupyter/api/kernels"} {
		expectStatus(t, requestDesktop(t, d, "GET", path, nil, ""), http.StatusForbidden)
		headers.Set("Origin", teacher.URL)
		expectStatus(t, requestDesktop(t, d, "GET", path, headers, ""), http.StatusForbidden)
	}
	headers.Del("Origin")
	expectStatus(t, requestDesktop(t, d, "GET", "/desktop/status", headers, ""), http.StatusOK)
	expectStatus(t, requestDesktop(t, d, "POST", "/api/publish", headers, "{}"), http.StatusNotFound)
	expectStatus(t, requestDesktop(t, d, "POST", "/api/capabilities", headers, "{}"), http.StatusForbidden)

	page := requestDesktop(t, d, "GET", "/student", nil, "")
	expectStatus(t, page, http.StatusOK)
	if strings.Contains(page.Body.String(), d.secret) || !strings.Contains(page.Body.String(), "embedded shell") {
		t.Fatal("desktop page did not use the local UI without leaking credentials")
	}
	if page.Header().Get("X-Frame-Options") != "DENY" {
		t.Fatal("desktop shell can be embedded")
	}

	headers.Set("Cookie", "session=local")
	headers.Set("Authorization", "local")
	room := requestDesktop(t, d, "GET", "/api/publish", headers, "")
	expectStatus(t, room, http.StatusOK)
	if room.Header().Get("Set-Cookie") != "" || !strings.Contains(room.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("unsafe response headers from classroom: %v", room.Header())
	}
	image := requestDesktop(t, d, "GET", "/api/assets/test", nil, "")
	expectStatus(t, image, http.StatusOK)
	if !strings.Contains(image.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Fatal("classroom asset lacks sandbox policy")
	}
}

func TestDraftStoreIgnoresStaleWritesAndPersists(t *testing.T) {
	dir := t.TempDir()
	store := newDraftStore(dir, "http://room:18280")
	put := func(body string) {
		w := httptest.NewRecorder()
		store.serve(w, httptest.NewRequest("PUT", "/desktop/drafts", strings.NewReader(body)))
		expectStatus(t, w, http.StatusNoContent)
	}
	put(`{"lessonId":"lesson","drafts":{"block":"new"},"sequence":2}`)
	put(`{"lessonId":"lesson","drafts":{"block":"old"},"sequence":1}`)
	resumed := newDraftStore(dir, "http://room:18280")
	w := httptest.NewRecorder()
	resumed.serve(w, httptest.NewRequest("GET", "/desktop/drafts", nil))
	expectStatus(t, w, http.StatusOK)
	if got := strings.TrimSpace(w.Body.String()); got != `{"lesson":{"block":"new"}}` {
		t.Fatalf("restored practice = %s", got)
	}
}

func TestNativePythonStreamInputAndStop(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("Python 3 unavailable")
	}
	d := testDesktop(t, "http://127.0.0.1:1")
	origin := "http://" + d.host
	dialer := websocket.Dialer{HandshakeTimeout: 2 * time.Second, Subprotocols: []string{sessionProtocol + d.secret}}
	if ws, resp, err := dialer.Dial("ws://"+d.host+"/desktop/python", http.Header{"Origin": {"http://example.test"}}); err == nil {
		ws.Close()
		t.Fatal("native execution accepted a foreign origin")
	} else if resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("expected 403, got %v: %v", resp, err)
	} else {
		resp.Body.Close()
	}
	ws, _, err := dialer.Dial("ws://"+d.host+"/desktop/python", http.Header{"Origin": {origin}})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Close()
	ws.SetReadDeadline(time.Now().Add(8 * time.Second))
	if err := ws.WriteJSON(nativeMessage{Type: "run", Text: `import sys
print("准备", flush=True)
value = input()
print(value, file=sys.stderr)
while True:
    pass`}); err != nil {
		t.Fatal(err)
	}
	var output string
	var wantStop bool
	for {
		var msg nativeMessage
		if err := ws.ReadJSON(&msg); err != nil {
			t.Fatal(err)
		}
		switch msg.Type {
		case "stdout":
			output += msg.Text
			if strings.Contains(output, "准备") {
				if err := ws.WriteJSON(nativeMessage{Type: "input", Text: "学生"}); err != nil {
					t.Fatal(err)
				}
			}
		case "stderr":
			if strings.Contains(msg.Text, "学生") {
				wantStop = true
				if err := ws.WriteJSON(nativeMessage{Type: "stop"}); err != nil {
					t.Fatal(err)
				}
			}
		case "done":
			if !wantStop || msg.Status != "aborted" {
				t.Fatalf("unexpected stop result %+v", msg)
			}
			return
		}
	}
}

func TestReadyKernelChecksActualPythonReply(t *testing.T) {
	for _, lang := range []string{"python", "julia"} {
		t.Run(lang, func(t *testing.T) {
			const token = "local-token"
			upgrader := websocket.Upgrader{}
			jupyter := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "token "+token {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				switch r.URL.Path {
				case "/api/kernelspecs":
					_, _ = io.WriteString(w, `{"kernelspecs":{"python3":{"spec":{"language":"python"}}}}`)
				case "/api/kernels":
					_, _ = io.WriteString(w, `{"id":"kernel-id"}`)
				case "/api/kernels/kernel-id/channels":
					ws, err := upgrader.Upgrade(w, r, nil)
					if err != nil {
						t.Error(err)
						return
					}
					defer ws.Close()
					var msg struct {
						Header map[string]string
					}
					if err := ws.ReadJSON(&msg); err != nil {
						t.Error(err)
						return
					}
					if msg.Header["msg_type"] != "kernel_info_request" {
						t.Errorf("verification sent unexpected frame %v", msg)
					}
					_ = ws.WriteJSON(map[string]any{
						"header": map[string]string{"msg_type": "kernel_info_reply"}, "parent_header": msg.Header,
						"content": map[string]any{"language_info": map[string]string{"name": lang}},
					})
				case "/api/kernels/kernel-id":
					w.WriteHeader(http.StatusNoContent)
				default:
					t.Errorf("unexpected Jupyter request %s", r.URL.Path)
					w.WriteHeader(http.StatusNotFound)
				}
			}))
			defer jupyter.Close()
			target, _ := url.Parse(jupyter.URL)
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_, _, id, err := readyKernel(ctx, target, token)
			if lang == "python" && (err != nil || id != "kernel-id") {
				t.Fatalf("Python kernel is not ready: %s %v", id, err)
			}
			if lang != "python" && err != errNoPythonKernel {
				t.Fatalf("non-Python kernel accepted: %s %v", id, err)
			}
		})
	}
}

func TestUnavailableConfiguredJupyterUsesNativePython(t *testing.T) {
	if _, err := findPython(context.Background()); err != nil {
		t.Skip("Python 3 unavailable")
	}
	configured := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/kernelspecs" {
			t.Errorf("unexpected probe: %s %s", r.Method, r.URL.Path)
		}
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer configured.Close()
	d, err := start("http://127.0.0.1:1", fstest.MapFS{"index.html": {Data: []byte("embedded shell")}},
		log.New(io.Discard, "", 0), t.TempDir(), time.Second, JupyterConfig{Server: configured.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	deadline := time.Now().Add(time.Second)
	for {
		status, target, _ := d.jupyter.snapshot()
		if status.State == "ready" || time.Now().After(deadline) {
			if status.Engine != "python" || status.State != "ready" || target != nil {
				t.Fatalf("unexpected fallback: %+v, target %v", status, target)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func testDesktop(t *testing.T, classroom string) *Desktop {
	t.Helper()
	files := fstest.MapFS{"index.html": {Data: []byte("embedded shell")}}
	d, err := start(classroom, files, log.New(io.Discard, "", 0), t.TempDir(), 1500*time.Millisecond, JupyterConfig{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(d.Close)
	return d
}

func requestDesktop(t *testing.T, d *Desktop, method, path string, headers http.Header, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "http://"+d.host+path, strings.NewReader(body))
	req.Header = headers.Clone()
	if req.Header == nil {
		req.Header = make(http.Header)
	}
	w := httptest.NewRecorder()
	d.ServeHTTP(w, req)
	return w
}

func expectStatus(t *testing.T, r *httptest.ResponseRecorder, status int) {
	t.Helper()
	if r.Code != status {
		t.Fatalf("status %d, want %d, body %s", r.Code, status, r.Body.String())
	}
}
