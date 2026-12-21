package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRenamePairs: takeRenamePair on what the folder has: source only
// (renamed, the archive's folders owner-only, the fault points called),
// target only (done), both with a later rename that refilled the source
// (done) and without (refused), neither (refused).
func TestRenamePairs(t *testing.T) {
	const arch = ".zone/archive/format-3/tree/a"
	cases := []struct {
		name    string
		have    []string
		rs      []formatRename
		i       int
		wantErr string
		points  int
		moved   bool
	}{
		{"source only", []string{"a/f"}, []formatRename{{"a", arch}}, 0, "", 2, true},
		{"target only", []string{arch + "/f"}, []formatRename{{"a", arch}}, 0, "", 0, false},
		{"both, refilled", []string{"a/g", arch + "/f"},
			[]formatRename{{"a", arch}, {"new/a", "a"}}, 0, "", 0, false},
		{"both, not refilled", []string{"a/f", arch + "/f"}, []formatRename{{"a", arch}}, 0, "are both there", 0, false},
		{"neither", nil, []formatRename{{"a", arch}}, 0, "neither", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, rel := range c.have {
				formatFrameWrite(t, dir, rel, "x")
			}
			points := 0
			err := takeRenamePair(dir, c.rs, c.i, func(string, string) error { points++; return nil })
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if points != c.points {
				t.Errorf("fault points = %d, want %d", points, c.points)
			}
			if c.moved {
				if _, err := os.Lstat(filepath.Join(dir, "a")); err == nil {
					t.Error("source still there")
				}
				if _, err := os.Lstat(filepath.Join(dir, arch, "f")); err != nil {
					t.Error(err)
				}
				fi, err := os.Stat(filepath.Join(dir, ".zone/archive/format-3/tree"))
				if err != nil || fi.Mode().Perm() != 0o700 {
					t.Errorf("archive folder = %v, %v; want 0700", fi, err)
				}
			}
		})
	}
}
