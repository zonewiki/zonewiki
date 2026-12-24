package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// mendStart: a wiki whose stores dev and plans were each saved in twice,
// its folder's lock taken, and what its gits were asked since the last look.
type mendStart struct {
	*Store
	t    *testing.T
	bin  string
	made map[string][]string // the commits of the two saves by store
}

func newMendStart(t *testing.T) *mendStart {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	m := &mendStart{Store: firstWriteStore(t, true), t: t, bin: t.TempDir(), made: map[string][]string{}}
	m.Cfg.Sync = true // or no saved note
	for _, key := range []string{"dev", "plans"} {
		for i := range 2 {
			d, err := firstWriteLand(t, m.Store, key+"/p.md", fmt.Sprintf("# %d\n", i))
			if err != nil {
				t.Fatal(err)
			}
			m.made[key] = append(m.made[key], string(d.Version))
		}
	}
	if err := m.TakeFolderLock(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.folderLock.Close() })
	// hang-dev beside it: a git fsck in dev hangs.
	script := "#!/bin/sh\necho \"${PWD##*/} $*\" >>" + m.bin + "/asked\n" +
		"case \"$*\" in *fsck*) [ -e " + m.bin + "/hang-${PWD##*/} ] && exec sleep 100;; esac\nexec " + real + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(m.bin, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", m.bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return m
}

func (m *mendStart) path(key, rel string) string { return filepath.Join(m.Cfg.Data, key, ".git", rel) }

func (m *mendStart) write(path, text string) {
	m.t.Helper()
	_ = os.Remove(path) // git's objects are read-only
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		m.t.Fatal(err)
	}
}

// mend: the check of a start, its log, and the stores it ran a git in.
func (m *mendStart) mend(limit time.Duration) (log, asked string) {
	m.t.Helper()
	_ = os.Remove(filepath.Join(m.bin, "asked"))
	log = finishStderr(m.t, func() { m.mendHistories(limit) })
	b, _ := os.ReadFile(filepath.Join(m.bin, "asked"))
	var in []string
	for line := range strings.Lines(string(b)) {
		in = append(in, strings.Fields(line)[0])
	}
	slices.Sort(in)
	return log, strings.Join(slices.Compact(in), " ")
}

// again: the stores the mark names, "none" without one.
func (m *mendStart) again() string {
	m.t.Helper()
	b, err := os.ReadFile(m.StatePath(bootedName))
	if err != nil {
		return "none"
	}
	var was booted
	if err := json.Unmarshal(b, &was); err != nil {
		m.t.Fatal(err)
	}
	return fmt.Sprint(was.Again)
}

// cut: the store's last commit torn, as a power cut leaves it.
func (m *mendStart) cut(key string) {
	id := m.made[key][1]
	m.write(m.path(key, "objects/"+id[:2]+"/"+id[2:]), "")
}

func (m *mendStart) head(key string) string {
	_, id := gitrepo.HeadID(m.path(key, ""))
	return id
}

// The histories are checked once a boot: another start then runs no git,
// and any mark but one of this boot and folder has every store checked.
func TestMendHistoriesOnceABoot(t *testing.T) {
	m := newMendStart(t)
	if log, asked := m.mend(time.Minute); asked != "dev plans" || log != "" || m.again() != "[]" {
		t.Fatalf("no mark: asked %q, the mark names %s, log %q", asked, m.again(), log)
	}
	now, err := bootedNow(m.Cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	mark := func(b booted) string { j, _ := json.Marshal(b); return string(j) }
	none, dev := []storage.StoreKey{}, []storage.StoreKey{"dev"}
	whole := mark(booted{now.Boot, now.Folder, none})
	for _, c := range []struct{ name, text, asked string }{
		{"this boot", whole, ""},
		{"a store named", mark(booted{now.Boot, now.Folder, dev}), "dev"},
		{"a store named that is gone", mark(booted{now.Boot, now.Folder, []storage.StoreKey{"gone"}}), ""},
		{"another boot", mark(booted{"b", now.Folder, dev}), "dev plans"},
		{"another folder", mark(booted{now.Boot, "1:2", dev}), "dev plans"},
		{"empty", "", "dev plans"},
		{"half", whole[:len(whole)-2], "dev plans"},
		{"zeros", strings.Repeat("\x00", len(whole)), "dev plans"},
		{"no list", mark(booted{now.Boot, now.Folder, nil}), "dev plans"},
		{"another shape", "[]", "dev plans"},
	} {
		m.write(m.StatePath(bootedName), c.text)
		if log, asked := m.mend(time.Minute); asked != c.asked || log != "" || m.again() != "[]" {
			t.Errorf("%s: asked %q, want %q; the mark names %s, log %q", c.name, asked, c.asked, m.again(), log)
		}
	}
}

// A start (StartKind) takes a broken store back by its saved note, before
// MendIndex, which has nothing left to do there; one that can't be told
// stays as it is, is named, and is looked at again by the next start.
func TestStartKindMendsABrokenHistory(t *testing.T) {
	m := newMendStart(t)
	m.cut("dev")
	m.write(m.path("dev", "index"), strings.Repeat("\x00", 200))
	ref, _ := gitrepo.HeadID(m.path("plans", ""))
	if err := os.Remove(m.path("plans", ref)); err != nil {
		t.Fatal(err)
	}
	start := func() string {
		return finishStderr(t, func() {
			_, _ = m.StartKind() // no users: refused after it
			if err := m.GitSetup(); err != nil {
				t.Error(err)
			}
		})
	}
	finishSays(t, "the start", start(), "a power cut broke the history in "+filepath.Join(m.Cfg.Data, "dev"),
		"the history in "+filepath.Join(m.Cfg.Data, "plans")+" isn't whole, or that can't be told")
	if m.head("dev") != m.made["dev"][0] || m.head("plans") != "" || m.again() != "[plans]" {
		t.Errorf("dev at %s, want %s; plans at %q; the mark names %s", m.head("dev"), m.made["dev"][0], m.head("plans"), m.again())
	}
	if kept, _ := filepath.Glob(m.path("dev", "index.damaged*")); len(kept) != 1 {
		t.Errorf("dev's damaged index kept as %q, want once", kept)
	}
	if log := start(); strings.Contains(log, "index") || strings.Contains(log, "power cut") || !strings.Contains(log, "plans isn't whole") {
		t.Errorf("the next start: %s", log)
	}
	if d, err := firstWriteLand(t, m.Store, "dev/p.md", "# after\n"); err != nil || m.head("dev") != string(d.Version) {
		t.Errorf("a save after it: %v, HEAD %s", err, m.head("dev"))
	}
}

// Without the folder's lock nothing is checked, repaired or marked.
func TestMendHistoriesNeedsTheFolderLock(t *testing.T) {
	m := newMendStart(t)
	m.cut("dev")
	lock := m.folderLock
	m.folderLock = nil
	log, asked := m.mend(time.Minute)
	m.folderLock = lock
	if asked != "" || m.again() != "none" || m.head("dev") != m.made["dev"][1] || strings.Count(log, "\n") != 1 {
		t.Errorf("asked %q, the mark names %s, log %q", asked, m.again(), log)
	}
}

// A store whose git hangs holds up the start for its limit, no more; the
// others are checked, and it is named.
func TestMendHistoriesLimitsAStoresTime(t *testing.T) {
	m := newMendStart(t)
	m.write(filepath.Join(m.bin, "hang-dev"), "")
	began := time.Now()
	log, asked := m.mend(3 * time.Second)
	if took := time.Since(began); took > 30*time.Second || asked != "dev plans" || m.again() != "[dev]" || m.head("dev") != m.made["dev"][1] {
		t.Errorf("took %v, asked %q, the mark names %s, log %q", took, asked, m.again(), log)
	}
}

// A store whose note can't be read, or that can't be opened, isn't touched
// and is named; no git runs in one that can't be opened.
func TestMendHistoriesNamesWhatItDidntCheck(t *testing.T) {
	m := newMendStart(t)
	m.cut("dev")
	m.cut("plans")
	if err := errors.Join(os.Remove(m.path("dev", "zonewiki-saved")), os.Mkdir(m.path("dev", "zonewiki-saved"), 0o700)); err != nil {
		t.Fatal(err)
	}
	_ = m.lost("plans", errors.New("not its own"))
	for range 2 {
		log, asked := m.mend(time.Minute)
		if asked != "dev" || m.again() != "[dev plans]" || !strings.Contains(log, "saved note") {
			t.Errorf("asked %q, the mark names %s, log %q", asked, m.again(), log)
		}
	}
	for _, key := range []string{"dev", "plans"} {
		if m.head(key) != m.made[key][1] {
			t.Errorf("%s went to %s", key, m.head(key))
		}
	}
}

// A store that comes back while Zonewiki runs takes the mark away, opened
// by a call or by a scan.
func TestAStoreComingBackTakesTheBootMark(t *testing.T) {
	m := newMendStart(t)
	dev, away := filepath.Join(m.Cfg.Data, "dev"), filepath.Join(t.TempDir(), "dev")
	for name, look := range map[string]func(){
		"a call": func() { _ = m.servedWay("dev") },
		"a scan": m.rescanStores,
	} {
		m.mend(time.Minute)
		if err := os.Rename(dev, away); err != nil {
			t.Fatal(err)
		}
		look()
		if m.unopenableErr("dev") == nil {
			// a call finds it gone only once it was set up in this process
			m.rescanStores()
		}
		if m.again() != "[]" {
			t.Fatalf("%s, dev away: the mark names %s", name, m.again())
		}
		if err := os.Rename(away, dev); err != nil {
			t.Fatal(err)
		}
		look()
		if err := m.unopenableErr("dev"); err != nil || m.again() != "none" {
			t.Errorf("%s, dev back: %v, the mark names %s", name, err, m.again())
		}
	}
}

// The locks a stopped git left go before the check, by the rule for
// index.lock; beside a younger one nothing is repaired.
func TestMendHistoriesRemovesOldLocks(t *testing.T) {
	for _, age := range []time.Duration{2 * time.Minute, 0, -2 * time.Minute} {
		m := newMendStart(t)
		m.cut("dev")
		ref, _ := gitrepo.HeadID(m.path("dev", ""))
		for _, lock := range []string{"index.lock", "HEAD.lock", ref + ".lock", "packed-refs.lock"} {
			m.write(m.path("dev", lock), "")
			at := time.Now().Add(-age)
			if err := os.Chtimes(m.path("dev", lock), at, at); err != nil {
				t.Fatal(err)
			}
		}
		log, _ := m.mend(time.Minute)
		want, named, word := m.made["dev"][0], "[]", "removed "
		if age != 2*time.Minute {
			want, named, word = m.made["dev"][1], "[dev]", "left "
		}
		if m.head("dev") != want || m.again() != named || strings.Count(log, word+m.path("dev", "")) != 4 {
			t.Errorf("locks %v old: dev at %s, want %s; the mark names %s, log %s", age, m.head("dev"), want, m.again(), log)
		}
	}
}

// HEAD on a branch without a commit, though commits are there, is said
// once, and nothing is changed; a branch kept in packed-refs is no such.
func TestMendHistoriesSaysABranchWithoutACommit(t *testing.T) {
	m := newMendStart(t)
	firstWriteGit(t, m.Store, "plans", "pack-refs", "--all")
	firstWriteGit(t, m.Store, "dev", "symbolic-ref", "HEAD", "refs/heads/other")
	log, _ := m.mend(time.Minute)
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "HEAD in "+filepath.Join(m.Cfg.Data, "dev")+" names a branch without a commit (refs/heads/other)") {
		t.Errorf("log %q", log)
	}
	if ref, id := gitrepo.HeadID(m.path("dev", "")); ref != "refs/heads/other" || id != "" || m.again() != "[]" {
		t.Errorf("HEAD at %s %s, the mark names %s", ref, id, m.again())
	}
}

// A folder the start refuses for one of its repositories (WikiFolderError)
// is left as it was: nothing repaired in any, no mark.
func TestMendHistoriesLeavesARefusedFolder(t *testing.T) {
	m := newMendStart(t)
	m.cut("dev")
	firstWriteGit(t, m.Store, "plans", "config", "core.bare", "true")
	if m.WikiFolderError() == nil {
		t.Fatal("a bare repository in plans isn't refused")
	}
	if log, _ := m.mend(time.Minute); log != "" || m.head("dev") != m.made["dev"][1] || m.again() != "none" {
		t.Errorf("dev at %s, the mark names %s, log %q", m.head("dev"), m.again(), log)
	}
}
