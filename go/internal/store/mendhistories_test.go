package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/gitstore"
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
	m := &mendStart{Store: scannedStore(t, true), t: t, bin: t.TempDir(), made: map[string][]string{}}
	m.Cfg.Sync = true // or no saved note
	for _, key := range []string{"dev", "plans"} {
		for i := range 2 {
			d, err := madeLand(t, m.Store, key+"/p.md", fmt.Sprintf("# %d\n", i))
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
		"case \"$*\" in *fsck*) [ -e " + m.bin + "/hang-${PWD##*/} ] && exec sleep 100;;\n" +
		"*read-tree*) [ -e " + m.bin + "/noindex ] && exit 1;;\n*--get-regexp*) cp '" + m.StatePath(bootedName) + "' " + m.bin + "/at-setup;; esac 2>/dev/null\nexec " + real + " \"$@\"\n"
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

// check: a start's check, and its mark without the commits between.
func (m *mendStart) check(limit time.Duration) {
	m.mendHistories(limit)
	if m.Store.mend != nil {
		m.markChecked(m.Store.mend, nil)
	}
}

// mend: the check of a start, its log but for the line that it runs, and
// the stores it ran a git in.
func (m *mendStart) mend(limit time.Duration) (log, asked string) {
	m.t.Helper()
	_ = os.Remove(filepath.Join(m.bin, "asked"))
	log = finishStderr(m.t, func() { m.check(limit) })
	b, _ := os.ReadFile(filepath.Join(m.bin, "asked"))
	var in []string
	for line := range strings.Lines(string(b)) {
		in = append(in, strings.Fields(line)[0])
	}
	slices.Sort(in)
	if first, rest, _ := strings.Cut(log, "\n"); strings.Contains(first, "checking the histories ") {
		log = rest
	}
	return log, strings.Join(slices.Compact(in), " ")
}

// whole: the stores the mark names, "none" without one.
func (m *mendStart) whole() string {
	m.t.Helper()
	b, err := os.ReadFile(m.StatePath(bootedName))
	if err != nil {
		return "none"
	}
	var was booted
	if err := json.Unmarshal(b, &was); err != nil {
		m.t.Fatal(err)
	}
	return fmt.Sprint(slices.Sorted(maps.Keys(was.Whole)))
}

// cutText: the text of the store's last commit torn, its commit whole.
func (m *mendStart) cutText(key string) {
	m.t.Helper()
	id := storeGit(m.t, m.Store, key, "rev-parse", "HEAD:p.md")
	m.write(m.path(key, "objects/"+id[:2]+"/"+id[2:]), "")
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
// and any mark but one of this boot and folder has every store checked, as
// has a store it doesn't name, or names with another .git.
func TestMendHistoriesOnceABoot(t *testing.T) {
	m := newMendStart(t)
	first := finishStderr(t, func() { m.check(time.Minute) })
	if strings.Count(first, "\n") != 1 || !strings.Contains(first, "(spaces: 2)") || m.whole() != "[dev plans]" {
		t.Fatalf("no mark: the mark names %s, log %q", m.whole(), first)
	}
	if st, err := os.Stat(m.StatePath(bootedName)); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the mark, which names private spaces: %v, %v", st, err)
	}
	again := finishStderr(t, func() { m.check(time.Minute) })
	if again != "" {
		t.Errorf("a second start says %q", again)
	}
	now, _ := m.readBooted()
	mark := func(boot, folder string, whole map[storage.StoreKey]string) string {
		j, _ := json.Marshal(booted{boot, folder, whole})
		return string(j)
	}
	whole := mark(now.Boot, now.Folder, now.Whole)
	for _, c := range []struct{ name, text, asked string }{
		{"this boot", whole, ""},
		{"a store not named", mark(now.Boot, now.Folder, map[storage.StoreKey]string{"plans": now.Whole["plans"]}), "dev"},
		{"another .git", mark(now.Boot, now.Folder, map[storage.StoreKey]string{"dev": "1:2", "plans": now.Whole["plans"]}), "dev"},
		{"a store that is gone", mark(now.Boot, now.Folder, map[storage.StoreKey]string{"dev": now.Whole["dev"], "gone": "1:2", "plans": now.Whole["plans"]}), ""},
		{"none named", mark(now.Boot, now.Folder, nil), "dev plans"},
		{"another boot", mark("b", now.Folder, now.Whole), "dev plans"},
		{"another folder", mark(now.Boot, "1:2", now.Whole), "dev plans"},
		{"an older mark", `{"boot":"` + now.Boot + `","folder":"` + now.Folder + `","again":[]}`, "dev plans"},
		{"empty", "", "dev plans"},
		{"half", whole[:len(whole)-2], "dev plans"},
		{"zeros", strings.Repeat("\x00", len(whole)), "dev plans"},
		{"another shape", "[]", "dev plans"},
	} {
		m.write(m.StatePath(bootedName), c.text)
		if log, asked := m.mend(time.Minute); asked != c.asked || log != "" || m.whole() != "[dev plans]" {
			t.Errorf("%s: asked %q, want %q; the mark names %s, log %q", c.name, asked, c.asked, m.whole(), log)
		}
	}
}

// A copy of a .git put back under the same inode has another HEAD, and is
// checked; a save writes none.
func TestMendHistoriesChecksACopyUnderTheSameInode(t *testing.T) {
	m := newMendStart(t)
	m.mend(time.Minute)
	if _, err := landText(t, m.Store, "dev/p.md", "# more\n"); err != nil {
		t.Fatal(err)
	}
	if _, asked := m.mend(time.Minute); asked != "" {
		t.Errorf("after a save: asked %q", asked)
	}
	head, err := os.ReadFile(m.path("dev", "HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	m.write(m.path("dev", "HEAD"), string(head))
	if _, asked := m.mend(time.Minute); asked != "dev" || m.whole() != "[dev plans]" {
		t.Errorf("another HEAD: asked %q, the mark names %s", asked, m.whole())
	}
}

// A mark that can't be read as a store comes back is said.
func TestAStoreComingBackSaysAMarkNotRead(t *testing.T) {
	m := newMendStart(t)
	if err := os.MkdirAll(m.StatePath(bootedName), 0o700); err != nil {
		t.Fatal(err)
	}
	if log := finishStderr(t, func() { m.checkAtNextStart("dev") }); strings.Count(log, "\n") != 1 || !strings.Contains(log, "can't be read") {
		t.Errorf("log %q", log)
	}
}

// A store not listed at one start is checked when it is listed again, in
// the same boot; the mark doesn't keep its name meanwhile.
func TestMendHistoriesChecksAStoreListedAgain(t *testing.T) {
	m := newMendStart(t)
	list := func(keys ...storage.StoreKey) {
		m.repos.Lock()
		defer m.repos.Unlock()
		m.putKeysLocked(keys)
	}
	m.mend(time.Minute)
	list("dev")
	if _, asked := m.mend(time.Minute); asked != "" || m.whole() != "[dev]" {
		t.Errorf("plans not listed: asked %q, the mark names %s", asked, m.whole())
	}
	m.cut("plans")
	list("dev", "plans")
	if _, asked := m.mend(time.Minute); asked != "plans" || m.whole() != "[dev plans]" || m.head("plans") != m.made["plans"][0] {
		t.Errorf("listed again: asked %q, the mark names %s, plans at %s", asked, m.whole(), m.head("plans"))
	}
}

// A store taken back whose index couldn't be built anew isn't named as
// whole, and the next start builds it.
func TestMendHistoriesLooksAgainForAnIndex(t *testing.T) {
	m := newMendStart(t)
	m.cutText("dev")
	m.write(filepath.Join(m.bin, "noindex"), "")
	log, _ := m.mend(time.Minute)
	if !strings.Contains(log, "could not be built anew") || m.whole() != "[plans]" || m.head("dev") != m.made["dev"][0] {
		t.Errorf("the mark names %s, dev at %s, log %q", m.whole(), m.head("dev"), log)
	}
	if err := os.Remove(filepath.Join(m.bin, "noindex")); err != nil {
		t.Fatal(err)
	}
	if log, asked := m.mend(time.Minute); asked != "dev" || !strings.Contains(log, "built git's index") || m.whole() != "[dev plans]" {
		t.Errorf("the next: asked %q, the mark names %s, log %q", asked, m.whole(), log)
	}
}

// A mark that can't be written is said, and the start goes on.
func TestMendHistoriesSaysAMarkNotWritten(t *testing.T) {
	m := newMendStart(t)
	if err := os.MkdirAll(m.StatePath(bootedName, "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	if log, asked := m.mend(time.Minute); asked != "dev plans" || strings.Count(log, "\n") != 1 || !strings.Contains(log, "can't be written") {
		t.Errorf("asked %q, log %q", asked, log)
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
			m.markChecked(m.Store.mend, nil)
			if err := m.GitSetup(); err != nil {
				t.Error(err)
			}
		})
	}
	finishSays(t, "the start", start(), "a power cut broke the history in "+filepath.Join(m.Cfg.Data, "dev"),
		"the history in "+filepath.Join(m.Cfg.Data, "plans")+" isn't whole, or that can't be told")
	if m.head("dev") != m.made["dev"][0] || m.head("plans") != "" || m.whole() != "[dev]" {
		t.Errorf("dev at %s, want %s; plans at %q; the mark names %s", m.head("dev"), m.made["dev"][0], m.head("plans"), m.whole())
	}
	if kept, _ := filepath.Glob(m.path("dev", "index.damaged*")); len(kept) != 1 {
		t.Errorf("dev's damaged index kept as %q, want once", kept)
	}
	if log := start(); strings.Contains(log, "built git's index") || strings.Contains(log, "a power cut broke the") || !strings.Contains(log, "plans isn't whole") {
		t.Errorf("the next start: %s", log)
	}
	if d, err := landText(t, m.Store, "dev/p.md", "# after\n"); err != nil || m.head("dev") != string(d.Version) {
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
	if asked != "" || m.whole() != "none" || m.head("dev") != m.made["dev"][1] || strings.Count(log, "\n") != 1 {
		t.Errorf("asked %q, the mark names %s, log %q", asked, m.whole(), log)
	}
}

// A store whose git hangs holds up the start for its limit, no more; the
// others are checked, and it is named.
func TestMendHistoriesLimitsAStoresTime(t *testing.T) {
	m := newMendStart(t)
	m.write(filepath.Join(m.bin, "hang-dev"), "")
	began := time.Now()
	log, asked := m.mend(3 * time.Second)
	if took := time.Since(began); took > 30*time.Second || asked != "dev plans" || m.whole() != "[plans]" || m.head("dev") != m.made["dev"][1] {
		t.Errorf("took %v, asked %q, the mark names %s, log %q", took, asked, m.whole(), log)
	}
}

// A store whose note can't be read, or that can't be opened, isn't touched
// and isn't named as whole; no git runs in either. Nor in one whose .git
// can't be looked at, which the log says once, but not of one that can't be
// opened (the scan said that), nor of one whose .git is a file.
func TestMendHistoriesDoesntNameWhatItDidntCheck(t *testing.T) {
	m := newMendStart(t)
	m.cutText("dev") // its commit's parent would be a way back without the note
	m.cut("plans")
	if err := errors.Join(os.Remove(m.path("dev", "zonewiki-saved")), os.Mkdir(m.path("dev", "zonewiki-saved"), 0o700)); err != nil {
		t.Fatal(err)
	}
	_ = m.lost("plans", nil, errors.New("not its own"))
	for range 2 {
		log, asked := m.mend(time.Minute)
		if asked != "" || m.whole() != "[]" || !strings.Contains(log, "saved note") {
			t.Errorf("asked %q, the mark names %s, log %q", asked, m.whole(), log)
		}
	}
	for _, key := range []string{"dev", "plans"} {
		if m.head(key) != m.made[key][1] {
			t.Errorf("%s went to %s", key, m.head(key))
		}
	}
	for _, key := range []string{"dev", "plans"} {
		if err := os.Rename(m.path(key, ""), m.path(key, "")+"-aside"); err != nil {
			t.Fatal(err)
		}
	}
	said := "the history in " + m.repoOf("dev").dir() + " isn't checked for what a power cut broke, and "
	for _, c := range []struct {
		name string
		git  func(path string) error
		why  error // in the log's one line; nil: no line
	}{
		{"a link to itself", func(git string) error { return os.Symlink(".git", git) }, syscall.ELOOP},
		{"a dead link past a file", func(git string) error { return os.Symlink("p.md/x", git) }, syscall.ENOTDIR},
		{"a file naming its repository", func(git string) error { return os.WriteFile(git, []byte("gitdir: .git-aside\n"), 0o600) }, nil},
	} {
		for _, key := range []string{"dev", "plans"} {
			_ = os.Remove(m.path(key, ""))
			if err := c.git(m.path(key, "")); err != nil {
				t.Fatal(err)
			}
		}
		log, asked := m.mend(time.Minute)
		ok := log == ""
		if c.why != nil {
			ok = strings.Contains(log, said) && strings.Contains(log, c.why.Error()) && strings.Count(log, "\n") == 1
		}
		if !ok || asked != "" || m.whole() != "[]" {
			t.Errorf("with .git %s: asked %q, the mark names %s, log %q, want a line with %v", c.name, asked, m.whole(), log, c.why)
		}
	}
}

// A store that comes back while Zonewiki runs is taken out of the mark,
// opened by a call or by a scan, before it is set up: a stop in between
// leaves it out.
func TestAStoreComingBackLeavesTheBootMark(t *testing.T) {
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
		m.rescanStores()
		if m.unopenableErr("dev") == nil || m.whole() != "[dev plans]" {
			t.Fatalf("%s, dev away: the mark names %s", name, m.whole())
		}
		if err := os.Rename(away, dev); err != nil {
			t.Fatal(err)
		}
		look()
		if err := m.unopenableErr("dev"); err != nil || m.whole() != "[plans]" {
			t.Errorf("%s, dev back: %v, the mark names %s", name, err, m.whole())
		}
		if b, err := os.ReadFile(filepath.Join(m.bin, "at-setup")); err != nil || strings.Contains(string(b), "dev") {
			t.Errorf("%s: the mark as dev was set up: %s %v", name, b, err)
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
		for _, lock := range []string{"index.lock", "HEAD.lock", ref + ".lock", "packed-refs.lock", "logs/HEAD.lock", "logs/" + ref + ".lock", "config.lock"} {
			m.write(m.path("dev", lock), "")
			at := time.Now().Add(-age)
			if err := os.Chtimes(m.path("dev", lock), at, at); err != nil {
				t.Fatal(err)
			}
		}
		log, _ := m.mend(time.Minute)
		want, named, word := m.made["dev"][0], "[dev plans]", "removed "
		if age != 2*time.Minute {
			want, named, word = m.made["dev"][1], "[plans]", "left "
		}
		if m.head("dev") != want || m.whole() != named || strings.Count(log, word+m.path("dev", "")) != 7 {
			t.Errorf("locks %v old: dev at %s, want %s; the mark names %s, log %s", age, m.head("dev"), want, m.whole(), log)
		}
	}
}

// HEAD on a branch without a commit, though commits are there, is said
// once, nothing is changed, and the mark doesn't name it; a branch kept in
// packed-refs is no such.
func TestMendHistoriesSaysABranchWithoutACommit(t *testing.T) {
	m := newMendStart(t)
	storeGit(t, m.Store, "plans", "pack-refs", "--all")
	storeGit(t, m.Store, "dev", "symbolic-ref", "HEAD", "refs/heads/other")
	log, _ := m.mend(time.Minute)
	if strings.Count(log, "\n") != 1 || !strings.Contains(log, "HEAD in "+filepath.Join(m.Cfg.Data, "dev")+" names a branch without a commit (refs/heads/other)") {
		t.Errorf("log %q", log)
	}
	if ref, id := gitrepo.HeadID(m.path("dev", "")); ref != "refs/heads/other" || id != "" || m.whole() != "[plans]" {
		t.Errorf("HEAD at %s %s, the mark names %s", ref, id, m.whole())
	}
}

// A landing carries all that the note's line says of it, its files too.
func TestSavedLandingsCarryTheLine(t *testing.T) {
	t.Parallel()
	files := map[string]*[2]int64{"a.md": {5, 7}, "gone.md": nil}
	got := savedLandings([]gitstore.SavedLine{{At: 9, Head: "h", Files: files, Closed: true, Made: "m"}, {At: 10}})
	want := []gitrepo.SavedLanding{{At: 9, Head: "h", Closed: true, Made: "m", Files: files}, {At: 10}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}

// A start leaves a space's branch, of whose file a cut left an older one, names
// the person's commit its log ends at, marks the space as whole, and a save goes
// on the older one.
func TestMendHistoriesNamesAPersonsCommitTheBranchHasnt(t *testing.T) {
	m := newMendStart(t)
	ref, was := gitrepo.HeadID(m.path("dev", ""))
	later := fmt.Sprintf("%d +0000", time.Now().Unix()+60)
	by := exec.Command("git", "-C", filepath.Join(m.Cfg.Data, "dev"), "-c", "user.name=a", "-c", "user.email=a@example.org", "commit", "-q", "--allow-empty", "-m", "by hand")
	by.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+later)
	if out, err := by.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	own := m.head("dev")
	m.write(m.path("dev", ref), was+"\n")
	at := time.Now().Add(-time.Minute)
	if err := os.Chtimes(m.path("dev", ref), at, at); err != nil {
		t.Fatal(err)
	}
	log, _ := m.mend(time.Minute)
	if m.head("dev") != was || m.whole() != "[dev plans]" {
		t.Errorf("dev at %s, want %s; the mark names %s", m.head("dev"), was, m.whole())
	}
	finishSays(t, "the start", log, "hasn't got: "+own, "merge "+own)
	if d, err := landText(t, m.Store, "dev/p.md", "# after\n"); err != nil || storeGit(t, m.Store, "dev", "rev-parse", string(d.Version)+"^") != was {
		t.Errorf("a save after it: %v, HEAD %s, want it on %s", err, m.head("dev"), was)
	}
}

// A space whose last commit, a person's, is lost waits for the admin: each start
// says so, and a save there writes its file and gets no commit. Once the admin
// has put the branch back the next start finds the space whole, and that text
// lies in its file, uncommitted, until the page is saved again.
func TestMendHistoriesASpaceWaitsForTheAdmin(t *testing.T) {
	m := newMendStart(t)
	if out, err := exec.Command("git", "-C", filepath.Join(m.Cfg.Data, "dev"), "-c", "user.name=a", "-c", "user.email=a@example.org",
		"commit", "-q", "--allow-empty", "-m", "by hand").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	own := m.head("dev")
	m.write(m.path("dev", "objects/"+own[:2]+"/"+own[2:]), "")
	waits := func(when string) {
		t.Helper()
		log := m.commitSavedStart()
		if m.head("dev") != own || m.whole() != "[plans]" {
			t.Errorf("%s: dev at %s, want %s; the mark names %s", when, m.head("dev"), own, m.whole())
		}
		finishSays(t, when, log, "the commit "+own+", or what it stands on, is lost", "update-ref '")
	}
	waits("the first start")
	if _, err := landText(t, m.Store, "dev/p.md", "# after\n"); err == nil {
		t.Error("a save in the space that waits has its commit")
	}
	lies := func(when string) {
		t.Helper()
		if b, err := os.ReadFile(filepath.Join(m.Cfg.Data, "dev", "p.md")); err != nil || string(b) != "# after\n" {
			t.Errorf("%s: the file of the save: %q, %v", when, b, err)
		}
	}
	waits("the second start")
	lies("the second start")
	ref, _ := gitrepo.HeadID(m.path("dev", ""))
	storeGit(t, m.Store, "dev", "update-ref", ref, m.made["dev"][1])
	if log := m.commitSavedStart(); m.head("dev") != m.made["dev"][1] || m.whole() != "[dev plans]" {
		t.Errorf("put back: dev at %s, the mark names %s, log %s", m.head("dev"), m.whole(), log)
	}
	lies("put back")
	uncommitted := func(when, want string) {
		t.Helper()
		drafts, err := m.Drafts()
		if _, shown := drafts["dev/p.md"]; err != nil || shown != (want != "") {
			t.Errorf("%s: the uncommitted files %v, %v", when, drafts, err)
		}
		if entry, status := m.commitSavedEntries("dev", m.made["dev"][1]); status != want || (entry == "") != (want != "") {
			t.Errorf("%s: committed %q, left %q, want %q", when, entry, status, want)
		}
	}
	uncommitted("put back", "M p.md")
	if _, err := landText(t, m.Store, "dev/p.md", "# after\n"); err != nil {
		t.Error(err)
	}
	uncommitted("saved again", "")
	lies("saved again")
}
