package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"dadu/internal/lesson"
	"dadu/internal/roster"
)

func reportCapability(t *testing.T, s *Server, ip, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/capabilities", strings.NewReader(body))
	req.RemoteAddr = ip + ":40000"
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

func TestCapabilityReportAndRosterJoin(t *testing.T) {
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

	// Students report from arbitrary (non-loopback) IPs: this endpoint must accept them.
	rec := reportCapability(t, s, "192.168.1.20",
		`{"reachable":true,"pythonAvailable":true,"kernels":["python3"]}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("report code = %d, body=%s", rec.Code, rec.Body.String())
	}
	// A machine outside roster.json must still show up (by IP).
	rec = reportCapability(t, s, "192.168.1.21",
		`{"reachable":false,"pythonAvailable":false,"kernels":[],"probeError":"Failed to fetch"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("report code = %d", rec.Code)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/roster", nil)
	req.RemoteAddr = "127.0.0.1:5555"
	rosterRec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rosterRec, req)
	if rosterRec.Code != http.StatusOK {
		t.Fatalf("roster code = %d", rosterRec.Code)
	}
	var payload struct {
		Students []struct {
			IP         string `json:"ip"`
			Name       string `json:"name"`
			Capability *struct {
				Reachable       bool     `json:"reachable"`
				PythonAvailable bool     `json:"pythonAvailable"`
				Kernels         []string `json:"kernels"`
				ProbeError      string   `json:"probeError"`
				UpdatedAt       string   `json:"updatedAt"`
			} `json:"capability"`
		} `json:"students"`
	}
	if err := json.Unmarshal(rosterRec.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	if len(payload.Students) != 2 {
		t.Fatalf("students = %+v", payload.Students)
	}
	byIP := map[string]int{}
	for i, row := range payload.Students {
		byIP[row.IP] = i
	}
	named := payload.Students[byIP["192.168.1.20"]]
	if named.Name != "王五" || named.Capability == nil || !named.Capability.PythonAvailable {
		t.Fatalf("named row = %+v", named)
	}
	if named.Capability.UpdatedAt == "" {
		t.Fatalf("updatedAt missing: %+v", named.Capability)
	}
	unnamed := payload.Students[byIP["192.168.1.21"]]
	if unnamed.Name != "" || unnamed.Capability == nil || unnamed.Capability.Reachable {
		t.Fatalf("unnamed row = %+v", unnamed)
	}
	if unnamed.Capability.ProbeError != "Failed to fetch" {
		t.Fatalf("probeError = %q", unnamed.Capability.ProbeError)
	}
}

func TestCapabilityReportLimits(t *testing.T) {
	s := New(Config{Lesson: lesson.New("x")})

	// Method guard.
	req := httptest.NewRequest(http.MethodGet, "/api/capabilities", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET code = %d", rec.Code)
	}

	// Bad JSON.
	if rec := reportCapability(t, s, "192.168.1.30", `{bad`); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad json code = %d", rec.Code)
	}

	// Oversized body.
	huge := `{"probeError":"` + strings.Repeat("x", capabilityMaxBodyBytes) + `"}`
	if rec := reportCapability(t, s, "192.168.1.31", huge); rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize code = %d", rec.Code)
	}

	// Too many kernels.
	kernels := make([]string, capabilityMaxKernels+1)
	for i := range kernels {
		kernels[i] = "python3"
	}
	body, _ := json.Marshal(map[string]any{"reachable": true, "kernels": kernels})
	if rec := reportCapability(t, s, "192.168.1.32", string(body)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("too many kernels code = %d", rec.Code)
	}

	// Overlong kernel name.
	body, _ = json.Marshal(map[string]any{"kernels": []string{strings.Repeat("k", capabilityMaxNameLen+1)}})
	if rec := reportCapability(t, s, "192.168.1.33", string(body)); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("long kernel name code = %d", rec.Code)
	}

	// probeError is truncated, not rejected.
	body, _ = json.Marshal(map[string]any{"probeError": strings.Repeat("e", capabilityMaxErrorLen+100)})
	if rec := reportCapability(t, s, "192.168.1.34", string(body)); rec.Code != http.StatusOK {
		t.Fatalf("long probeError code = %d", rec.Code)
	}
	s.mu.Lock()
	stored := s.capabilities["192.168.1.34"]
	s.mu.Unlock()
	if len(stored.ProbeError) != capabilityMaxErrorLen {
		t.Fatalf("probeError len = %d", len(stored.ProbeError))
	}
}

func TestCapabilityReportRateLimit(t *testing.T) {
	s := New(Config{Lesson: lesson.New("x")})
	if rec := reportCapability(t, s, "192.168.1.40", `{"reachable":true}`); rec.Code != http.StatusOK {
		t.Fatalf("first report code = %d", rec.Code)
	}
	if rec := reportCapability(t, s, "192.168.1.40", `{"reachable":true}`); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second report code = %d", rec.Code)
	}
	// A different IP is unaffected.
	if rec := reportCapability(t, s, "192.168.1.41", `{"reachable":true}`); rec.Code != http.StatusOK {
		t.Fatalf("other ip code = %d", rec.Code)
	}
}

func TestRosterStillLoopbackOnly(t *testing.T) {
	s := New(Config{Lesson: lesson.New("x")})
	req := httptest.NewRequest(http.MethodGet, "/api/roster", nil)
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-loopback roster code = %d", rec.Code)
	}
}