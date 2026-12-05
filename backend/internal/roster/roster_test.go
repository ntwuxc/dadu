package roster

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadAndLookup(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "roster.json")
	writeRoster(t, path, `{"students":[{"ip":"192.168.1.10","name":"张三"},{"ip":"192.168.1.11","name":"李四"}]}`)

	r, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got := r.Name("192.168.1.10"); got != "张三" {
		t.Fatalf("Name(192.168.1.10) = %q", got)
	}
	if got := r.Name("192.168.1.99"); got != "" {
		t.Fatalf("unregistered IP returned %q", got)
	}
	if got := len(r.Entries()); got != 2 {
		t.Fatalf("Entries() len = %d", got)
	}
}

func TestValidateRejectsBadInput(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "roster.json")

	writeRoster(t, path, `{"students":[{"ip":"not-an-ip","name":"x"}]}`)
	if _, err := Load(path); err == nil {
		t.Fatal("expected invalid IP error")
	}

	writeRoster(t, path, `{"students":[{"ip":"192.168.1.10","name":""}]}`)
	if _, err := Load(path); err == nil {
		t.Fatal("expected empty name error")
	}

	writeRoster(t, path, `{"students":[{"ip":"192.168.1.10","name":"a"},{"ip":"192.168.1.10","name":"b"}]}`)
	if _, err := Load(path); err == nil {
		t.Fatal("expected duplicate IP error")
	}
}

func TestReloadPicksUpChanges(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "roster.json")
	writeRoster(t, path, `{"students":[{"ip":"192.168.1.10","name":"张三"}]}`)

	r, err := Load(path)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	writeRoster(t, path, `{"students":[{"ip":"192.168.1.10","name":"张三"},{"ip":"192.168.1.11","name":"李四"}]}`)
	if err := r.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got := r.Name("192.168.1.11"); got != "李四" {
		t.Fatalf("reload did not pick up new entry, got %q", got)
	}
}

func TestPythonRosterReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "student-list.py")
	writeRoster(t, path, `# IP to name
STUDENTS = {
    "192.168.1.10": "张三",
    '192.168.1.11': '李四', # trailing comma
}
`)
	r, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Name("192.168.1.11"); got != "李四" {
		t.Fatalf("name = %q", got)
	}
	writeRoster(t, path, `STUDENTS = {"192.168.1.11": str("李四")}`)
	if err := r.Reload(); err == nil {
		t.Fatal("expected a literal dictionary")
	}
	if got := r.Name("192.168.1.11"); got != "李四" {
		t.Fatalf("failed reload changed name to %q", got)
	}
	writeRoster(t, path, `STUDENTS = {"192.168.1.11": "王五"}`)
	if err := r.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := r.Name("192.168.1.11"); got != "王五" {
		t.Fatalf("reloaded name = %q", got)
	}
}

func writeRoster(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write roster: %v", err)
	}
}
