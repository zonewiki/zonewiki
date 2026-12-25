package pages

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store/storetest"
)

// A start takes away the temp files of writes a kill cut off in the
// pages' folders and the uploads' (a batch's staging, an upload's write),
// the short-named ones too, found by its one walk of the pages, which
// still hands back the stray marks; it leaves a temp file newer than the
// start (a write running now), and everything that isn't one of Zonewiki's
// temp files, whatever its name looks like: a name not in the writer's
// form, a file git tracks, a link (and what it points at), a folder, a
// file in a hidden folder or one reached through a linked folder.
func TestAStartDropsCutTempsAndNothingElse(t *testing.T) {
	storeOnDiskOnly(t, "a temp-like file git tracks, links and hidden folders on disk")
	cn := importOpContent(t)
	gone := []string{"main/.x.md.tmp-1", "main/notes/deep/.p.md.tmp-42", layouttest.Uploads(layouttest.Main, ".a.png.tmp-7"), "main/notes/.~.tmp-3", layouttest.Uploads(layouttest.Main, ".~.tmp-9")}
	kept := []string{"main/notes/.y.md.tmp-01", "main/notes/y.md.tmp-3", "main/notes/.y.md.tmp-x", "main/notes/.y.md.tmp--1",
		"main/notes/.tracked.md.tmp-5", ".zone/.cache.tmp-4", layouttest.Tasks(layouttest.Main, ".tasks.json.tmp-6x"), "main/notes/.fresh.md.tmp-8"}
	for _, rel := range append(append([]string{"main/~odd/a.md"}, gone...), kept...) {
		accesstest.PutFile(t, cn.Access, rel, []byte("half"))
		if rel != "main/notes/.fresh.md.tmp-8" {
			accesstest.MakeOld(t, cn.Access, rel)
		}
	}
	cutTempsSpaceGit(t, cn, "main", "add", "-f", "notes/.tracked.md.tmp-5")
	cutTempsSpaceGit(t, cn, "main", "commit", "-q", "-m", "Keep it", "--", "notes/.tracked.md.tmp-5")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, ".o.md.tmp-2"), []byte("theirs"), 0o666); err != nil {
		t.Fatal(err)
	}
	if old := time.Now().Add(-2 * time.Hour); os.Chtimes(filepath.Join(outside, ".o.md.tmp-2"), old, old) != nil {
		t.Fatal("can't age the file outside")
	}
	for link, to := range map[string]string{"main/notes/.l.md.tmp-2": filepath.Join(outside, ".o.md.tmp-2"), "main/linked": outside} {
		if err := os.Symlink(to, filepath.Join(cn.Cfg.Data, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, "main", "notes", ".d.tmp-9"), 0o777); err != nil {
		t.Fatal(err)
	}
	kept = append(kept, "main/notes/.l.md.tmp-2", "main/notes/.d.tmp-9")

	marks := cn.SweepAtStart(time.Now().Add(-time.Hour))
	if strings.Join(marks, ",") != "main/~odd/" {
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
	ph := sharedtest.HoldPages(t, cn)
	name := strings.Repeat("n", 246) + ".png"
	plan := moveVaultPlan("main/vault")
	plan.Files = append(plan.Files, mdimport.File{Src: "My Vault/deck.pdf", Name: name})
	if _, err := cn.ImportOp(ph, access.AsUser("alice"), "main/vault", plan, moveVaultFiles, "My Vault", ""); err != nil {
		t.Fatal(err)
	}
	if got, ok := accesstest.Read(cn.Access, layouttest.Uploads(layouttest.Main, name)); !ok || got != "%PDF-1.4\n" {
		t.Errorf("the upload: %q, %v", got, ok)
	}
	if storetest.KeptWhole() {
		return // the SQLite store writes no temp file in the wiki's folder: the upload landed in its database
	}
	if temps, err := atomicfile.TempsIn(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main))); err != nil || len(temps) != 0 {
		t.Errorf("temp files left: %q %v", temps, err)
	}
}

// A start never sweeps an uploads' folder reached through a link, the
// folder itself linked (_assets) or one it is in (a space's folder), with
// git or without: what lies there is outside the wiki, no write's of its.
func TestAStartSweepsNoLinkedUploadsFolder(t *testing.T) {
	for _, git := range []bool{true, false} {
		cn := importOpContent(t)
		cn.Cfg.Caps.History = git
		assets, inAssets := cutTempsOutside(t, ".theirs.png.tmp-7")
		space, inSpace := cutTempsOutside(t, layouttest.Uploads(layouttest.Main, ".theirs.png.tmp-8"))
		_ = os.RemoveAll(filepath.Join(cn.Cfg.Data, layouttest.Uploads(layouttest.Main)))
		for link, to := range map[string]string{layouttest.Uploads(layouttest.Main): assets, layouttest.Space("ext"): space} {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(cn.Cfg.Data, link)), 0o777); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(to, filepath.Join(cn.Cfg.Data, filepath.FromSlash(link))); err != nil {
				t.Fatal(err)
			}
		}
		cn.SweepAtStart(time.Now())
		if !pagefiles.Exists(inAssets) || !pagefiles.Exists(inSpace) {
			t.Errorf("git %v: a start took away a file outside the wiki, through a linked folder", git)
		}
	}
}

// Where the wiki has a history (.git, a folder or a gitdir file) and git
// can't be asked (not on PATH), or git's folder is named by a file (a
// worktree), a file git tracks is never taken for a temp file.
func TestAStartLeavesTrackedTempsWhereGitCantBeAsked(t *testing.T) {
	storeOnDiskOnly(t, "a file git tracks, .git as a gitdir file")
	for _, gitdirFile := range []bool{false, true} {
		cn := importOpContent(t)
		rel := "main/notes/.mine.md.tmp-5"
		accesstest.PutFile(t, cn.Access, rel, []byte("mine"))
		cutTempsSpaceGit(t, cn, "main", "add", "-f", "notes/.mine.md.tmp-5")
		cutTempsSpaceGit(t, cn, "main", "commit", "-q", "-m", "Keep it", "--", "notes/.mine.md.tmp-5")
		accesstest.MakeOld(t, cn.Access, rel)
		if gitdirFile {
			moved := filepath.Join(t.TempDir(), "repo.git")
			if err := os.Rename(filepath.Join(cn.Cfg.Data, "main", ".git"), moved); err != nil {
				t.Fatal(err)
			}
			accesstest.PutFile(t, cn.Access, "main/.git", []byte("gitdir: "+moved+"\n"))
		} else {
			cn.Cfg.Caps.History = false // git not on PATH
		}
		cn.SweepAtStart(time.Now())
		if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, rel)) {
			t.Errorf("gitdir file %v: a start took away a file git tracks", gitdirFile)
		}
	}
}

// A person's own repository inside a page folder (notes/sub/.git) is not
// the wiki's history: the wiki's git calls its files untracked, so a file
// there named like a temp file is left, committed in it or not.
func TestAStartLeavesTempsInAnInnerRepository(t *testing.T) {
	cn := importOpContent(t)
	rel := "main/notes/sub/.mine.md.tmp-5"
	accesstest.PutFile(t, cn.Access, rel, []byte("mine"))
	accesstest.PutFile(t, cn.Access, "main/notes/sub/.git/HEAD", []byte("ref: refs/heads/main\n"))
	accesstest.MakeOld(t, cn.Access, rel)
	cn.SweepAtStart(time.Now())
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, filepath.FromSlash(rel))) {
		t.Error("a start took away a file in a person's own repository inside the wiki")
	}
}

// A start takes away the packs a stopped git add or repack left in the
// repository (.git/objects/pack/tmp_pack_*), older than the start: git
// never does. A newer one (a git of this process), a pack, a folder of
// that name stay, and so does one in a packs' folder that is a link.
func TestAStartDropsCutPacks(t *testing.T) {
	cn := importOpContent(t)
	pack := "main/.git/objects/pack/"
	for _, rel := range []string{pack + "tmp_pack_cut", pack + "tmp_pack_new", pack + "pack-x.pack"} {
		accesstest.PutFile(t, cn.Access, rel, []byte("half"))
		if rel != pack+"tmp_pack_new" {
			accesstest.MakeOld(t, cn.Access, rel)
		}
	}
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, "main", ".git", "objects", "pack", "tmp_pack_dir"), 0o777); err != nil {
		t.Fatal(err)
	}
	cn.SweepAtStart(time.Now().Add(-time.Hour))
	for rel, want := range map[string]bool{"tmp_pack_cut": false, "tmp_pack_new": true, "pack-x.pack": true, "tmp_pack_dir": true} {
		if got := pagefiles.Exists(filepath.Join(cn.Cfg.Data, "main", ".git", "objects", "pack", rel)); got != want {
			t.Errorf("%s there: %v, want %v", rel, got, want)
		}
	}

	linked := importOpContent(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "tmp_pack_theirs"), []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	if old := time.Now().Add(-2 * time.Hour); os.Chtimes(filepath.Join(outside, "tmp_pack_theirs"), old, old) != nil {
		t.Fatal("can't age the file outside")
	}
	packs := filepath.Join(linked.Cfg.Data, "main", ".git", "objects", "pack")
	if err := os.RemoveAll(packs); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, packs); err != nil {
		t.Fatal(err)
	}
	linked.SweepAtStart(time.Now().Add(-time.Hour))
	if !pagefiles.Exists(filepath.Join(outside, "tmp_pack_theirs")) {
		t.Error("a pack in a linked packs' folder taken away")
	}
}

// A start clears .zone/aside, where landings a stop cut off left the old
// files they set aside (a landing's folder, its files); the rest of
// .zone stays. A folder a failed take-back kept (kept-<n>) stays and is
// said in the log at every start; one that can't be cleared (a folder in
// it that may not be written) is said in the log and left, and the start
// goes on: its temp files are swept all the same. Not parallel: the log
// is the process's stderr.
func TestSweepAtStartFollowsNoLinkedAsides(t *testing.T) {
	cn := importOpContent(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "x1"), []byte("not the wiki's"), 0o644); err != nil {
		t.Fatal(err)
	}
	accesstest.PutFile(t, cn.Access, ".zone/keep", []byte("k"))
	aside := filepath.Join(cn.Cfg.Data, ".zone", "aside")
	if err := os.Symlink(outside, aside); err != nil {
		t.Fatal(err)
	}
	cn.SweepAtStart(time.Now())
	if b, err := os.ReadFile(filepath.Join(outside, "x1")); err != nil || string(b) != "not the wiki's" {
		t.Errorf("a file the linked .zone/aside reached, after a start: %q, %v", b, err)
	}
	if _, err := os.Lstat(aside); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the link .zone/aside after a start: %v", err)
	}
}
