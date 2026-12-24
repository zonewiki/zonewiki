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
	"zonewiki/internal/access"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/shared"
	"zonewiki/internal/shared/sharedtest"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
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
	storetest.GitOn(t, cn.Store)
	cn.WithPagesLocked(func(ph shared.PagesHeld) {
		teamList(t, ph, cn, "alice")
		newTestTask(t, ph, cn, "alice", "First", false)
	})
	cn.Cfg.Sync = on
	return cn, pastContentSelectiveSyncs(t, nil)
}

// With ZONE_SYNC on, a page saved and a task added are on disk before
// they are said done: each file's bytes synced before its rename, its
// folders up to its store's top after (Land; main's folder), and git syncs its own
// (core.fsync, through git's environment, never .git/config). Off,
// a page and a task of one owner make no sync where the task's file is
// there (a new one is written durably), and git keeps its default.
func TestAPageAndATaskAreSyncedWithZoneSync(t *testing.T) {
	storeOnDiskOnly(t, "ZONE_SYNC's fsync of the files and folders a write makes on disk")
	for _, on := range []bool{true, false} {
		cn, synced := pastContentSyncWiki(t, on)
		page := filepath.Join(cn.Cfg.Data, "main", "plan.md")
		top := filepath.Dir(page)
		ph := sharedtest.HoldPages(t, cn)
		if err := cn.CreatePageOp(ph, access.AsUser("alice"), "main/plan", "# Plan\n", ""); err != nil {
			t.Fatal(err)
		}
		saved := synced()
		newTestTask(t, ph, cn, "alice", "Errand", false)
		tasked := synced()[len(saved):]
		taskSynced := slices.ContainsFunc(tasked, func(s string) bool { return strings.Contains(s, "/_tasks/") && strings.Contains(s, ".tmp-") })
		if on && (!pastContentSyncedWrite(saved, page) || !slices.Contains(saved, top) || !taskSynced || !slices.Contains(tasked, top)) {
			t.Errorf("ZONE_SYNC on: the save synced %q, the task %q", saved, tasked)
		}
		if !on && len(synced()) != 0 {
			t.Errorf("ZONE_SYNC off: synced %q", synced())
		}
		want := map[bool]string{true: "objects,derived-metadata,reference", false: ""}[on]
		if got := strings.TrimSpace(storetest.GitIn(t, cn.Store, "main", "config", "--get", "core.fsync").Stdout); got != want {
			t.Errorf("ZONE_SYNC %v: git's core.fsync is %q, want %q", on, got, want)
		}
		if b, err := os.ReadFile(filepath.Join(cn.Cfg.Data, "main", ".git", "config")); err != nil || strings.Contains(string(b), "fsync") {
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
		return storetest.GitIn(t, cn.Store, "main", "log", "--oneline", "--", slug+".md").Stdout != ""
	}
	page := filepath.Join(cn.Cfg.Data, "main", "plan.md")
	ph := sharedtest.HoldPages(t, cn)
	err := cn.CreatePageOp(ph, access.AsUser("alice"), "main/plan", "# Plan\n", "")
	if !pagefiles.WrittenAnyway(err) || committed("plan") || draftWriterOf(cn, page) != "alice" {
		t.Errorf("stopped before git: %v, committed %v, draft of %q", err, committed("plan"), draftWriterOf(cn, page))
	}
	if got := synced(); !pastContentSyncedWrite(got, page) || !slices.Contains(got, filepath.Dir(page)) { // up to main's store's top
		t.Errorf("stopped before git: synced %q", got)
	}
	cn.Steps = func(step store.Step, l store.Landing) error { steps = append(steps, step); return nil }
	for i, refused := range []error{syscall.EIO, syscall.EINVAL, syscall.ENOTSUP} {
		plaintest.Set(t, &atomicfile.SyncFile, func(f *os.File) error {
			if st, err := f.Stat(); err == nil && st.IsDir() {
				return refused
			}
			return nil
		})
		steps = nil
		slug := fmt.Sprintf("note%d", i)
		err := cn.CreatePageOp(ph, access.AsUser("alice"), "main/"+slug, "# Note\n", "")
		path := filepath.Join(cn.Cfg.Data, "main", slug+".md")
		if refused == syscall.EIO && (!pagefiles.WrittenAnyway(err) || !errors.Is(err, syscall.EIO) ||
			slices.Contains(steps, store.StepCommit) || committed(slug) || draftWriterOf(cn, path) != "alice") {
			t.Errorf("EIO: %v, steps %q, committed %v, draft of %q", err, steps, committed(slug), draftWriterOf(cn, path))
		}
		if refused != syscall.EIO && (err != nil || !committed(slug) || draftWriterOf(cn, path) != "") {
			t.Errorf("%v: %v, committed %v, draft of %q", refused, err, committed(slug), draftWriterOf(cn, path))
		}
	}
}
