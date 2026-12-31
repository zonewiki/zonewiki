package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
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
	head, err := os.Stat(h.path("HEAD"))
	if err != nil {
		t.Fatal(err)
	}
	c.headAt(head.ModTime().Unix())
	return &c
}

// headAt: .git/HEAD last written at at.
func (h *mendHist) headAt(at int64) {
	h.t.Helper()
	if err := os.Chtimes(h.path("HEAD"), time.Unix(at, 0), time.Unix(at, 0)); err != nil {
		h.t.Fatal(err)
	}
}

func (h *mendHist) git(args ...string) string {
	h.t.Helper()
	date := fmt.Sprintf("%d +0000", h.now)
	out := must(h.t, h.r, Call{Env: []string{"GIT_AUTHOR_NAME=a", "GIT_AUTHOR_EMAIL=a@example.org", "GIT_AUTHOR_DATE=" + date,
		"GIT_COMMITTER_NAME=a", "GIT_COMMITTER_EMAIL=a@example.org", "GIT_COMMITTER_DATE=" + date}}, args...)
	if st, err := os.Stat(h.path("HEAD")); err == nil && st.ModTime().Nanosecond() != 0 { // this git wrote it
		h.headAt(h.now)
	}
	return strings.TrimSpace(out)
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

// ref: the file of the branch HEAD names.
func (h *mendHist) ref() string {
	ref, _ := HeadID(h.path(""))
	return h.path(ref)
}

func (h *mendHist) log() string { return h.path("logs/refs/heads/m") }

// tear: the branch's file emptied, last written at at.
func (h *mendHist) tear(at int64) {
	h.t.Helper()
	mendIndexWrite(h.t, h.ref(), nil)
	h.wrote(at)
}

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
	files := map[string]*[2]int64{}
	for _, rel := range []string{fmt.Sprintf("p%d.md", i), "same.md"} {
		files[rel] = &[2]int64{h.now * 1e9, int64(len(mendIndexRead(h.t, filepath.Join(h.r.Dir, rel))))}
	}
	h.landings = append(h.landings, SavedLanding{At: h.now, Head: was, Closed: true, Made: made, Files: files})
}

func (h *mendHist) last() *SavedLanding { return &h.landings[len(h.landings)-1] }

// open: the last landing's closing line lost in the cut.
func (h *mendHist) open() { h.last().Closed, h.last().Made = false, "" }

// logCut: the last n lines of the branch's log lost.
func (h *mendHist) logCut(n int) {
	h.t.Helper()
	lines := slices.Collect(strings.Lines(string(mendIndexRead(h.t, h.log()))))
	mendIndexWrite(h.t, h.log(), []byte(strings.Join(lines[:len(lines)-n], "")))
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
	before := packsOf(h.t, h.r)
	h.pack()
	for _, p := range packsOf(h.t, h.r) {
		if !slices.Contains(before, p) {
			return strings.TrimSuffix(p, ".pack") + ext
		}
	}
	h.t.Fatal("no new pack")
	return ""
}

func (h *mendHist) mend() (HistoryState, string) {
	state, _, said := h.r.MendHistory(context.Background(), time.Minute, h.landings)
	return state, said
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
	packed, _ := os.ReadFile(h.path("packed-refs"))
	return fmt.Sprintf("%q\n%q\n%x\n%s", ref, packed, mendIndexRead(h.t, h.path("index")), b.String())
}

// cantTell: MendHistory can't tell, says why with all of words, and changes nothing.
func (h *mendHist) cantTell(words ...string) (said string) {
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
	return said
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
		{"the branch empty", func(h *mendHist) { h.tear(h.now) }, HistoryBack, 6},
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
			for _, stop := range []string{"", "found", "moved", "aside", "graph", "index", "ref"} {
				t.Run(fmt.Sprintf("%s, packed %d, stop %s", d.name, pack, stop), func(t *testing.T) {
					t.Parallel()
					h := whole.copied(t)
					d.do(h)
					torn := mendHistTorn(t, h, whole)
					if stop != "" {
						was, stopped := string(mendIndexRead(t, h.ref())), false
						h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
							if step == stop {
								stopped = true
								return errors.New("the power went")
							}
							return nil
						})
						if now := string(mendIndexRead(t, h.ref())); stopped && stop != "ref" && now != was {
							t.Errorf("stopped before that, it moved the branch from %q to %q", was, now)
						}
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
		{"a pack without index", packed, func(h *mendHist) { h.remove(h.newestPack(".idx")) }, ".idx: no such file"},
		{"an index without pack", packed, func(h *mendHist) { h.remove(h.newestPack(".pack")) }, ".pack: no such file"},
		{"a cut off repack's pack, its index torn", loose, func(h *mendHist) {
			h.remove(h.object("HEAD"))
			h.put("objects/pack/.tmp-7-pack-1234.pack", "PACKhalf")
			h.put("objects/pack/.tmp-7-pack-1234.idx", "torn")
		}, "or its index isn't"},
		{"a cut off repack's index, no pack", loose, func(h *mendHist) {
			lose(h)
			h.put("objects/pack/.tmp-7-pack-1234.idx", "of no pack")
		}, "no such file"},
		{"a cut off repack's index, its pack without one", packed, func(h *mendHist) {
			idx := h.newestPack(".idx")
			h.save(8)
			lose(h)
			if err := os.Rename(idx, filepath.Join(filepath.Dir(idx), ".tmp-7-"+filepath.Base(idx))); err != nil {
				h.t.Fatal(err)
			}
		}, ".idx: no such file"},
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
		{"the branch gone with its log", packed, func(h *mendHist) { h.remove(h.ref()); h.remove(h.log()) }, "can't be read"},
		{"the branch gone but for packed-refs, unreadable", packed, func(h *mendHist) {
			h.git("pack-refs", "--all")
			h.remove(h.log())
			h.headAt(h.now)
			h.unread(h.path("packed-refs"))
		}, "can't be read"},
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
		{"HEAD.lock", loose, put("HEAD.lock"), "HEAD.lock"},
		{"HEAD.lock, the branch torn", loose, func(h *mendHist) { h.put("HEAD.lock", ""); h.tear(h.now) }, "HEAD.lock"},
		{"the branch's lock", loose, func(h *mendHist) { h.put("refs/heads/m.lock", ""); h.tear(h.now) }, "m.lock"},
		{"packed-refs.lock", loose, put("packed-refs.lock"), "packed-refs.lock"},
		{".git a link", loose, func(h *mendHist) {
			lose(h)
			away := filepath.Join(t.TempDir(), "away")
			if err := errors.Join(os.Rename(h.path(""), away), os.Symlink(away, h.path(""))); err != nil {
				t.Fatal(err)
			}
		}, "no folder"},
		{"a loose folder a link", loose, func(h *mendHist) {
			at, away := filepath.Dir(h.object("HEAD")), filepath.Join(t.TempDir(), "away")
			lose(h)
			if err := errors.Join(os.Rename(at, away), os.Symlink(away, at)); err != nil {
				t.Fatal(err)
			}
		}, "but a link"},
		{"no saved note, no log", loose, func(h *mendHist) { lose(h); h.remove(h.log()); h.landings = nil }, "isn't Zonewiki's"},
		{"no saved note, no log, the branch torn", loose, func(h *mendHist) { h.remove(h.log()); h.tear(h.now); h.landings = nil }, "(the branch's file is torn, and no line of a saved note can be read)"},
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
	for name, run := range map[string]func() (HistoryState, bool, string){
		"no time": func() (HistoryState, bool, string) { return h.r.MendHistory(context.Background(), 1, h.landings) },
		"stopped": func() (HistoryState, bool, string) {
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			return h.r.MendHistory(ctx, time.Minute, h.landings)
		},
	} {
		if state, done, said := run(); state != HistoryCantTell || done || h.kept() != was {
			t.Errorf("%s: state %d: %s", name, state, said)
		}
	}
	index := whole.copied(t)
	t.Run("no time for the index", func(t *testing.T) {
		mendIndexGitScript(t, `case " $* " in *" --cache "*) exit 124;; esac`)
		if state, done, said := index.r.MendHistory(context.Background(), time.Minute, index.landings); state != HistoryCantTell || done {
			t.Errorf("state %d, done %v: %s", state, done, said)
		}
	})
	// Killed or dead at the index alone, and naming no lost object: not
	// whole, but where the index is damaged itself, which is MendIndex's.
	zeros := whole.copied(t)
	zeros.put("index", strings.Repeat("\x00", 200))
	for _, end := range []string{"kill -9 $$", "echo 'fatal: unable to create thread' >&2; exit 128"} {
		t.Run("the index: "+end, func(t *testing.T) {
			mendIndexGitScript(t, `case " $* " in *" --cache "*) `+end+`;; esac`)
			if state, done, said := index.r.MendHistory(context.Background(), time.Minute, index.landings); state != HistoryCantTell || done {
				t.Errorf("state %d, done %v: %s", state, done, said)
			}
			if state, done, said := zeros.r.MendHistory(context.Background(), time.Minute, zeros.landings); state != HistoryWhole || !done || said != "" {
				t.Errorf("a damaged index: state %d, done %v: %s", state, done, said)
			}
		})
	}
	for name, body := range map[string]string{
		"fails":                    `exit 1`,
		"calls a text lost":        `echo "missing blob ` + whole.git("rev-parse", "HEAD:same.md") + `"; exit 2`,
		"calls no id lost":         `echo "missing blob abc"; exit 2`,
		"calls HEAD invalid":       `echo "error: HEAD: invalid sha1 pointer" >&2; exit 2`,
		"calls a packed text lost": `echo "missing blob ` + whole.git("rev-parse", "HEAD:p1.md") + `"; exit 2`,
	} {
		t.Run("a git that "+name, func(t *testing.T) {
			h := whole.copied(t)
			mendIndexGitScript(t, `case " $* " in *" fsck "*) `+body+`;; esac`)
			h.cantTell("no object is shown to be lost")
		})
	}
	h = whole.copied(t)
	t.Setenv("PATH", t.TempDir())
	h.cantTell()
}

// A missing index is MendIndex's, and no word is said of it.
func TestMendHistoryLeavesAMissingIndex(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.empty("HEAD")
	h.remove(h.path("index"))
	if state, said := h.mend(); state != HistoryBack || strings.Contains(said, "index") {
		t.Errorf("state %d: %s", state, said)
	}
}

// A git that doesn't know --no-references is asked without it.
func TestMendHistoryWithAnOlderGit(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.empty("HEAD")
	mendIndexGitScript(t, `case " $* " in *" --no-references "*) exit 129;; esac`)
	h.back(h.landings[4].Made)
}

// Damage that isn't the branch's doesn't keep it from being mended: a
// person's torn tag, a broken index over the packs.
func TestMendHistoryBesideOtherDamage(t *testing.T) {
	h := mendHistRepo(t, 3, 1)
	h.git("tag", "v1")
	h.put("refs/tags/v1", "")
	h.put("objects/pack/multi-pack-index", "torn")
	idx := strings.TrimSuffix(packsOf(t, h.r)[0], ".pack") + ".idx"
	h.put("objects/pack/.tmp-7-"+filepath.Base(idx), string(mendIndexRead(t, idx))) // cut off between its renames
	h.put("objects/pack/.tmp-7-pack-1234.pack", "PACKhalf")                         // a repack's, cut off
	h.empty("HEAD")
	h.back(h.landings[4].Made)
}

// What a branch's file held is told only by its time: from the line's
// second to a minute after what the landing made, if it made any; before
// it, where it is torn, what the landing found; after that minute it isn't told. Both sides of each limit.
func TestMendHistoryAsksWhenTheBranchWasWritten(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	open := func(h *mendHist) { h.open(); h.emptySince(1); h.logCut(1) }
	for _, c := range []struct {
		name          string
		do            func(h *mendHist)
		before, after int // the save gone back to by a file from before the line, and from after; 0: can't be told
	}{
		{"torn, made", func(h *mendHist) { h.tear(0) }, 6, 6},
		{"torn, made and lost", func(h *mendHist) { h.emptySince(1); h.tear(0) }, 5, 5},
		{"torn, none made", func(h *mendHist) {
			h.now += 100
			h.landings = append(h.landings, SavedLanding{At: h.now, Head: h.last().Made, Closed: true})
			h.tear(0)
		}, 6, 0},
		{"torn, not closed", func(h *mendHist) { open(h); h.tear(0) }, 5, 5},
		{"whole, not closed", open, 0, 5},
	} {
		for since, at := range map[int64]int{-3600: c.before, -1: c.before, 0: c.after, 60: c.after, 61: 0} {
			t.Run(fmt.Sprintf("%s, %d s", c.name, since), func(t *testing.T) {
				h := whole.copied(t)
				c.do(h)
				h.wrote(h.now + since)
				if at == 0 {
					h.cantTell("the branch was")
				} else {
					h.back(whole.landings[at-1].Made)
				}
			})
		}
	}
	t.Run("only in packed-refs", func(t *testing.T) {
		h := whole.copied(t)
		h.git("pack-refs", "--all")
		open(h)
		h.cantTell("no file of its own")
	})
	t.Run("only in packed-refs, no log, after a switch", func(t *testing.T) { // not a new branch
		h := whole.copied(t)
		h.git("pack-refs", "--all")
		h.remove(h.log())
		h.headAt(h.now)
		h.empty("HEAD")
		h.back(whole.landings[4].Made)
	})
}

// Someone else's commit within the landing's minute is never given up: it
// shows as a loose commit on the landing's or in the branch's log. A log
// that lost its end, or none, refuses nothing; nor does a commit that holds
// just what the last save's open line says, another branch's too: it is
// passed over, never taken.
func TestMendHistorySeesSomeoneElsesCommit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	own := func(h *mendHist) { h.person("commit", "-q", "--allow-empty", "-m", "own") }
	noLog := func(h *mendHist) { h.remove(h.log()) }
	tear := func(h *mendHist) { h.tear(h.now) }
	made := func(at int) string { return whole.landings[at-1].Made }
	beside := func(h *mendHist) { // a person's on what the last landing found, whose file is on disk, torn
		h.git("commit", "-q", "--amend", "-m", "own")
		h.tear(h.now - 1)
	}
	dated := func(h *mendHist, by int64) { // a person's, lost, by a clock set by by
		h.now += by
		h.git("commit", "-q", "--allow-empty", "-m", "own")
		h.now -= by
		h.remove(h.object("HEAD"))
		tear(h)
	}
	none := func(h *mendHist) { // a last landing without a commit, the branch's file from before it
		h.landings = append(h.landings, SavedLanding{At: h.now + 5, Head: made(6), Closed: true})
	}
	lostUnder := func(h *mendHist, on string) { // the last one's commit lost, a person's on another made after the branch's file
		h.now++
		h.git("commit-tree", "HEAD^{tree}", "-p", on, "-m", "own")
		h.empty("HEAD")
	}
	lastLine := func(h *mendHist) string {
		lines := strings.SplitAfter(string(mendIndexRead(h.t, h.log())), "\n")
		return lines[len(lines)-2]
	}
	cutLine := func(h *mendHist, n int) { // a person's commit lost, the last n bytes of its line in the log too
		own(h)
		h.empty("HEAD")
		b := mendIndexRead(h.t, h.log())
		mendIndexWrite(h.t, h.log(), b[:len(b)-n])
		tear(h)
	}
	beside5 := func(h *mendHist, branch string) string { // a person's commit beside the last one's, lost and not closed; torn, no log
		h.open()
		id := h.git("commit-tree", "HEAD^{tree}", "-p", made(5), "-m", "side")
		if branch != "" {
			h.git("branch", branch, id)
		}
		h.empty("HEAD")
		noLog(h)
		tear(h)
		return id
	}
	killed := func(h *mendHist) { // a save stopped before its commit
		h.now += h.step
		h.landings = append(h.landings, SavedLanding{At: h.now, Head: made(6)})
	}
	for _, c := range []struct {
		name string
		do   func(h *mendHist)
		back string // "": can't be told; "found", "made": the last landing's
	}{
		{"a commit, no log", func(h *mendHist) { own(h); noLog(h); tear(h) }, ""},
		{"a commit lost, in the log", func(h *mendHist) { own(h); h.remove(h.object("HEAD")); tear(h) }, ""},
		{"a commit lost, one on it whole, no log", func(h *mendHist) {
			own(h)
			own(h)
			h.remove(h.object("HEAD~1"))
			noLog(h)
			tear(h)
		}, ""},
		{"a commit on an earlier landing's, no log", func(h *mendHist) {
			h.person("reset", "-q", "--soft", made(3))
			own(h)
			noLog(h)
			tear(h)
		}, ""},
		{"a commit on an earlier landing's in the last one's second, no log", func(h *mendHist) {
			h.step = 0
			h.person("reset", "-q", "--soft", made(3))
			own(h)
			noLog(h)
			tear(h)
		}, ""},
		{"a commit on another branch, from before", func(h *mendHist) {
			h.now--
			h.git("branch", "side", h.git("commit-tree", "HEAD~3^{tree}", "-p", made(3), "-m", "side"))
			h.now++
			tear(h)
		}, made(6)},
		{"a commit lost, in the log behind an earlier cut's zeros", func(h *mendHist) {
			mendIndexWrite(h.t, h.log(), append(mendIndexRead(h.t, h.log()), make([]byte, 99)...))
			own(h)
			h.remove(h.object("HEAD"))
			tear(h)
		}, ""},
		{"a commit lost, in the log behind half a line of a landing's", func(h *mendHist) {
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), b[:len(b)-9])
			own(h)
			h.remove(h.object("HEAD"))
			tear(h)
		}, ""},
		{"a commit lost, in the log behind half a line and zeros", func(h *mendHist) {
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), append(b[:len(b)-40], make([]byte, 99)...))
			own(h)
			h.remove(h.object("HEAD"))
			tear(h)
		}, ""},
		{"a commit no landing found, in the log from before", func(h *mendHist) {
			line := strings.Repeat("0", 40) + " " + strings.Repeat("1", 40) + " a <a@example.org> 1 +0000\tcommit: own\n"
			mendIndexWrite(h.t, h.log(), append([]byte(line), mendIndexRead(h.t, h.log())...))
			tear(h)
		}, made(6)},
		{"a commit by hand, packed", func(h *mendHist) {
			own(h)
			h.pack()
			tear(h)
		}, ""},
		{"a pull, packed", func(h *mendHist) {
			h.now++
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "own"))
			h.pack()
			tear(h)
		}, ""},
		{"a reset to a landing's", func(h *mendHist) { h.person("reset", "-q", "--soft", made(4)); tear(h) }, ""},
		{"an amended one, not in the log", func(h *mendHist) {
			h.person("commit", "-q", "--amend", "-m", "amended")
			h.logCut(1)
			tear(h)
		}, ""},
		{"the log unreadable", func(h *mendHist) { tear(h); h.unread(h.log()) }, ""},
		{"the log without its end", func(h *mendHist) { h.logCut(1); tear(h) }, made(6)},
		{"the log cut in a line", func(h *mendHist) {
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), b[:len(b)-9])
			tear(h)
		}, made(6)},
		{"the log's end zeros", func(h *mendHist) {
			b := mendIndexRead(h.t, h.log())
			clear(b[len(b)-150:])
			mendIndexWrite(h.t, h.log(), b)
			tear(h)
		}, made(6)},
		{"no log", func(h *mendHist) { noLog(h); tear(h) }, made(6)},
		{"written before, made", func(h *mendHist) { h.tear(h.now - 1) }, made(6)},
		{"written before, made, a commit beside it, no log", func(h *mendHist) { beside(h); noLog(h) }, ""},
		{"written before, made and lost, a commit beside it, no log", func(h *mendHist) {
			beside(h)
			noLog(h)
			h.empty(made(6))
		}, ""},
		{"written before, made, a commit on it, no log", func(h *mendHist) { own(h); noLog(h); h.tear(h.now - 2) }, ""},
		{"written before, made, a commit lost, in the log", func(h *mendHist) {
			own(h)
			h.remove(h.object("HEAD"))
			h.tear(h.now - 2)
		}, ""},
		{"written before, not closed, a commit beside it, no log", func(h *mendHist) { h.open(); beside(h); noLog(h) }, ""},
		{"written before, not closed, a commit on it, no log", func(h *mendHist) {
			h.open()
			own(h)
			noLog(h)
			h.tear(h.now - 2)
		}, ""},
		{"written before, none made, a commit there, no log", func(h *mendHist) {
			none(h)
			own(h)
			noLog(h)
			tear(h)
		}, ""},
		{"not closed, its own commit there, the log without its end", func(h *mendHist) { h.open(); h.logCut(1); tear(h) }, made(5)},
		{"not closed, its own commit there, a line on the same before it", func(h *mendHist) {
			h.landings = slices.Insert(h.landings, 5, SavedLanding{At: h.now, Head: made(5)})
			h.open()
			tear(h)
		}, made(6)},
		{"not closed, two commits there", func(h *mendHist) {
			h.open()
			h.git("commit", "-q", "--amend", "-m", "amended")
			noLog(h)
			tear(h)
		}, ""},
		{"not closed, two commits in the log, both lost", func(h *mendHist) {
			h.open()
			h.git("reset", "-q", "--soft", made(5))
			own(h)
			h.empty("HEAD", made(6))
			tear(h)
		}, ""},
		{"not closed, its own in the log, the branch at one beside it without its tree", func(h *mendHist) {
			h.open()
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
			h.git("add", "n.md")
			h.person("commit", "-q", "--amend", "-m", "amended")
			h.empty("HEAD^{tree}")
		}, ""},
		{"not closed, two commits, the first lost, the second not whole, no log", func(h *mendHist) {
			h.open()
			own(h)
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
			h.git("add", "n.md")
			own(h)
			text, first := h.object("HEAD:n.md"), h.object("HEAD~1")
			h.remove(text)
			h.remove(first)
			noLog(h)
		}, ""},
		{"the last lost, the branch at it, a commit elsewhere, the log without its end", func(h *mendHist) { lostUnder(h, made(3)) }, ""},
		{"the last lost, the branch at it, a commit on it, the log without its end", func(h *mendHist) { lostUnder(h, made(6)) }, ""},
		{"not closed, lost, the branch at it, a commit elsewhere, the log without its end", func(h *mendHist) {
			h.open()
			lostUnder(h, made(3))
		}, ""},
		{"not closed, lost, the branch at it, a commit on it, the log without its end", func(h *mendHist) {
			h.open()
			lostUnder(h, made(6))
		}, ""},
		{"the branch at a lost one before the last, a commit elsewhere, the log without its end", func(h *mendHist) {
			lostUnder(h, made(3))
			h.empty(made(5))
			mendIndexWrite(h.t, h.ref(), []byte(made(5)+"\n"))
			h.wrote(h.now)
			h.logCut(1)
		}, ""},
		{"no commit made, the one before lost, the branch at it, a commit elsewhere", func(h *mendHist) {
			killed(h)
			lostUnder(h, made(3))
		}, ""},
		{"no commit made and closed, the one before lost, the branch at it, a commit elsewhere", func(h *mendHist) {
			none(h)
			h.now += 5
			lostUnder(h, made(3))
		}, ""},
		{"not closed, its tree lost, the branch at it, no log", func(h *mendHist) {
			h.open()
			h.empty("HEAD^{tree}")
			noLog(h)
		}, made(5)},
		{"not closed, its tree lost, the branch at it, a commit elsewhere, no log", func(h *mendHist) {
			h.open()
			h.now++
			h.git("commit-tree", "HEAD~1^{tree}", "-p", made(3), "-m", "own")
			h.empty("HEAD^{tree}")
			noLog(h)
		}, ""},
		{"the last lost, the branch at it, a history made one commit, the log without its end", func(h *mendHist) {
			h.now++
			h.git("commit-tree", "HEAD^{tree}", "-m", "all")
			h.empty("HEAD")
		}, ""},
		{"a commit packed, one on it lost, the log without its end", func(h *mendHist) {
			own(h)
			h.pack()
			own(h)
			h.empty("HEAD")
			h.logCut(2)
			tear(h)
		}, ""},
		{"a commit on the last one's dated before it, no log", func(h *mendHist) {
			h.now -= 100
			h.git("commit", "-q", "--allow-empty", "-m", "own")
			h.now += 100
			noLog(h)
			tear(h)
		}, ""},
		{"two commits lost, in the last one's second, only the second in the log", func(h *mendHist) {
			h.step = 0
			own(h)
			own(h)
			lines := strings.SplitAfter(string(mendIndexRead(h.t, h.log())), "\n")
			mendIndexWrite(h.t, h.log(), []byte(lines[len(lines)-2]))
			h.empty("HEAD", "HEAD~1")
			tear(h)
		}, ""},
		{"a commit lost, in a cut line of the log", func(h *mendHist) { cutLine(h, 30) }, ""},
		{"a commit lost, in a line of the log cut in its words", func(h *mendHist) { cutLine(h, 5) }, ""},
		{"a commit lost, in a line of the log cut in its id", func(h *mendHist) { cutLine(h, len(lastLine(h))-61) }, ""},
		{"a commit lost, in a line of the log cut in the id before its", func(h *mendHist) { cutLine(h, len(lastLine(h))-20) }, ""},
		{"a commit lost, in the log without words behind half a line", func(h *mendHist) {
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), b[:len(b)-3])
			h.now++
			h.git("update-ref", "refs/heads/m", h.git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "own"))
			h.empty("HEAD")
			tear(h)
		}, ""},
		{"an old commit without a time, packed", func(h *mendHist) {
			raw := filepath.Join(h.t.TempDir(), "c")
			mendIndexWrite(h.t, raw, []byte("tree "+h.git("rev-parse", "HEAD^{tree}")+"\nauthor a <a@example.org> 1 +0000\ncommitter a <a@example.org>\n\nold\n"))
			h.git("branch", "old", h.git("hash-object", "-t", "commit", "--literally", "-w", raw))
			h.pack()
			h.save(7)
			h.empty("HEAD")
		}, "found"},
		{"a log line in a save's words", func(h *mendHist) {
			h.save(7)
			h.git("commit", "-q", "--amend", "-m", "see "+strings.Repeat("a", 40)+" "+strings.Repeat("b", 40)+" A <a@example.org> 17 +0000")
			h.remove(h.object(h.last().Made))
			h.last().Made = h.git("rev-parse", "HEAD")
			tear(h)
		}, "made"},
		{"two commits in the last one's second, under it", func(h *mendHist) {
			h.step = 0
			own(h)
			own(h)
			h.save(7)
			h.empty("HEAD")
			tear(h)
		}, "found"},
		{"a commit in the last one's second, under it", func(h *mendHist) {
			h.step = 0
			own(h)
			h.save(7)
			h.empty("HEAD")
			tear(h)
		}, "found"},
		{"the note's last line alone, the log without its end", func(h *mendHist) {
			h.landings = h.landings[5:]
			h.logCut(2)
			tear(h)
		}, made(6)},
		{"a commit lost, in the log dated before", func(h *mendHist) { dated(h, -100) }, ""},
		{"a commit lost, in the log dated before, its only line", func(h *mendHist) {
			noLog(h)
			dated(h, -100)
		}, ""},
		{"a commit lost, in the log dated before, the last save made none", func(h *mendHist) {
			none(h)
			dated(h, -100)
		}, ""},
		{"a reset to a commit no line names, the last save made none", func(h *mendHist) {
			h.landings = h.landings[4:]
			none(h)
			h.git("reset", "-q", "--soft", made(2))
			tear(h)
		}, ""},
		{"ids in a save's words", func(h *mendHist) {
			h.save(7)
			h.git("commit", "-q", "--amend", "-m", "compare "+strings.Repeat("a", 40)+" "+strings.Repeat("b", 40)+" x")
			h.remove(h.object(h.last().Made))
			h.last().Made = h.git("rev-parse", "HEAD")
			tear(h)
		}, "made"},
		{"ids in a save's words, the log cut in them", func(h *mendHist) {
			h.now++
			h.git("commit", "-q", "--amend", "-m", "like "+strings.Repeat("a", 40)+" bbbb x")
			h.last().At, h.last().Made = h.now, h.git("rev-parse", "HEAD")
			h.remove(h.object(made(6)))
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), b[:len(b)-2])
			tear(h)
		}, "made"},
		{"a history made one commit, the log without its end", func(h *mendHist) {
			h.now++
			h.git("reset", "-q", "--soft", h.git("commit-tree", "HEAD^{tree}", "-m", "all"))
			h.logCut(1)
			tear(h)
		}, ""},
		{"not closed, its commit in the log", func(h *mendHist) { h.open(); h.emptySince(1) }, made(5)},
		{"not closed, its commit in the log behind half a line", func(h *mendHist) {
			lines := strings.SplitAfter(string(mendIndexRead(h.t, h.log())), "\n")
			mendIndexWrite(h.t, h.log(), []byte(strings.Join(lines[:6], "")+lines[5][:99]+lines[6]))
			h.open()
			h.emptySince(1)
		}, made(5)},
		{"not closed, an own commit on it lost that the branch names, no log", func(h *mendHist) {
			h.open()
			own(h)
			h.empty("HEAD")
			noLog(h)
		}, made(5)},
		{"not closed, a commit on it not whole that the branch names, no log", func(h *mendHist) {
			h.open()
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
			h.git("add", "n.md")
			own(h)
			h.empty("HEAD^{tree}")
			noLog(h)
		}, ""},
		{"not closed and lost, a commit on it whole but for its tree, no log", func(h *mendHist) {
			h.open()
			mendIndexWrite(h.t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
			h.git("add", "n.md")
			own(h)
			h.empty("HEAD^{tree}", "HEAD~1")
			noLog(h)
		}, ""},
		{"not closed and lost, beside it another branch's commit, its file lost and its log cut, no log", func(h *mendHist) {
			beside5(h, "side")
			h.remove(h.path("refs/heads/side"))
			log := h.path("logs/refs/heads/side")
			mendIndexWrite(h.t, log, mendIndexRead(h.t, log)[:60])
		}, made(5)},
		{"not closed and lost, beside it another branch's commit, its file and log from before, no log", func(h *mendHist) {
			h.git("branch", "side", made(3))
			beside5(h, "")
		}, made(5)},
		{"not closed and lost, beside it a commit only fetched, no log", func(h *mendHist) {
			h.put("FETCH_HEAD", beside5(h, "")+"\t\tbranch 'x' of elsewhere\n")
		}, made(5)},
		{"not closed and lost, beside it a commit on no branch, HEAD from before", func(h *mendHist) {
			h.open()
			h.git("checkout", "-q", "--detach", made(5))
			own(h)
			h.put("HEAD", "ref: refs/heads/m\n")
			h.headAt(mendHistStart - 9)
			h.empty(made(6))
			h.logCut(1)
			tear(h)
		}, ""},
		{"not closed, its commit in the log cut in its words", func(h *mendHist) {
			h.open()
			h.emptySince(1)
			b := mendIndexRead(h.t, h.log())
			mendIndexWrite(h.t, h.log(), b[:len(b)-5])
			tear(h)
		}, made(5)},
		{"not closed, commits packed, one on them lost, no log", func(h *mendHist) {
			h.open()
			own(h)
			h.pack()
			own(h)
			h.empty("HEAD")
			noLog(h)
		}, ""},
		{"not closed, the one it found not known, its commit lost", func(h *mendHist) {
			h.open()
			h.last().Head = ""
			h.empty("HEAD")
		}, ""},
		{"no commit made, the one before amended and lost", func(h *mendHist) {
			killed(h)
			h.person("commit", "-q", "--amend", "-m", "amended")
			h.empty("HEAD")
		}, ""},
		{"no commit made, a save on the same reset before it", func(h *mendHist) {
			h.step = 0
			h.save(7)
			h.git("reset", "-q", "--soft", made(6))
			killed(h)
			tear(h)
		}, made(6)},
		{"no commit made, a save on the same, no log", func(h *mendHist) {
			killed(h)
			h.save(7)
			noLog(h)
			tear(h)
		}, "made"},
		{"no commit made, a save on the same amended, the log without its end", func(h *mendHist) {
			killed(h)
			h.save(7)
			h.person("commit", "-q", "--amend", "-m", "amended")
			h.logCut(1)
			tear(h)
		}, ""},
		{"no commit made, commits packed, a lost one, a save on it lost, no log", func(h *mendHist) {
			killed(h)
			own(h)
			h.pack()
			own(h)
			h.save(7)
			h.empty("HEAD", "HEAD~1")
			noLog(h)
		}, ""},
		{"no commit made, a pull and a save on it lost", func(h *mendHist) {
			killed(h)
			h.git("update-ref", "-m", "pull: Fast-forward", "HEAD", h.git("commit-tree", "HEAD^{tree}", "-p", "HEAD", "-m", "own"))
			h.save(7)
			h.empty("HEAD", "HEAD~1")
			h.logCut(1)
		}, ""},
		{"no commit made, a switch, a commit and a save on it lost", func(h *mendHist) {
			killed(h)
			h.git("checkout", "-q", "-b", "other", "HEAD~3")
			own(h)
			h.save(7)
			h.empty("HEAD", "HEAD~1")
			h.remove(h.path("logs/refs/heads/other"))
		}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			c.do(h)
			switch c.back {
			case "":
				h.cantTell()
			case "found":
				h.back(h.last().Head)
			case "made":
				h.back(h.last().Made)
			default:
				h.back(c.back)
			}
		})
	}
}

// A commit is a landing's where it was made up to a minute after its line,
// where the branch's log shows it, and where git answers for the packs; one made
// later is somebody's, and left to the admin.
func TestMendHistoryOwnCommitsMinute(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	made := func(t *testing.T, after int64) (h *mendHist, id string) {
		h = whole.copied(t)
		h.landings = append(h.landings, SavedLanding{At: h.now + 5, Head: h.last().Made})
		h.now += 5 + after
		h.git("commit", "-q", "--allow-empty", "-m", "save 7")
		id = h.git("rev-parse", "HEAD")
		h.pack()
		h.tear(h.last().At)
		return h, id
	}
	for after, back := range map[int64]bool{-1: false, 0: true, 60: true, 61: false} {
		if h, id := made(t, after); back {
			h.back(id)
		} else {
			h.cantTell(id)
		}
	}
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	for _, git := range []string{`cat-file "*) exit 0`, `cat-file "*) '` + real + `' "$@"; exit 1`, `cat-file "*) echo "x missing"`,
		`rev-list "*) exit 0`, `rev-list "*) '` + real + `' "$@"; exit 1`} {
		t.Run(git, func(t *testing.T) {
			h, _ := made(t, 0)
			mendIndexGitScript(t, `case " $* " in *" `+git+`;; esac`)
			h.cantTell()
		})
	}
}

// What a save tried on the torn branch left, a commit without a parent,
// doesn't keep the branch from being put back, and is named.
func TestMendHistoryLeavesOutWhatBeganAnew(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	tree := h.git("rev-parse", "HEAD^{tree}")
	h.tear(h.now)
	h.now += 3600
	id := h.git("commit-tree", tree, "-m", "save 7")
	state, said := h.mend()
	if _, at := HeadID(h.path("")); state != HistoryBack || at != h.last().Made || !strings.Contains(said, id) {
		t.Errorf("state %d, at %s: %s", state, at, said)
	}
}

// Each start says the same of a history that can't be told, and leaves its log.
func TestMendHistorySaysTheSameAgain(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	for range 4 {
		h.person("commit", "-q", "--allow-empty", "-m", "own")
	}
	h.remove(h.object("HEAD~3"))
	h.logCut(4)
	h.tear(h.now)
	log, said := string(mendIndexRead(t, h.log())), h.cantTell("is newer")
	for range 5 {
		h.cantTell(said)
	}
	if string(mendIndexRead(t, h.log())) != log {
		t.Error("the log was changed")
	}
}

// The note doesn't say which branch a line is of: only a HEAD written before
// the last line shows that nobody has switched since.
func TestMendHistorySeesASwitch(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, since := range []int64{5, 0, -5, -3600} {
		h := whole.copied(t)
		h.git("branch", "other", "HEAD~3")
		h.person("checkout", "-q", "other")
		h.tear(whole.now + since)
		h.cantTell("HEAD was written")
	}
	h := whole.copied(t) // a branch with an own whole commit
	h.git("checkout", "-q", "-b", "other", "HEAD~3")
	h.person("commit", "-q", "--allow-empty", "-m", "own")
	h.remove(h.path("logs/refs/heads/other"))
	h.tear(whole.now - 3)
	h.cantTell("HEAD was written")

	h = whole.copied(t) // the file whole, its commit lost
	h.open()
	h.git("checkout", "-q", "-b", "other", "HEAD~3")
	h.person("commit", "-q", "--allow-empty", "-m", "own")
	h.empty("HEAD")
	h.remove(h.path("logs/refs/heads/other"))
	h.cantTell("HEAD was written")

	h = whole.copied(t)
	h.tear(h.now)
	h.headAt(h.now)
	h.cantTell("HEAD was written")
	h.headAt(h.now - 1)
	h.back(whole.landings[5].Made)

	h = whole.copied(t) // gone once the layout was looked at
	h.empty("HEAD")
	h.tear(h.now)
	_, _, said := h.r.mendHistory(t.Context(), time.Minute, h.landings, func(step string) error {
		if step == "aside" {
			h.remove(h.path("HEAD"))
		}
		return nil
	})
	if !strings.Contains(said, "HEAD was written") {
		t.Errorf("without HEAD: %s", said)
	}
}

// In the last save's own second HEAD is from before it where it is older
// than the save's newest file; in doubt it may have been switched.
func TestMendHistorySeesASwitchInTheSavesSecond(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	type files = map[string]*[2]int64
	file := func(ns int64) *[2]int64 { return &[2]int64{whole.now*1e9 + ns, 1} }
	for _, c := range []struct {
		name  string
		head  int64 // ns after the save's second began
		files files
		back  bool
	}{
		{"before the save", 500, files{"a": file(501)}, true},
		{"before the newest of its files", 500, files{"a": file(5), "b": file(501), "c": file(-5e9), "gone": nil}, true},
		{"after the save", 502, files{"a": file(501)}, false},
		{"at the same time", 501, files{"a": file(501)}, false},
		{"no file", 500, nil, false},
		{"only a file removed", 500, files{"gone": nil}, false},
		{"an old file", 500, files{"a": file(-1)}, false},
		{"a file of the future", 500, files{"a": file(1e9)}, false},
		{"a file of the future beside one written before", 500, files{"a": file(5), "b": file(1e9)}, false},
		{"a time in whole seconds", 0, files{"a": file(501)}, false},
		{"a second after the save", 1e9 + 1, files{"a": file(501)}, false},
		{"a second before the save, no file", -1, nil, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			h.last().Files = c.files
			h.tear(h.now)
			if err := os.Chtimes(h.path("HEAD"), time.Unix(h.now, c.head), time.Unix(h.now, c.head)); err != nil {
				t.Fatal(err)
			}
			if c.back {
				h.back(whole.last().Made)
			} else {
				h.cantTell("HEAD was written")
			}
		})
	}
}

// A last save that only took a file away has no time of its own: HEAD is from
// before it where it is older than a file of another save in that second.
func TestMendHistorySeesASwitchBesideTheSecondsOtherSaves(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	for _, c := range []struct {
		name         string
		head, file   int64 // ns after the last save's second began: HEAD, and the file of a save before
		at           int64 // that save's second, from the last one's
		savesBetween int
		between      int64 // their second, from the last one's
		back         bool
	}{
		{"before the other save", 500, 501, 0, 0, 0, true},
		{"before the first of three", 500, 501, 0, 1, 0, true},
		{"between the two", 502, 501, 0, 0, 0, false},
		{"at the other's time", 501, 501, 0, 0, 0, false},
		{"a time in whole seconds", 0, 501, 0, 0, 0, false},
		{"another second's save, by a clock set back since", 500, 1e9 + 1, 1, 0, 0, false},
		{"the same second before a later one's save, by a clock set back since", 500, 501, 0, 1, 3, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := whole.copied(t)
			n := len(h.landings)
			for i := n - 2 - c.savesBetween; i < n; i++ {
				h.landings[i].At, h.landings[i].Files = h.now, map[string]*[2]int64{"gone": nil}
				if i < n-1 {
					h.landings[i].At += c.between
				}
			}
			other := &h.landings[n-2-c.savesBetween]
			other.At = h.now + c.at
			other.Files = map[string]*[2]int64{"a": {h.now*1e9 + c.file, 1}}
			h.tear(h.now)
			if err := os.Chtimes(h.path("HEAD"), time.Unix(h.now, c.head), time.Unix(h.now, c.head)); err != nil {
				t.Fatal(err)
			}
			if c.back {
				h.back(whole.last().Made)
			} else {
				h.cantTell("HEAD was written")
			}
		})
	}
}

// A new branch in the last save's second is whole, whether HEAD was written
// after the save or, as in a space whose first save was cut before its
// commit, before it.
func TestMendHistoryLeavesANewBranchInTheSavesSecond(t *testing.T) {
	for _, ns := range []int64{500, 502} {
		h := mendHistRepo(t, 0, 1)
		h.git("checkout", "-q", "--orphan", "new")
		h.last().Files = map[string]*[2]int64{"a": {h.now*1e9 + 501, 1}}
		if err := os.Chtimes(h.path("HEAD"), time.Unix(h.now, ns), time.Unix(h.now, ns)); err != nil {
			t.Fatal(err)
		}
		if state, said := h.mend(); state != HistoryWhole || said != "" {
			t.Errorf("HEAD at %d ns: state %d: %s", ns, state, said)
		}
	}
}

// A branch without a commit yet is whole.
func TestMendHistoryLeavesANewBranch(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	h.git("checkout", "-q", "--orphan", "new")
	if state, said := h.mend(); state != HistoryWhole || said != "" {
		t.Errorf("state %d: %s", state, said)
	}
}

// Saves are said to be at risk only where something is shown to be lost.
func TestMendHistoryAlarmsOnlyForALoss(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	must(t, h.r, Call{Input: "tree " + h.git("rev-parse", "HEAD^{tree}") + "\nauthor a a@e> 1 +0000\ncommitter a a@e> 1 +0000\n\nodd\n"},
		"hash-object", "-t", "commit", "-w", "--literally", "--stdin")
	risk := "saves there may not be committed"
	if said := h.cantTell("no object is shown to be lost"); strings.Contains(said, risk) {
		t.Errorf("nothing is lost, but it says %q", said)
	}
	h.empty("HEAD")
	h.landings = nil
	h.cantTell(risk)
}

// Where it can't tell, the line names what helps, and that does: here in a
// folder whose name a shell would take apart.
func TestMendHistorySaysWhatHelps(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	torn := func(h *mendHist) { h.tear(h.now); h.remove(h.log()) }
	for name, do := range map[string]func(h *mendHist){
		"the commit lost":      func(h *mendHist) { h.empty("HEAD"); h.remove(h.log()) },
		"the branch torn":      torn,
		"the branch cut short": func(h *mendHist) { mendIndexWrite(t, h.ref(), []byte("abc123")) },
		"the index empty too": func(h *mendHist) {
			torn(h)
			mendIndexWrite(t, h.path("index"), nil)
		},
		"the index zeros too": func(h *mendHist) {
			torn(h)
			mendIndexWrite(t, h.path("index"), make([]byte, 4096))
		},
		"the index cut short too": func(h *mendHist) {
			torn(h)
			b := mendIndexRead(t, h.path("index"))
			mendIndexWrite(t, h.path("index"), b[:len(b)/2])
		},
		"the index half zeros too": func(h *mendHist) {
			torn(h)
			b := mendIndexRead(t, h.path("index"))
			clear(b[len(b)/2:])
			mendIndexWrite(t, h.path("index"), b)
		},
	} {
		t.Run(name, func(t *testing.T) {
			h := whole.copied(t)
			dir := filepath.Join(t.TempDir(), "a wiki's")
			if err := os.Rename(h.r.Dir, dir); err != nil {
				t.Fatal(err)
			}
			h.r.Dir, h.landings = dir, nil
			do(h)
			said := h.cantTell("stop Zonewiki and any git there")
			sh := func(re, end string) {
				if part := regexp.MustCompile(re).FindStringSubmatch(said); part == nil {
					t.Errorf("no %s in %q", re, said)
				} else if out, err := exec.Command("sh", "-c", part[1]+" "+end).CombinedOutput(); err != nil {
					t.Errorf("%s %s: %v: %s", part[1], end, err, out)
				}
			}
			fsck := func() string { // fails, as something is lost
				look := regexp.MustCompile("then (git -C .+? fsck --no-reflogs) ").FindStringSubmatch(said)
				if look == nil {
					t.Fatalf("no git fsck in %q", said)
				}
				out, _ := exec.Command("sh", "-c", look[1]).CombinedOutput()
				return string(out)
			}
			out := fsck()
			if stops := strings.Contains(out, "fatal: "); stops != strings.HasPrefix(name, "the index") {
				t.Errorf("git fsck stops: %v: %s", stops, out)
			} else if stops {
				sh("if git fsck stops at the index, first (mv .+?) ELSEWHERE", t.TempDir())
				out = fsck()
			}
			if !strings.Contains(out, "dangling commit ") {
				t.Errorf("git fsck names no whole commit: %s", out)
			}
			if name != "the commit lost" {
				sh("a whole one: (mv .+) ELSEWHERE", t.TempDir())
			} else if strings.Contains(said, "a whole one: mv ") {
				t.Errorf("a whole branch file is to be moved: %q", said)
			}
			sh("(git -C [^;]+ update-ref .+) COMMIT", whole.landings[4].Made)
			if state, said := h.mend(); state != HistoryWhole && state != HistoryMended {
				t.Errorf("then state %d: %s", state, said)
			}
			if _, id := HeadID(h.path("")); id != whole.landings[4].Made {
				t.Errorf("then the branch is at %q", id)
			}
		})
	}
}

// Only a branch file that was read and is torn is to be moved away: not a
// folder, which holds other branches, nor one that can't be read.
func TestMendHistoryMovesNoOtherBranchAway(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	folder := whole.copied(t)
	folder.git("branch", "sub/x")
	folder.put("HEAD", "ref: refs/heads/sub\n")
	unread := whole.copied(t)
	unread.unread(unread.ref())
	for words, h := range map[string]*mendHist{"is no file": folder, "permission denied": unread} {
		if said := h.cantTell(words); strings.Contains(said, "a whole one: mv ") {
			t.Errorf("it says to move the file away: %s", said)
		}
	}
}

// How many commits were given up is said, and their ids where they are known.
func TestMendHistorySaysWhatItGaveUp(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	own := ""
	for name, c := range map[string]struct {
		do   func(h *mendHist)
		want string // 5, 6: those saves' commits, own: a person's; "": nothing given up
	}{
		"two":               {func(h *mendHist) { h.emptySince(2) }, "; commits given up: 2: 6 5;"},
		"two, no log":       {func(h *mendHist) { h.emptySince(2); h.remove(h.log()) }, "; commits given up: 2: 6 5;"},
		"torn, none":        {func(h *mendHist) { h.tear(h.now) }, ""},
		"torn, from before": {func(h *mendHist) { h.emptySince(1); h.tear(h.now - 1) }, "; commits given up: 1: 6;"},
		"torn, the last made none": {func(h *mendHist) {
			h.landings = append(h.landings, SavedLanding{At: h.now + 5, Head: h.last().Made, Closed: true})
			h.tear(h.now)
		}, ""},
		"torn, one not known": {func(h *mendHist) { h.open(); h.emptySince(1); h.logCut(1); h.tear(h.now) }, "; commits given up: at most 1;"},
		"open, its commit on the lost one": {func(h *mendHist) {
			h.landings = append(h.landings, SavedLanding{At: h.now + 1, Head: h.last().Made, Files: map[string]*[2]int64{"same.md": {h.now * 1e9, 6}}})
			h.person("commit", "-q", "--allow-empty", "-m", "own")
			own = h.git("rev-parse", "HEAD")
			mendIndexWrite(h.t, h.ref(), []byte(whole.landings[5].Made+"\n"))
			h.empty("HEAD")
		}, "; commits given up: 2: own 6;"},
		"torn, one not known, an earlier save's own beside it, not whole": {func(h *mendHist) {
			h.step = 0
			h.save(7)
			h.empty("HEAD:p7.md")
			h.git("reset", "-q", "--soft", "HEAD~1")
			h.landings = append(h.landings, SavedLanding{At: h.now, Head: whole.landings[5].Made})
			h.tear(h.now)
		}, "; commits given up: at most 1;"},
		"torn, and one is lost": {func(h *mendHist) { h.emptySince(1); h.tear(h.now) }, "; commits given up: 1: 6;"},
	} {
		h := whole.copied(t)
		c.do(h)
		_, said := h.mend()
		if want := strings.NewReplacer("own", own, " 6", " "+whole.landings[5].Made, " 5", " "+whole.landings[4].Made).Replace(c.want); !strings.Contains(said, want) || strings.Contains(said, "given up:") != (want != "") {
			t.Errorf("%s: it says %q, not %q", name, said, want)
		}
	}
}

// An index is built anew only for a loss of its own: git's check reads
// those of the linked worktrees too.
func TestMendHistoryLeavesAnIndexForAnothersLoss(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	side := filepath.Join(t.TempDir(), "side")
	h.git("worktree", "add", "-q", side, "-b", "side")
	mendIndexWrite(t, filepath.Join(side, "s.md"), []byte("in the worktree\n"))
	for _, args := range [][]string{{"add", "s.md"}, {"ls-files", "-s", "s.md"}} { // h.git knows only its own index
		cmd := exec.Command("git", args...)
		cmd.Dir = side
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %s", args, out)
		}
		if f := strings.Fields(string(out)); len(f) > 1 {
			h.remove(h.object(f[1]))
		}
	}
	if h.r.Run(context.Background(), Call{Timeout: time.Minute}, "fsck", "--cache").Code == 0 {
		t.Fatal("git's check doesn't see the loss")
	}
	mendIndexWrite(t, filepath.Join(h.r.Dir, "mine.md"), []byte("staged\n"))
	h.git("add", "mine.md")
	was := h.kept()
	if state, said := h.mend(); state != HistoryWhole || said != "" || h.kept() != was {
		t.Errorf("state %d: %s", state, said)
	}
}

// A commit's parent is its own, not one git replace gives it. The commit it
// makes for that is a person's, and like any other stops the repair where it
// is no older than the last save.
func TestMendHistoryAsksForNoReplacedCommit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	h := whole.copied(t)
	h.git("replace", "--graft", "HEAD~1", "HEAD~4")
	h.empty("HEAD:same.md", "HEAD~1:same.md")
	h.back(h.landings[3].Made)

	h = whole.copied(t)
	h.git("replace", "--graft", "HEAD", "HEAD~3")
	h.empty("HEAD")
	h.cantTell("is newer")
}

// What a person did to the branch between two landings, or after the last,
// is no step of the way back: where it is lost, nothing is touched, whatever the
// branch's log says of it.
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
	// The landings before a clock set back aren't someone else's newer commits.
	back := mendHistRepo(t, 1, 1) // the first commit, a person's, packed
	back.now -= 3600
	back.headAt(back.now)
	back.save(8)
	back.tear(back.now)
	back.back(back.last().Made)
	// Given up unseen, by the branch's file alone, a landing's commit counts too.
	h := mendHistRepo(t, 0, 1)
	h.now += 3600
	h.save(8)
	h.emptySince(2)
	h.tear(h.now - 1)
	h.cantTell("10 minutes")
	h.open() // nor is it known then whether there was one
	h.remove(h.log())
	h.cantTell("10 minutes")
}

// Another git that was at work beside it is seen: what it made whole, and a
// branch it wrote, stay.
func TestMendHistoryBesideAnotherGit(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	run := func(h *mendHist, at string, do func()) HistoryState {
		state, _, said := h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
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
			h.tear(h.now)
		}
		state := run(h, "graph", func() { mendIndexWrite(t, h.ref(), []byte(other+"\n")) })
		if _, id := HeadID(h.path("")); state != HistoryCantTell || id != other {
			t.Errorf("the branch written, torn %v: state %d, at %s", torn, state, id)
		}
	}
	// Whole again by the time the way back begins, which then starts at none of
	// the note's: nothing asks what lies beside, so nothing moves.
	h = whole.copied(t)
	m := &historyMend{Repo: h.r, ctx: context.Background(), timeout: time.Minute, stop: func(string) error { return nil }}
	_, err := m.tornAside()
	err = errors.Join(err, m.mendable(), m.readBranch(), m.ownCommit())
	to, given, wayErr := m.wayBack()
	if err != nil || wayErr != nil || m.landed || to != want {
		t.Fatalf("the way back to %s, landed %v: %v, %v", to, m.landed, err, wayErr)
	}
	was := h.kept()
	if said, err := m.goBack(to, given); err == nil || h.kept() != was {
		t.Errorf("it went back, saying %q, %v", said, err)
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
			h.tear(h.now)
		}
		trace := filepath.Join(t.TempDir(), "trace")
		h.r.Env = []string{"GIT_TRACE2_EVENT=" + trace}
		synced := mendHistSynced(t)
		_, _, _ = h.r.mendHistory(context.Background(), time.Minute, h.landings, func(step string) error {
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
// the first, and the old index is kept; one whose place isn't synced is said.
func TestMendHistoryKeepsWhatItSetsAside(t *testing.T) {
	h := mendHistRepo(t, 0, 1)
	file := h.object("HEAD")
	index := mendIndexRead(t, h.path("index"))
	was := atomicfile.SyncFile
	t.Cleanup(func() { atomicfile.SyncFile = was })
	atomicfile.SyncFile = func(f *os.File) error { // the first after the index went aside fails
		if _, err := os.Lstat(h.path("index")); f.Name() != h.path("") || err == nil {
			return nil
		}
		atomicfile.SyncFile = was
		return errors.New("the disk refuses")
	}
	for _, text := range []string{"one", "two", "three"} {
		mendIndexWrite(t, h.path("torn"), []byte(text))
		if err := os.Rename(h.path("torn"), file); err != nil {
			t.Fatal(err)
		}
		if _, said := h.mend(); text == "one" && !strings.Contains(said, "the index put aside is not known to be on disk: the disk refuses") {
			t.Errorf("a sync that failed isn't said: %s", said)
		}
	}
	id := h.landings[5].Made
	for name, want := range map[string]string{id: "one", id + ".1": "two", id + ".2": "three"} {
		if got := string(mendIndexRead(t, h.path("zonewiki-torn/"+name))); got != want {
			t.Errorf("%s holds %q", name, got)
		}
	}
	mendIndexWrite(t, filepath.Join(h.r.Dir, "n.md"), []byte("n\n"))
	h.git("add", "n.md")
	h.empty(":n.md")
	second := mendIndexRead(t, h.path("index"))
	h.mend()
	if string(mendIndexRead(t, h.path("index.damaged"))) != string(index) || string(mendIndexRead(t, h.path("index.damaged.1"))) != string(second) {
		t.Error("the old indexes aren't kept")
	}
}

// A repository of SHA-256 ids is mended as well.
func TestMendHistorySha256(t *testing.T) {
	h := mendSha256(t)
	cut := h.copied(t)
	h.emptySince(1)
	h.back(h.landings[1].Made)
	log := string(mendIndexRead(t, cut.log()))
	mendIndexWrite(t, cut.log(), []byte(log[:strings.LastIndex(log, " "+cut.last().Made)+51]))
	cut.tear(cut.now)
	cut.back(cut.last().Made)
}

// What a repair leaves undone is said beside its words, so that the next
// start looks again, and that one then finishes it.
func TestMendHistorySaysWhatItLeftUndone(t *testing.T) {
	whole := mendHistRepo(t, 0, 1)
	whole.git("commit-graph", "write", "--reachable")
	for name, c := range map[string]struct {
		script string
		undo   func(h *mendHist)
		state  HistoryState
	}{
		"the index, gone back":     {`case " $* " in *" read-tree "*) exit 1;; esac`, nil, HistoryBack},
		"the index, of an old one": {`case " $* " in *" read-tree "*) exit 1;; esac`, func(h *mendHist) { h.git("update-ref", "HEAD", "HEAD~1") }, HistoryMended},
		"the commit-graph": {"", func(h *mendHist) {
			info := h.path("objects/info")
			h.setMode(info, 0o500)
			h.t.Cleanup(func() { _ = os.Chmod(info, 0o700) })
			if os.WriteFile(filepath.Join(info, "x"), nil, 0o600) == nil {
				h.t.Skip("this user writes anywhere")
			}
		}, HistoryBack},
	} {
		t.Run(name, func(t *testing.T) {
			h := whole.copied(t)
			tree := h.object("HEAD:same.md")
			commit := h.object("HEAD")
			if c.undo != nil {
				c.undo(h)
			}
			for _, f := range []string{tree, commit} {
				h.setMode(f, 0o644)
				mendIndexWrite(t, f, nil)
			}
			path := os.Getenv("PATH")
			if c.script != "" {
				mendIndexGitScript(t, c.script)
			}
			if state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings); state != c.state || done {
				t.Errorf("state %d, done %v: %s", state, done, said)
			}
			t.Setenv("PATH", path)
			if state, done, said := h.r.MendHistory(context.Background(), time.Minute, h.landings); !done || c.script != "" && state != HistoryMended {
				t.Errorf("the next: state %d, done %v: %s", state, done, said)
			}
		})
	}
}

// mendSha256: a mendHist of three saves whose ids are SHA-256's.
func mendSha256(t *testing.T) *mendHist {
	t.Helper()
	h := mendHistRepo(t, 0, 1)
	h.r.Dir, h.landings = t.TempDir(), nil
	h.git("init", "-q", "--object-format=sha256", "-b", "m")
	h.person("commit", "-q", "--allow-empty", "-m", "first")
	h.save(1)
	h.pack()
	h.save(2)
	h.save(3)
	return h
}
