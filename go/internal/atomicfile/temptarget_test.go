package atomicfile

import (
	"strings"
	"testing"
)

// tempTarget reads a name as a temp file's only in the writer's own form
// (createTemp: a dot, the target's name, tempMark, a Uint32 as %d writes
// it), and no name stops it: the sweep at start reads every name in the
// data folder and the uploads folders.
func TestTempTargetNames(t *testing.T) {
	long := strings.Repeat("ä", 120) + ".png"
	for _, c := range []struct {
		name, target string
		ok           bool
	}{
		{"", "", false}, {"a", "", false}, {"go", "", false}, {".", "", false},
		{".tmp-", "", false}, {".tmp-1", "", false}, {"..tmp-1", "", false},
		{".a.tmp-", "", false}, {".a.tmp-1x", "", false}, {".a.tmp--1", "", false},
		{".a.tmp-+1", "", false}, {".a.tmp- 1", "", false}, {".a.tmp-٣", "", false},
		{".a.tmp-01", "", false}, {".a.tmp-4294967296", "", false}, {".a.tmp-12345678901", "", false},
		{"a.md.tmp-3", "", false}, {"ä.tmp-1", "", false}, {".a.tmp-1\x00", "", false},
		{".a.tmp-0", "a", true}, {".a.tmp-1", "a", true}, {".a.tmp-4294967295", "a", true},
		{".ä.png.tmp-42", "ä.png", true}, {"." + long + ".tmp-7", long, true},
		{"..zone-format.tmp-3", ".zone-format", true}, {".a.tmp-1.tmp-2", "a.tmp-1", true},
	} {
		target, ok := tempTarget(c.name)
		if target != c.target || ok != c.ok {
			t.Errorf("tempTarget(%q) = %q, %v; want %q, %v", c.name, target, ok, c.target, c.ok)
		}
	}
}

// No name stops tempTarget, and what it reads as a temp file's name is
// one the writer makes for that target.
func FuzzTempTarget(f *testing.F) {
	for _, s := range []string{"", "a", ".tmp-", "..tmp-1", ".a.tmp-", ".a.tmp-1x", ".ä.tmp-42", ".a.tmp-4294967295"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		target, ok := tempTarget(name)
		if ok && (target == "" || !strings.HasPrefix(name, "."+target+tempMark)) {
			t.Errorf("tempTarget(%q) = %q", name, target)
		}
	})
}
