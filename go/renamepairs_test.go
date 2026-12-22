package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/modetest"
)

// TestRenamePairs: takeRenamePair on what the folder has: source only
// (renamed, the caller's archive folders owner-only, whichever archive
// it is, the fault points called), target only (done), both with a later
// rename that refilled the source, done or with only its folders made
// (done), and without (refused, naming the one that is neither the
// archive's nor the stage's), an empty _assets/ an older Zonewiki made
// again (removed, done) and one that holds something (refused), neither (refused). A have entry ending
// in "/" is a folder alone.
func TestRenamePairs(t *testing.T) {
	const fmtArch, adoptArch = ".zone/archive/before-format-4", ".zone/archive/adopted"
	const arch, assets = fmtArch + "/tree/a", fmtArch + "/tree/_assets"
	cases := []struct {
		name    string
		archive string
		have    []string
		rs      []formatRename
		wantErr string
		points  int
		moved   bool
	}{
		{"source only", fmtArch, []string{"a/f"}, []formatRename{{"a", arch}}, "", 2, true},
		{"source only, another archive", adoptArch, []string{"a/f"}, []formatRename{{"a", adoptArch + "/tree/a"}}, "", 2, true},
		{"target only", fmtArch, []string{arch + "/f"}, []formatRename{{"a", arch}}, "", 0, false},
		{"both, refilled", fmtArch, []string{"a/g", arch + "/f"},
			[]formatRename{{"a", arch}, {"new/a", "a"}}, "", 0, false},
		{"both, refilled by folders only", fmtArch, []string{"a/x/", arch + "/f", "new/y/f"},
			[]formatRename{{"a", arch}, {"new/y", "a/x/y"}}, "", 0, false},
		{"both, a file beside the made folders", fmtArch, []string{"a/x/", "a/g", arch + "/f", "new/y/f"},
			[]formatRename{{"a", arch}, {"new/y", "a/x/y"}}, "/a is none of the format's", 0, false},
		{"both, not refilled", fmtArch, []string{"a/f", arch + "/f"}, []formatRename{{"a", arch}}, "/a is none of the format's", 0, false},
		{"both, the target no archive's", fmtArch, []string{"stage/a/f", "a/f"}, []formatRename{{"stage/a", "a"}}, "/a is none of the format's", 0, false},
		{"both, an empty folder", fmtArch, []string{"a/", arch + "/f"}, []formatRename{{"a", arch}}, "/a is none of the format's", 0, false},
		{"both, an empty _assets", fmtArch, []string{"_assets/", assets + "/f"}, []formatRename{{"_assets", assets}}, "", 0, false},
		{"both, _assets holding a folder", fmtArch, []string{"_assets/x/", assets + "/f"}, []formatRename{{"_assets", assets}}, "/_assets is none of the format's", 0, false},
		{"neither", fmtArch, nil, []formatRename{{"a", arch}}, "the format can't tell", 0, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, rel := range c.have {
				if strings.HasSuffix(rel, "/") {
					if err := os.MkdirAll(filepath.Join(dir, rel), 0o755); err != nil {
						t.Fatal(err)
					}
					continue
				}
				formatFrameWrite(t, dir, rel, "x")
			}
			points := 0
			err := takeRenamePair(dir, c.rs, 0, renameCaller{c.archive, "the format", func(string, string) error { points++; return nil }})
			if c.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), c.wantErr) || strings.Contains(err.Error(), filepath.Join(dir, c.archive)+"/tree/a is none") {
					t.Fatalf("err = %v, want %q", err, c.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Lstat(filepath.Join(dir, "_assets")); err == nil && c.wantErr == "" {
				t.Error("the empty _assets/ is still there")
			}
			if points != c.points {
				t.Errorf("fault points = %d, want %d", points, c.points)
			}
			if c.moved {
				to := filepath.Join(dir, filepath.FromSlash(c.rs[0].To))
				if _, err := os.Lstat(filepath.Join(dir, "a")); err == nil {
					t.Error("source still there")
				}
				if _, err := os.Lstat(filepath.Join(to, "f")); err != nil {
					t.Error(err)
				}
				for _, d := range []string{filepath.Dir(to), filepath.Join(dir, c.archive)} {
					if fi, err := os.Stat(d); err != nil {
						t.Error(err)
					} else if fi.Mode().Perm() != 0o700 {
						t.Errorf("archive folder %s: %v, want 0700", d, fi.Mode().Perm())
					}
				}
			}
		})
	}
}

// TestRenamePairsFaultPoints: the two fault points in their order (the
// first before the target's folder is made, the second after it and
// before the rename), and a point's error stopping there: the source
// left, the target not there, its folder made only past the first.
func TestRenamePairsFaultPoints(t *testing.T) {
	const to = ".zone/archive/before-format-4/tree/a"
	stop := errors.New("stop")
	for at := 0; at <= 2; at++ {
		dir := t.TempDir()
		formatFrameWrite(t, dir, "a/f", "x")
		there := func(rel string) bool {
			_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rel)))
			return err == nil
		}
		var seen []string
		n := 0
		point := func(step, _ string) error {
			n++
			seen = append(seen, step)
			if !there("a/f") || there(to) {
				t.Errorf("stop %d, point %d: renamed already", at, n)
			}
			if wantDir := n == 2; there(filepath.Dir(to)) != wantDir {
				t.Errorf("stop %d, point %d: target's folder there = %v, want %v", at, n, !wantDir, wantDir)
			}
			if n == at {
				return stop
			}
			return nil
		}
		err := takeRenamePair(dir, []formatRename{{"a", to}}, 0, renameCaller{".zone/archive/before-format-4", "the format", point})
		want := []string{"rename a", "rename a (its folder made)"}
		if at > 0 {
			want = want[:at]
			if !errors.Is(err, stop) {
				t.Fatalf("stop %d: err = %v, want the point's", at, err)
			}
			if !there("a/f") || there(to) || there(filepath.Dir(to)) != (at == 2) {
				t.Errorf("stop %d: source %v, target %v, its folder %v", at, there("a/f"), there(to), there(filepath.Dir(to)))
			}
		} else if err != nil || there("a") || !there(to+"/f") {
			t.Errorf("no stop: err %v, source %v, target %v", err, there("a"), there(to+"/f"))
		}
		if strings.Join(seen, "|") != strings.Join(want, "|") {
			t.Errorf("stop %d: points %q, want %q", at, seen, want)
		}
	}
}

// Only an empty folder is removed in dropEmptyAssets' last step: never a
// file, nor a folder that holds something, put there since it was looked
// at.
func TestRemoveEmptyFolder(t *testing.T) {
	dir := t.TempDir()
	formatFrameWrite(t, dir, "file", "x")
	formatFrameWrite(t, dir, "full/x", "x")
	for _, rel := range []string{"file", "full"} {
		p := filepath.Join(dir, rel)
		if err := removeEmptyFolder(p); err == nil || !strings.Contains(err.Error(), p) {
			t.Errorf("%s: %v, want an error naming it", rel, err)
		}
		if _, err := os.Lstat(p); err != nil {
			t.Errorf("%s: %v", rel, err)
		}
	}
	p := filepath.Join(dir, "empty")
	if err := os.Mkdir(p, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := removeEmptyFolder(p); err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(p); !os.IsNotExist(err) {
		t.Errorf("the empty folder is still there (%v)", err)
	}
}

// An _assets/ that can't be listed stops the rename, saying what to do,
// and both stay as they are.
func TestRenamePairsUnlistableAssets(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("a folder's mode keeps nobody out here")
	}
	dir := t.TempDir()
	const arch = ".zone/archive/before-format-4"
	formatFrameWrite(t, dir, arch+"/tree/_assets/f", "x")
	p := filepath.Join(dir, "_assets")
	if err := os.Mkdir(p, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(p, 0o700) })
	err := takeRenamePair(dir, []formatRename{{"_assets", arch + "/tree/_assets"}}, 0, renameCaller{arch, "the format", func(string, string) error { return nil }})
	if err == nil || !strings.Contains(err.Error(), p+" can't be listed") || !strings.Contains(err.Error(), "then run the format again") {
		t.Errorf("err = %v", err)
	}
	for _, want := range []string{p, filepath.Join(dir, arch, "tree", "_assets", "f")} {
		if _, err := os.Lstat(want); err != nil {
			t.Error(err)
		}
	}
}
