package server

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"

	"dadu/internal/lesson"
	"dadu/internal/roster"
)

// Config configures a Server.
type Config struct {
	Logger            *log.Logger
	WebFS             fs.FS
	Roster            *roster.Roster
	Lesson            *lesson.Lesson
	BrowserJupyterURL string
	TeacherExecutor   http.Handler
}

// Server hosts the teacher HTTP/WebSocket service and owns the lesson state.
type Server struct {
	mu                sync.Mutex
	lesson            *lesson.Lesson
	roster            *roster.Roster
	hub               *hub
	logger            *log.Logger
	webFS             fs.FS
	browserJupyterURL string
	teacherExecutor   http.Handler

	// The lesson is the open draft. The classroom keeps the last successful
	// publication and its assets even when a different draft is opened.
	sectionID         string
	published         *lesson.Published
	publishedLessonID string
	publishedAssets   map[string]*lesson.Asset
	publishedIndex    int
	classroomID       string
	eventSequence     int64

	// liveCode holds teacher demonstration code edits made in display mode.
	// It is an in-memory teaching overlay: students see it immediately, but it
	// does not mutate the draft or published document until "apply to draft".
	liveCode        map[string]string
	liveCodeVersion map[string]int64

	// capabilities holds the latest local-Jupyter probe report per student IP
	// (POST /api/capabilities). In-memory only; it powers the teacher's
	// machine-compliance view and never influences execution.
	capabilities map[string]capabilityReport
}

// New constructs a Server with sane defaults for any zero Config field.
func New(cfg Config) *Server {
	if cfg.Logger == nil {
		cfg.Logger = log.New(io.Discard, "", 0)
	}
	if cfg.Roster == nil {
		cfg.Roster = roster.LoadEmpty()
	}
	if cfg.Lesson == nil {
		cfg.Lesson = lesson.New("未命名课程")
	}
	var classroomID [16]byte
	if _, err := rand.Read(classroomID[:]); err != nil {
		panic(err)
	}
	s := &Server{
		classroomID:       hex.EncodeToString(classroomID[:]),
		lesson:            cfg.Lesson,
		roster:            cfg.Roster,
		hub:               newHub(),
		logger:            cfg.Logger,
		webFS:             cfg.WebFS,
		browserJupyterURL: cfg.BrowserJupyterURL,
		teacherExecutor:   cfg.TeacherExecutor,
		liveCode:          make(map[string]string),
		liveCodeVersion:   make(map[string]int64),
		capabilities:      make(map[string]capabilityReport),
	}
	s.sectionID = firstSectionID(cfg.Lesson.Document.Sections)
	s.setPublishedLocked()
	return s
}

// Lesson returns the current lesson (not safe for concurrent mutation).
func (s *Server) Lesson() *lesson.Lesson {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lesson
}

// Handler builds the HTTP routes.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", s.handleHealth)
	if s.teacherExecutor != nil {
		mux.HandleFunc("/desktop/", s.requireLoopback(s.handleTeacherExecutor))
	}
	mux.HandleFunc("/api/state", s.handleState)
	mux.HandleFunc("/api/document", s.requireLoopback(s.handleDocument))
	mux.HandleFunc("/api/publish", s.handlePublish)
	mux.HandleFunc("/api/student-config", s.handleStudentConfig)
	mux.HandleFunc("/api/section", s.requireLoopback(s.handleSection))
	mux.HandleFunc("/api/live/code", s.requireLoopback(s.handleLiveCode))
	mux.HandleFunc("/api/live/code-presence", s.requireLoopback(s.handleCodePresence))
	mux.HandleFunc("/api/live/page-pointer", s.requireLoopback(s.handlePagePointer))
	mux.HandleFunc("/api/lesson/new", s.requireLoopback(s.handleLessonNew))
	mux.HandleFunc("/api/lesson/open", s.requireLoopback(s.handleLessonOpen))
	mux.HandleFunc("/api/lesson/import", s.requireLoopback(s.handleLessonImport))
	mux.HandleFunc("/api/lesson/export", s.requireLoopback(s.handleLessonExport))
	mux.HandleFunc("/api/lesson/save", s.requireLoopback(s.handleLessonSave))
	mux.HandleFunc("/api/lesson/save-as", s.requireLoopback(s.handleLessonSaveAs))
	mux.HandleFunc("/api/roster", s.requireLoopback(s.handleRoster))
	mux.HandleFunc("/api/capabilities", s.handleCapabilities)
	mux.HandleFunc("/api/assets", s.requireLoopback(s.handleAssetImport))
	mux.HandleFunc("/api/assets/", s.handleAssetServe)
	mux.HandleFunc("/ws", s.handleWS)
	mux.HandleFunc("/", s.handleSPA)
	return mux
}

func (s *Server) handleStudentConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, map[string]string{"jupyterServer": s.browserJupyterURL})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	revision := int64(0)
	if s.published != nil {
		revision = s.published.Revision
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revision": revision})
}

func (s *Server) handleState(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	sameLesson := s.published != nil && s.publishedLessonID == s.lesson.Manifest.ID
	var publishedDocument *lesson.Document
	var revision int64
	if s.published != nil {
		revision = s.published.Revision
		if sameLesson {
			doc := s.published.Document()
			publishedDocument = &doc
		}
	}
	response := map[string]any{
		"ok":                    true,
		"title":                 s.lesson.Document.Title,
		"lessonId":              s.lesson.Manifest.ID,
		"revision":              revision,
		"hasPublished":          sameLesson,
		"classroomHasPublished": s.published != nil,
		"publishedDocument":     publishedDocument,
		"path":                  s.lesson.Path(),
		"sectionIndex":          clampSectionIndex(sectionIndex(s.lesson.Document.Sections, s.sectionID), len(s.lesson.Document.Sections)),
		"schemaVersion":         lesson.SchemaVersion,
	}
	if sameLesson {
		response["liveCode"] = s.liveCode
		response["liveCodeVersion"] = s.liveCodeVersion
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *Server) handleDocument(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		doc := s.lesson.Document
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "document": doc})
	case http.MethodPut:
		var body struct {
			Document lesson.Document `json:"document"`
			LessonID string          `json:"lessonId"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
			return
		}
		if err := body.Document.Validate(); err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-document", err.Error()))
			return
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		if body.LessonID != "" && body.LessonID != s.lesson.Manifest.ID {
			writeJSON(w, http.StatusConflict, errorResponse("draft-changed", "当前备课文件已切换"))
			return
		}
		candidate := *s.lesson
		candidate.Document = body.Document
		if body.Document.Title != "" {
			candidate.Manifest.Title = body.Document.Title
		}
		if err := saveLocked(&candidate); err != nil {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse("save-failed", err.Error()))
			return
		}
		*s.lesson = candidate
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
	}
}

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) {
	if r.Method == http.MethodGet {
		s.mu.Lock()
		defer s.mu.Unlock()
		response := s.classroomStateLocked()
		response["ok"] = true
		if s.published != nil {
			response["document"] = s.published.Document()
			response["liveCode"] = s.liveCode
			response["liveCodeVersion"] = s.liveCodeVersion
		}
		writeJSON(w, http.StatusOK, response)
		return
	}
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	if !isLoopback(r) {
		writeJSON(w, http.StatusForbidden, errorResponse("forbidden", "publish is loopback-only"))
		return
	}

	var body struct {
		LessonID  string           `json:"lessonId"`
		SectionID string           `json:"sectionId"`
		Document  *lesson.Document `json:"document"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if body.LessonID != "" && body.LessonID != s.lesson.Manifest.ID {
		writeJSON(w, http.StatusConflict, errorResponse("draft-changed", "当前备课文件已切换"))
		return
	}
	candidate := *s.lesson
	if body.Document != nil {
		candidate.Document = *body.Document
		if candidate.Document.Title != "" {
			candidate.Manifest.Title = candidate.Document.Title
		}
	}
	if err := candidate.Publish(); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-document", err.Error()))
		return
	}
	if s.published != nil && candidate.Published.Revision <= s.published.Revision {
		candidate.Published.Revision = s.published.Revision + 1
	}
	if err := saveLocked(&candidate); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("save-failed", err.Error()))
		return
	}

	*s.lesson = candidate
	if body.SectionID != "" {
		s.sectionID = body.SectionID
	}
	s.setPublishedLocked()
	s.liveCode = make(map[string]string)
	s.liveCodeVersion = make(map[string]int64)
	s.broadcastLocked("publish", s.classroomStateLocked())
	writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "revision": s.published.Revision, "sectionIndex": s.publishedIndex,
	})
}

func (s *Server) handleSection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	var body struct {
		Index     int    `json:"index"`
		SectionID string `json:"sectionId"`
		LessonID  string `json:"lessonId"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if body.LessonID != "" && body.LessonID != s.lesson.Manifest.ID {
		writeJSON(w, http.StatusConflict, errorResponse("draft-changed", "当前备课文件已切换"))
		return
	}
	index := clampSectionIndex(body.Index, len(s.lesson.Document.Sections))
	if body.SectionID == "" && len(s.lesson.Document.Sections) > 0 {
		body.SectionID = s.lesson.Document.Sections[index].ID
	}
	s.sectionID = body.SectionID
	if s.published != nil && s.publishedLessonID == s.lesson.Manifest.ID {
		if next := sectionIndex(s.published.Sections, body.SectionID); next >= 0 {
			s.publishedIndex = next
			s.broadcastLocked("section", map[string]any{"index": next, "sectionId": body.SectionID})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "index": index})
}

type codeChange struct {
	From   int    `json:"from"`
	To     int    `json:"to"`
	Insert string `json:"insert"`
}

// handleLiveCode applies an incremental teacher demonstration edit and
// broadcasts only the change ranges. It never writes the draft or published
// document.
func (s *Server) handleLiveCode(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	var body struct {
		BlockID     string       `json:"blockId"`
		Revision    int64        `json:"revision"`
		BaseVersion int64        `json:"baseVersion"`
		Changes     []codeChange `json:"changes"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	if body.BlockID == "" {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", "blockId is required"))
		return
	}

	s.mu.Lock()
	if s.published == nil || s.publishedLessonID != s.lesson.Manifest.ID ||
		(body.Revision != 0 && body.Revision != s.published.Revision) {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, errorResponse("publication-changed", "请先发布当前课件或重新加载"))
		return
	}
	base, found := s.codeBlockCodeLocked(body.BlockID)
	if !found {
		s.mu.Unlock()
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("unknown-block", "code block not found"))
		return
	}
	if live, ok := s.liveCode[body.BlockID]; ok {
		base = live
	}
	base = normalizeEditorCode(base)
	version := s.liveCodeVersion[body.BlockID]
	if len(body.Changes) == 0 {
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version})
		return
	}
	if body.BaseVersion != version {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, map[string]any{
			"ok":       false,
			"error":    "live code version mismatch",
			"code":     "version-mismatch",
			"version":  version,
			"codeText": base,
		})
		return
	}

	next, err := applyCodeChanges(base, body.Changes)
	if err != nil {
		s.mu.Unlock()
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-change", err.Error()))
		return
	}
	if len(next) > 1<<20 {
		s.mu.Unlock()
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse("too-large", "code exceeds 1 MiB"))
		return
	}
	s.liveCode[body.BlockID] = next
	version++
	s.liveCodeVersion[body.BlockID] = version
	s.broadcastLocked("code", map[string]any{
		"blockId": body.BlockID,
		"changes": body.Changes,
		"version": version,
	})
	s.mu.Unlock()

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "version": version})
}

func (s *Server) handleLessonNew(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Title string `json:"title"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	s.mu.Lock()
	s.lesson = lesson.New(body.Title)
	s.sectionID = firstSectionID(s.lesson.Document.Sections)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleLessonOpen(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path string `json:"path"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	opened, err := lesson.Open(body.Path)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("open-failed", err.Error()))
		return
	}
	s.mu.Lock()
	s.lesson = opened
	s.sectionID = firstSectionID(s.lesson.Document.Sections)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "title": opened.Document.Title})
}

// handleLessonImport accepts raw .dadu bytes from a browser file picker and
// makes them the current in-memory lesson (no server-side path is bound).
func (s *Server) handleLessonImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	const maxImportBytes = 256 << 20
	data, err := io.ReadAll(io.LimitReader(r.Body, maxImportBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	if len(data) > maxImportBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse("too-large", "lesson file exceeds 256 MiB"))
		return
	}
	imported, err := lesson.Decode(data)
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("import-failed", err.Error()))
		return
	}
	imported.SetPath("")
	s.mu.Lock()
	s.lesson = imported
	s.sectionID = firstSectionID(s.lesson.Document.Sections)
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "title": imported.Document.Title})
}

// handleLessonExport serializes the current lesson (draft + published snapshot)
// and lets the browser save it via its normal download dialog.
func (s *Server) handleLessonExport(w http.ResponseWriter, r *http.Request) {
	var body struct {
		LessonID string           `json:"lessonId"`
		Document *lesson.Document `json:"document"`
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
			return
		}
	default:
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	s.mu.Lock()
	if body.LessonID != "" && body.LessonID != s.lesson.Manifest.ID {
		s.mu.Unlock()
		writeJSON(w, http.StatusConflict, errorResponse("draft-changed", "当前备课文件已切换"))
		return
	}
	candidate := *s.lesson
	if body.Document != nil {
		candidate.Document = *body.Document
		candidate.Manifest.Title = body.Document.Title
	}
	data, err := candidate.Encode()
	title := candidate.Document.Title
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("export-failed", err.Error()))
		return
	}
	filename := safeFilename(title) + ".dadu"
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition",
		fmt.Sprintf("attachment; filename=\"lesson.dadu\"; filename*=UTF-8''%s", url.PathEscape(filename)))
	_, _ = w.Write(data)
}

func safeFilename(title string) string {
	cleaned := strings.Map(func(r rune) rune {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			return -1
		}
		if r < 0x20 {
			return -1
		}
		return r
	}, strings.TrimSpace(title))
	if cleaned == "" {
		return "lesson"
	}
	return cleaned
}

func (s *Server) handleLessonSave(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	err := s.lesson.Save()
	path := s.lesson.Path()
	s.mu.Unlock()
	if err != nil {
		code := "save-failed"
		if errors.Is(err, lesson.ErrNoPath) {
			code = "no-path"
		}
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse(code, err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": path})
}

func (s *Server) handleLessonSaveAs(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Path     string           `json:"path"`
		LessonID string           `json:"lessonId"`
		Document *lesson.Document `json:"document"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if body.LessonID != "" && body.LessonID != s.lesson.Manifest.ID {
		writeJSON(w, http.StatusConflict, errorResponse("draft-changed", "当前备课文件已切换"))
		return
	}
	candidate := *s.lesson
	if body.Document != nil {
		candidate.Document = *body.Document
		candidate.Manifest.Title = body.Document.Title
	}
	if err := candidate.SaveAs(body.Path); err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("save-failed", err.Error()))
		return
	}
	*s.lesson = candidate
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "path": body.Path})
}

func (s *Server) handleRoster(w http.ResponseWriter, r *http.Request) {
	_ = s.roster.Reload()
	online := s.hub.onlineIPs()
	entries := s.roster.Entries()
	type row struct {
		IP         string              `json:"ip"`
		Name       string              `json:"name"`
		Online     bool                `json:"online"`
		Capability *capabilityReport   `json:"capability"`
		Reception  *classroomReception `json:"reception,omitempty"`
	}
	rows := make(map[string]row)
	for _, entry := range entries {
		rows[entry.IP] = row{IP: entry.IP, Name: entry.Name}
	}
	s.mu.Lock()
	var revision int64
	if s.published != nil {
		revision = s.published.Revision
	}
	for ip := range s.capabilities {
		item := rows[ip]
		item.IP = ip
		item.Capability = s.capabilityLocked(ip)
		rows[ip] = item
	}
	s.mu.Unlock()
	for ip, reception := range online {
		item := rows[ip]
		item.IP = ip
		item.Online = true
		if !reception.ReceivedAt.IsZero() {
			received := reception
			item.Reception = &received
		}
		rows[ip] = item
	}
	students := make([]row, 0, len(rows))
	for _, item := range rows {
		students = append(students, item)
	}
	sort.Slice(students, func(i, j int) bool { return students[i].IP < students[j].IP })
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "revision": revision, "students": students})
}

// capabilityLocked returns a copy of the report for ip, or nil. Callers must
// hold s.mu.
func (s *Server) capabilityLocked(ip string) *capabilityReport {
	report, ok := s.capabilities[ip]
	if !ok {
		return nil
	}
	report.Kernels = append([]string(nil), report.Kernels...)
	return &report
}

func (s *Server) handleAssetImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	var body struct {
		ID   string `json:"id"`
		MIME string `json:"mime"`
		Data string `json:"data"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	raw, err := base64.StdEncoding.DecodeString(body.Data)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", "data must be base64"))
		return
	}
	s.mu.Lock()
	id, err := s.lesson.ImportAsset(body.ID, body.MIME, raw)
	s.mu.Unlock()
	if err != nil {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("import-failed", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}

func (s *Server) handleAssetServe(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimPrefix(r.URL.Path, "/api/assets/")
	if id == "" {
		http.NotFound(w, r)
		return
	}
	s.mu.Lock()
	asset := s.lesson.Assets[id]
	if r.URL.Query().Has("classroom") {
		asset = nil
		if s.published != nil && r.URL.Query().Get("classroom") == s.assetVersionLocked() {
			asset = s.publishedAssets[id]
		}
	}
	s.mu.Unlock()
	if asset == nil {
		http.NotFound(w, r)
		return
	}
	contentType := asset.MIME
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	w.Header().Set("Content-Type", contentType)
	if r.URL.Query().Has("classroom") {
		w.Header().Set("Cache-Control", "public, max-age=3600")
	} else {
		w.Header().Set("Cache-Control", "no-cache")
	}
	_, _ = w.Write(asset.Data)
}

func (s *Server) handleSPA(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch {
	case r.URL.Path == "/" || r.URL.Path == "/teacher" || r.URL.Path == "/student":
		if r.URL.Path != "/student" && !isLoopback(r) {
			writeJSON(w, http.StatusForbidden, errorResponse("forbidden", "teacher page is loopback-only"))
			return
		}
		s.serveIndex(w, r)
	case strings.HasPrefix(r.URL.Path, "/assets/"):
		if strings.HasPrefix(r.URL.Path, "/assets/brythonWorker-") {
			w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'")
		}
		http.FileServer(http.FS(s.webFS)).ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

func (s *Server) serveIndex(w http.ResponseWriter, _ *http.Request) {
	const fallback = "<!doctype html><html><head><meta charset=\"utf-8\"><title>dadu</title></head><body><p>dadu webui not built</p></body></html>"
	if s.webFS != nil {
		if data, err := fs.ReadFile(s.webFS, "index.html"); err == nil {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(data)
			return
		}
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(fallback))
}

func clampSectionIndex(index, length int) int {
	if length <= 0 {
		return 0
	}
	if index < 0 {
		return 0
	}
	if index >= length {
		return length - 1
	}
	return index
}

// codeBlockCodeLocked returns the published baseline for a code block.
// Callers must hold s.mu.
func (s *Server) codeBlockCodeLocked(id string) (string, bool) {
	for _, section := range s.published.Sections {
		for _, block := range section.Blocks {
			if block.ID == id && block.Kind == lesson.KindCode {
				return block.Code, true
			}
		}
	}
	return "", false
}

// CodeMirror uses LF for line breaks even when a saved lesson uses CRLF.
func normalizeEditorCode(code string) string {
	return strings.ReplaceAll(strings.ReplaceAll(code, "\r\n", "\n"), "\r", "\n")
}

// applyCodeChanges applies CodeMirror-style UTF-16 offsets to a Go string.
func applyCodeChanges(base string, changes []codeChange) (string, error) {
	current := base
	ordered := append([]codeChange(nil), changes...)
	sort.SliceStable(ordered, func(i, j int) bool {
		return ordered[i].From > ordered[j].From
	})
	for _, change := range ordered {
		if change.From < 0 || change.To < change.From {
			return "", fmt.Errorf("invalid change range [%d,%d]", change.From, change.To)
		}
		from, ok := utf16IndexToByte(current, change.From)
		if !ok {
			return "", fmt.Errorf("change start %d is out of range", change.From)
		}
		to, ok := utf16IndexToByte(current, change.To)
		if !ok {
			return "", fmt.Errorf("change end %d is out of range", change.To)
		}
		current = current[:from] + change.Insert + current[to:]
	}
	return current, nil
}

// utf16IndexToByte converts a JavaScript string offset (UTF-16 code units)
// to a byte offset in a Go string.
func utf16IndexToByte(text string, index int) (int, bool) {
	if index == 0 {
		return 0, true
	}
	units := 0
	for byteIndex, r := range text {
		if units == index {
			return byteIndex, true
		}
		if r > 0xFFFF {
			units += 2
		} else {
			units++
		}
		if units > index {
			return 0, false
		}
	}
	if units == index {
		return len(text), true
	}
	return 0, false
}

func copyStringMap(in map[string]string) map[string]string {
	out := make(map[string]string, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func copyInt64Map(in map[string]int64) map[string]int64 {
	out := make(map[string]int64, len(in))
	for key, value := range in {
		out[key] = value
	}
	return out
}

func firstSectionID(sections []lesson.Section) string {
	if len(sections) == 0 {
		return ""
	}
	return sections[0].ID
}

func sectionIndex(sections []lesson.Section, id string) int {
	for index, section := range sections {
		if section.ID == id {
			return index
		}
	}
	return -1
}

func (s *Server) setPublishedLocked() {
	if s.lesson.Published == nil {
		return
	}
	s.published = s.lesson.Published
	s.publishedLessonID = s.lesson.Manifest.ID
	s.publishedIndex = clampSectionIndex(sectionIndex(s.published.Sections, s.sectionID), len(s.published.Sections))
	s.publishedAssets = make(map[string]*lesson.Asset, len(s.lesson.Assets))
	for id, asset := range s.lesson.Assets {
		s.publishedAssets[id] = asset
	}
}

func (s *Server) assetVersionLocked() string {
	return fmt.Sprintf("%s:%d", s.classroomID, s.published.Revision)
}

func (s *Server) classroomStateLocked() map[string]any {
	state := map[string]any{
		"classroomId":  s.classroomID,
		"sequence":     s.eventSequence,
		"revision":     int64(0),
		"hasPublished": s.published != nil,
		"sectionIndex": s.publishedIndex,
	}
	if s.published != nil {
		state["revision"] = s.published.Revision
		state["lessonId"] = s.publishedLessonID
		state["assetVersion"] = s.assetVersionLocked()
	}
	return state
}

func (s *Server) broadcastLocked(kind string, message map[string]any) {
	s.eventSequence++
	message["type"] = kind
	message["sequence"] = s.eventSequence
	message["classroomId"] = s.classroomID
	message["revision"] = s.published.Revision
	data, _ := json.Marshal(message)
	s.hub.broadcast(data)
}

// saveLocked persists the lesson when it has a path; an unsaved in-memory
// lesson is allowed to stay in memory (e.g. default template before first save).
func saveLocked(l *lesson.Lesson) error {
	if l.Path() == "" {
		return nil
	}
	return l.Save()
}
