package access

// The reads access asks of the store (storage design, B4.2): a read that
// fails is never taken for "not there, go ahead".

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/place"
)

// accessUnlistable: below the folder rel of the wiki in dir a chain of
// folders whose path is longer than the system takes (ENAMETOOLONG: root
// can't list it either), made by names relative to each folder, with a
// page at its end; its slug.
func accessUnlistable(t *testing.T, dir, rel string) string {
	t.Helper()
	r, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.MkdirAll(rel, 0o755); err != nil {
		t.Fatal(err)
	}
	cur, err := r.OpenRoot(rel)
	if err != nil {
		t.Fatal(err)
	}
	name, slug := strings.Repeat("d", 250), rel
	for range 20 { // 20 × 251 bytes: past PATH_MAX (4096)
		if err := cur.Mkdir(name, 0o755); err != nil {
			t.Fatal(err)
		}
		next, err := cur.OpenRoot(name)
		cur.Close()
		if err != nil {
			t.Fatal(err)
		}
		cur, slug = next, slug+"/"+name
	}
	if err := cur.WriteFile("deep.md", []byte("# Deep\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cur.Close()
	return slug + "/deep"
}

// A slug whose path the store can't judge (its links can't be followed)
// opens no file: never the path as asked, as if there were no link.
func TestSafePathOpensNothingItCantJudge(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"index": "# Home\n"})
	deep := accessUnlistable(t, ac.Cfg.Data, "notes")
	if p := ac.SafePath(deep); p != "" {
		t.Errorf("SafePath of a path it can't judge: %d bytes", len(p))
	}
	if ac.SafePath("notes/new") == "" {
		t.Error("a page not there yet has no file")
	}
}

// A place's folder whose pages can't all be listed doesn't move: where
// each would land can't be asked.
func TestFolderMoveRefusedWhereThePagesCantBeListed(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, map[string]string{"spaces/dev/a": "# A\n"})
	if err := ac.FolderMoveRefused(AsUser("alice"), "spaces/dev", "spaces/ops"); err != nil {
		t.Fatalf("a folder listed whole: %v", err)
	}
	accessUnlistable(t, ac.Cfg.Data, "spaces/dev/z")
	if err := ac.FolderMoveRefused(AsUser("alice"), "spaces/dev", "spaces/ops"); err == nil {
		t.Error("a folder listed in part moves")
	}
	if paths, holds := ac.FolderHolds("spaces/dev"); !holds {
		t.Errorf("a folder listed in part holds nothing: %q", paths)
	}
}

// Where a file the wiki's guide pulls in can't be read, a page of the main
// space's folder it might pull in is written only by who writes the
// guide; who reads it doesn't change.
func TestAGuideThatCantBeReadGuardsWhatItMayPullIn(t *testing.T) {
	t.Parallel()
	ac, _ := configAccess(t, entriesUser("alice", ""))
	writeSpace(t, ac, place.MainSpaceFile, "members = everyone:writes, admins:owns\n")
	alice := AsUser("alice")
	write := func(rel, text string) {
		p := filepath.Join(ac.Cfg.Data, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("wiki-guide.md", "# Guide\n\n@notes/style.md\n")
	write("notes/z.md", "# Z\n")
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "wiki-guide.md")})
	if ac.GuideRefused(alice, "notes/z") {
		t.Fatal("a page no guide pulls in is guarded")
	}
	// notes/style.md is a folder: the guide's file there can't be read.
	write("notes/style.md/x.md", "# X\n")
	ac.ForgetGuideReadings([]string{filepath.Join(ac.WikiRoot(), "wiki-guide.md")})
	if !ac.GuideRefused(alice, "notes/z") {
		t.Error("a page the guide may pull in is written while the guide can't be read")
	}
	if !ac.CanSee(alice, "notes/z") {
		t.Error("who reads the page changed")
	}
}
