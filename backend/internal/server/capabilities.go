package server

import (
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// capabilityReport is the whitelisted shape a student machine may report
// about its local Jupyter (probe result of shared/local-executor). It is
// informational only: the server never executes code and never trusts local
// run results (tianji ADR-0005 trust boundary).
type capabilityReport struct {
	Reachable       bool      `json:"reachable"`
	PythonAvailable bool      `json:"pythonAvailable"`
	Kernels         []string  `json:"kernels"`
	ProbeError      string    `json:"probeError"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

const (
	capabilityMaxBodyBytes = 8 << 10
	capabilityMaxKernels   = 32
	capabilityMaxNameLen   = 64
	capabilityMaxErrorLen  = 512
	// capabilityMinInterval throttles repeat reports per IP.
	capabilityMinInterval = time.Second
)

// handleCapabilities accepts student capability reports. This is the only
// write endpoint open to non-loopback clients, so it is deliberately narrow:
// small body, whitelisted fields, per-IP rate limit, in-memory only.
func (s *Server) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, errorResponse("method", "method not allowed"))
		return
	}
	data, err := io.ReadAll(io.LimitReader(r.Body, capabilityMaxBodyBytes+1))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	if len(data) > capabilityMaxBodyBytes {
		writeJSON(w, http.StatusRequestEntityTooLarge, errorResponse("too-large", "capability report exceeds 8 KiB"))
		return
	}
	var body struct {
		Reachable       bool     `json:"reachable"`
		PythonAvailable bool     `json:"pythonAvailable"`
		Kernels         []string `json:"kernels"`
		ProbeError      string   `json:"probeError"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse("bad-request", err.Error()))
		return
	}
	if len(body.Kernels) > capabilityMaxKernels {
		writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-report", "too many kernels"))
		return
	}
	for _, name := range body.Kernels {
		if len(name) > capabilityMaxNameLen {
			writeJSON(w, http.StatusUnprocessableEntity, errorResponse("invalid-report", "kernel name too long"))
			return
		}
	}
	if len(body.ProbeError) > capabilityMaxErrorLen {
		body.ProbeError = body.ProbeError[:capabilityMaxErrorLen]
	}

	ip := clientIP(r)
	now := time.Now()
	s.mu.Lock()
	if prev, ok := s.capabilities[ip]; ok && now.Sub(prev.UpdatedAt) < capabilityMinInterval {
		s.mu.Unlock()
		writeJSON(w, http.StatusTooManyRequests, errorResponse("rate-limited", "reporting too frequently"))
		return
	}
	s.capabilities[ip] = capabilityReport{
		Reachable:       body.Reachable,
		PythonAvailable: body.PythonAvailable,
		Kernels:         append([]string(nil), body.Kernels...),
		ProbeError:      body.ProbeError,
		UpdatedAt:       now,
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}