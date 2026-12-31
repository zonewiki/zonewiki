// A repository's packs: packing its loose objects, the commit-graph, and
// joining the packs into one.

package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/atomicfile"
)

// Pack packs the repository's loose objects into a pack of their own (git
// repack -l: what is packed already stays as it is, so it costs what is
// new): the versions of a file become differences, and a task file written
// whole at every change takes what changed. The objects it packed are still
// there loose as well, until Prune. Beside commits; it may take long in a
// large repository, timeout bounds it.
func (r Repo) Pack(ctx context.Context, timeout time.Duration) Result {
	return r.Run(ctx, Call{Timeout: timeout}, "repack", "-l", "-q")
}

// WriteGraph adds the commits that aren't in the repository's commit-graph
// to it, with the paths each one changed (Bloom filters; their version 2,
// which hashes names beyond ASCII right), as a layer of its own (--split:
// it costs what is new, and git joins the layers as they grow). git's own
// maintenance would write it (gc), but Zonewiki turns that off (baseEnv), so
// without this no wiki has one, and a log of one path (a page's history,
// its latest change, whether a name was ever used) reads and compares every
// commit of the history: measured 2026-11-19 on 200,000 commits, 0.4 to
// 2.2 s, and 5 to 80 ms with the graph. The first write of a long history
// takes seconds (4 s at 200,000 commits); a commit meanwhile is no matter,
// git takes its lock only to put the new graph in place.
func (r Repo) WriteGraph(ctx context.Context, timeout time.Duration) Result {
	return r.writeGraph(ctx, Call{Timeout: timeout}, "--split")
}

// writeGraph: WriteGraph with split, git's --split or --split=replace.
func (r Repo) writeGraph(ctx context.Context, call Call, split string) Result {
	return r.Run(ctx, call, "-c", "commitGraph.changedPathsVersion=2",
		"commit-graph", "write", "--reachable", "--changed-paths", split)
}

// HasGraph: the repository has a commit-graph (WriteGraph), in one file or
// in layers.
func (r Repo) HasGraph() bool {
	info := filepath.Join(r.Dir, ".git", "objects", "info")
	for _, f := range []string{"commit-graph", filepath.Join("commit-graphs", "commit-graph-chain")} {
		if _, err := os.Stat(filepath.Join(info, f)); err == nil {
			return true
		}
	}
	return false
}

// packDir: where the repository's packs are.
func (r Repo) packDir() string { return filepath.Join(r.Dir, ".git", "objects", "pack") }

// packFiles: the names of the files in the packs' folder; none where it
// isn't there. One that can't be listed is an error, never a repository without packs:
// what is dropped goes by it.
func (r Repo) packFiles() ([]string, error) {
	entries, err := os.ReadDir(r.packDir())
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("the packs' folder can't be listed: %w", err)
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names, nil
}

// promisor: whether a file of names, the packs' folder's, marks a pack of a
// partial clone, which may lack objects that git would fetch.
func promisor(names []string) bool {
	return slices.ContainsFunc(names, func(n string) bool { return strings.HasSuffix(n, ".promisor") })
}

// packs: the repository's packs (their .pack files).
func (r Repo) packs() (packs []string, err error) {
	names, err := r.packFiles()
	for _, name := range names {
		if strings.HasSuffix(name, ".pack") {
			packs = append(packs, filepath.Join(r.packDir(), name))
		}
	}
	return packs, err
}

// joinable: the repository's packs a join makes one (Join, TimeToJoin),
// and the names of those it leaves out: a pack kept by hand (a .keep
// beside it, whatever the pack's name) and a cruft pack. A
// cruft pack (git repack --cruft's, of objects nothing reaches, each
// object's age in its .mtimes; a <stem>.pack with its <stem>.mtimes) is
// left out, else each join copied its objects into the joined pack with
// a fresh age and none ever expired. One listing says all of it: a .keep
// looked for by itself and not read would have its pack dropped, which git
// left out of the joined one. A pack without its index is left out too: git
// doesn't read it (another git is putting it there, its name first), so the
// joined pack doesn't stand for it. A cruft pack that hasn't its name yet
// (packNamed) is joined: left out, what only it and an old pack hold was
// lost once that git failed and took it away. An error in a partial clone
// (promisor): git can't read the objects it lacks, and each join failed.
func (r Repo) joinable() (packs, out []string, err error) {
	names, err := r.packFiles()
	if err == nil && promisor(names) {
		err = errors.New("a partial clone (a .promisor pack) isn't joined")
	}
	if err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		stem, ok := strings.CutSuffix(name, ".pack")
		switch {
		case !ok || !slices.Contains(names, stem+".idx"):
		case slices.Contains(names, stem+".keep") || packNamed(name) && slices.Contains(names, stem+".mtimes"):
			out = append(out, name)
		default:
			packs = append(packs, filepath.Join(r.packDir(), name))
		}
	}
	return packs, out, nil
}

// TimeToJoin: the repository's packs are to be made one (Join): there are
// more than packsMany, and those beside the largest outweigh half of it, or
// there are more than packsMost. By their weight and not by their number
// alone: a join reads the whole history, so one every so many commits costs
// more each time, for ever (measured 2026-11-16 on 40 task files: 3 s at
// 50,000 commits, 23 s at 200,000, on 16 cores), while one that waits until
// the new packs are half of what is joined costs a share of the history
// that stays the same, and the repository is at most half again its joined
// size meanwhile. packsMost bounds their number where the largest pack is
// mostly uploads, which no number of changes outweighs.
//
// Only the packs a join would make one count (joinable): not one kept by
// hand, nor a cruft pack. Never while they can't be listed, nor in a partial
// clone.
func (r Repo) TimeToJoin() bool {
	packs, _, err := r.joinable()
	if err != nil || len(packs) <= packsMany {
		return false
	}
	var largest, all int64
	for _, p := range packs {
		if info, err := os.Stat(p); err == nil {
			all += info.Size()
			largest = max(largest, info.Size())
		}
	}
	return (all-largest)*2 > largest || len(packs) > packsMost
}

// Joined: what a Join made, for Drop: the packs it stands for now (Old) and
// those git wrote (Made), which have to be there still when the old ones go.
type Joined struct{ Old, Made []string }

// Join writes one pack of everything the repository's packs and loose
// objects hold (git repack -a -l, but by pack-objects, which takes
// --keep-unreachable without -d), with the differences between a file's
// versions computed anew (-f, in a window of 50), and returns what it made
// and what that stands for, for Drop. It isn't begun where nothing may be
// removed (mayRemove): Drop would refuse, and the whole history was read for
// nothing. Without -f git keeps the differences the packs
// have, and a pack of what was loose holds each file it touches whole once
// more: measured on 5,000 tasks in 40 files (2026-11-15), 10,000 changes
// took 57 MB packed in steps, 52 MB joined without -f and 8 MB joined with
// it. So a change costs what it changed (about 0.4 KB with its commit and
// trees) once it is joined, and a task file needs no other format for that.
//
// Beside commits, like Pack: it removes nothing (no -d), so nobody waits
// for it, however long the history is, but while it lists the packs to
// drop (commits: the commit lock, held a listing's time); what is committed
// meanwhile stays loose, or in a pack git add wrote (a big file's), for the next
// Pack or Join. It reads every object, so it takes as long as
// the repository is large, on half of the machine's processors (the other
// half answers requests); uploads are left out of the comparing
// (NoDeltaAttributes). A pack that is kept by hand (a .keep file beside it)
// as the packs are listed is left out and is none of those returned; so is
// a cruft pack (joinable). No packs are returned
// when it failed, the packs' folder that can't be listed too, or when git
// wrote none (nothing to join): there is nothing to drop then. The packs
// git wrote are never among those returned, by the names it says: where a
// join was stopped before its Drop, the next one's pack has the name of the
// one that is there.
//
// What git reads to join is the refs, reflogs and index of that moment,
// and every object of the packs (--keep-unreachable): a packed blob that
// none of them reached (a bulk add cut before its index write, whose pack
// the start indexed again; one staged and then staged away) may be named
// by a commit meanwhile, since git add finds it packed and writes no copy;
// left out of the joined pack, Drop would take it away. The cost: what no
// commit reaches is kept, packed, for good (a cut add's blobs, undo's
// leftovers), as the loose objects no commit reaches always were.
func (r Repo) Join(ctx context.Context, timeout time.Duration, commits sync.Locker) (Joined, Result) {
	if err := r.mayRemove(); err != nil {
		return Joined{}, Result{1, "", "the packs aren't joined: " + err.Error()}
	}
	r.removeStaleTemps()
	// The packs to drop are listed under the commit lock, and git reads
	// what to join after that: a pack git add writes (a big file's, renamed
	// in before the index names its blobs) is then either not listed, or
	// listed with its commit made, its blobs joined. Listed beside the
	// landing, its blobs were left out of the join and dropped with it.
	commits.Lock()
	old, out, err := r.joinable()
	commits.Unlock()
	if err != nil {
		return Joined{}, Result{1, "", err.Error()}
	}
	// git repack -a -l -f as it calls pack-objects, and --keep-unreachable:
	// repack passes that on only with -d, which removes packs and loose
	// objects beside commits. The objects of the packs left out stay in them
	// (--keep-pack), a reachable one in a cruft pack too, until a prune moves
	// it. Not --honor-pack-keep: git would look for a .keep by itself, later
	// than the listing, and one there only meanwhile had its pack dropped
	// without being joined.
	args := append([]string{"--window=50", "--no-reuse-delta", "--keep-unreachable"}, keepPacks(out)...)
	res := r.Run(ctx, Call{Timeout: timeout}, packReached(r.packDir(), args...)...)
	if res.Code != 0 {
		return Joined{}, res
	}
	made, err := packsSaid(r.packDir(), res.Stdout)
	if err != nil {
		return Joined{}, Result{1, "", err.Error()}
	}
	if len(made) == 0 {
		return Joined{}, res
	}
	return Joined{slices.DeleteFunc(old, func(p string) bool { return slices.Contains(made, p) }), made}, res
}

// packReached: the git command that packs what refs, reflogs, HEAD and the
// index reach into dir, as git repack -a -l has pack-objects do it, with more
// of its options. The pack has its finished name as soon as it is whole:
// nothing takes it away again, as repack does its own when it fails later.
func packReached(dir string, more ...string) []string {
	args := []string{"-c", packThreads(), "pack-objects", "--local", "--quiet", "--delta-base-offset",
		"--keep-true-parents", "--non-empty", "--all", "--reflog", "--indexed-objects"}
	return append(append(args, more...), filepath.Join(dir, "pack"))
}

// packThreads: git's setting for packing on half of the machine's processors.
func packThreads() string { return "pack.threads=" + strconv.Itoa(max(1, runtime.NumCPU()/2)) }

// keepPacks: git's options that leave the objects of packs, by their paths or
// names, where they are.
func keepPacks(packs []string) []string {
	args := make([]string, len(packs))
	for i, p := range packs {
		args[i] = "--keep-pack=" + filepath.Base(p)
	}
	return args
}

// packsSaid: the packs in dir that packReached's git says it wrote (ids), also
// one that was there under its name before; an error where one isn't there.
func packsSaid(dir, ids string) (made []string, err error) {
	for _, id := range strings.Fields(ids) { // an id a pack: more than one by pack.packSizeLimit
		p := filepath.Join(dir, "pack-"+id+".pack")
		if _, err := os.Lstat(p); err != nil || !fullIDRe.MatchString(id) {
			return nil, fmt.Errorf("the new pack %q can't be looked at, so nothing is removed: %v", id, err)
		}
		made = append(made, p)
	}
	return made, nil
}

// SyncPacks: the packs' folder on disk, where r syncs (Sync), before what a
// new pack stands for is removed (Prune, Drop): git syncs a pack, not the
// folder it renames it into, and a power cut could keep the removal and
// lose the pack's name. A failed Result where it can't be synced or looked
// at: the caller removes nothing. Nothing to sync where it isn't there.
func (r Repo) SyncPacks() Result {
	if !r.Sync {
		return Result{}
	}
	_, err := os.Lstat(r.packDir())
	if errors.Is(err, fs.ErrNotExist) {
		return Result{}
	}
	if err == nil {
		err = atomicfile.SyncDirs(r.packDir(), r.packDir())
	}
	if err != nil {
		return Result{1, "", fmt.Sprintf("the packs' folder can't be synced, so nothing is removed: %v", err)}
	}
	return Result{}
}

// packNamed: whether a file in the packs' folder has a finished pack's name,
// which git gives it last: pack-<hash>, or loose-<hash> from the
// loose-objects task of git's maintenance.
func packNamed(name string) bool {
	return strings.HasPrefix(name, "pack-") || strings.HasPrefix(name, "loose-")
}

// packsMany: with no more packs than this nothing is joined (TimeToJoin):
// a few packs cost nothing, and a young repository joins as it did when
// this number alone decided. packsMost: more are joined whatever they weigh
// (git's own limit, gc.autoPackLimit, is 50 too).
const (
	packsMany = 4
	packsMost = 50
)
