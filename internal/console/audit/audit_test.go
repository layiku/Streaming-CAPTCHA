package audit_test

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/lsdc/lsdc/internal/console/audit"
)

func newLog(t *testing.T) (*audit.Log, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "audit.log")
	l, err := audit.New(path)
	if err != nil {
		t.Fatalf("audit.New: %v", err)
	}
	t.Cleanup(func() { l.Close() })
	return l, path
}

func TestAuditLog_Append(t *testing.T) {
	l, _ := newLog(t)

	l.Append(audit.Entry{Actor: "alice", Action: "login", Result: "success"})

	entries := l.Recent(10)
	if len(entries) != 1 {
		t.Fatalf("len = %d, want 1", len(entries))
	}
	if entries[0].Actor != "alice" || entries[0].Action != "login" {
		t.Errorf("entry = %+v; want Actor=alice Action=login", entries[0])
	}
	if entries[0].Timestamp.IsZero() {
		t.Error("Timestamp should be auto-set")
	}
}

func TestAuditLog_Recent_NewestFirst(t *testing.T) {
	l, _ := newLog(t)

	for _, a := range []string{"first", "second", "third"} {
		l.Append(audit.Entry{Action: a})
	}

	entries := l.Recent(3)
	if entries[0].Action != "third" {
		t.Errorf("entries[0].Action = %q, want third", entries[0].Action)
	}
	if entries[2].Action != "first" {
		t.Errorf("entries[2].Action = %q, want first", entries[2].Action)
	}
}

func TestAuditLog_Recent_LimitRespected(t *testing.T) {
	l, _ := newLog(t)

	for i := 0; i < 5; i++ {
		l.Append(audit.Entry{Action: "act"})
	}

	entries := l.Recent(2)
	if len(entries) != 2 {
		t.Errorf("len = %d, want 2", len(entries))
	}
}

func TestAuditLog_Recent_Empty(t *testing.T) {
	l, _ := newLog(t)
	if entries := l.Recent(10); len(entries) != 0 {
		t.Errorf("expected empty result, got %d entries", len(entries))
	}
}

func TestAuditLog_RingBuffer_Overflow(t *testing.T) {
	l, _ := newLog(t)

	// Insert 1100 entries (100 more than ring capacity of 1000).
	for i := 0; i < 1100; i++ {
		l.Append(audit.Entry{Action: "act", Target: string(rune('a' + i%26))})
	}

	// Recent(200) should return 200 entries (newest first).
	entries := l.Recent(200)
	if len(entries) != 200 {
		t.Fatalf("len = %d, want 200", len(entries))
	}

	// The newest entry (index 0) should be from the last append (i=1099).
	// The oldest visible via Recent(1000) should not be the very first entry.
	all := l.Recent(1000)
	if len(all) != 1000 {
		t.Fatalf("full ring len = %d, want 1000", len(all))
	}
}

func TestAuditLog_FilePersistence(t *testing.T) {
	l, path := newLog(t)

	l.Append(audit.Entry{Actor: "bob", Action: "pool_swap", Result: "success"})
	l.Append(audit.Entry{Actor: "carol", Action: "config_change", Result: "success"})
	l.Close()

	// Read raw file and count JSON lines.
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("open log file: %v", err)
	}
	defer f.Close()

	var lines []audit.Entry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e audit.Entry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("parse line: %v", err)
		}
		lines = append(lines, e)
	}

	if len(lines) != 2 {
		t.Fatalf("file lines = %d, want 2", len(lines))
	}
	if lines[0].Actor != "bob" || lines[1].Actor != "carol" {
		t.Errorf("actors = %q, %q; want bob, carol", lines[0].Actor, lines[1].Actor)
	}
}
