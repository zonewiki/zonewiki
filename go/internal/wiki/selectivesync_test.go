package wiki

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
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/content"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// selectiveSyncs: atomicfile.SyncFile swapped, till the test ends, for one
// that syncs nothing and keeps what it was asked to: a file's or folder's
// path, "" for every file (atomicfile.SyncAll). at, when not nil, is called
// at each before it is kept. Not for a test that runs in parallel.
func selectiveSyncs(t *testing.T, at func(path string)) func() []string {
	var mu sync.Mutex
	var synced []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		path := ""
		if f != nil {
			path = f.Name()
		}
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

// durablyWritten: path was written by atomicfile.WriteDurable: a temp file
// of it synced, its folder after.
func durablyWritten(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	i := slices.IndexFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
	return i >= 0 && slices.Contains(synced[i+1:], filepath.Clean(dir))
}

// The files whose old or cut copy would change who sees what, or break a
// recovery, are written durably: a space's file (its members set, an entry
// of a removed user taken out), a list registry, the data format, the
// records of a new task's uploads.
func TestTheFilesOfWhoSeesWhatAreWrittenDurably(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("a")+"\ngroups = dev\n[user bob]\npassword = "+people.HashPassword("b")+"\n")
	synced := selectiveSyncs(t, nil)
	writeUnsaved := func() error {
		wk.UnsavedFiles.Lock()
		defer wk.UnsavedFiles.Unlock()
		wk.LoadUnsaved()
		return wk.WriteUnsaved()
	}
	dev := wk.StatePath(people.SpaceFilesDir, "dev")
	for _, c := range []struct {
		path  string
		write func() error
	}{
		{dev, func() error {
			return wk.SetSpaceMembers("", "dev", []SpaceEntry{{Who: "bob", Role: people.SpaceOwns}, {Who: "alice", Role: people.SpaceWrites}})
		}},
		{dev, func() error { return wk.rewriteSpaceMembers("", "dev", map[string]string{"bob": ""}) }},
		{wk.TaskFiles.ListsPath(taskmodel.SharedOwner), func() error { mustList(t, wk, "alice", "shop", false); return nil }},
		{wk.FormatPath(), func() error { _, err := wk.WriteWikiFormat(store.WikiFormat); return err }},
		{wk.StatePath("unsaved-files.json"), writeUnsaved},
	} {
		before := len(synced())
		if err := c.write(); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; !durablyWritten(got, c.path) {
			t.Errorf("%s not written durably: synced %q", c.path, got)
		}
	}
}

// syncedWrite: path was written by atomicfile.WriteSynced or
// WriteDurable: a temp file of it synced.
func syncedWrite(synced []string, path string) bool {
	dir, base := filepath.Split(path)
	return slices.ContainsFunc(synced, func(s string) bool { return strings.HasPrefix(s, dir+"."+base+".tmp-") })
}

// syncWiki: a wiki with git and the user alice, her list made and a task
// on it (so its file is there), ZONE_SYNC on or off (a test's wiki has
// it off: the suite pays no fsync per write); what it syncs from then on
// is seen (selectiveSyncs).
func syncWiki(t *testing.T, on bool) (*Wiki, func() []string) {
	t.Helper()
	wk := testWiki(t, nil)
	if wk.Cfg.Sync {
		t.Error("a test's wiki has ZONE_SYNC on")
	}
	withUsers(t, wk, "alice")
	wk.Cfg.GitEnabled = true
	wk.GitSetup()
	teamList(t, wk, "alice")
	newTestTask(t, wk, "alice", "First", false)
	wk.Cfg.Sync = on
	return wk, selectiveSyncs(t, nil)
}

// With ZONE_SYNC on, a page saved and a task added are on disk before
// they are said done: each file's bytes synced before its rename, its
// folders up to the wiki's top after (Land), and git syncs its own
// (core.fsync=all, through git's environment, never .git/config). Off,
// a page and a task of one owner make no sync where the task's file is
// there (a new one is written durably), and git keeps its default.
func TestAPageAndATaskAreSyncedWithZoneSync(t *testing.T) {
	for _, on := range []bool{true, false} {
		wk, synced := syncWiki(t, on)
		page := filepath.Join(wk.Cfg.Data, "plan.md")
		if err := wk.CreatePageOp(access.AsUser("alice"), "plan", "# Plan\n", ""); err != nil {
			t.Fatal(err)
		}
		saved := synced()
		newTestTask(t, wk, "alice", "Errand", false)
		tasked := synced()[len(saved):]
		taskSynced := slices.ContainsFunc(tasked, func(s string) bool { return strings.Contains(s, "/_tasks/") && strings.Contains(s, ".tmp-") })
		if on && (!syncedWrite(saved, page) || !slices.Contains(saved, wk.Cfg.Data) || !taskSynced || !slices.Contains(tasked, wk.Cfg.Data)) {
			t.Errorf("ZONE_SYNC on: the save synced %q, the task %q", saved, tasked)
		}
		if !on && len(synced()) != 0 {
			t.Errorf("ZONE_SYNC off: synced %q", synced())
		}
		want := map[bool]string{true: "all", false: ""}[on]
		if got := strings.TrimSpace(wk.RunGit("config", "--get", "core.fsync").Stdout); got != want {
			t.Errorf("ZONE_SYNC %v: git's core.fsync is %q, want %q", on, got, want)
		}
		if b, err := os.ReadFile(filepath.Join(wk.Cfg.Data, ".git", "config")); err != nil || strings.Contains(string(b), "fsync") {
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
	wk, synced := syncWiki(t, true)
	var steps []store.Step
	wk.Steps = func(step store.Step, l store.Landing) error {
		steps = append(steps, step)
		if step == store.StepCommit {
			return errors.New("stopped")
		}
		return nil
	}
	committed := func(slug string) bool {
		return wk.RunGit("log", "--oneline", "--", slug+".md").Stdout != ""
	}
	page := filepath.Join(wk.Cfg.Data, "plan.md")
	err := wk.CreatePageOp(access.AsUser("alice"), "plan", "# Plan\n", "")
	if !pagefiles.WrittenAnyway(err) || committed("plan") || wk.DraftAuthor(page) != "alice" {
		t.Errorf("stopped before git: %v, committed %v, draft of %q", err, committed("plan"), wk.DraftAuthor(page))
	}
	if got := synced(); !syncedWrite(got, page) || !slices.Contains(got, wk.Cfg.Data) {
		t.Errorf("stopped before git: synced %q", got)
	}
	wk.Steps = func(step store.Step, l store.Landing) error { steps = append(steps, step); return nil }
	for i, refused := range []error{syscall.EIO, syscall.EINVAL, syscall.ENOTSUP} {
		set(t, &atomicfile.SyncFile, func(f *os.File) error {
			if st, err := f.Stat(); err == nil && st.IsDir() {
				return refused
			}
			return nil
		})
		steps = nil
		slug := fmt.Sprintf("note%d", i)
		err := wk.CreatePageOp(access.AsUser("alice"), slug, "# Note\n", "")
		path := filepath.Join(wk.Cfg.Data, slug+".md")
		if refused == syscall.EIO && (!pagefiles.WrittenAnyway(err) || !errors.Is(err, syscall.EIO) ||
			slices.Contains(steps, store.StepCommit) || committed(slug) || wk.DraftAuthor(path) != "alice") {
			t.Errorf("EIO: %v, steps %q, committed %v, draft of %q", err, steps, committed(slug), wk.DraftAuthor(path))
		}
		if refused != syscall.EIO && (err != nil || !committed(slug) || wk.DraftAuthor(path) != "") {
			t.Errorf("%v: %v, committed %v, draft of %q", refused, err, committed(slug), wk.DraftAuthor(path))
		}
	}
}

// The move into spaces/ writes its journal and the spaces' files durably,
// the rest of its steps without a sync, and syncs every file before the
// journal goes: a crash of the host leaves the journal or all the steps'
// files. The past of the tasks' files it keeps after is durable too.
func TestTheMoveIntoSpacesIsOnDiskBeforeItsJournalGoes(t *testing.T) {
	wk := oldLayoutWiki(t)
	journal, journalAtSync := wk.spacesJournal(), false
	synced := selectiveSyncs(t, func(path string) {
		if path == "" {
			journalAtSync = pagefiles.Exists(journal)
		}
	})
	if _, err := startMove(t, wk); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{journal, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile), wk.StatePath(people.SpaceFilesDir, "dev")} {
		if !durablyWritten(synced(), p) {
			t.Errorf("%s not written durably: synced %q", p, synced())
		}
	}
	if !slices.Contains(synced(), "") || !journalAtSync || pagefiles.Exists(journal) {
		t.Errorf("every file synced %v, the journal there then %v, there after %v", slices.Contains(synced(), ""), journalAtSync, pagefiles.Exists(journal))
	}
	if _, known := wk.MixedPast(); !known || !durablyWritten(synced(), wk.StatePath(access.MixedPastFile)) {
		t.Errorf("the past of the tasks' files known %v, written durably %v", known, durablyWritten(synced(), wk.StatePath(access.MixedPastFile)))
	}
}

// A watch file of 0 bytes (a write a crash of the host cut off) is none,
// and the next change writes it; one with anything in it that doesn't
// read stays as it is.
func TestAnEmptyWatchFileIsWrittenOver(t *testing.T) {
	t.Parallel()
	for _, text := range []string{"", " ", "{"} {
		wk := testWiki(t, map[string]string{"roadmap": "# Roadmap\n"})
		withUsers(t, wk, "alice")
		path := wk.WatchPath("alice")
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil || os.WriteFile(path, []byte(text), 0o600) != nil {
			t.Fatal(err)
		}
		wk.SetWatch(access.AsUser("alice"), "roadmap", true)
		_, watched := wk.WatchesOf("alice").Watch["roadmap"]
		b, _ := os.ReadFile(path)
		if written := strings.Contains(string(b), "roadmap"); watched != (text == "") || written != (text == "") {
			t.Errorf("%q: watched %v, the file %q", text, watched, b)
		}
	}
}

// The move's pages are written durably: a page a crash of the host left
// empty would be taken for one changed by hand when the steps run again,
// and stop the start (writeSpacesPages). (Review 1 of 6b5f3e14.)
func TestTheMovesPagesAreWrittenDurably(t *testing.T) {
	wk := oldLayoutWiki(t)
	synced := selectiveSyncs(t, nil)
	m := beginMove(t, wk)
	for i, step := range wk.spacesSteps(m)[:6] { // through writeSpacesPages
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	n := 0
	for _, rel := range tasksyntax.SortedKeys(m.Pages) {
		if p := wk.SafePath(strings.TrimSuffix(rel, ".md")); p != "" && pagefiles.Exists(p) {
			n++
			if !durablyWritten(synced(), p) {
				t.Errorf("%s not written durably", rel)
			}
		}
	}
	if n == 0 {
		t.Fatal("no page with a new text")
	}
}

// The move syncs every file before its links' commit, which a start that
// finds the journal reads as done (spacesLinked: it only finishes): alice's
// watch file, re-keyed without a sync and not in git, is on disk with its
// new keys while the commit isn't made yet. (Review 1 of 6b5f3e14.)
func TestTheMoveSyncsBeforeItsLinksCommit(t *testing.T) {
	wk := oldLayoutWiki(t)
	watch := wk.WatchPath("alice")
	var m *spacesMove
	before := false
	selectiveSyncs(t, func(path string) {
		if path != "" || m == nil {
			return
		}
		b, _ := os.ReadFile(watch)
		linked, _ := wk.spacesCommitted(m, linksCommit)
		before = before || !linked && !strings.Contains(string(b), "private/alice/plan") && strings.Contains(string(b), "spaces/~/alice/plan")
	})
	m = beginMove(t, wk)
	steps := wk.spacesSteps(m)
	for i, step := range steps[:len(steps)-1] { // all but finishSpacesMove
		if err := step(); err != nil {
			t.Fatalf("step %d: %v", i, err)
		}
	}
	if linked, err := wk.spacesCommitted(m, linksCommit); !linked || err != nil {
		t.Fatalf("no links' commit: %v", err)
	}
	if !before {
		t.Error("nothing synced the re-keyed watch file before the links' commit")
	}
}

// A sync of the disk that fails stops the move before its mark: no
// journal is written, so nothing reads the move as begun.
func TestAFailedSyncStopsTheMoveBeforeItsMark(t *testing.T) {
	wk := oldLayoutWiki(t)
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		if f == nil {
			return errors.New("no sync")
		}
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	if _, err := startMove(t, wk); err == nil || pagefiles.Exists(wk.spacesJournal()) {
		t.Errorf("the move: %v, its journal there %v", err, pagefiles.Exists(wk.spacesJournal()))
	}
}

// syncedIn: how many files right in dir were synced (a folder's own sync,
// Land's, is no file of it).
func syncedIn(synced []string, dir string) int {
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
	for _, on := range []bool{true, false} {
		wk := importOpWiki(t)
		wk.Cfg.Sync = on
		synced := selectiveSyncs(t, nil)
		assets := filepath.Join(wk.Cfg.Data, "_assets")
		if err := wk.StoreUpload(access.AsUser("alice"), wk.PlaceOf("index"), "new.bin", strings.NewReader("bytes"), ""); err != nil {
			t.Fatal(err)
		}
		if got := synced(); on != syncedWrite(got, filepath.Join(assets, "new.bin")) || !on && len(got) != 0 {
			t.Errorf("ZONE_SYNC %v: the upload synced %q", on, got)
		}
		before := len(synced())
		if _, err := wk.ImportOp(access.AsUser("alice"), "my-vault", vaultPlan("my-vault"), vaultFiles, "My Vault", ""); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; syncedIn(got, assets) != map[bool]int{true: 2, false: 0}[on] {
			t.Errorf("ZONE_SYNC %v: the import synced %q", on, got)
		}

		mw := moveWiki(t)
		mw.Cfg.Sync = on
		putFile(t, mw, "_assets/a.png", []byte("a"))
		putFile(t, mw, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
		plan, err := mw.PlanUploads(map[string]string{"x": "spaces/dev/x"})
		if err != nil {
			t.Fatal(err)
		}
		before = len(synced())
		if _, err := content.ShareUploads(plan); err != nil {
			t.Fatal(err)
		}
		if got := synced()[before:]; syncedIn(got, filepath.Join(mw.Cfg.Data, "spaces/dev/_assets")) != map[bool]int{true: 1, false: 0}[on] {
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
	wk := importOpWiki(t)
	wk.Cfg.Sync = true
	selectiveSyncs(t, at)
	if _, err := wk.ImportOp(access.AsUser("alice"), "my-vault", vaultPlan("my-vault"), vaultFiles, "My Vault", ""); err != nil {
		t.Fatal(err)
	}
	mw := moveWiki(t)
	mw.Cfg.Sync = true
	putFile(t, mw, "_assets/a.png", []byte("a"))
	putFile(t, mw, "x.md", []byte("# X\n\n![a](/_assets/a.png)\n"))
	plan, err := mw.PlanUploads(map[string]string{"x": "spaces/dev/x"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := content.ShareUploads(plan); err != nil {
		t.Fatal(err)
	}
	if len(named) != 0 {
		t.Errorf("named before their bytes were synced: %q", named)
	}
}
