package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// addStrayWiki: a format-4 wiki folder with the user alice, started, and
// a run of zonewiki space on it: its exit code, output and errors.
func addStrayWiki(t *testing.T) (dir string, run func(args ...string) (int, string, string)) {
	t.Helper()
	wk := wiki.NewWiki()
	dir = t.TempDir()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	var out, errs bytes.Buffer
	if code := userMain(wk, []string{"add", "alice"}, getenv, strings.NewReader("password\npassword\n"), &out, &errs); code != 0 {
		t.Fatalf("user add alice: %s", errs.String())
	}
	startWikiFolder(t, wk)
	return dir, func(args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := spaceMain(wk, args, getenv, &out, &errs)
		return code, out.String(), errs.String()
	}
}

// addStrayFile: the space's file of name in the wiki folder dir, "" where
// there is none.
func addStrayFile(dir, name string) string {
	b, _ := os.ReadFile(filepath.Join(dir, ".zone", "spaces", name))
	return string(b)
}

// zonewiki space add on a format-4 wiki over what lies at the space's
// place, a top folder of its name, that no space's file is of: whatever
// lies there (a folder holding only a link, an empty folder, a link, a
// folder that can't be read) takes the name, not taken for free because
// no store keeps it yet. None is a folder to make the space on with
// --existing-folder (no repository would be made in it), so the refusal
// doesn't point there. Where nothing lies, the space is made.
func TestSpaceAddStrayFolderOnDisk(t *testing.T) {
	dir, run := addStrayWiki(t)
	mk := func(rel string) string {
		t.Helper()
		p := filepath.Join(dir, rel)
		if err := os.MkdirAll(p, 0o777); err != nil {
			t.Fatal(err)
		}
		return p
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(mk("linky"), "elsewhere")); err != nil {
		t.Fatal(err)
	}
	mk("bare")
	if err := os.Symlink(mk("aside"), filepath.Join(dir, "linked")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"linky", "bare"} {
		if code, _, errs := run("add", name, "+alice:owns"); code != 1 || strings.Contains(errs, "--existing-folder") || addStrayFile(dir, name) != "" {
			t.Errorf("%s, unasked: %d %q", name, code, errs)
		}
		if code, _, errs := run("add", name, "--existing-folder", "+alice:owns"); code != 1 || addStrayFile(dir, name) != "" {
			t.Errorf("%s, with --existing-folder: %d %q", name, code, errs)
		}
	}
	for _, args := range [][]string{{"add", "linked", "+alice:owns"}, {"add", "linked", "--existing-folder", "+alice:owns"}} {
		if code, _, errs := run(args...); code != 1 || addStrayFile(dir, "linked") != "" {
			t.Errorf("a link at the space's place, %v: %d %q", args, code, errs)
		}
	}
	shut := mk("shut")
	if err := os.WriteFile(filepath.Join(shut, "page.md"), []byte("# P\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(shut, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(shut, 0o777) }) //nolint:errcheck // the temp folder's removal says it
	if _, err := os.ReadDir(shut); err == nil {
		t.Log("a folder without permissions is read here (root): its case is skipped")
	} else {
		for _, args := range [][]string{{"add", "shut", "+alice:owns"}, {"add", "shut", "--existing-folder", "+alice:owns"}} {
			if code, _, errs := run(args...); code != 1 || addStrayFile(dir, "shut") != "" {
				t.Errorf("a folder that can't be read, %v: %d %q", args, code, errs)
			}
		}
	}
	if code, out, errs := run("add", "fresh", "+alice:owns"); code != 0 || out != "fresh: alice:owns (alice).\n" {
		t.Errorf("nothing at the space's place: %d %q %q", code, out, errs)
	}
}
