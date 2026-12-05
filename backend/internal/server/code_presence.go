package server

import (
	"encoding/json"
	"net/http"

	"dadu/internal/lesson"
)

type codePointer struct {
	Pos   int     `json:"pos"`
	DX    float64 `json:"dx"`
	DY    float64 `json:"dy"`
	Click int64   `json:"click,omitempty"`
}

type codeSelection struct {
	Anchor int `json:"anchor"`
	Head   int `json:"head"`
}

type codePresence struct {
	Pointer   *codePointer   `json:"pointer"`
	Selection *codeSelection `json:"selection"`
}

func (s *Server) handleCodePresence(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	var body struct {
		BlockID  string        `json:"blockId"`
		Revision int64         `json:"revision"`
		Version  int64         `json:"version"`
		Presence *codePresence `json:"presence"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.published == nil || s.publishedLessonID != s.lesson.Manifest.ID ||
		body.Revision != s.published.Revision || body.Version != s.liveCodeVersion[body.BlockID] {
		writeJSON(w, http.StatusConflict, errorResponse("stale-presence", "code version changed"))
		return
	}
	if body.Presence != nil {
		var code string
		var found bool
		if s.publishedIndex < len(s.published.Sections) {
			for _, block := range s.published.Sections[s.publishedIndex].Blocks {
				if block.ID == body.BlockID && block.Kind == lesson.KindCode {
					code, found = block.Code, true
					break
				}
			}
		}
		if !found {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse("unknown-block", "code block not in the active section"))
			return
		}
		if live, ok := s.liveCode[body.BlockID]; ok {
			code = live
		}
		code = normalizeEditorCode(code)
		validPosition := func(pos int) bool {
			_, ok := utf16IndexToByte(code, pos)
			return ok
		}
		pointer, selection := body.Presence.Pointer, body.Presence.Selection
		if (pointer != nil && !validPosition(pointer.Pos)) ||
			(selection != nil && (!validPosition(selection.Anchor) || !validPosition(selection.Head))) {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-position", "position outside code"))
			return
		}
	}
	data, _ := json.Marshal(map[string]any{
		"type": "code-presence", "classroomId": s.classroomID, "revision": body.Revision,
		"blockId": body.BlockID, "version": body.Version, "presence": body.Presence, "sequence": s.eventSequence,
	})
	s.hub.broadcastPresence(data)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
