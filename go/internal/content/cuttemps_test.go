package content

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/modetest"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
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
	storeOnDiskOnly(t, "a temp-like file git tracks, links and hidden folders on disk")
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
	if got, ok := storeRead(cn, "_assets/"+name); !ok || got != "%PDF-1.4\n" {
		t.Errorf("the upload: %q, %v", got, ok)
	}
	if store.OpenStore != nil {
		return // the SQLite store writes no temp file in the wiki's folder: the upload landed in its database
	}
	if temps, err := atomicfile.TempsIn(filepath.Join(cn.Cfg.Data, "_assets")); err != nil || len(temps) != 0 {
		t.Errorf("temp files left: %q %v", temps, err)
	}
}

// cutTempsOutside: a folder outside the wiki holding rel, a file of a
// temp's name older than any start, for a link in the wiki to reach.
func cutTempsOutside(t *testing.T, rel string) (dir, file string) {
	t.Helper()
	dir = t.TempDir()
	file = filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(file), 0o777); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.WriteFile(file, []byte("theirs"), 0o666); err != nil || os.Chtimes(file, old, old) != nil {
		t.Fatal("can't make the file outside")
	}
	return dir, file
}

// A start never sweeps an uploads' folder reached through a link, the
// folder itself linked (_assets) or one it is in (a space's folder), with
// git or without: what lies there is outside the wiki, no write's of its.
func TestAStartSweepsNoLinkedUploadsFolder(t *testing.T) {
	for _, git := range []bool{true, false} {
		cn := importOpContent(t)
		cn.Cfg.Caps.History = git
		assets, inAssets := cutTempsOutside(t, ".theirs.png.tmp-7")
		space, inSpace := cutTempsOutside(t, "_assets/.theirs.png.tmp-8")
		_ = os.RemoveAll(filepath.Join(cn.Cfg.Data, "_assets"))
		for link, to := range map[string]string{"_assets": assets, "spaces/ext": space} {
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
		rel := "notes/.mine.md.tmp-5"
		putFile(t, cn, rel, []byte("mine"))
		moveGitIn(t, cn, "add", "-f", rel)
		moveGitIn(t, cn, "commit", "-q", "-m", "Keep it", "--", rel)
		cutTempsOld(t, cn, rel)
		if gitdirFile {
			moved := filepath.Join(t.TempDir(), "repo.git")
			if err := os.Rename(filepath.Join(cn.Cfg.Data, ".git"), moved); err != nil {
				t.Fatal(err)
			}
			putFile(t, cn, ".git", []byte("gitdir: "+moved+"\n"))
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
	rel := "notes/sub/.mine.md.tmp-5"
	putFile(t, cn, rel, []byte("mine"))
	putFile(t, cn, "notes/sub/.git/HEAD", []byte("ref: refs/heads/main\n"))
	cutTempsOld(t, cn, rel)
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
	pack := ".git/objects/pack/"
	for _, rel := range []string{pack + "tmp_pack_cut", pack + "tmp_pack_new", pack + "pack-x.pack"} {
		putFile(t, cn, rel, []byte("half"))
		if rel != pack+"tmp_pack_new" {
			cutTempsOld(t, cn, rel)
		}
	}
	if err := os.Mkdir(filepath.Join(cn.Cfg.Data, ".git", "objects", "pack", "tmp_pack_dir"), 0o777); err != nil {
		t.Fatal(err)
	}
	cn.SweepAtStart(time.Now().Add(-time.Hour))
	for rel, want := range map[string]bool{"tmp_pack_cut": false, "tmp_pack_new": true, "pack-x.pack": true, "tmp_pack_dir": true} {
		if got := pagefiles.Exists(filepath.Join(cn.Cfg.Data, ".git", "objects", "pack", rel)); got != want {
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
	packs := filepath.Join(linked.Cfg.Data, ".git", "objects", "pack")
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

// A packs' folder that can't be read, and a cut pack that can't be taken
// away (its folder not writable), are said in the log; the pack stays.
func TestAStartLogsCutPacksItCantTake(t *testing.T) {
	if !modetest.FolderModeHolds(t) {
		t.Skip("root reads and writes any folder")
	}
	cn := importOpContent(t)
	rel := ".git/objects/pack/tmp_pack_stuck"
	putFile(t, cn, rel, []byte("half"))
	cutTempsOld(t, cn, rel)
	packs := filepath.Join(cn.Cfg.Data, ".git", "objects", "pack")
	for mode, want := range map[os.FileMode]string{0o555: "can't take away " + filepath.Join(packs, "tmp_pack_stuck"), 0: "can't read " + packs} {
		if err := os.Chmod(packs, mode); err != nil {
			t.Fatal(err)
		}
		logged := stderrOf(t, func() { cn.SweepAtStart(time.Now().Add(-time.Hour)) })
		if err := os.Chmod(packs, 0o755); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(logged, want) {
			t.Errorf("mode %o: the log says %q, want %q", mode, logged, want)
		}
		if !pagefiles.Exists(filepath.Join(packs, "tmp_pack_stuck")) {
			t.Errorf("mode %o: the pack taken away", mode)
		}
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
	putFile(t, cn, ".zone/keep", []byte("k"))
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

func TestSweepAtStartClearsTheAsides(t *testing.T) {
	cn := importOpContent(t)
	aside := filepath.Join(cn.Cfg.Data, ".zone", "aside")
	putFile(t, cn, ".zone/aside/x1/0", []byte("a private file"))
	putFile(t, cn, ".zone/keep", []byte("k"))
	cn.SweepAtStart(time.Now())
	if _, err := os.Lstat(aside); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf(".zone/aside after a start: %v", err)
	}
	if !pagefiles.Exists(filepath.Join(cn.Cfg.Data, ".zone", "keep")) {
		t.Error("the start took away .zone/keep")
	}
	putFile(t, cn, ".zone/aside/kept-7/0", []byte("an old file's only copy"))
	for range 2 {
		logged := stderrOf(t, func() { cn.SweepAtStart(time.Now()) })
		if b, err := os.ReadFile(filepath.Join(aside, "kept-7", "0")); err != nil || string(b) != "an old file's only copy" {
			t.Errorf("a kept aside after a start: %q, %v", b, err)
		}
		if want := filepath.Join(aside, "kept-7") + " holds old files a failed write couldn't put back"; !strings.Contains(logged, want) {
			t.Errorf("the log says %q, want %q", logged, want)
		}
	}
	if !modetest.FolderModeHolds(t) {
		t.Skip("root reads and writes any folder")
	}
	putFile(t, cn, ".zone/aside/x2/0", []byte("a private file"))
	putFile(t, cn, "notes/.n.md.tmp-3", []byte("cut"))
	cutTempsOld(t, cn, "notes/.n.md.tmp-3")
	stuck := filepath.Join(aside, "x2")
	if err := os.Chmod(stuck, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(stuck, 0o755) })
	logged := stderrOf(t, func() { cn.SweepAtStart(time.Now()) })
	if want := "can't take away " + stuck; !strings.Contains(logged, want) {
		t.Errorf("the log says %q, want %q", logged, want)
	}
	if pagefiles.Exists(filepath.Join(cn.Cfg.Data, "notes", ".n.md.tmp-3")) {
		t.Error("the start stopped at the aside it couldn't clear: a temp file left")
	}
}
