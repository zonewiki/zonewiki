package content

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/mdimport"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// pastContentSelectiveSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path. at, when not nil, is called at each before it is kept. Not for a
// test that runs in parallel.
func pastContentSelectiveSyncs(t *testing.T, at func(path string)) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := f.Name()
		if at != nil {
			at(path)
		}
		mu.Lock()
		defer mu.Unlock()
		synced = append(synced, path)
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(synced)
	}
}

// pastContentSyncedWrite: path was written by atomicfile.WriteSynced or
// WriteDurable: a temp file of it synced.
func pastContentSyncedWrite(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	return slices.ContainsFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
}

// pastContentSyncWiki: a wiki with git and the user alice, her list made and a task
// on it (so its file is there), ZONE_SYNC on or off (a test's wiki has
// it off: the suite pays no fsync per write); what it syncs from then on
// is seen (pastContentSelectiveSyncs).
func pastContentSyncWiki(t *testing.T, on bool) (*Content, func() []string) {
	t.Helper()
	cn := testContent(t, nil)
	if cn.Cfg.Sync {
		t.Error("a test's wiki has ZONE_SYNC on")
	}
	withUsers(t, cn, "alice")
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	teamList(t, cn, "alice")
	newTestTask(t, cn, "alice", "First", false)
	cn.Cfg.Sync = on
	return cn, pastContentSelectiveSyncs(t, nil)
}

// With ZONE_SYNC on, a page saved and a task added are on disk before
// they are said done: each file's bytes synced before its rename, its
// folders up to the wiki's top after (Land), and git syncs its own
// (core.fsync=all, through git's environment, never .git/config). Off,
// a page and a task of one owner make no sync where the task's file is
// there (a new one is written durably), and git keeps its default.
func TestAPageAndATaskAreSyncedWithZoneSync(t *testing.T) {
	storeOnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	for _, on := range []bool{true, false} {
		cn, synced := pastContentSyncWiki(t, on)
		page := filepath.Join(cn.Cfg.Data, "plan.md")
		if err := cn.CreatePageOp(access.AsUser("alice"), "plan", "# Plan\n", ""); err != nil {
			t.Fatal(err)
		}
		saved := synced()
		newTestTask(t, cn, "alice", "Errand", false)
		tasked := synced()[len(saved):]
		taskSynced := slices.ContainsFunc(tasked, func(s string) bool { return strings.Contains(s, "/_tasks/") && strings.Contains(s, ".tmp-") })
		if on && (!pastContentSyncedWrite(saved, page) || !slices.Contains(saved, cn.Cfg.Data) || !taskSynced || !slices.Contains(tasked, cn.Cfg.Data)) {
			t.Errorf("ZONE_SYNC on: the save synced %q, the task %q", saved, tasked)
		}
		if !on && len(synced()) != 0 {
			t.Errorf("ZONE_SYNC off: synced %q", synced())
		}
		want := map[bool]string{true: "all", false: ""}[on]
		if got := strings.TrimSpace(cn.RunGit("config", "--get", "core.fsync").Stdout); got != want {
			t.Errorf("ZONE_SYNC %v: git's core.fsync is %q, want %q", on, got, want)
		}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, ".git", "config")); err != nil || strings.Contains(string(b), "fsync") {
			t.Errorf(".git/config: %v, %q", err, b)
		}
	}
}

// A synced save stopped after its sync step, git not yet asked, has its
// page's bytes and folders on disk, is said written but not committed,
// and stays alice's draft. A folder sync the disk refuses (EIO) is the
// same failure, before git is asked; one the filesystem can't do (EINVAL,
// ENOTSUP) fails nothing.
func TestASyncedSaveStoppedBeforeGitStaysADraft(t *testing.T) {
	storeOnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	cn, synced := pastContentSyncWiki(t, true)
	var steps []store.Step
	cn.Steps = func(step store.Step, l store.Landing) error {
		steps = append(steps, step)
		if step == store.StepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	committed := func(slug string) bool {
		return cn.RunGit("log", "--oneline", "--", slug+".md").Stdout != ""
	}
	page := filepath.Join(cn.Cfg.Data, "plan.md")
	err := cn.CreatePageOp(access.AsUser("alice"), "plan", "# Plan\n", "")
	if !pagefiles.WrittenAnyway(err) || committed("plan") || draftWriterOf(cn, page) != "alice" {
		t.Errorf("stopped before git: %v, committed %v, draft of %q", err, committed("plan"), draftWriterOf(cn, page))
	}
	if got := synced(); !pastContentSyncedWrite(got, page) || !slices.Contains(got, cn.Cfg.Data) {
		t.Errorf("stopped before git: synced %q", got)
	}
	cn.Steps = func(step store.Step, l store.Landing) error { steps = append(steps, step); return nil }
	for i, refused := range []error{syscall.EIO, syscall.EINVAL, syscall.ENOTSUP} {
		set(t, &atomicfile.SyncFile, func(f *os.File) error {
			if st, err := f.Stat(); err == nil && st.IsDir() {
				return refused
			}
			return nil
		})
		steps = nil
		slug := fmt.Sprintf("note%d", i)
		err := cn.CreatePageOp(access.AsUser("alice"), slug, "# Note\n", "")
		path := filepath.Join(cn.Cfg.Data, slug+".md")
		if refused == syscall.EIO && (!pagefiles.WrittenAnyway(err) || !errors.Is(err, syscall.EIO) ||
			slices.Contains(steps, store.StepCommit) || committed(slug) || draftWriterOf(cn, path) != "alice") {
			t.Errorf("EIO: %v, steps %q, committed %v, draft of %q", err, steps, committed(slug), draftWriterOf(cn, path))
		}
		if refused != syscall.EIO && (err != nil || !committed(slug) || draftWriterOf(cn, path) != "") {
			t.Errorf("%v: %v, committed %v, draft of %q", refused, err, committed(slug), draftWriterOf(cn, path))
		}
	}
}

// pastContentSyncedIn: how many files right in dir were synced (a folder's own sync,
// Land's, is no file of it).
func pastContentSyncedIn(synced []string, dir string) int {
	n := 0
	for _, s := range synced {
		if filepath.Dir(s) == dir && s != dir {
			n++
		}
	}
	return n
}

// With ZONE_SYNC on, an upload, the files of an md import and the copies
// a move takes along each have their bytes synced before their name is
// there; off, none of them is.
func TestUploadsAndTheirCopiesAreSyncedWithZoneSync(t *testing.T) {
	storeOnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	for _, on := range []bool{true, false} {
		cn := importOpContent(t)
		cn.Cfg.Sync = on
		synced := pastContentSelectiveSyncs(t, nil)
		assets := filepath.Join(cn.Cfg.Data, "_assets")
		if err := cn.StoreUpload(access.AsUser("alice"), cn.PlaceOf("index"), "new.bin", strings.NewReader("bytes"), "", shared.UploadSeen{}); err != nil {
			t.Fatal(err)
		}
		if got := synced(); on != pastContentSyncedWrite(got, filepath.Join(assets, "new.bin")) || !on && len(got) != 0 {
			t.Errorf("ZONE_SYNC %v: the upload synced %q", on, got)
		}
		before := len(synced())
		if _, err := cn.ImportOp(access.AsUser("alice"), "my-vault", pastContentVaultPlan("my-vault"), pastContentVaultFiles, "My Vault", ""); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; pastContentSyncedIn(got, assets) != map[bool]int{true: 2, false: 0}[on] {
			t.Errorf("ZONE_SYNC %v: the import synced %q", on, got)
		}

		mw := movesWiki(t)
		mw.Cfg.Sync = on
		movesPutFile(t, mw, "_assets/a.png", []byte("a"))
		movesPutFile(t, mw, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
		before = len(synced())
		if err := moveLandingPage(mw, "x", "spaces/dev/x2", func() {}); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; pastContentSyncedIn(got, filepath.Join(mw.Cfg.Data, "spaces/dev/_assets")) != map[bool]int{true: 1, false: 0}[on] {
			t.Errorf("ZONE_SYNC %v: the move's copy synced %q", on, got)
		}
	}
}

// An md import's files and a move's copies are made whole before their
// name is there: when a file's bytes are synced in an uploads folder, the
// name it is written for (the file's own, or the one its temp file is for)
// isn't there yet, so a crash of the host leaves no cut-off file under it.
func TestAnUploadsCopyHasNoNameTillItsBytesAreSynced(t *testing.T) {
	var named []string
	at := func(path string) {
		name := filepath.Base(path)
		if ok, _ := filepath.Match(atomicfile.TempGlob, name); ok {
			name = name[1:strings.LastIndex(name, ".tmp-")]
		}
		if st, err := os.Stat(path); err == nil && !st.IsDir() && filepath.Base(filepath.Dir(path)) == "_assets" && pagefiles.Exists(filepath.Join(filepath.Dir(path), name)) {
			named = append(named, path)
		}
	}
	cn := importOpContent(t)
	cn.Cfg.Sync = true
	pastContentSelectiveSyncs(t, at)
	if _, err := cn.ImportOp(access.AsUser("alice"), "my-vault", pastContentVaultPlan("my-vault"), pastContentVaultFiles, "My Vault", ""); err != nil {
		t.Fatal(err)
	}
	mw := movesWiki(t)
	mw.Cfg.Sync = true
	movesPutFile(t, mw, "_assets/a.png", []byte("a"))
	movesPutFile(t, mw, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	if err := moveLandingPage(mw, "x", "spaces/dev/x2", func() {}); err != nil {
		t.Fatal(err)
	}
	if len(named) != 0 {
		t.Errorf("named before their bytes were synced: %q", named)
	}
}

// The files of a vault: a picture with CR LF and NUL in it, which must
// arrive byte for byte, and a PDF.
var pastContentVaultFiles = fstest.MapFS{
	"My Vault/attachments/pic.png": {Data: []byte("\x89PNG\r\n\x1a\n\x00\x01\r\nend")},
	"My Vault/deck.pdf":            {Data: []byte("%PDF-1.4\n")},
}

// pastContentVaultPlan: a plan as the converter makes one, into folder, its files'
// names given in place's uploads.
func pastContentVaultPlan(folder string) *mdimport.Plan {
	return &mdimport.Plan{
		Pages: []mdimport.Page{
			{Slug: folder + "/garden", Text: "# Garden\n\n![pic](/_assets/pic.png)\n"},
			{Slug: folder + "/deep/notes", Text: "# Notes\n\n[deck](/_assets/deck.pdf)\n"},
		},
		Index: mdimport.Page{Slug: folder + "/index", Text: "# My Vault\n\n- [[" + folder + "/garden]]\n- [[" + folder + "/deep/notes]]\n"},
		Files: []mdimport.File{{Src: "My Vault/attachments/pic.png", Name: "pic.png"}, {Src: "My Vault/deck.pdf", Name: "deck.pdf"}},
	}
}

// With ZONE_SYNC on, a task that makes its file new (a private one, the
// first in alice's own list, made before) syncs each folder once: the write's Land
// syncs the file's folder, the write itself doesn't as well.
func TestATaskFolderIsSyncedOnceWithZoneSync(t *testing.T) {
	storeOnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	cn, synced := pastContentSyncWiki(t, true)
	ownList(t, cn, "alice") // its registry is written durably, on its own
	before := len(synced())
	newTestTask(t, cn, "alice", "Mine", true)
	seen := map[string]int{}
	for _, s := range synced()[before:] {
		if !strings.Contains(filepath.Base(s), ".tmp-") {
			seen[s]++
		}
	}
	for dir, n := range seen {
		if n != 1 {
			t.Errorf("%s synced %d times, want once: %q", dir, n, synced())
		}
	}
	if len(seen) == 0 {
		t.Errorf("no folder synced: %q", synced())
	}
}
