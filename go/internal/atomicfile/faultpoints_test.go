//go:build faultpoints

package atomicfile

import (
	"errors"
	"fmt"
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
		"StageSynced": func() error {
			s, errs := StageSynced([]string{a}, []string{"new"})
			return errors.Join(errs[0], s[0].Place())
		},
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

// A fault at write in the middle of a batch (StageSynced) stops it
// there: the files placed before hold their new text whole, the one
// stopped and those after their old, and no temp file is left once the
// rest are dropped.
func TestAFaultInABatchLeavesEachFileWhole(t *testing.T) {
	t.Cleanup(func() { setFault("") })
	dir := t.TempDir()
	var paths, texts []string
	for i := range 6 {
		p := filepath.Join(dir, fmt.Sprintf("p%d.md", i))
		if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
			t.Fatal(err)
		}
		paths, texts = append(paths, p), append(texts, fmt.Sprintf("new text %d", i))
	}
	if err := setFault("write:3:fail"); err != nil {
		t.Fatal(err)
	}
	staged, errs := StageSynced(paths, texts)
	stopped := -1
	for i, s := range staged {
		if errs[i] != nil {
			t.Fatalf("%s not staged: %v", paths[i], errs[i])
		}
		if stopped >= 0 {
			s.Drop()
		} else if err := s.Place(); err != nil {
			stopped = i
		}
	}
	if stopped != 2 {
		t.Errorf("stopped at file %d, want 2", stopped)
	}
	for i, p := range paths {
		want := texts[i]
		if i >= 2 {
			want = "old"
		}
		if got, err := os.ReadFile(p); err != nil || string(got) != want {
			t.Errorf("%s holds %q (%v), want %q", p, got, err, want)
		}
	}
	if temps, err := TempsIn(dir); err != nil || len(temps) != 0 {
		t.Errorf("temp files left: %v (%v)", temps, err)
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
