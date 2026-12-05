package roster

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// Entry maps one student IP address to a name.
type Entry struct {
	IP   string `json:"ip"`
	Name string `json:"name"`
}

// Roster maps static IPs to student names and hot-reloads on file change.
type Roster struct {
	mu      sync.RWMutex
	path    string
	entries []Entry
	byIP    map[string]string
}

// Load reads and validates a Python dictionary or a legacy JSON roster.
func Load(path string) (*Roster, error) {
	r := &Roster{path: path}
	if err := r.reload(); err != nil {
		return nil, err
	}
	return r, nil
}

// LoadEmpty returns a roster with no entries (used when no file is configured).
func LoadEmpty() *Roster {
	return &Roster{byIP: map[string]string{}}
}

func (r *Roster) reload() error {
	data, err := os.ReadFile(r.path)
	if err != nil {
		return err
	}
	entries, err := parseEntries(r.path, data)
	if err != nil {
		return fmt.Errorf("parse roster: %w", err)
	}
	if err := validate(entries); err != nil {
		return fmt.Errorf("invalid roster: %w", err)
	}

	byIP := make(map[string]string, len(entries))
	for _, entry := range entries {
		byIP[entry.IP] = entry.Name
	}
	r.mu.Lock()
	r.entries = entries
	r.byIP = byIP
	r.mu.Unlock()
	return nil
}

func parseEntries(path string, data []byte) ([]Entry, error) {
	if strings.EqualFold(filepath.Ext(path), ".py") {
		return parsePythonRoster(string(data))
	}
	var payload struct {
		Students []Entry `json:"students"`
	}
	err := json.Unmarshal(data, &payload)
	return payload.Students, err
}

// Reload re-reads the file unconditionally (used after modification).
func (r *Roster) Reload() error {
	if r.path == "" {
		return nil
	}
	return r.reload()
}

// Name returns the student name for an IP, or "" when unregistered.
func (r *Roster) Name(ip string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if r.byIP == nil {
		return ""
	}
	return r.byIP[ip]
}

// Entries returns a copy of the ordered student list.
func (r *Roster) Entries() []Entry {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Entry, len(r.entries))
	copy(out, r.entries)
	return out
}

func validate(entries []Entry) error {
	seen := make(map[string]bool, len(entries))
	for _, entry := range entries {
		ip := strings.TrimSpace(entry.IP)
		name := strings.TrimSpace(entry.Name)
		if parsed := net.ParseIP(ip); parsed == nil {
			return fmt.Errorf("invalid IP %q", entry.IP)
		}
		if name == "" {
			return fmt.Errorf("empty name for IP %q", ip)
		}
		if seen[ip] {
			return fmt.Errorf("duplicate IP %q", ip)
		}
		seen[ip] = true
	}
	return nil
}

// SortedIPs returns the registered IPs in lexical order.
func (r *Roster) SortedIPs() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	ips := make([]string, 0, len(r.byIP))
	for ip := range r.byIP {
		ips = append(ips, ip)
	}
	sort.Strings(ips)
	return ips
}
