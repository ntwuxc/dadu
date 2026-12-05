package server

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"dadu/internal/lesson"
	"dadu/internal/roster"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	s := New(Config{Lesson: lesson.New("测试课程")})
	httpSrv := httptest.NewServer(s.Handler())
	t.Cleanup(httpSrv.Close)
	return s, httpSrv
}

func TestTeacherExecutorAccess(t *testing.T) {
	handler := New(Config{TeacherExecutor: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})}).Handler()
	for _, tc := range []struct {
		name, remote, host, origin, method, path, session, protocol string
		want                                                        int
	}{
		{"status", "127.0.0.1:40000", "127.0.0.1:18280", "", "GET", "/desktop/status", "teacher", "", 204},
		{"local socket", "127.0.0.1:40000", "127.0.0.1:18280", "http://127.0.0.1:18280", "GET", "/desktop/python", "", "dadu.teacher", 204},
		{"LAN request", "192.0.2.1:40000", "127.0.0.1:18280", "", "GET", "/desktop/status", "teacher", "", 403},
		{"external host", "127.0.0.1:40000", "example.test:18280", "http://example.test:18280", "GET", "/desktop/python", "", "dadu.teacher", 403},
		{"external origin", "127.0.0.1:40000", "127.0.0.1:18280", "http://example.test", "GET", "/desktop/python", "", "dadu.teacher", 403},
		{"socket without origin", "127.0.0.1:40000", "127.0.0.1:18280", "", "GET", "/desktop/python", "", "dadu.teacher", 403},
		{"status without session", "127.0.0.1:40000", "127.0.0.1:18280", "", "GET", "/desktop/status", "", "", 403},
		{"write without origin", "127.0.0.1:40000", "127.0.0.1:18280", "", "POST", "/desktop/jupyter/api/kernels/id/restart", "teacher", "", 403},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.path, nil)
			req.RemoteAddr, req.Host = tc.remote, tc.host
			req.Header.Set("Origin", tc.origin)
			req.Header.Set("X-Dadu-Session", tc.session)
			if tc.protocol != "" {
				req.Header.Set("Upgrade", "websocket")
				req.Header.Set("Sec-WebSocket-Protocol", tc.protocol)
			}
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
		})
	}
}

func TestLoopbackGuard(t *testing.T) {
	s := New(Config{Lesson: lesson.New("x")})
	handler := s.Handler()

	// httptest.NewRequest defaults RemoteAddr to a non-loopback address.
	req := httptest.NewRequest(http.MethodPost, "/api/publish", strings.NewReader("{}"))
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback publish code = %d", rec.Code)
	}

	body := bytes.NewBufferString(`{"document":{"formatVersion":1,"title":"x","sections":[]}}`)
	req = httptest.NewRequest(http.MethodPut, "/api/document", body)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback document code = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/section", strings.NewReader(`{"index":0}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback section code = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/live/code", strings.NewReader(`{"blockId":"x","code":"y"}`))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback live code = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/live/code-presence", strings.NewReader("{}"))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback code presence = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/live/page-pointer", strings.NewReader("{}"))
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback page pointer = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/publish", strings.NewReader("{}"))
	req.RemoteAddr = "127.0.0.1:5555"
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("loopback publish code = %d, body=%s", rec.Code, rec.Body.String())
	}
}

func TestSectionBroadcast(t *testing.T) {
	l := lesson.New("课堂")
	l.Document.Sections = []lesson.Section{
		{
			ID:     lesson.NewSectionID(),
			Title:  "第一节",
			Blocks: []lesson.Block{{ID: lesson.NewBlockID(), Kind: lesson.KindText, HTML: "<p>1</p>"}},
		},
		{
			ID:     lesson.NewSectionID(),
			Title:  "第二节",
			Blocks: []lesson.Block{{ID: lesson.NewBlockID(), Kind: lesson.KindText, HTML: "<p>2</p>"}},
		},
	}
	s := New(Config{Lesson: l})
	httpSrv := httptest.NewServer(s.Handler())
	defer httpSrv.Close()

	if res := postJSON(t, httpSrv.URL+"/api/publish", map[string]any{}); res["ok"] != true {
		t.Fatalf("publish = %v", res)
	}

	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	hello := readWSMap(t, conn)
	if hello["type"] != "hello" || hello["sectionIndex"] != float64(0) {
		t.Fatalf("unexpected hello: %v", hello)
	}

	res := postJSON(t, httpSrv.URL+"/api/section", map[string]any{"index": 1})
	if res["index"] != float64(1) {
		t.Fatalf("section response = %v", res)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	msg := readWSMap(t, conn)
	if msg["type"] != "section" || msg["index"] != float64(1) {
		t.Fatalf("section broadcast = %v", msg)
	}

	state := getJSON(t, httpSrv.URL+"/api/state")
	if state["sectionIndex"] != float64(1) {
		t.Fatalf("state sectionIndex = %v", state)
	}
	pub := getJSON(t, httpSrv.URL+"/api/publish")
	if pub["sectionIndex"] != float64(1) {
		t.Fatalf("publish sectionIndex = %v", pub)
	}

	res = postJSON(t, httpSrv.URL+"/api/section", map[string]any{"index": 99})
	if res["index"] != float64(1) {
		t.Fatalf("high clamp = %v", res)
	}
	_ = readWSMap(t, conn)
	res = postJSON(t, httpSrv.URL+"/api/section", map[string]any{"index": -5})
	if res["index"] != float64(0) {
		t.Fatalf("low clamp = %v", res)
	}
	_ = readWSMap(t, conn)
}

func TestLiveCodeBroadcast(t *testing.T) {
	l := lesson.New("代码演示")
	l.Document.Sections = []lesson.Section{{
		ID:    lesson.NewSectionID(),
		Title: "代码段",
		Blocks: []lesson.Block{{
			ID:       "code_live",
			Kind:     lesson.KindCode,
			Language: "python",
			Code:     "print(1)",
		}},
	}}
	s := New(Config{Lesson: l})
	httpSrv := httptest.NewServer(s.Handler())
	defer httpSrv.Close()

	if res := postJSON(t, httpSrv.URL+"/api/publish", map[string]any{}); res["ok"] != true {
		t.Fatalf("publish = %v", res)
	}

	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	_ = readWSMap(t, conn) // hello

	res := postJSON(t, httpSrv.URL+"/api/live/code", map[string]any{
		"blockId":     "code_live",
		"baseVersion": 0,
		"changes": []map[string]any{{
			"from": 6, "to": 7, "insert": "42",
		}},
	})
	if res["ok"] != true {
		t.Fatalf("live code = %v", res)
	}
	if res["version"] != float64(1) {
		t.Fatalf("live code version = %v", res)
	}
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	msg := readWSMap(t, conn)
	changes, _ := msg["changes"].([]any)
	if msg["type"] != "code" || msg["blockId"] != "code_live" || msg["version"] != float64(1) || len(changes) != 1 {
		t.Fatalf("code broadcast = %v", msg)
	}
	if change := changes[0].(map[string]any); change["from"] != float64(6) || change["to"] != float64(7) || change["insert"] != "42" {
		t.Fatalf("broadcast change = %v", change)
	}

	presence := map[string]any{
		"blockId": "code_live", "revision": msg["revision"], "version": 0,
		"presence": map[string]any{
			"pointer":   map[string]any{"pos": 6, "dx": 1.5, "dy": 3, "click": 123},
			"selection": map[string]any{"anchor": 8, "head": 6},
		},
	}
	presenceURL := httpSrv.URL + "/api/live/code-presence"
	if status := postJSONStatus(t, presenceURL, presence); status != http.StatusConflict {
		t.Fatalf("stale presence status = %d", status)
	}
	presence["version"] = 1
	postJSON(t, presenceURL, presence)
	cursor := readWSMap(t, conn)
	if cursor["type"] != "code-presence" || cursor["sequence"] != msg["sequence"] || cursor["version"] != msg["version"] {
		t.Fatalf("presence broadcast = %v", cursor)
	}
	state := cursor["presence"].(map[string]any)
	if state["pointer"].(map[string]any)["click"] != float64(123) ||
		state["selection"].(map[string]any)["anchor"] != float64(8) {
		t.Fatalf("presence state = %v", state)
	}
	presence["presence"] = nil
	postJSON(t, presenceURL, presence)
	if cleared := readWSMap(t, conn); cleared["type"] != "code-presence" || cleared["presence"] != nil {
		t.Fatalf("presence clear = %v", cleared)
	}

	pointerURL := httpSrv.URL + "/api/live/page-pointer"
	pointer := map[string]any{
		"x": 0.2, "y": 0.4,
		"anchor": map[string]any{"id": "heading", "x": 0.5, "y": 0.7},
	}
	page := map[string]any{"revision": msg["revision"], "sectionId": "other", "pointer": pointer}
	if status := postJSONStatus(t, pointerURL, page); status != http.StatusConflict {
		t.Fatalf("stale page pointer status = %d", status)
	}
	page["sectionId"] = l.Document.Sections[0].ID
	pointer["y"] = 1.1
	if status := postJSONStatus(t, pointerURL, page); status != http.StatusUnprocessableEntity {
		t.Fatalf("invalid page pointer status = %d", status)
	}
	pointer["y"] = 0.4
	if status := postJSONStatus(t, pointerURL, page); status != http.StatusNoContent {
		t.Fatalf("page pointer status = %d", status)
	}
	pageMessage := readWSMap(t, conn)
	if pageMessage["type"] != "page-pointer" || pageMessage["sequence"] != nil ||
		pageMessage["classroomId"] != msg["classroomId"] || pageMessage["sectionId"] != page["sectionId"] {
		t.Fatalf("page pointer broadcast = %v", pageMessage)
	}
	position := pageMessage["pointer"].(map[string]any)
	if position["x"] != 0.2 || position["y"] != 0.4 || position["anchor"].(map[string]any)["id"] != "heading" {
		t.Fatalf("page pointer position = %v", position)
	}
	page["pointer"] = nil
	if status := postJSONStatus(t, pointerURL, page); status != http.StatusNoContent {
		t.Fatalf("page pointer clear status = %d", status)
	}
	if cleared := readWSMap(t, conn); cleared["type"] != "page-pointer" || cleared["pointer"] != nil {
		t.Fatalf("page pointer clear = %v", cleared)
	}

	pub := getJSON(t, httpSrv.URL+"/api/publish")
	if pub["sequence"] != msg["sequence"] {
		t.Fatalf("presence changed sequence: got %v, want %v", pub["sequence"], msg["sequence"])
	}
	live := pub["liveCode"].(map[string]any)
	if live["code_live"] != "print(42)" {
		t.Fatalf("published liveCode = %v", live)
	}
	document := pub["document"].(map[string]any)
	sections := document["sections"].([]any)
	blocks := sections[0].(map[string]any)["blocks"].([]any)
	if blocks[0].(map[string]any)["code"] != "print(1)" {
		t.Fatalf("live code mutated published document: %v", blocks[0])
	}

	if status := postJSONStatus(t, httpSrv.URL+"/api/live/code", map[string]any{
		"blockId":     "missing",
		"baseVersion": 0,
		"changes":     []map[string]any{{"from": 0, "to": 0, "insert": "x"}},
	}); status != http.StatusUnprocessableEntity {
		t.Fatalf("unknown block status = %d", status)
	}
	if status := postJSONStatus(t, httpSrv.URL+"/api/live/code", map[string]any{
		"blockId":     "code_live",
		"baseVersion": 0,
		"changes":     []map[string]any{{"from": 0, "to": 0, "insert": "x"}},
	}); status != http.StatusConflict {
		t.Fatalf("stale version status = %d", status)
	}

	if res := postJSON(t, httpSrv.URL+"/api/publish", map[string]any{}); res["ok"] != true {
		t.Fatalf("republish = %v", res)
	}
	pub = getJSON(t, httpSrv.URL+"/api/publish")
	if live := pub["liveCode"].(map[string]any); len(live) != 0 {
		t.Fatalf("liveCode not cleared on publish: %v", live)
	}
	if versions := pub["liveCodeVersion"].(map[string]any); len(versions) != 0 {
		t.Fatalf("liveCodeVersion not cleared on publish: %v", versions)
	}
}

func TestApplyCodeChangesUTF16(t *testing.T) {
	base := "print('你好😀')"
	// UTF-16 offsets: 你=7, 好=8, 😀=9..10, closing quote=11.
	next, err := applyCodeChanges(base, []codeChange{{From: 7, To: 9, Insert: "世界"}})
	if err != nil {
		t.Fatalf("applyCodeChanges: %v", err)
	}
	if next != "print('世界😀')" {
		t.Fatalf("UTF-16 change = %q", next)
	}
}

func TestTeacherPageLoopbackOnly(t *testing.T) {
	s := New(Config{Lesson: lesson.New("x")})
	handler := s.Handler()

	req := httptest.NewRequest(http.MethodGet, "/teacher", nil)
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback /teacher code = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/student", nil)
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("public /student code = %d", rec.Code)
	}
}

func TestPublishFlowAndBroadcast(t *testing.T) {
	s, httpSrv := newTestServer(t)

	// Seed the draft with content.
	doc := lesson.NewDocument("测试课程")
	doc.Sections[0].Blocks = []lesson.Block{
		{ID: lesson.NewBlockID(), Kind: lesson.KindText, HTML: "<p>初始内容</p>"},
	}
	putJSON(t, httpSrv.URL+"/api/document", map[string]any{"document": doc})

	// Public read before any publish.
	res := getJSON(t, httpSrv.URL+"/api/publish")
	if res["hasPublished"] != false {
		t.Fatalf("expected hasPublished=false, got %v", res)
	}

	// Connect a student websocket.
	wsURL := "ws" + strings.TrimPrefix(httpSrv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	if err != nil {
		t.Fatalf("dial ws: %v", err)
	}
	defer conn.Close()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	hello := readWSMap(t, conn)
	if hello["type"] != "hello" || hello["hasPublished"] != false {
		t.Fatalf("unexpected hello: %v", hello)
	}

	// Publish (the httptest client originates from 127.0.0.1 → loopback).
	res = postJSON(t, httpSrv.URL+"/api/publish", map[string]any{})
	if res["revision"] != float64(1) {
		t.Fatalf("publish revision = %v", res)
	}

	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	notify := readWSMap(t, conn)
	if notify["type"] != "publish" || notify["revision"] != float64(1) {
		t.Fatalf("unexpected publish notify: %v", notify)
	}

	res = getJSON(t, httpSrv.URL+"/api/publish")
	if res["hasPublished"] != true || res["revision"] != float64(1) {
		t.Fatalf("published read = %v", res)
	}
	_ = s
}

func TestDraftDoesNotAffectStudents(t *testing.T) {
	_, httpSrv := newTestServer(t)

	doc := lesson.NewDocument("课")
	doc.Sections[0].Blocks = []lesson.Block{{ID: lesson.NewBlockID(), Kind: lesson.KindText, HTML: "<p>v1</p>"}}
	putJSON(t, httpSrv.URL+"/api/document", map[string]any{"document": doc})
	postJSON(t, httpSrv.URL+"/api/publish", map[string]any{})

	// Edit draft without publishing.
	doc.Sections[0].Blocks[0].HTML = "<p>v2 草稿</p>"
	putJSON(t, httpSrv.URL+"/api/document", map[string]any{"document": doc})

	published := getJSON(t, httpSrv.URL+"/api/publish")
	document := published["document"].(map[string]any)
	sections := document["sections"].([]any)
	blocks := sections[0].(map[string]any)["blocks"].([]any)
	if blocks[0].(map[string]any)["html"] != "<p>v1</p>" {
		t.Fatalf("draft change leaked into published: %v", blocks[0])
	}
}

func TestRosterAndAssets(t *testing.T) {
	dir := t.TempDir()
	rosterPath := filepath.Join(dir, "roster.json")
	if err := os.WriteFile(rosterPath, []byte(`{"students":[{"ip":"192.168.1.20","name":"王五"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := roster.Load(rosterPath)
	if err != nil {
		t.Fatal(err)
	}
	s := New(Config{Lesson: lesson.New("x"), Roster: r})
	httpSrv := httptest.NewServer(s.Handler())
	defer httpSrv.Close()

	importRes := postJSON(t, httpSrv.URL+"/api/assets", map[string]any{
		"mime": "image/png",
		"data": base64.StdEncoding.EncodeToString([]byte{1, 2, 3, 4}),
	})
	assetID, _ := importRes["id"].(string)
	if assetID == "" {
		t.Fatalf("asset import failed: %v", importRes)
	}

	resp, err := http.Get(httpSrv.URL + "/api/assets/" + assetID)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Content-Type") != "image/png" {
		t.Fatalf("asset serve status=%d type=%s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}

	rosterRes := getJSON(t, httpSrv.URL+"/api/roster")
	students := rosterRes["students"].([]any)
	if len(students) != 1 || students[0].(map[string]any)["name"] != "王五" {
		t.Fatalf("roster = %v", rosterRes)
	}
}

func TestLessonSaveOpenAPI(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "save-open.dadu")
	_, httpSrv := newTestServer(t)

	res := postJSON(t, httpSrv.URL+"/api/lesson/save-as", map[string]any{"path": path})
	if res["ok"] != true {
		t.Fatalf("save-as = %v", res)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file not written: %v", err)
	}

	openRes := postJSON(t, httpSrv.URL+"/api/lesson/open", map[string]any{"path": path})
	if openRes["ok"] != true {
		t.Fatalf("open = %v", openRes)
	}
}

func TestLessonImportExport(t *testing.T) {
	dir := t.TempDir()
	sourcePath := filepath.Join(dir, "source.dadu")
	source := lesson.New("导入导出测试")
	source.Document.Sections[0].Blocks = []lesson.Block{
		{ID: lesson.NewBlockID(), Kind: lesson.KindText, HTML: "<p>内容</p>"},
	}
	if err := source.SaveAs(sourcePath); err != nil {
		t.Fatalf("SaveAs: %v", err)
	}
	raw, err := os.ReadFile(sourcePath)
	if err != nil {
		t.Fatal(err)
	}

	_, httpSrv := newTestServer(t)
	importRes := postRaw(t, httpSrv.URL+"/api/lesson/import", raw)
	if importRes["ok"] != true || importRes["title"] != "导入导出测试" {
		t.Fatalf("import = %v", importRes)
	}

	resp, err := http.Get(httpSrv.URL + "/api/lesson/export")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("export status = %d", resp.StatusCode)
	}
	if !strings.Contains(resp.Header.Get("Content-Disposition"), "attachment") {
		t.Fatalf("missing attachment header: %q", resp.Header.Get("Content-Disposition"))
	}
	exportedBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	exported, err := lesson.Decode(exportedBytes)
	if err != nil {
		t.Fatalf("decode exported lesson: %v", err)
	}
	if exported.Document.Title != "导入导出测试" {
		t.Fatalf("exported title = %q", exported.Document.Title)
	}

	bad := postRawStatus(t, httpSrv.URL+"/api/lesson/import", []byte("not a zip"))
	if bad != http.StatusUnprocessableEntity {
		t.Fatalf("garbage import status = %d", bad)
	}
}

func getJSON(t *testing.T, url string) map[string]any {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func postJSON(t *testing.T, url string, payload any) map[string]any {
	t.Helper()
	return sendJSON(t, http.MethodPost, url, payload)
}

func putJSON(t *testing.T, url string, payload any) map[string]any {
	t.Helper()
	return sendJSON(t, http.MethodPut, url, payload)
}

func sendJSON(t *testing.T, method, url string, payload any) map[string]any {
	t.Helper()
	body, _ := json.Marshal(payload)
	req, err := http.NewRequest(method, url, bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func readWSMap(t *testing.T, conn *websocket.Conn) map[string]any {
	t.Helper()
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read ws: %v", err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("decode ws message %q: %v", data, err)
	}
	return out
}

func postRaw(t *testing.T, url string, data []byte) map[string]any {
	t.Helper()
	resp, err := http.Post(url, "application/octet-stream", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return out
}

func postRawStatus(t *testing.T, url string, data []byte) int {
	t.Helper()
	resp, err := http.Post(url, "application/octet-stream", bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func postJSONStatus(t *testing.T, url string, payload any) int {
	t.Helper()
	body, _ := json.Marshal(payload)
	resp, err := http.Post(url, "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	return resp.StatusCode
}

func TestFailedPublicationKeepsClassroomAndDraft(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "course")
	l := lesson.NewDefault()
	if err := l.SaveAs(filepath.Join(dir, "lesson.dadu")); err != nil {
		t.Fatal(err)
	}
	s := New(Config{Lesson: l})
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()

	postJSON(t, ts.URL+"/api/publish", map[string]any{})
	before := getJSON(t, ts.URL+"/api/publish")
	if err := os.Rename(dir, dir+"-backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dir, []byte("blocks saving"), 0o600); err != nil {
		t.Fatal(err)
	}

	draft := l.Document
	draft.Title = "未成功发布的草稿"
	status := postJSONStatus(t, ts.URL+"/api/publish", map[string]any{"document": draft})
	if status != http.StatusUnprocessableEntity {
		t.Fatalf("publish status: %d", status)
	}
	after := getJSON(t, ts.URL+"/api/publish")
	if after["revision"] != before["revision"] || after["sequence"] != before["sequence"] ||
		after["document"].(map[string]any)["title"] != l.Document.Title || s.Lesson().Document.Title == draft.Title {
		t.Fatalf("failed publication changed state: before=%v after=%v", before, after)
	}
}

func TestClassroomSurvivesDraftChangesAndTracksSectionIDs(t *testing.T) {
	l := lesson.New("第一课")
	firstID := l.Document.Sections[0].ID
	secondID := lesson.NewSectionID()
	l.Document.Sections = append(l.Document.Sections, lesson.Section{ID: secondID, Title: "第二段"})
	assetID, err := l.ImportAsset("", "image/png", []byte("first-lesson-image"))
	if err != nil {
		t.Fatal(err)
	}
	l.Document.Sections[0].Blocks = []lesson.Block{{ID: lesson.NewBlockID(), Kind: lesson.KindImage, AssetID: assetID}}

	s := New(Config{Lesson: l})
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	postJSON(t, ts.URL+"/api/publish", map[string]any{})
	pub := getJSON(t, ts.URL+"/api/publish")

	// The teacher moved the second section to the top of the unsaved draft.
	postJSON(t, ts.URL+"/api/section", map[string]any{"index": 0, "sectionId": secondID})
	afterMove := getJSON(t, ts.URL+"/api/publish")
	if afterMove["sectionIndex"] != float64(1) || afterMove["sequence"] != float64(2) {
		t.Fatalf("section switched by draft index: %v", afterMove)
	}

	postJSON(t, ts.URL+"/api/lesson/new", map[string]any{"title": "第二课"})
	postJSON(t, ts.URL+"/api/section", map[string]any{"index": 0})
	afterNew := getJSON(t, ts.URL+"/api/publish")
	if afterNew["lessonId"] != pub["lessonId"] || afterNew["sectionIndex"] != float64(1) ||
		afterNew["sequence"] != afterMove["sequence"] {
		t.Fatalf("new draft replaced the active classroom: %v", afterNew)
	}

	resp, err := http.Get(ts.URL + "/api/assets/" + assetID + "?classroom=" + pub["assetVersion"].(string))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	image, err := io.ReadAll(resp.Body)
	if err != nil || resp.StatusCode != http.StatusOK || string(image) != "first-lesson-image" {
		t.Fatalf("published asset unavailable: %d %q %v", resp.StatusCode, image, err)
	}

	postJSON(t, ts.URL+"/api/publish", map[string]any{"sectionId": firstID})
	next := getJSON(t, ts.URL+"/api/publish")
	if next["lessonId"] == pub["lessonId"] || next["revision"] != float64(2) || next["sectionIndex"] != float64(0) {
		t.Fatalf("new lesson was not published: %v", next)
	}
}
