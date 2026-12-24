package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"zonewiki/internal/atomicfile"
)

// mendHist: a repository six landings filled (save 1 to 6, step seconds
// apart), its saved note, and the hands that damage it.
type mendHist struct {
	t        *testing.T
	r        Repo
	now      int64
	step     int64
	landings []SavedLanding
}

const mendHistStart = 1790000000

// mendHistRepo: a mendHist, packed after save pack (0: never).
func mendHistRepo(t *testing.T, pack int, step int64) *mendHist {
	t.Helper()
	h := &mendHist{t: t, r: repo(t), now: mendHistStart, step: step}
	h.git("symbolic-ref", "HEAD", "refs/heads/m")
	h.person("commit", "-q", "--allow-empty", "-m", "first")
	for i := 1; i <= 6; i++ {
		h.save(i)
		if i == pack {
			h.pack()
		}
	}
	return h
}

// copied: h again in a folder of its own, for t.
func (h *mendHist) copied(t *testing.T) *mendHist {
	t.Helper()
	c := *h
	c.t, c.r.Dir, c.landings = t, t.TempDir(), slices.Clone(h.landings)
	if err := os.CopyFS(c.r.Dir, os.DirFS(h.r.Dir)); err != nil {
		t.Fatal(err)
	}
	c.wrote(c.now)
	return &c
}

func (h *mendHist) git(args ...string) string {
	h.t.Helper()
	date := fmt.Sprintf("%d +0000", h.now)
	return strings.TrimSpace(must(h.t, h.r, Call{Env: []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.org", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.org", "GIT_COMMITTER_DATE=" + date}}, args...))
}

// person: git by hand, a step later.
func (h *mendHist) person(args ...string) {
	h.t.Helper()
	h.now += h.step
	h.git(args...)
	h.wrote(h.now)
}

func (h *mendHist) pack() {
	h.t.Helper()
	h.git("repack", "-l", "-q")
	h.git("prune-packed", "-q")
}

func (h *mendHist) path(rel string) string { return filepath.Join(h.r.Dir, ".git", rel) }
func (h *mendHist) ref() string            { return h.path("refs/heads/m") }

// wrote: the branch's file last written at at.
func (h *mendHist) wrote(at int64) {
	h.t.Helper()
	if err := os.Chtimes(h.ref(), time.Unix(at, 0), time.Unix(at, 0)); err != nil && !os.IsNotExist(err) {
		h.t.Fatal(err)
	}
}

// save: landing i, noted as gitstore does.
func (h *mendHist) save(i int) {
	h.t.Helper()
	h.now += h.step
	_, was := HeadID(h.path(""))
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, fmt.Sprintf("p%d.md", i)), fmt.Appendf(nil, "text %d\n", i))
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, "same.md"), fmt.Appendf(nil, "run %d\n", i))
	h.git("add", "-A")
	h.git("commit", "-q", "-m", fmt.Sprintf("save %d", i))
	h.wrote(h.now)
	_, made := HeadID(h.path(""))
	h.landings = append(h.landings, SavedLanding{At: h.now, Head: was, Closed: true, Made: made})
}

func (h *mendHist) last() *SavedLanding { return &h.landings[len(h.landings)-1] }

// open: the last landing's closing line lost in the cut.
func (h *mendHist) open() { h.last().Closed, h.last().Made = false, "" }

// logCut: the last n lines of the branch's log lost.
func (h *mendHist) logCut(n int) {
	h.t.Helper()
	log := h.path("logs/refs/heads/m")
	lines := slices.Collect(strings.Lines(string(mendIndexRead(h.t, log))))
	mendIndexWrite(h.t, log, []byte(strings.Join(lines[:len(lines)-n], "")))
}

func (h *mendHist) object(rev string) string {
	h.t.Helper()
	id := h.git("rev-parse", rev)
	return h.path("objects/" + id[:2] + "/" + id[2:])
}

// empty: the objects revs name emptied, as a cut does.
func (h *mendHist) empty(revs ...string) {
	h.t.Helper()
	var files []string
	for _, rev := range revs {
		files = append(files, h.object(rev))
	}
	for _, f := range files {
		h.setMode(f, 0o644)
		mendIndexWrite(h.t, f, nil)
	}
}

// emptySince: all that the last n commits brought emptied.
func (h *mendHist) emptySince(n int) {
	h.t.Helper()
	h.empty(strings.Fields(h.git("rev-list", "--objects", "--no-object-names", "HEAD", fmt.Sprintf("^HEAD~%d", n)))...)
}

func (h *mendHist) remove(path string) {
	h.t.Helper()
	if err := os.Remove(path); err != nil {
		h.t.Fatal(err)
	}
}

func (h *mendHist) setMode(path string, mode os.FileMode) {
	h.t.Helper()
	if err := os.Chmod(path, mode); err != nil {
		h.t.Fatal(err)
	}
}

// unread: nobody may read path till the test ends.
func (h *mendHist) unread(path string) {
	h.t.Helper()
	st, err := os.Stat(path)
	if err != nil {
		h.t.Fatal(err)
	}
	h.setMode(path, 0)
	h.t.Cleanup(func() { _ = os.Chmod(path, st.Mode().Perm()) })
	if f, err := os.Open(path); err == nil {
		_ = f.Close()
		h.t.Skip("this user reads any file")
	}
}

func (h *mendHist) put(rel, text string) {
	h.t.Helper()
	if err := os.MkdirAll(filepath.Dir(h.path(rel)), 0o777); err != nil {
		h.t.Fatal(err)
	}
	mendIndexWrite(h.t, h.path(rel), []byte(text))
}

// newestPack: the one file of the pack of saves 4 to 6 that ends in ext,
// the older saves' in a pack of its own (a mendHist packed after save 3).
func (h *mendHist) newestPack(ext string) string {
	h.t.Helper()
	before := h.r.packs()
	h.pack()
	for _, p := range h.r.packs() {
		if !slices.Contains(before, p) {
			return strings.TrimSuffix(p, ".pack") + ext
		}
	}
	h.t.Fatal("no new pack")
	return ""
}

func (h *mendHist) mend() (HistoryState, string) {
	return h.r.MendHistory(context.Background(), time.Minute, h.landings)
}

// back: MendHistory took the branch to want.
func (h *mendHist) back(want string) {
	h.t.Helper()
	state, said := h.mend()
	if _, id := HeadID(h.path("")); state != HistoryBack || id != want {
		h.t.Errorf("state %d, at %s, want back at %s: %s", state, id, want, said)
	}
}

// kept: what a run that can't tell leaves as it was: the branch's file,
// the index, the packs.
func (h *mendHist) kept() string {
	h.t.Helper()
	var b strings.Builder
	packs, _ := os.ReadDir(h.r.packDir())
	for _, p := range packs {
		info, err := p.Info()
		if err != nil {
			h.t.Fatal(err)
		}
		fmt.Fprintln(&b, p.Name(), info.Size())
	}
	ref, _ := os.ReadFile(h.ref())
	return fmt.Sprintf("%q\n%q\n%x\n%s", ref, mendIndexRead(h.t, h.path("packed-refs")), mendIndexRead(h.t, h.path("index")), b.String())
}

// cantTell: MendHistory can't tell, says why with all of words, and changes nothing.
func (h *mendHist) cantTell(words ...string) {
	h.t.Helper()
	was := h.kept()
	state, said := h.mend()
	if state != HistoryCantTell {
		h.t.Errorf("state %d, want can't tell: %s", state, said)
	}
	for _, w := range words {
		if !strings.Contains(said, w) {
			h.t.Errorf("it says %q, not %q", said, w)
		}
	}
	if h.kept() != was {
		h.t.Errorf("the branch, the index or a pack was changed: %s", said)
	}
}

// saves: what the history holds after what is on disk was committed and
// one more text saved; the texts and every object looked at.
func (h *mendHist) saves() string {
	h.t.Helper()
	h.git("add", "-A")
	h.git("commit", "-q", "--allow-empty", "-m", "repaired")
	mendIndexWrite(h.t, filepath.Join(h.r.Dir, "p1.md"), []byte("more\n"))
	h.git("add", "p1.md")
	h.git("commit", "-q", "-m", "save 7", "--", "p1.md")
	h.git("fsck", "--full", "--no-dangling", "--no-reflogs", "--no-progress")
	if got := h.git("show", "HEAD:p6.md", "HEAD:same.md"); got != "text 6\nrun 6" {
		h.t.Errorf("the last texts are %q", got)
	}
	if got := h.git("status", "--porcelain"); got != "" {
		h.t.Errorf("left uncommitted: %s", got)
	}
	return strings.ReplaceAll(h.git("log", "--format=%s"), "\n", ",")
}

// Each damage a cut does is mended, packed history or not, and also by the
// next start where the run was stopped after any step: the texts whole,
// no torn object lost, a further save committed.
func TestMendHistoryMendsWhatACutBreaks(t *testing.T) {
	damages := []struct {
		name  string
		do    func(h *mendHist)
		state HistoryState
		at    int // the save the branch is at then
	}{
		{"the commit empty", func(h *mendHist) { h.empty("HEAD") }, HistoryBack, 5},
		{"the commit gone", func(h *mendHist) { h.remove(h.object("HEAD")) }, HistoryBack, 5},
		{"the commit cut", func(h *mendHist) {
			f := h.object("HEAD")
			h.setMode(f, 0o644)
			mendIndexWrite(t, f, mendIndexRead(t, f)[:40])
		}, HistoryBack, 5},
		{"a text another's", func(h *mendHist) {
			f := h.object("HEAD:same.md")
			h.setMode(f, 0o644)
			mendIndexWrite(t, f, mendIndexRead(t, h.object("HEAD:p6.md")))
		}, HistoryBack, 5},
		{"the last two", func(h *mendHist) { h.emptySince(2) }, HistoryBack, 4},
		{"the last two, the last not closed", func(h *mendHist) { h.open(); h.emptySince(2); h.logCut(1) }, HistoryBack, 4},
		{"a text", func(h *mendHist) { h.empty("HEAD:same.md") }, HistoryBack, 5},
		{"the tree gone", func(h *mendHist) { h.remove(h.object("HEAD^{tree}")) }, HistoryBack, 5},
		{"a text of save 5 gone", func(h *mendHist) { h.remove(h.object("HEAD~1:same.md")) }, HistoryBack, 4},
		{"the branch empty", func(h *mendHist) { mendIndexWrite(t, h.ref(), nil); h.wrote(h.now) }, HistoryBack, 6},
		{"the branch zeros, the last not closed", func(h *mendHist) {
			h.open()
			h.emptySince(1)
			h.logCut(1)
			mendIndexWrite(t, h.ref(), make([]byte, 41))
			h.wrote(h.now)
		}, HistoryBack, 5},
		{"the branch old", func(h *mendHist) { h.git("update-ref", "refs/heads/m", "HEAD~2") }, HistoryWhole, 4},
		{"a stray", func(h *mendHist) { h.put("objects/ab/"+strings.Repeat("c", 38), "") }, HistoryMended, 6},
		{"a staged text", func(h *mendHist) {
			mendIndexWrite(t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
			h.git("add", "n.md")
			h.empty(":n.md")
		}, HistoryMended, 6},
	}
	for _, pack := range []int{0, 3} {
		whole := mendHistRepo(t, pack, 1)
		whole.git("commit-graph", "write", "--reachable")
		for _, d := range damages {
			for _, stop := range []string{"", "moved", "aside", "graph", "ref"} {
				t.Run(fmt.Sprintf("%s, packed %d, stop %s", d.name, pack, stop), func(t *testing.T) {
					t.Parallel()
					h := whole.copied(t)
					d.do(h)
					torn := mendHistTorn(t, h, whole)
					if stop != "" {
						h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
							if step == stop {
								return errors.New("the power went")
							}
							return nil
						})
						h.r.MendIndex(context.Background(), time.Minute) // the next start's
					}
					state, said := h.mend()
					if stop == "" && state != d.state || state == HistoryCantTell {
						t.Errorf("state %d, want %d: %s", state, d.state, said)
					}
					if _, id := HeadID(h.path("")); id != whole.landings[d.at-1].Made {
						t.Errorf("the branch is at %s, not at save %d: %s", id, d.at, said)
					}
					if aside, _ := os.ReadDir(h.path("zonewiki-torn")); len(aside) != torn {
						t.Errorf("%d torn objects are set aside, %d were there", len(aside), torn)
					}
					if state, said := h.mend(); state != HistoryWhole || said != "" {
						t.Errorf("a further run: state %d, %q", state, said)
					}
					h.git("fsck", "--no-full", "--no-dangling", "--cache", "HEAD") // the index names nothing lost
					want := "save 7,repaired"
					for i := d.at; i > 0; i-- {
						want += fmt.Sprintf(",save %d", i)
					}
					if got := h.saves(); got != want+",first" {
						t.Errorf("the history is %s", got)
					}
				})
			}
		}
	}
}

// mendHistTorn: how many of h's loose objects aren't as in whole, or are
// empty and only h's.
func mendHistTorn(t *testing.T, h, whole *mendHist) int {
	t.Helper()
	files, err := filepath.Glob(h.path("objects/[0-9a-f][0-9a-f]/*"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		rel, err := filepath.Rel(h.r.Dir, f)
		if err != nil {
			t.Fatal(err)
		}
		b, was := mendIndexRead(t, f), mendIndexRead(t, filepath.Join(whole.r.Dir, rel))
		if was != nil && string(b) != string(was) || len(b) == 0 {
			n++
		}
	}
	return n
}

// What Go can't read, what a cut doesn't do and what isn't a plain
// repository leave the branch, the index and the packs as they are, where
// a way back would be there. (In most, the last commit is lost as well.)
func TestMendHistoryLeavesWhatItCantTell(t *testing.T) {
	packed, loose, hourly := mendHistRepo(t, 3, 1), mendHistRepo(t, 0, 1), mendHistRepo(t, 0, 3600)
	lose := func(h *mendHist) { h.remove(h.object("HEAD")) }
	put := func(rel string) func(h *mendHist) {
		return func(h *mendHist) { lose(h); h.put(rel, "") }
	}
	tear := func(ext string, cut int) func(h *mendHist) { // the end of the newest pack's file changed
		return func(h *mendHist) {
			f := h.newestPack(ext)
			h.save(8)
			lose(h)
			b := mendIndexRead(t, f)
			b[len(b)-cut] ^= 1
			h.setMode(f, 0o644)
			mendIndexWrite(t, f, b)
		}
	}
	for _, c := range []struct {
		name  string
		of    *mendHist
		do    func(h *mendHist)
		words string
	}{
		{"a pack unreadable", packed, func(h *mendHist) { h.unread(h.newestPack(".pack")) }, "permission denied"},
		{"a pack's index unreadable", packed, func(h *mendHist) { h.unread(h.newestPack(".idx")) }, "permission denied"},
		{"a pack without index", packed, func(h *mendHist) { h.remove(h.newestPack(".idx")) }, "lacks its index"},
		{"an index without pack", packed, func(h *mendHist) { h.remove(h.newestPack(".pack")) }, "lacks its index"},
		{"a pack torn", packed, tear(".pack", 1), "or its index isn't"},
		{"a pack's index torn", packed, tear(".idx", 60), "or its index isn't"},
		{"the packs' folder unreadable", packed, func(h *mendHist) { lose(h); h.unread(h.r.packDir()) }, "permission denied"},
		{"the packs' folder gone", loose, func(h *mendHist) { lose(h); h.remove(h.r.packDir()) }, "no folder"},
		{"a loose object unreadable", loose, func(h *mendHist) { h.unread(h.object("HEAD")) }, "permission denied"},
		{"a loose folder unreadable", loose, func(h *mendHist) { h.unread(filepath.Dir(h.object("HEAD"))) }, "permission denied"},
		{"a stray's folder unreadable", loose, func(h *mendHist) {
			lose(h)
			h.put("objects/ab/x", "")
			h.unread(h.path("objects/ab"))
		}, "permission denied"},
		{"an old text gone, a save an hour", hourly, func(h *mendHist) { h.remove(h.object("HEAD~4:same.md")) }, "10 minutes"},
		{"the branch gone", packed, func(h *mendHist) { h.remove(h.ref()) }, "can't be read"},
		{"the branch cut short", packed, func(h *mendHist) { mendIndexWrite(t, h.ref(), []byte("abc123")) }, "no commit's id"},
		{"HEAD detached", loose, func(h *mendHist) { id := h.git("rev-parse", "HEAD"); lose(h); h.put("HEAD", id+"\n") }, "names no branch"},
		{"HEAD no branch", loose, func(h *mendHist) {
			h.git("update-ref", "refs/other/m", "HEAD")
			lose(h)
			h.put("HEAD", "ref: refs/other/m\n")
		}, "names no branch"},
		{"alternates", loose, put("objects/info/alternates"), "alternates"},
		{"grafts", loose, put("info/grafts"), "grafts"},
		{"shallow", loose, put("shallow"), "shallow"},
		{"reftable", loose, put("reftable/tables.list"), "reftable"},
		{"a partial clone", loose, put("objects/pack/pack-1.promisor"), "partial clone"},
		{"index.lock", loose, put("index.lock"), "index.lock"},
		{"the branch's lock", loose, func(h *mendHist) { h.put("refs/heads/m.lock", ""); mendIndexWrite(t, h.ref(), nil); h.wrote(h.now) }, "m.lock"},
		{"packed-refs.lock", loose, put("packed-refs.lock"), "packed-refs.lock"},
		{".git a link", loose, func(h *mendHist) {
			lose(h)
			away := filepath.Join(t.TempDir(), "away")
			if err := errors.Join(os.Rename(h.path(""), away), os.Symlink(away, h.path(""))); err != nil {
				t.Fatal(err)
			}
		}, "no folder"},
		{"no saved note", loose, func(h *mendHist) { lose(h); h.landings = nil }, "isn't Zonewiki's"},
		{"no saved note, the branch torn", loose, func(h *mendHist) { mendIndexWrite(t, h.ref(), nil); h.landings = nil }, "no saved note"},
		{"a note in a circle", loose, func(h *mendHist) {
			h.emptySince(2)
			h.landings[4].Head = h.landings[5].Made
		}, "circle"},
		{"the first commit lost", loose, func(h *mendHist) {
			h.landings[4].Head = ""
			h.emptySince(2)
		}, "was the first"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := c.of.copied(t)
			h.t = t
			c.do(h)
			h.cantTell(c.words)
		})
	}
}

// A whole history is left alone however odd the rest: a git may be at work
// there, and nothing of it is looked at but by git's check.
func TestMendHistoryLeavesAWholeOne(t *testing.T) {
	h := mendHistRepo(t, 3, 1)
	h.put("index.lock", "")
	was := h.kept()
	if state, said := h.mend(); state != HistoryWhole || said != "" || h.kept() != was {
		t.Errorf("state %d: %s", state, said)
	}
}

// What git says or how it ends never leads to a change by itself: one that
// runs out of time, isn't there, fails, or calls lost what isn't.
func TestMendHistoryTakesNoGitsWord(t *testing.T) {
	whole := mendHistRepo(t, 3, 1)
	h := whole.copied(t)
	h.remove(h.object("HEAD"))
	was := h.kept()
	for name, run := range map[string]func() (HistoryState, string){
		"no time": func() (HistoryState, string) { return h.r.MendHistory(context.Background(), 1, h.landings) },
		"stopped": func() (HistoryState, string) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return h.r.MendHistory(ctx, time.Minute, h.landings)
		},
	} {
		if state, said := run(); state != HistoryCantTell || h.kept() != was {
			t.Errorf("%s: state %d: %s", name, state, said)
		}
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"fails":                    `exit 1`,
		"calls a text lost":        `echo "missing blob ` + whole.git("rev-parse", "HEAD:same.md") + `"; exit 2`,
		"calls no id lost":         `echo "missing blob abc"; exit 2`,
		"calls HEAD invalid":       `echo "error: HEAD: invalid sha1 pointer" >&2; exit 2`,
		"calls a packed text lost": `echo "missing blob ` + whole.git("rev-parse", "HEAD:p1.md") + `"; exit 2`,
	} {
		h := whole.copied(t)
		mendHistFakeGit(t, `case " $* " in *" fsck "*) `+body+`;; esac; exec `+real+` "$@"`)
		t.Log("a git that " + name)
		h.cantTell("no object is shown to be lost")
		t.Setenv("PATH", filepath.Dir(real)+":"+os.Getenv("PATH"))
	}
	h = whole.copied(t)
	t.Setenv("PATH", t.TempDir())
	h.cantTell()
}

// mendHistFakeGit: script is the git till the test ends.
func mendHistFakeGit(t *testing.T, script string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
}

// A git that doesn't know --no-references is asked without it.
func TestMendHistoryWithAnOlderGit(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.empty("HEAD")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	mendHistFakeGit(t, `case " $* " in *" --no-references "*) exit 129;; esac; exec `+real+` "$@"`)
	h.back(h.landings[4].Made)
}

// Damage that isn't the branch's doesn't keep it from being mended: a
// person's torn tag, a broken index over the packs.
func TestMendHistoryBesideOtherDamage(t *testing.T) {
	h := mendHistRepo(t, 3, 1)
	h.git("tag", "v1")
	h.put("refs/tags/v1", "")
	h.put("objects/pack/multi-pack-index", "torn")
	h.empty("HEAD")
	h.back(h.landings[4].Made)
}

// What a branch's file held is told only by its time: from the line's
// second to a minute after what the landing made, if it made any; before
// it, where it is torn, what the landing found. Both sides of each limit.
func TestMendHistoryAsksWhenTheBranchWasWritten(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	tear := func(h *mendHist) { mendIndexWrite(h.t, h.ref(), nil) }
	none := func(h *mendHist) { // a landing that made no commit
		h.now += 100
		_, id := HeadID(h.path(""))
		h.landings = append(h.landings, SavedLanding{At: h.now, Head: id, Closed: true})
		tear(h)
	}
	open := func(h *mendHist) { h.open(); h.emptySince(1); h.logCut(1) }
	for _, c := range []struct {
		name  string
		do    func(h *mendHist)
		at    int // the save gone back to
		since int64
		ok    bool
	}{
		{"torn, made", tear, 5, -3600, true},
		{"torn, made", tear, 5, -1, true},
		{"torn, made", tear, 6, 0, true},
		{"torn, made", tear, 6, 60, true},
		{"torn, made", tear, 6, 61, false},
		{"torn, none made", none, 6, -1, true},
		{"torn, none made", none, 6, 0, false},
		{"torn, none made", none, 6, 61, false},
		{"torn, not closed", func(h *mendHist) { open(h); tear(h) }, 5, -1, true},
		{"torn, not closed", func(h *mendHist) { open(h); tear(h) }, 5, 0, true},
		{"torn, not closed", func(h *mendHist) { open(h); tear(h) }, 5, 60, true},
		{"torn, not closed", func(h *mendHist) { open(h); tear(h) }, 5, 61, false},
		{"whole, not closed", open, 5, -1, false},
		{"whole, not closed", open, 5, 0, true},
		{"whole, not closed", open, 5, 60, true},
		{"whole, not closed", open, 5, 61, false},
	} {
		t.Run(fmt.Sprintf("%s, %d s", c.name, c.since), func(t *testing.T) {
			h := whole.copied(t)
			c.do(h)
			h.wrote(h.now + c.since)
			if c.ok {
				h.back(whole.landings[c.at-1].Made)
			} else {
				h.cantTell("the branch was")
			}
		})
	}
	t.Run("only in packed-refs", func(t *testing.T) {
		h := whole.copied(t)
		h.git("pack-refs", "--all")
		open(h)
		h.cantTell("no file of its own")
	})
}

// Someone else's commit within the landing's minute is never given up: it
// shows as a loose commit on the landing's or in the branch's log. A log
// that lost its end, or none, refuses nothing.
func TestMendHistorySeesSomeoneElsesCommit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	own := func(h *mendHist) { h.person("commit", "-q", "--allow-empty", "-m", "own") }
	noLog := func(h *mendHist) { h.remove(h.path("logs/refs/heads/m")) }
	tear := func(h *mendHist) { mendIndexWrite(h.t, h.ref(), nil); h.wrote(h.now) }
	made := func(at int) string { return whole.landings[at-1].Made }
	beside := func(h *mendHist) { // a person's on what the last landing found, whose file is on disk, torn
		h.git("commit", "-q", "--amend", "-m", "own")
		tear(h)
		h.wrote(h.now - 1)
	}
	for _, c := range []struct {
		name string
		do   func(h *mendHist)
		back string // "": can't be told
	}{
		{"a commit, no log", func(h *mendHist) { own(h); noLog(h); tear(h) }, ""},
		{"a commit lost, in the log", func(h *mendHist) { own(h); h.remove(h.object("HEAD")); tear(h) }, ""},
		{"a pull, packed", func(h *mendHist) { own(h); h.pack(); tear(h) }, ""},
		{"a reset to a landing's", func(h *mendHist) { h.person("reset", "-q", "--soft", made(4)); tear(h) }, ""},
		{"a switch to another branch", func(h *mendHist) {
			h.person("checkout", "-q", "-b", "other", "HEAD~3")
			own(h)
			other := h.path("refs/heads/other")
			mendIndexWrite(h.t, other, nil)
			if err := os.Chtimes(other, time.Unix(h.now, 0), time.Unix(h.now, 0)); err != nil {
				h.t.Fatal(err)
			}
		}, ""},
		{"the log unreadable", func(h *mendHist) { tear(h); h.unread(h.path("logs/refs/heads/m")) }, ""},
		{"the log without its end", func(h *mendHist) { h.logCut(1); tear(h) }, made(6)},
		{"the log cut in a line", func(h *mendHist) {
			log := h.path("logs/refs/heads/m")
			b := mendIndexRead(h.t, log)
			mendIndexWrite(h.t, log, b[:len(b)-9])
			tear(h)
		}, made(6)},
		{"the log's end zeros", func(h *mendHist) {
			log := h.path("logs/refs/heads/m")
			b := mendIndexRead(h.t, log)
			clear(b[len(b)-150:])
			mendIndexWrite(h.t, log, b)
			tear(h)
		}, made(6)},
		{"no log", func(h *mendHist) { noLog(h); tear(h) }, made(6)},
		{"written before, made", func(h *mendHist) { tear(h); h.wrote(h.now - 1) }, made(5)},
		{"written before, made, a commit beside it, no log", func(h *mendHist) { beside(h); noLog(h) }, ""},
		{"written before, made and lost, a commit beside it, no log", func(h *mendHist) {
			beside(h)
			noLog(h)
			h.empty(made(6))
		}, ""},
		{"written before, made, a commit on it, no log", func(h *mendHist) { own(h); noLog(h); tear(h); h.wrote(h.now - 2) }, ""},
		{"written before, made, a commit lost, in the log", func(h *mendHist) {
			own(h)
			h.remove(h.object("HEAD"))
			tear(h)
			h.wrote(h.now - 2)
		}, ""},
		{"written before, not closed, a commit beside it, no log", func(h *mendHist) { h.open(); beside(h); noLog(h) }, ""},
		{"written before, not closed, a commit on it, no log", func(h *mendHist) {
			h.open()
			own(h)
			noLog(h)
			tear(h)
			h.wrote(h.now - 2)
		}, ""},
		{"written before, none made, a commit there, no log", func(h *mendHist) {
			h.landings = append(h.landings, SavedLanding{At: h.now + 5, Head: made(6), Closed: true})
			own(h)
			noLog(h)
			tear(h)
		}, ""},
		{"not closed, its own commit there", func(h *mendHist) { h.open(); h.logCut(1); tear(h) }, made(5)},
		{"not closed, two commits there", func(h *mendHist) {
			h.open()
			h.git("commit", "-q", "--amend", "-m", "amended")
			noLog(h)
			tear(h)
		}, ""},
		// The landing's own commit in the log can't be told from a person's.
		{"not closed, its commit in the log", func(h *mendHist) { h.open(); h.emptySince(1) }, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			c.do(h)
			if c.back != "" {
				h.back(c.back)
				return
			}
			h.cantTell()
		})
	}
}

// What a person did to the branch between two landings, or after the last,
// is no step of the way back: where it is lost, nothing is touched.
func TestMendHistoryStopsAtAPersonsCommit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	head := func(h *mendHist) string { return h.git("rev-parse", "HEAD") }
	for name, do := range map[string]func(h *mendHist){
		"commit": func(h *mendHist) { h.person("commit", "-q", "--allow-empty", "-m", "own") },
		"amend":  func(h *mendHist) { h.person("commit", "-q", "--amend", "-m", "amended") },
		"another line": func(h *mendHist) {
			h.git("checkout", "-q", "--detach", "HEAD~3")
			h.person("commit", "-q", "--allow-empty", "-m", "other line")
			h.git("checkout", "-q", "-B", "m")
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := whole.copied(t)
			do(h)
			h.empty("HEAD")
			h.cantTell("isn't Zonewiki's")
		})
		for _, open := range []bool{false, true} {
			between := func(t *testing.T) (h *mendHist, own string) {
				h = whole.copied(t)
				do(h)
				own = head(h)
				h.save(8)
				if open {
					h.open()
				}
				return h, own
			}
			t.Run(fmt.Sprintf("%s, then a landing, not closed %v", name, open), func(t *testing.T) {
				h, own := between(t)
				h.emptySince(1)
				h.logCut(1)
				h.back(own)
			})
			t.Run(fmt.Sprintf("%s, then a landing, both lost, not closed %v", name, open), func(t *testing.T) {
				h, own := between(t)
				h.emptySince(1)
				h.empty(own)
				h.logCut(1)
				h.cantTell("isn't Zonewiki's")
			})
		}
	}
	t.Run("reset", func(t *testing.T) {
		h := whole.copied(t)
		h.person("reset", "-q", "--soft", "HEAD~2")
		h.save(8)
		h.emptySince(1)
		h.back(whole.landings[3].Made)
	})
}

// A clock set by more than 10 minutes among the lost commits, either way,
// leaves all as it is; before them it is no matter.
func TestMendHistoryAndTheClock(t *testing.T) {
	for _, jump := range []int64{3600, -3600} {
		h := mendHistRepo(t, 0, 1)
		h.now += jump
		h.save(8)
		both := h.copied(t)
		h.emptySince(1)
		h.back(h.landings[5].Made)
		both.emptySince(2)
		both.cantTell("10 minutes")
	}
	// Given up unseen, by the branch's file alone, a landing's commit counts too.
	h := mendHistRepo(t, 0, 1)
	h.now += 3600
	h.save(8)
	h.emptySince(2)
	mendIndexWrite(t, h.ref(), nil)
	h.wrote(h.now - 1)
	h.cantTell("10 minutes")
}

// Another git that was at work beside it is seen: what it made whole, and a
// branch it wrote, stay.
func TestMendHistoryBesideAnotherGit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	run := func(h *mendHist, at string, do func()) HistoryState {
		state, said := h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
			if step == at {
				do()
			}
			return nil
		})
		t.Log(said)
		return state
	}
	want := whole.landings[5].Made
	h := whole.copied(t)
	file := h.object("HEAD")
	b := mendIndexRead(t, file)
	h.remove(file)
	state := run(h, "found", func() { mendIndexWrite(t, file, b) })
	if _, id := HeadID(h.path("")); state != HistoryWhole || id != want {
		t.Errorf("whole again: state %d, at %s", state, id)
	}
	other := whole.landings[1].Made
	for _, torn := range []bool{false, true} {
		h := whole.copied(t)
		h.remove(h.object("HEAD"))
		if torn {
			mendIndexWrite(t, h.ref(), nil)
			h.wrote(h.now)
		}
		state := run(h, "graph", func() { mendIndexWrite(t, h.ref(), []byte(other+"\n")) })
		if _, id := HeadID(h.path("")); state != HistoryCantTell || id != other {
			t.Errorf("the branch written, torn %v: state %d, at %s", torn, state, id)
		}
	}
}

// The branch put back is on disk with its folders before the run goes on:
// torn by a second cut, it would have the repair's time, and stay so.
func TestMendHistorySyncsTheBranch(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, torn := range []bool{false, true} {
		h := whole.copied(t)
		h.empty("HEAD")
		if torn {
			mendIndexWrite(t, h.ref(), nil)
			h.wrote(h.now)
		}
		trace := filepath.Join(t.TempDir(), "trace")
		h.r.Env = []string{"GIT_TRACE2_EVENT=" + trace}
		synced := mendHistSynced(t)
		_, _ = h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
			if step == "ref" {
				return errors.New("the power went")
			}
			return nil
		})
		for _, dir := range []string{"refs/heads", "refs", ""} {
			if !synced(h.path(dir)) {
				t.Errorf("torn %v: .git/%s isn't synced", torn, dir)
			}
		}
		if torn && !synced(filepath.Join(h.path("refs/heads"), ".m.tmp-")) {
			t.Error("the branch's own file isn't synced")
		}
		if !torn && !strings.Contains(string(mendIndexRead(t, trace)), `"name":"hardware-flush"`) {
			t.Error("git update-ref syncs nothing")
		}
		mendIndexWrite(t, h.ref(), nil) // a disk that lied
		h.cantTell("wasn't written by the last save")
	}
}

// mendHistSynced: whether a path beginning with the one asked for was
// synced since (a folder: itself).
func mendHistSynced(t *testing.T) func(path string) bool {
	var mu sync.Mutex
	var seen []string
	was := atomicfile.SyncFile
	atomicfile.SyncFile = func(f *os.File) error {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, f.Name())
		return nil
	}
	t.Cleanup(func() { atomicfile.SyncFile = was })
	return func(path string) bool {
		mu.Lock()
		defer mu.Unlock()
		return slices.ContainsFunc(seen, func(s string) bool {
			return s == path || strings.HasSuffix(path, ".tmp-") && strings.HasPrefix(s, path)
		})
	}
}

// Nothing torn is written over: an object torn again is set aside beside
// the first, and the old index is kept.
func TestMendHistoryKeepsWhatItSetsAside(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	file := h.object("HEAD")
	index := mendIndexRead(t, h.path("index"))
	for _, text := range []string{"one", "two", "three"} {
		mendIndexWrite(t, h.path("torn"), []byte(text))
		if err := os.Rename(h.path("torn"), file); err != nil {
			t.Fatal(err)
		}
		h.mend()
	}
	id := h.landings[5].Made
	for name, want := range map[string]string{id: "one", id + ".1": "two", id + ".2": "three"} {
		if got := string(mendIndexRead(t, h.path("zonewiki-torn/"+name))); got != want {
			t.Errorf("%s holds %q", name, got)
		}
	}
	if string(mendIndexRead(t, h.path("index.damaged"))) != string(index) {
		t.Error("the old index isn't kept")
	}
}

// A repository of SHA-256 ids is mended as well.
func TestMendHistorySha256(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.r.Dir, h.landings = t.TempDir(), nil
	h.git("init", "-q", "--object-format=sha256", "-b", "m")
	h.person("commit", "-q", "--allow-empty", "-m", "first")
	h.save(1)
	h.pack()
	h.save(2)
	h.save(3)
	h.emptySince(1)
	h.back(h.landings[1].Made)
}
