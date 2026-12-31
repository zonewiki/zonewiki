package shared

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"zonewiki/internal/modetest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// What a write commits first is asked of the spaces its files lie in: with
// dev's git broken, main's pending page is committed before a write to it,
// and a write to dev's is refused.
func TestKeepPendingPagesAsksTheSpacesOfItsFiles(t *testing.T) {
	sh, _, _ := historyByRelShared(t)
	at := func(rel string) string { return filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)) }
	for _, rel := range []string{"main/a.md", "dev/b.md"} {
		if err := os.WriteFile(at(rel), []byte("by hand\n"), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Rename(at("dev/.git/objects"), at("dev/.git/away")); err != nil {
		t.Fatal(err)
	}
	sh.WithPagesLocked(func(ph PagesHeld) {
		if n, err := sh.KeepPendingPages(ph, []string{at("main/a.md")}, "a"); n != 1 || err != nil {
			t.Errorf("main's page: %d kept, %v; want 1", n, err)
		}
		if n, err := sh.KeepPendingPages(ph, []string{at("main/a.md"), at("dev/b.md")}, "both"); n != 0 || err == nil {
			t.Errorf("dev's page too: %d kept, %v; want an error", n, err)
		}
	})
}

// Of several files, one in a folder git can't list (new or ignored there) or
// can't look at (in one it can't go into) is an error, never "nothing pending"
// or "not ignored", and nothing is committed; one it tracks there and can look
// at, or one elsewhere, is answered all the same.
func TestSeveralFilesOneOfWhichGitCantTellOf(t *testing.T) {
	storetest.OnDiskOnly(t, "folders on disk that git can't open")
	sh := importOpContent(t)
	versionsTestWrite(t, sh, "main/in/kept.md", "# Kept\n", "Create kept")
	versionsTestWrite(t, sh, "main/listed/kept.md", "# Kept\n", "Create kept")
	for rel, text := range map[string]string{"main/.gitignore": "hidden.md\n", "main/a.md": "by hand\n", "main/in/new.md": "by hand\n", "main/in/hidden.md": "by hand\n"} {
		versionsTestWrite(t, sh, rel, text, "")
	}
	at := func(rel string) string { return filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)) }
	shut := func(rel string, mode os.FileMode) {
		modetest.Unreadable(t, at(rel))
		if err := os.Chmod(at(rel), mode); err != nil {
			t.Fatal(err)
		}
	}
	check := func(rel string, told bool) {
		t.Helper()
		rels, kept := []string{"main/a.md", rel}, 0
		if told {
			kept = 1
		}
		if got, err := sh.GitIgnored(rels...); len(got) != 0 || (err == nil) != told {
			t.Errorf("GitIgnored(%q): %q, %v; want none, told %v", rels, got, err, told)
		}
		sh.WithPagesLocked(func(ph PagesHeld) {
			if n, err := sh.KeepPendingPages(ph, []string{at(rels[0]), at(rels[1])}, "both"); n != kept || (err == nil) != told {
				t.Errorf("KeepPendingPages(%q): %d, %v; want %d, told %v", rels, n, err, kept, told)
			}
		})
	}
	shut("main/in", 0o300)
	check("main/in/new.md", false)
	check("main/in/hidden.md", false)
	check("main/in/kept.md", true)
	versionsTestWrite(t, sh, "main/a.md", "by hand again\n", "")
	shut("main/listed", 0o444)
	check("main/listed/kept.md", false)
	check("main/in/kept.md", true)
}

// Files elsewhere than in a folder git can't go into are answered by the one
// question for them all.
func TestSeveralFilesBesideAShutFolderAreOneQuestion(t *testing.T) {
	storetest.OnDiskOnly(t, "a folder on disk that git can't go into")
	sh := importOpContent(t)
	var paths []string
	for _, rel := range []string{"main/a.md", "main/in/b.md", "main/listed/kept.md"} {
		versionsTestWrite(t, sh, rel, "# Kept\n", "Create "+rel)
		paths = append(paths, filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)))
	}
	modetest.Unreadable(t, filepath.Dir(paths[2]))
	if err := os.Chmod(filepath.Dir(paths[2]), 0o444); err != nil {
		t.Fatal(err)
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	asked := filepath.Join(bin, "asked")
	script := "#!/bin/sh\nfor a in \"$@\"; do [ \"$a\" = status ] && echo >> '" + asked + "'; done\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	sh.WithPagesLocked(func(ph PagesHeld) {
		if n, err := sh.KeepPendingPages(ph, paths[:2], "both"); n != 0 || err != nil {
			t.Errorf("%d kept, %v; want none", n, err)
		}
	})
	if got, err := os.ReadFile(asked); err != nil || string(got) != "\n" {
		t.Errorf("git status ran %d times (%v), want once", len(got), err)
	}
}

// The spaces files lie in, each once; none for a file in no space or
// outside the wiki.
func TestPartsOfNamesTheSpacesOfTheFiles(t *testing.T) {
	sh := testShared(t, nil)
	at := func(rel string) string { return filepath.Join(sh.Cfg.Data, filepath.FromSlash(rel)) }
	got := sh.partsOf([]string{at("main/a.md"), at("~/alice/home/x.md"), at("dev/b.md"), at("main/n/c.md"), at("loose.md"), "/elsewhere/dev/x.md"})
	if want := storage.Under("dev", "main", "~/alice/home"); !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
	if got := sh.partsOf([]string{at("loose.md")}); !got.Empty() {
		t.Errorf("a file in no space: %+v, want nothing", got)
	}
}
