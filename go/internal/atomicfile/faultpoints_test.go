//go:build faultpoints

package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The fault point fails the nth write that comes to its step, and only it;
// a value it can't read is an error.
func TestFaultFromFailsTheNthAtItsStep(t *testing.T) {
	stop, err := faultFrom("sync:2:fail")
	if err != nil {
		t.Fatal(err)
	}
	got := []bool{stop("sync", "a") != nil, stop("write", "b") != nil, stop("sync", "c") != nil, stop("sync", "d") != nil}
	if want := []bool{false, false, true, false}; !equalBools(got, want) {
		t.Errorf("sync:2:fail failed %v, want %v", got, want)
	}
	for _, v := range []string{"sync", "sync:0:fail", "sync:x:kill", "sync:1:stop", "sync:1:fail:more"} {
		if _, err := faultFrom(v); err == nil {
			t.Errorf("ZONE_FAULT=%q: no error", v)
		}
	}
}

// A synced write, Rename and Remove ask the fault point at write: each
// fails there and leaves the file as it was; a plain write doesn't ask.
func TestTheWritesAskTheFaultPoint(t *testing.T) {
	t.Cleanup(func() { setFault("") })
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for name, write := range map[string]func() error{
		"WriteSynced":     func() error { return WriteSynced(a, "new") },
		"WriteFromSynced": func() error { return WriteFromSynced(a, strings.NewReader("new"), 0) },
		"Rename":          func() error { return Rename(a, b) },
		"Remove":          func() error { return Remove(a) },
	} {
		if err := os.WriteFile(a, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := setFault("write:1:fail"); err != nil {
			t.Fatal(err)
		}
		if err := write(); err == nil {
			t.Errorf("%s: no error at the fault point", name)
		}
		if got, err := os.ReadFile(a); err != nil || string(got) != "old" {
			t.Errorf("%s: a is %q (%v), want it as it was", name, got, err)
		}
	}
	if err := setFault("write:1:fail"); err != nil {
		t.Fatal(err)
	}
	if err := Write(a, "plain"); err != nil {
		t.Errorf("Write asked the fault point: %v", err)
	}
}

func equalBools(a, b []bool) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
