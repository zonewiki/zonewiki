// What is removed from a repository: the packs a join stands for, stopped
// packs, loose objects, and what nothing has reached for long.

package gitrepo

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Drop removes packs that another stands for (Join's, repackCruft's), each with the
// files that belong to it; its index first, as git does, so that no git
// finds a pack that is half gone. A git that is reading one of them looks
// for its objects again and finds them in the pack that stands for it (as
// beside git's own repack -d). Quick: it reads no object. One kept by hand
// since they were listed stays, and one of which that can't be told. An
// index over several packs (multi-pack-index, another git's: it says again
// what the packs' own indexes say) goes before them, as by git's repack.
//
// Another git's gc that keeps the largest pack (--keep-largest-pack,
// gc.bigPackThreshold) and listed the packs after the join wrote its own
// keeps an old one and removes the joined one: the old one dropped too, the
// history was gone. So a look first, and a failed Result with nothing
// removed where a pack the join made isn't there whole (that gc is through)
// or nothing may be removed (mayRemove: a gc has yet to), the gc looked for first: one
// that ends between the looks has removed the pack. An index over several packs that can't be
// removed fails it before any pack goes. A pack whose index can't be stays
// whole; any other file that can't be is passed over, and so is that pack, for
// the packs after it: one stuck for good had each later join leave a pack of
// the whole history more. What is left is said in a failed Result. The caller
// holds the commit lock.
func (r Repo) Drop(j Joined) Result {
	if err := r.mayRemove(); err != nil {
		return Result{1, "", "the packs the new ones stand for aren't removed: " + err.Error()}
	}
	for _, p := range j.Made {
		for _, f := range []string{p, strings.TrimSuffix(p, ".pack") + ".idx"} {
			if _, err := os.Lstat(f); err != nil {
				return Result{1, "", fmt.Sprintf("the new pack isn't there whole, or that can't be told, so nothing is removed: %v", err)}
			}
		}
	}
	var left []error
	for _, p := range j.Old {
		stem := strings.TrimSuffix(p, ".pack")
		if _, err := os.Lstat(stem + ".keep"); !errors.Is(err, fs.ErrNotExist) {
			continue
		}
		// The one file, or the layers (multi-pack-index.d, its chain first).
		for _, f := range []string{"multi-pack-index", "multi-pack-index.d/multi-pack-index-chain", "multi-pack-index.d"} {
			if err := os.RemoveAll(filepath.Join(r.packDir(), f)); err != nil {
				return Result{1, "", fmt.Sprintf("the packs the new ones stand for aren't removed, as an index names them: %v", err)}
			}
		}
		for _, ext := range []string{".idx", ".rev", ".bitmap", ".mtimes", ".promisor", ".pack"} {
			if err := os.Remove(stem + ext); err != nil && !errors.Is(err, fs.ErrNotExist) {
				if left = append(left, err); ext == ".idx" {
					break
				}
			}
		}
	}
	if len(left) > 0 {
		return Result{1, "", fmt.Sprintf("old packs can't be removed whole: %v", errors.Join(left...))}
	}
	return Result{}
}

// tempsStale: how old a pack that git was writing is before it counts as
// left behind (removeStaleTemps): longer than any Pack or Join runs.
const tempsStale = 24 * time.Hour

// removeStaleTemps removes the packs git was writing when it was stopped (a
// Join out of time, a Zonewiki that ended): git leaves them where they are, as
// large as they got, and nothing else of Zonewiki's would take them away.
func (r Repo) removeStaleTemps() {
	r.removeTemps(func(_ string, changed time.Time) bool { return time.Since(changed) > tempsStale })
}

// removeTemps removes the temp files in the packs' folder (tmp_*, .tmp-*)
// that drop takes by name and when they last changed; never a .tmp- one whose
// index is there (repack's pack before its rename, which git reads as a
// pack: its objects may be in no other place now), nor one whose index
// can't be told absent, which the next Join or prune takes into its pack
// and away.
func (r Repo) removeTemps(drop func(name string, changed time.Time) bool) {
	entries, _ := os.ReadDir(r.packDir())
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, "tmp_") && !strings.HasPrefix(name, ".tmp-") {
			continue
		}
		if _, err := os.Lstat(filepath.Join(r.packDir(), strings.TrimSuffix(name, filepath.Ext(name))+".idx")); !errors.Is(err, fs.ErrNotExist) && strings.HasPrefix(name, ".tmp-") {
			continue
		}
		if info, err := e.Info(); err == nil && !info.IsDir() && drop(name, info.ModTime()) {
			_ = os.Remove(filepath.Join(r.packDir(), name))
		}
	}
}

// PruneAfter: how long an object that nothing reaches (no ref, reflog,
// HEAD or the index) is kept before PruneUnreachable takes it away: two
// weeks, git gc's own default. One constant, for the packed objects
// (repack's --cruft-expiration) and the loose ones (prune's --expire).
const PruneAfter = 14 * 24 * time.Hour

// pruneShareMost: PruneUnreachable refuses when more than one in this many
// of the repository's objects reach nothing: a repository whose refs were
// lost or rewound by hand would otherwise lose its history in two weeks.
const pruneShareMost = 10

// Pruned: what PruneUnreachable counted: the repository's objects before
// (each once, however many packs hold it) and how many of them something
// reached, the objects after, and how the commit-graph's rewrite ended.
type Pruned struct {
	Objects, Reachable, Left int
	Graph                    Result
}

// PruneUnreachable takes away the objects nothing has reached for
// PruneAfter before now (a cut add's blobs, undo's leftovers, which Join
// keeps), but none in a repository left alone (LeftAlone): first the packs a
// stopped git left (removeStaleTemps), then the checks (pruneChecks), then every pack made one: the reachable objects in one
// pack (packFirst), then by git repack --cruft the unreachable ones not yet
// expired in a cruft pack, each with its age (the old packs removed only
// once the new ones are whole, and on disk where r syncs, and no gc runs: repackCruft), then git prune of the expired loose ones (not where packsStay says no),
// then the commit-graph rewritten whole (--split=replace: it may name a
// pruned commit). A step that fails, writes to stderr or runs past timeout
// (all of it) stops it before the next: no prune after a repack that said
// anything; a repack that failed takes its temp files along (repackOnce). Where
// nothing unreachable is old enough to go (pruneHasOld) it stops after
// the checks, removing nothing: not even the loose objects' empty folders,
// which a git of the user's writing beside it may have just made (prune
// and prune-packed take them, and its git add fails). Not beside a commit or a Join: a blob git add finds packed
// gets no copy, and taken away meanwhile, the commit names what is gone;
// a cruft pack written beside a Join's listing would be joined (its
// objects' age begun again). Its caller holds the commit lock (the one
// Join lists its packs under) and runs no Join meanwhile.
func (r Repo) PruneUnreachable(ctx context.Context, timeout time.Duration, now time.Time) (p Pruned, res Result) {
	if err := r.LeftAlone(); err != nil {
		return p, Result{1, "", err.Error()}
	}
	r.removeStaleTemps()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	call := Call{Timeout: timeout, Env: []string{"LC_ALL=C"}}
	expiry := now.Add(-PruneAfter).UTC().Format("2006-01-02 15:04:05 +0000")
	if p, res = r.pruneChecks(ctx, call); res.Code != 0 || !r.pruneHasOld(ctx, call, p, expiry) {
		p.Left = p.Objects
		return p, res
	}
	if res = r.repackCruft(ctx, call, expiry); res.Code != 0 {
		return p, res
	}
	if err := r.packsStay(); err != nil { // git prune runs prune-packed too
		return p, Result{1, "", "the loose objects aren't pruned: " + err.Error()}
	}
	if res = quiet(r.Run(ctx, call, "prune", "--expire="+expiry)); res.Code != 0 {
		return p, res
	}
	p.Left, _ = r.countLines(ctx, call, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)")
	if p.Graph = r.writeGraph(ctx, call, "--split=replace"); p.Graph.Code != 0 {
		p.Graph.Stderr += r.removeGraph()
	}
	return p, res
}

// repackOnce: a git repack or pack-objects of repackCruft's; one that git
// itself fails or that is stopped takes the temp files along that weren't
// there before it, as large as they got: a full disk would stay full. Not
// while another git's gc runs, and not where git went through and only its
// words refuse the prune (quiet): it left none then, and they are another
// git's. One that another git (a fetch) began beside a repack that failed
// can't be told from its own, and goes: that git fails, and loses nothing.
func (r Repo) repackOnce(ctx context.Context, call Call, args []string) Result {
	there, err := r.packFiles()
	res := r.Run(ctx, call, args...)
	if res.Code != 0 && err == nil && r.gcRuns() == nil {
		r.removeTemps(func(name string, _ time.Time) bool { return !slices.Contains(there, name) })
	}
	return quiet(res)
}

// repackCruft: PruneUnreachable's git repack --cruft, what is older than
// expiry left out, begun once what is reached is in a pack of its own
// (packFirst). Never with -d, which removes the old packs at the end of
// minutes of reading: a gc begun meanwhile that keeps the largest pack kept an
// old one and removed the new one, and the history was gone with both. So
// git writes the new packs, their names are synced (SyncPacks: a power cut
// could keep the removal and lose them), and git reads once more with the
// new ones kept (--keep-pack), which writes a pack only of what is wanted
// again since (a branch made at an old commit, a blob of an old pack added
// again): then, as where an old pack isn't what it was before the first
// reading (git add touches the one that has its blob), nothing is removed.
// Drop does the removing, right after its look for a gc. What fails or is
// stopped before that leaves packs twice, which the next prune, or a Join,
// makes one. None is begun beside a gc (gcRuns), whose gc.pid left behind had
// each start write it all again.
func (r Repo) repackCruft(ctx context.Context, call Call, expiry string) Result {
	if err := r.gcRuns(); err != nil {
		return Result{1, "", err.Error()}
	}
	// Asked before packFirst writes: each start on an old git wrote the whole
	// history again for nothing.
	if res := r.Run(ctx, call, "pack-objects", "--cruft", "-h"); strings.Contains(res.Stderr, "unknown option") {
		return Result{1, "", "this git has no cruft packs, git 2.37 or newer prunes: " + res.Stderr}
	}
	// The user's own config may ask for a bitmap: where the repository has
	// alternates git says that it writes none, which quiet takes for a failure.
	args := []string{"-c", packThreads(), "repack", "-a", "-l", "-q", "--cruft",
		"--cruft-expiration=" + expiry, "--no-write-bitmap-index"}
	// Each repack writes a partial clone's promisor packs anew, --keep-pack or
	// not: they looked like another git's, and each start left more packs.
	if names, err := r.packFiles(); err != nil || promisor(names) {
		return Result{1, "", fmt.Sprintf("a partial clone (a .promisor pack), or that can't be told (%v), isn't pruned", err)}
	}
	before, err := r.packInfos()
	if err != nil {
		return Result{1, "", err.Error()}
	}
	made, res := r.writeCruft(ctx, call, args, before)
	if res.Code != 0 {
		return res
	}
	read, kept, err := r.readPacks()
	if err != nil {
		return Result{1, "", err.Error()}
	}
	// By the list alone: git would look for a .keep by itself, later, and one
	// there only then had its pack removed without being read.
	args = append(append(args, "--pack-kept-objects"), keepPacks(append(kept, made...))...)
	if res := r.repackOnce(ctx, call, args); res.Code != 0 {
		return res
	}
	old, err := r.unchangedPacks(before, made)
	if err != nil {
		return Result{1, "", err.Error()}
	}
	old = slices.DeleteFunc(old, func(p string) bool { return !slices.Contains(read, p) })
	if len(made) == 0 {
		if len(old) == 0 { // every pack is kept by hand
			return Result{}
		}
		return Result{1, "", "git wrote no pack, so nothing is removed"}
	}
	return r.Drop(Joined{old, made})
}

// writeCruft: repackCruft's new packs, beside before, the packs there are:
// what is reached (packFirst), then by git's repack with args the rest. Both
// leave the packs out that have a .keep by one listing, which is theirs
// alone: the last reading lists anew, or a pack whose .keep went meanwhile
// was removed unread.
func (r Repo) writeCruft(ctx context.Context, call Call, args []string, before map[string]os.FileInfo) (made []string, res Result) {
	_, kept, err := r.readPacks()
	if err != nil {
		return nil, Result{1, "", err.Error()}
	}
	first, res := r.packFirst(ctx, call, keepPacks(kept)...)
	if res.Code != 0 {
		return nil, res
	}
	args = slices.Concat(args, []string{"--pack-kept-objects"}, keepPacks(append(kept, first...)))
	if res := r.repackOnce(ctx, call, args); res.Code != 0 {
		return nil, res
	}
	written, err := r.packInfos() // before the sync: a gc that is through by then may have taken one
	if err != nil {
		return nil, Result{1, "", err.Error()}
	}
	made = newPacks(before, written)
	for _, p := range first { // one a stopped prune left is there under its name before
		if !slices.Contains(made, p) {
			made = append(made, p)
		}
	}
	return made, r.SyncPacks()
}

// packFirst writes what is reached into a pack of its own, on disk
// (SyncPacks) before git's repack --cruft begins: that one's first pack has
// a temporary name until its end, which other gits read all the same. A
// repack -d or prune-packed of theirs removed the loose copies of what it
// holds, repack's next pack-objects died for want of them, repack took its
// first pack away, and the history was gone. None where nothing is reached
// but in the packs that more leaves out. A failure where a gc began meanwhile:
// the repack isn't begun beside it.
func (r Repo) packFirst(ctx context.Context, call Call, more ...string) (made []string, res Result) {
	if res = r.repackOnce(ctx, call, packReached(r.packDir(), more...)); res.Code != 0 {
		return nil, res
	}
	made, err := packsSaid(r.packDir(), res.Stdout)
	if err != nil {
		return nil, Result{1, "", err.Error()}
	}
	if err := r.gcRuns(); err != nil { // begun while this read
		return nil, Result{1, "", err.Error()}
	}
	return made, r.SyncPacks()
}

// newPacks: the packs of written that weren't there before, or were made again
// under their old name (another file by git's rename).
func newPacks(before, written map[string]os.FileInfo) (made []string) {
	for p, info := range written {
		if was := before[p]; was == nil || !os.SameFile(was, info) {
			made = append(made, p)
		}
	}
	return made
}

// readPacks: the repository's packs whose objects a repack packs again, and
// those with a .keep beside them, which it leaves out; in neither list one
// without its index (another git is putting it there). Only what the first
// list names is in other packs then. Listed before the last reading: one
// looked at only as the packs are removed may have lost its .keep (a fetch's,
// once its refs are written) or got its index meanwhile.
func (r Repo) readPacks() (packs, kept []string, err error) {
	names, err := r.packFiles()
	for _, name := range names {
		stem, ok := strings.CutSuffix(name, ".pack")
		switch {
		case !ok || !slices.Contains(names, stem+".idx"):
		case slices.Contains(names, stem+".keep"):
			kept = append(kept, filepath.Join(r.packDir(), name))
		default:
			packs = append(packs, filepath.Join(r.packDir(), name))
		}
	}
	return packs, kept, err
}

// unchangedPacks: the repository's packs but those made, each as it was
// before; an error where one came or changed since: another git wrote it, or
// touched it for a blob it holds, and may need what the old packs hold.
func (r Repo) unchangedPacks(before map[string]os.FileInfo, made []string) (old []string, err error) {
	now, err := r.packInfos()
	if err != nil {
		return nil, err
	}
	for p, info := range now {
		if slices.Contains(made, p) {
			continue
		}
		if was := before[p]; was == nil || !os.SameFile(was, info) || was.Size() != info.Size() || !was.ModTime().Equal(info.ModTime()) {
			return nil, fmt.Errorf("a pack came or changed meanwhile (%s), so nothing is removed: another git may need what the old packs hold", p)
		}
		old = append(old, p)
	}
	return old, nil
}

// packInfos: the repository's packs, each as it lies there. One that can't be
// looked at is an error: what is dropped goes by it.
func (r Repo) packInfos() (map[string]os.FileInfo, error) {
	packs, err := r.packs()
	if err != nil {
		return nil, err
	}
	infos := map[string]os.FileInfo{}
	for _, p := range packs {
		if infos[p], err = os.Stat(p); err != nil {
			return nil, fmt.Errorf("a pack can't be looked at, so nothing is removed: %w", err)
		}
	}
	return infos, nil
}

// removeGraph removes the repository's commit-graph, the one file and the
// layers (their chain first, so no git reads a chain whose layers are
// gone), what it couldn't remove in words: git reads the history
// without one, and the next WriteGraph writes it whole.
func (r Repo) removeGraph() string {
	info := filepath.Join(r.Dir, ".git", "objects", "info")
	_ = os.Remove(filepath.Join(info, "commit-graphs", "commit-graph-chain")) // RemoveAll says what is left
	var failed []string
	for _, err := range []error{
		os.RemoveAll(filepath.Join(info, "commit-graphs")),
		os.Remove(filepath.Join(info, "commit-graph")),
	} {
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err.Error())
		}
	}
	if len(failed) == 0 {
		return " (the commit-graph is removed)"
	}
	return " (the commit-graph can't be removed: " + strings.Join(failed, "; ") + ")"
}

// pruneChecks: what PruneUnreachable makes sure of before it removes
// anything, a failed Result (and the counts) where one doesn't hold:
// git lists every ref without a word on stderr (a broken or bad-named one
// is only a warning there, which repack would refuse anyway); HEAD names
// a branch that has a commit (not detached, not unborn); and no more than
// a tenth of the objects reach nothing (pruneShareMost), counted by git's
// own walk (rev-list --all --reflog --indexed-objects, as repack walks)
// against every object, each once (cat-file --batch-all-objects).
func (r Repo) pruneChecks(ctx context.Context, call Call) (p Pruned, res Result) {
	if res = quiet(r.Run(ctx, call, "for-each-ref", "--format=%(refname)")); res.Code != 0 {
		return p, res
	}
	head := r.Run(ctx, call, "symbolic-ref", "-q", "HEAD")
	if head.Code != 0 || strings.TrimSpace(head.Stdout) == "" ||
		r.Run(ctx, call, "rev-parse", "-q", "--verify", "HEAD^{commit}").Code != 0 {
		return p, Result{1, "", "HEAD names no branch with a commit"}
	}
	if p.Objects, res = r.countLines(ctx, call, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)"); res.Code != 0 {
		return p, res
	}
	if p.Reachable, res = r.countLines(ctx, call, "rev-list", "--objects", "--all", "--reflog", "--indexed-objects"); res.Code != 0 {
		return p, res
	}
	if (p.Objects-p.Reachable)*pruneShareMost > p.Objects {
		return p, Result{1, "", fmt.Sprintf("%d of %d objects reach nothing, more than a tenth", p.Objects-p.Reachable, p.Objects)}
	}
	return p, res
}

// pruneHasOld: something unreachable may be old enough to go by expiry:
// an unreachable loose object older (git prune -n, which removes nothing),
// or an unreachable object that isn't loose (in a pack, whose age is
// read only by the repack). Of prune -n's lines it counts only those
// that name an object ("<id> <type>", pruneObjectLine): not the temp
// files it lists (a stopped repack's tmp_ files, of any age), nor the
// "rm -f" of its dry prune-packed, one for each loose copy of a packed
// object. A failed count says yes: the repack's own checks then stand.
// Where it says no, nothing would be removed but what a prune removes
// beside: those temp files and loose copies, which Pack, Prune and
// removeStaleTemps take in their time, and the empty object folders.
func (r Repo) pruneHasOld(ctx context.Context, call Call, p Pruned, expiry string) bool {
	if p.Objects <= p.Reachable {
		return false
	}
	old, res := r.countMatching(ctx, call, pruneObjectLine, "prune", "-n", "--expire="+expiry)
	loose, all := r.countMatching(ctx, call, pruneObjectLine, "prune", "-n", "--expire=now")
	return res.Code != 0 || all.Code != 0 || old > 0 || loose < p.Objects-p.Reachable
}

// pruneObjectLine: a line of git prune -n that names an object: its id
// (SHA-1 or SHA-256) and its type.
var pruneObjectLine = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64}) [a-z]+$`)

// countLines: how many lines git writes with args, read as they come
// (Stream); a git that fails or writes to stderr is a failed Result.
func (r Repo) countLines(ctx context.Context, call Call, args ...string) (int, Result) {
	return r.countMatching(ctx, call, nil, args...)
}

// countMatching: countLines of the lines that match line (nil: all).
func (r Repo) countMatching(ctx context.Context, call Call, line *regexp.Regexp, args ...string) (int, Result) {
	n := 0
	res := r.Stream(ctx, call, func(out io.Reader) bool {
		lines, long := bufio.NewReaderSize(out, 64<<10), false
		for {
			l, err := lines.ReadSlice('\n')
			if err == nil && (line == nil || !long && line.Match(l[:len(l)-1])) {
				n++
			}
			if long = err == bufio.ErrBufferFull; err != nil && !long { // long: the line goes on
				return false
			}
		}
	}, args...)
	return n, quiet(res)
}

// Prune removes the loose objects that are in a pack (git prune-packed),
// after Pack. Not beside a commit, or any git that writes objects: it
// removes the folders it empties, and a git about to write an object into
// one of them fails (git add: "unable to create temporary file: No such
// file or directory"), which is why Pack leaves it to its caller, who knows
// when no commit runs. Quick: it reads no object.
//
// A failed Result, with nothing removed, in a repository left alone, beside
// another git's gc, maintenance or unfinished pack, or where that can't be
// told (packsStay): a person's commit of many files starts git's own maintenance, whose
// temporary pack was for a moment the only one that held them; the loose
// copies removed over it, that git failed for want of them and took its pack
// away, and the history was gone. The objects stay loose until a later Prune.
func (r Repo) Prune(ctx context.Context, timeout time.Duration) Result {
	if err := r.packsStay(); err != nil {
		return Result{1, "", "the loose objects that are packed aren't removed: " + err.Error()}
	}
	return r.Run(ctx, Call{Timeout: timeout}, "prune-packed", "-q")
}
