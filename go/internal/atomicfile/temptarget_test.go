package atomicfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tempTarget reads a name as a temp file's only in the writer's own form
// (createTemp: a dot, the target's name, tempMark, a Uint32 as %d writes
// it), and no name stops it: the sweep at start reads every name in the
// data folder and the uploads folders; IsTemp says the same.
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
		{".~.tmp-5", "", true}, {".~~.tmp-5", "~~", true}, {"~.tmp-5", "", false},
	} {
		target, ok := tempTarget(c.name)
		if target != c.target || ok != c.ok {
			t.Errorf("tempTarget(%q) = %q, %v; want %q, %v", c.name, target, ok, c.target, c.ok)
		}
		if IsTemp(c.name) != c.ok {
			t.Errorf("IsTemp(%q) = %v; want %v", c.name, !c.ok, c.ok)
		}
	}
}

// No name stops tempTarget, and what it reads as a temp file's name is
// one the writer makes for that target, or a short one (shortTemp).
func FuzzTempTarget(f *testing.F) {
	for _, s := range []string{"", "a", ".tmp-", "..tmp-1", ".a.tmp-", ".a.tmp-1x", ".ä.tmp-42", ".a.tmp-4294967295"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, name string) {
		target, ok := tempTarget(name)
		if short := "." + shortTemp + tempMark; ok && (target == "" && !strings.HasPrefix(name, short) || target != "" && !strings.HasPrefix(name, "."+target+tempMark)) {
			t.Errorf("tempTarget(%q) = %q", name, target)
		}
	})
}

// A name too long for its temp file's name to fit in the file system's
// 255 bytes (250 bytes: the temp's would be up to 266) is written all the
// same, a single write and a batch's, its temp file named short (shortTemp,
// "." + shortTemp + tempMark + a number), which TempsIn finds and
// DropTemps of no target takes away; a name that fits keeps the long form.
// Not parallel: it swaps beforeRename.
func TestALongNameIsWrittenThroughAShortTemp(t *testing.T) {
	dir := t.TempDir()
	long := filepath.Join(dir, strings.Repeat("ä", 123)+".pdf")
	var temps []string
	was := beforeRename
	beforeRename = func(tmp string) error { temps = append(temps, filepath.Base(tmp)); return nil }
	defer func() { beforeRename = was }()
	if err := Write(long, "one"); err != nil {
		t.Fatal(err)
	}
	staged, errs := StageSynced([]string{long}, []string{"two"})
	if errs[0] != nil {
		t.Fatal(errs[0])
	}
	if err := staged[0].Place(); err != nil {
		t.Fatal(err)
	}
	if err := Write(filepath.Join(dir, "short.md"), "x"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(long); string(b) != "two" {
		t.Errorf("the long name holds %q", b)
	}
	if len(temps) != 3 || !strings.HasPrefix(temps[0], "."+shortTemp+tempMark) || !strings.HasPrefix(temps[1], "."+shortTemp+tempMark) ||
		!strings.HasPrefix(temps[2], ".short.md"+tempMark) {
		t.Errorf("the temp files: %q", temps)
	}
	if target, ok := tempTarget(temps[0]); !ok || target != "" {
		t.Errorf("tempTarget(%q) = %q, %v", temps[0], target, ok)
	}
	left := filepath.Join(dir, "."+shortTemp+tempMark+"5")
	if err := os.WriteFile(left, nil, 0o666); err != nil {
		t.Fatal(err)
	}
	if got := DropTemps(long); len(got) != 0 {
		t.Errorf("DropTemps of a long name took away %q", got)
	}
	if got, _ := TempsIn(dir); len(got) != 1 || got[0] != left {
		t.Errorf("TempsIn: %q", got)
	}
}
