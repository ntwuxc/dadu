package server

import (
	"encoding/json"
	"mime"
	"net/http"
)

type pointerPosition struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
}

func (p pointerPosition) valid() bool {
	return p.X >= 0 && p.X <= 1 && p.Y >= 0 && p.Y <= 1
}

type pagePointer struct {
	pointerPosition
	Anchor *struct {
		ID string `json:"id"`
		pointerPosition
	} `json:"anchor,omitempty"`
}

func (s *Server) handlePagePointer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	if mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type")); err != nil || mediaType != "application/json" {
		writeJSON(w, http.StatusUnsupportedMediaType, errorResponse("content-type", "expected application/json"))
		return
	}
	var body struct {
		Revision  int64        `json:"revision"`
		SectionID string       `json:"sectionId"`
		Pointer   *pagePointer `json:"pointer"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	pointer := body.Pointer
	if pointer != nil && (!pointer.valid() ||
		(pointer.Anchor != nil && (pointer.Anchor.ID == "" || !pointer.Anchor.valid()))) {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-position", "pointer outside page or anchor"))
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if pointer != nil && (s.published == nil || s.publishedLessonID != s.lesson.Manifest.ID ||
		body.Revision != s.published.Revision || body.SectionID == "" ||
		s.publishedIndex >= len(s.published.Sections) ||
		body.SectionID != s.published.Sections[s.publishedIndex].ID) {
		writeJSON(w, http.StatusConflict, errorResponse("stale-pointer", "published section changed"))
		return
	}
	data, _ := json.Marshal(map[string]any{
		"type": "page-pointer", "classroomId": s.classroomID, "revision": body.Revision,
		"sectionId": body.SectionID, "pointer": pointer,
	})
	s.hub.broadcastPagePointer(data)
	w.WriteHeader(http.StatusNoContent)
}
