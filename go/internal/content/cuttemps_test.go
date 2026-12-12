package content

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/pagefiles"
)

// cutTempsOld: rel's file in the wiki made older than a start an hour ago,
// as a write a kill cut off before that start left it.
func cutTempsOld(t *testing.T, cn *Content, rel string) {
	t.Helper()
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel)), old, old); err != nil {
		t.Fatal(err)
	}
}

// A start takes away the temp files of writes a kill cut off in the
// pages' folders and the uploads' (a batch's staging, an upload's write),
// the short-named ones too, found by its one walk of the pages, which
// still hands back the stray marks; it leaves a temp file newer than the
// start (a write running now), and everything that isn't one of Zonewiki's
// temp files, whatever its name looks like: a name not in the writer's
// form, a file git tracks, a link (and what it points at), a folder, a
// file in a hidden folder or one reached through a linked folder.
func TestAStartDropsCutTempsAndNothingElse(t *testing.T) {
	cn := importOpContent(t)
	gone := []string{".x.md.tmp-1", "notes/deep/.p.md.tmp-42", "_assets/.a.png.tmp-7", "notes/.~.tmp-3", "_assets/.~.tmp-9"}
	kept := []string{"notes/.y.md.tmp-01", "notes/y.md.tmp-3", "notes/.y.md.tmp-x", "notes/.y.md.tmp--1",
		"notes/.tracked.md.tmp-5", ".zone/.cache.tmp-4", "_tasks/.tasks.json.tmp-6x", "notes/.fresh.md.tmp-8"}
	for _, rel := range append(append([]string{"~odd/a.md"}, gone...), kept...) {
		putFile(t, cn, rel, []byte("half"))
		if rel != "notes/.fresh.md.tmp-8" {
			cutTempsOld(t, cn, rel)
		}
	}
	moveGitIn(t, cn, "add", "-f", "notes/.tracked.md.tmp-5")
	moveGitIn(t, cn, "commit", "-q", "-m", "Keep it", "--", "notes/.tracked.md.tmp-5")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, ".o.md.tmp-2"), []byte("theirs"), 0o666); err != nil {
		t.Fatal(err)
	}
	if old := time.Now().Add(-2 * time.Hour); os.Chtimes(filepath.Join(outside, ".o.md.tmp-2"), old, old) != nil {
		t.Fatal("can't age the file outside")
	}
	for link, to := range map[string]string{"notes/.l.md.tmp-2": filepath.Join(outside, ".o.md.tmp-2"), "linked": outside} {
		if err := os.Symlink(to, filepath.Join(cn.Cfg.Data, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, "notes", ".d.tmp-9"), 0o777); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, "notes/.l.md.tmp-2", "notes/.d.tmp-9")

	marks := cn.SweepAtStart(time.Now().Add(-time.Hour))
	if strings.Join(marks, ",") != "~odd/" {
		t.Errorf("the stray marks: %q", marks)
	}
	for _, rel := range gone {
		if _, err := os.Lstat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err == nil {
			t.Errorf("%s is left after a start", rel)
		}
	}
	for _, rel := range kept {
		if _, err := os.Lstat(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))); err != nil {
			t.Errorf("a start took away %s", rel)
		}
	}
	if !pagefiles.Exists(filepath.Join(outside, ".o.md.tmp-2")) {
		t.Error("a start took away a file a link points at, outside the wiki")
	}
}

// An upload whose name is 250 bytes long is imported: its temp file is
// named short (the long form would pass the file system's 255 bytes), and
// none is left.
func TestAnImportTakesAnUploadOf250Bytes(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	name := strings.Repeat("n", 246) + ".png"
	plan := moveVaultPlan("vault")
	plan.Files = append(plan.Files, mdimport.File{Src: "My Vault/deck.pdf", Name: name})
	if _, err := cn.ImportOp(access.AsUser("alice"), "vault", plan, moveVaultFiles, "My Vault", ""); err != nil {
		t.Fatal(err)
	}
	if got, ok := moveDataFile(t, cn, "_assets/"+name); !ok || got != "%PDF-1.4\n" {
		t.Errorf("the upload: %q, %v", got, ok)
	}
	if temps, err := atomicfile.TempsIn(filepath.Join(cn.Cfg.Data, "_assets")); err != nil || len(temps) != 0 {
		t.Errorf("temp files left: %q %v", temps, err)
	}
}
