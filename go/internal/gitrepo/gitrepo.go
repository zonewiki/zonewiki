// Package gitrepo runs git in a repository: one process a call, under a
// time limit and a context, its output as text. What Zonewiki asks of git, and
// what it makes of the answers, is the callers': one repository's upkeep
// (go/internal/spacerepo), pages and commits (go/internal/gitstore), and
// which repository and when (go/internal/store).
package gitrepo

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"zonewiki/internal/atomicfile"
)

// TimedOut: the exit code of a git that ran out of time or was stopped (as
// the shell's timeout gives it).
const TimedOut = 124

// git (2.47+) starts its automatic maintenance after a commit as a detached
// background process. In the container Zonewiki is PID 1 and never reaps that
// orphan, so every commit left a zombie process behind until the PID limit
// was reached and nothing could start any more. Not detached, git runs the
// (usually trivial) maintenance itself and reaps its own children.
//
// Every path Zonewiki hands git is a file's name, never a pattern: a page may be
// called anything ("*", "p?", ":(glob)**/x"), and read as a pathspec such a
// name would match other files, another user's private pages among them
// (git show <sha> -- '*.md'). So git takes all pathspecs literally
// (GIT_LITERAL_PATHSPECS, git's --literal-pathspecs for every call); a call
// that means a pattern, or a command that refuses the setting (check-ignore),
// turns it off for itself (Call.Env).
//
// A commit doesn't pack: git's own maintenance after a commit (gc.auto) runs
// inside it, and when its turn comes that one commit, and the request that
// made it, waits for the whole repository's loose objects to be packed.
// Whoever commits packs when it suits them (Pack, Prune, Join, Drop).
//
// A reading git takes no lock (GIT_OPTIONAL_LOCKS=0, git's
// --no-optional-locks): git status writes back the index it has refreshed,
// and while it holds the index's lock a commit beside it (a task ticked off
// as the page asks what is uncommitted) failed, and the write answered 500.
//
// No git fetches an object its repository lacks (GIT_NO_LAZY_FETCH=1): in a
// partial clone git would ask the remote the repository's config names, by
// the program it names (remote.<name>.uploadpack, core.sshCommand, an ext::
// address), whoever put the repository there. Zonewiki keeps whole
// repositories and fetches only by a fetch of its own.
//
// Of the environment Zonewiki was started with, what names a repository is
// left out (withoutRepoVars): with GIT_DIR naming another one (Zonewiki
// started from a git hook, or a shell that exports it) the wiki's config and
// commits went to that other repository. Every call names its own instead
// (Repo.env: Dir's .git), unless its Repo is to Find one. A caller's own
// Repo.Env and Call.Env are kept, but can't change git's settings: those
// come after them (Repo.env).
var baseEnv = append(withoutRepoVars(os.Environ()),
	"GIT_LITERAL_PATHSPECS=1",
	"GIT_OPTIONAL_LOCKS=0",
	"GIT_NO_LAZY_FETCH=1",
)

// configPair: a setting every git of a kind runs with, given through the
// environment (GIT_CONFIG_KEY_n, GIT_CONFIG_VALUE_n): it wins over the
// repository's config, the user's and the system's.
type configPair struct{ key, value string }

// basePairs: the settings of every git Zonewiki runs. Maintenance not
// detached and no packing after a commit (above). And no hook, no
// fsmonitor, no signing: what a repository's config or its hooks/ folder
// names (a post-commit push, an fsmonitor command, hooks git init copied
// from the host's init.templateDir, a gpg.program a commit, a tag or a
// log's signature runs) never runs, whoever put it there. A hook folder
// that isn't one (/dev/null) has no hook in it; a config-based hook
// (hook.<name>.event and hook.<name>.command, in the repository's config,
// the user's or the system's), which core.hooksPath doesn't reach, is
// turned off by its event (hookEvents). A filter driver has no key that
// turns every one off: only the config of the wiki's own repositories and
// the host's name one to git, as an import never unpacks an archive's
// config and an adopt never reads its source's, whatever that names
// (adopt.MakeSkeleton copies the objects alone). And a repository is made with
// its refs in files, whatever the host's git makes: a start can mend no
// others (plainLayout).
var basePairs = append([]configPair{
	{"maintenance.autoDetach", "false"},
	{"gc.autoDetach", "false"},
	{"gc.auto", "0"},
	{"maintenance.auto", "false"},
	{"core.hooksPath", "/dev/null"},
	{"core.fsmonitor", "false"},
	{"commit.gpgSign", "false"},
	{"tag.gpgSign", "false"},
	{"log.showSignature", "false"},
	{"init.defaultRefFormat", "files"},
}, hookEventsOff()...)

// hookEvents: every hook event git knows (git 2.56's githooks list,
// hookEventsGit), each turned off with hook.<event>.enabled=false (git
// 2.55 on), which beats a hook's own hook.<name>.enabled. git has no key
// that turns every event off, so each is named, the ones no command of
// Zonewiki's runs today as well: a call added later opens no hole. With no
// hook enabled hook.jobs and hook.<name>.parallel have nothing to run. A
// git before config-based hooks (before 2.54; the tools image's is 2.43)
// ignores the keys, as it does any it doesn't know; 2.54 itself, which has
// them but not the key, is refused (CheckHooks). A newer git's new event
// would run: TestHookEventsGuard fails on a git newer than hookEventsGit.
var hookEvents = []string{"applypatch-msg", "pre-applypatch", "post-applypatch",
	"pre-commit", "pre-merge-commit", "prepare-commit-msg", "commit-msg", "post-commit",
	"pre-rebase", "post-checkout", "post-merge", "pre-push", "pre-receive", "update",
	"proc-receive", "post-receive", "post-update", "reference-transaction",
	"push-to-checkout", "pre-auto-gc", "post-rewrite", "sendemail-validate",
	"fsmonitor-watchman", "p4-changelist", "p4-prepare-changelist", "p4-post-changelist",
	"p4-pre-submit", "post-index-change"}

// hookEventsGit: the git (major, minor) whose hook list hookEvents is.
var hookEventsGit = [2]int{2, 56}

// CheckHooks: an error when the git on PATH runs hooks Zonewiki can't turn
// off, or doesn't say its version (hooksVersionError).
func CheckHooks(ctx context.Context) error {
	res := Repo{Find: true}.Run(ctx, Call{Timeout: 30 * time.Second}, "version")
	if res.Code != 0 {
		return fmt.Errorf("git version fails: %s", strings.TrimSpace(res.Stderr))
	}
	return hooksVersionError(res.Stdout)
}

// hooksVersionError: an error for git 2.54, `git version` answering out,
// which runs config-based hooks but has no hook.<event>.enabled to turn
// them off (2.55 brought it), and for an answer that names no version.
func hooksVersionError(out string) error {
	v, ok := gitVersion(out)
	switch {
	case !ok:
		return fmt.Errorf("git's version can't be read from %q: Zonewiki can't tell whether it turns its hooks off", strings.TrimSpace(out))
	case v == [2]int{2, 54}:
		return errors.New("git 2.54 runs hooks Zonewiki can't turn off; use 2.55 or later, or 2.53 or earlier")
	}
	return nil
}

// gitVersion: git's (major, minor) from `git version`'s output ("git
// version 2.56.1", "... 2.39.5 (Apple Git-154)", "... 2.45.2.windows.1").
func gitVersion(out string) ([2]int, bool) {
	m := gitVersionRe.FindStringSubmatch(out)
	if m == nil {
		return [2]int{}, false
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	return [2]int{major, minor}, err1 == nil && err2 == nil
}

var gitVersionRe = regexp.MustCompile(`^git version (\d+)\.(\d+)`)

// hookEventsOff: hook.<event>.enabled=false for each of hookEvents.
func hookEventsOff() []configPair {
	var pairs []configPair
	for _, e := range hookEvents {
		pairs = append(pairs, configPair{"hook." + e + ".enabled", "false"})
	}
	return pairs
}

// syncPairs: what a Repo that syncs adds to basePairs: git syncs its packs,
// their indexes and the commit-graph, each before its rename, as what they
// stand for is removed after. Neither a loose object nor a ref: what a
// power cut takes of those a start mends (MendHistory), and commits the
// texts anew (store's CommitSaved). Not the index: a start builds a damaged
// one anew (MendIndex). The names (the folders) git never syncs: whoever
// packs does (SyncPacks). Not "none,pack": git passes over none in a list.
var syncPairs = []configPair{{"core.fsync", "pack,derived-metadata,-loose-object,-reference"}}

// syncRefPairs: syncPairs for a Repo that has every object and the refs
// synced too: syncRefs, and where no start could mend them (plainLayout).
var syncRefPairs = []configPair{{"core.fsync", "objects,derived-metadata,reference"}}

// configEnv: pairs as git's environment, GIT_CONFIG_COUNT their number and
// each one's index its place in pairs.
func configEnv(pairs []configPair) []string {
	env := []string{"GIT_CONFIG_COUNT=" + strconv.Itoa(len(pairs))}
	for i, p := range pairs {
		env = append(env, fmt.Sprintf("GIT_CONFIG_KEY_%d=%s", i, p.key), fmt.Sprintf("GIT_CONFIG_VALUE_%d=%s", i, p.value))
	}
	return env
}

// settingInArgs: an error when args give git one of the settings
// (basePairs, syncPairs) before its command, with -c or --config-env,
// which git takes over GIT_CONFIG_COUNT: a call can't turn a hook back on
// or name one of its own.
// Each -c and --config-env among git's options counts, wherever it stands
// (gitValueOptions' values are skipped, not read as the command), and
// none may give a key that would set one from elsewhere (settingIn).
func settingInArgs(args []string) error {
	for i := 0; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		kv, ok := strings.CutPrefix(args[i], "--config-env=")
		switch {
		case args[i] == "-c" || args[i] == "--config-env":
			if i++; i == len(args) {
				return nil
			}
			kv, ok = args[i], true
		case slices.Contains(gitValueOptions, args[i]):
			i++
		}
		if !ok {
			continue
		}
		if key := settingIn(kv); key != "" {
			return fmt.Errorf("git %s: %s gives Zonewiki's settings, not a call's", args[i], key)
		}
	}
	return nil
}

// gitValueOptions: git's own options (before its command) whose value is
// the next argument, as git 2.56 takes them.
var gitValueOptions = []string{"-C", "--git-dir", "--work-tree", "--namespace", "--attr-source"}

// argsSections: the config sections a call's -c can't name: include and
// includeIf load another file, whose settings git takes over
// GIT_CONFIG_COUNT, and hook names a config-based hook (its command, its
// event) or turns one back on.
var argsSections = []string{"include", "includeif", "hook"}

// settingIn: the key of a -c or --config-env value (key=value) when it is
// one of the settings or in one of argsSections, or an alias git reads
// options from (its own -c): one that isn't a shell command (!...), the
// call's own code. Else "".
func settingIn(kv string) string {
	key, value, _ := strings.Cut(kv, "=")
	section, _, _ := strings.Cut(key, ".")
	if slices.Contains(argsSections, strings.ToLower(section)) ||
		strings.EqualFold(section, "alias") && !strings.HasPrefix(value, "!") {
		return key
	}
	for _, p := range append(slices.Clone(basePairs), syncPairs...) {
		if strings.EqualFold(key, p.key) {
			return p.key
		}
	}
	return ""
}

// withoutRepoVars: env without the variables git takes as local to a
// repository, as `git rev-parse --local-env-vars` lists them (the same on
// git 2.43 and 2.56), and the GIT_CONFIG_KEY_n and GIT_CONFIG_VALUE_n that
// go with GIT_CONFIG_COUNT. And without GIT_PROTOCOL, which a client hands
// a git serving it, never Zonewiki's own. GIT_CONFIG_GLOBAL,
// GIT_CONFIG_SYSTEM and GIT_CONFIG_NOSYSTEM aren't among them and stay.
func withoutRepoVars(env []string) []string {
	local := []string{"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS",
		"GIT_CONFIG_COUNT", "GIT_OBJECT_DIRECTORY", "GIT_DIR", "GIT_WORK_TREE", "GIT_IMPLICIT_WORK_TREE",
		"GIT_GRAFT_FILE", "GIT_INDEX_FILE", "GIT_NO_REPLACE_OBJECTS", "GIT_REPLACE_REF_BASE", "GIT_PREFIX",
		"GIT_SHALLOW_FILE", "GIT_COMMON_DIR", "GIT_PROTOCOL"}
	return slices.DeleteFunc(slices.Clone(env), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(local, name) ||
			strings.HasPrefix(name, "GIT_CONFIG_KEY_") || strings.HasPrefix(name, "GIT_CONFIG_VALUE_")
	})
}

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

// SyncWhole: all of the repository's own folder on disk, where r syncs
// (atomicfile.SyncTree): git syncs only packs, and no folder. For a
// repository made or added to in place, before it is taken as the wiki's.
func (r Repo) SyncWhole() error {
	if !r.Sync {
		return nil
	}
	return atomicfile.SyncTree(filepath.Join(r.Dir, ".git"))
}

// gcExpires: how old another git's gc.pid or maintenance.lock is before it
// counts as left behind: git gc's own time.
const gcExpires = 12 * time.Hour

// gcRuns: an error, which names the file, while another git's gc or
// maintenance runs in the repository: by the gc.pid of a git gc, or the
// lock of a git maintenance run, which git starts by itself after a commit
// by hand, and which writes no gc.pid (Zonewiki's own git calls start none:
// baseEnv).
func (r Repo) gcRuns() error {
	for _, name := range []string{"gc.pid", "objects/maintenance.lock"} {
		if err := r.gcHolds(name); err != nil {
			return err
		}
	}
	return nil
}

// gcHolds: gcRuns by one file, name in the repository's .git, as git gc
// itself goes by its gc.pid: one there and not older than gcExpires, whatever
// process it names, which may be a container's or another machine's. One of a
// time to come counts too, as for git, however far: a gc may run whose clock
// is ahead of this one, or was until it was set back, and packs dropped beside
// it can cost the history; a file left behind costs only the pruning and the
// joins till someone removes it. One that can't be looked at is an error as
// well, never "nobody runs".
func (r Repo) gcHolds(name string) error {
	path := filepath.Join(r.Dir, ".git", name)
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("whether a git gc or maintenance runs can't be told: %w", err)
	}
	age := time.Since(info.ModTime())
	if age > gcExpires {
		return nil
	}
	if age < -time.Minute {
		return fmt.Errorf("a git gc or maintenance may run: %s is dated in the future (%s); if none runs, remove it", path, info.ModTime().Format(time.RFC3339))
	}
	return fmt.Errorf("a git gc or maintenance runs, or was stopped less than %s ago (%s)", gcExpires, path)
}

// ErrLeftAlone: the repository is one Zonewiki leaves alone (LeftAlone).
var ErrLeftAlone = errors.New("the repository is left to its owner")

// LeftAlone: ErrLeftAlone, with why, where Zonewiki packs, joins, prunes and
// removes nothing in the repository: a .git that is a file (a linked
// worktree's, a submodule's) or a link names one that belongs to a person,
// whose own git gc sees to it, as adopt takes none either; and where
// extensions.preciousObjects is set its owner forbids git to remove objects,
// as others may borrow them, which git's own prune and repack -d heed, but
// not the repack without -d and the removals (Drop) of Zonewiki's. git goes by
// .git/config alone for it, so a true counts wherever it stands, whatever an
// included file or config.worktree says after it. Zonewiki's commits go there
// all the same. Another error where it can't be told; nil for any other.
func (r Repo) LeftAlone() error {
	git, err := os.Lstat(filepath.Join(r.Dir, ".git"))
	if err != nil {
		return fmt.Errorf("whether the repository is left to its owner can't be told: %w", err)
	}
	if !git.IsDir() {
		return fmt.Errorf("%w: its .git is a file or a link that names it", ErrLeftAlone)
	}
	// With a false of the call's own an answer always comes with code 0: no
	// other is "not set". With a warning it is none: git passes over
	// .git/config where that names an extension it doesn't know.
	res := quiet(r.Run(context.Background(), Call{Timeout: time.Minute}, "-c", "extensions.preciousObjects=false", "config", "--type=bool", "--get-all", "extensions.preciousObjects"))
	switch precious := strings.Fields(res.Stdout); {
	case res.Code == 0 && slices.Contains(precious, "true"):
		return fmt.Errorf("%w: it has extensions.preciousObjects, so no object may be removed", ErrLeftAlone)
	case res.Code != 0 || len(precious) == 0:
		return fmt.Errorf("whether objects may be removed (extensions.preciousObjects) can't be told: %s", strings.TrimSpace(res.Stderr))
	}
	return nil
}

// mayRemove: an error where nothing may be removed from the repository now:
// it is left alone (LeftAlone), or another git's gc runs (gcRuns).
func (r Repo) mayRemove() error {
	if err := r.LeftAlone(); err != nil {
		return err
	}
	return r.gcRuns()
}

// packsStay: an error where an object that is packed may be so only in a
// pack that another git takes away again, so that its loose copy has to
// stay (Prune): where nothing may be removed (mayRemove), and beside a pack
// that has an index but not its name yet (a repack's .tmp-<pid>-pack-<hash>,
// which git reads as any other, and which goes with a repack that fails).
// That one whatever its age: one a killed git left may be removed by hand,
// and stays until a join takes its objects into its own pack. The folder is
// looked at last: a repack begun since the look for a gc shows there.
func (r Repo) packsStay() error {
	if err := r.mayRemove(); err != nil {
		return err
	}
	names, err := r.packFiles()
	if err != nil {
		return err
	}
	for _, name := range names {
		if strings.HasSuffix(name, ".idx") && !packNamed(name) {
			return fmt.Errorf("another git is writing a pack, or was stopped before it was done (%s)", filepath.Join(r.packDir(), name))
		}
	}
	return nil
}

// packNamed: whether a file in the packs' folder has a finished pack's name,
// which git gives it last: pack-<hash>, or loose-<hash> from the
// loose-objects task of git's maintenance.
func packNamed(name string) bool {
	return strings.HasPrefix(name, "pack-") || strings.HasPrefix(name, "loose-")
}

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

// quiet: res, failed (code 1) when git said anything on stderr though it
// exited 0: a warning before a removal stops it.
func quiet(res Result) Result {
	if res.Code == 0 && strings.TrimSpace(res.Stderr) != "" {
		res.Code = 1
	}
	return res
}

// NoDeltaAttributes: lines for the repository's .git/info/attributes that
// keep git from looking for differences between the files under each of
// folders (glob patterns of folders: "_assets", "private/*/_assets"):
// uploads, images and PDFs, which have none worth finding. With 300 MB of
// them a Join took 15 s, and 0.6 s with these lines, for the same size.
func NoDeltaAttributes(folders ...string) []string {
	out := make([]string, len(folders))
	for i, f := range folders {
		out[i] = f + "/** -delta"
	}
	return out
}

// AsStoredAttributes: the line for the repository's .git/info/attributes
// that has git store each file as it is on disk, and write it out as it is
// stored, whatever a .gitattributes in the files says: no filter driver, no
// other encoding, no line ends changed (core.autocrlf's neither), no $Id$
// filled in. It wins over every .gitattributes, their macros and the
// attributes of the host's own config. -working-tree-encoding would be an
// error of git's, so that one is unset with "!".
const AsStoredAttributes = "* -filter !working-tree-encoding -text !eol -ident"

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

// packsMany: with no more packs than this nothing is joined (TimeToJoin):
// a few packs cost nothing, and a young repository joins as it did when
// this number alone decided. packsMost: more are joined whatever they weigh
// (git's own limit, gc.autoPackLimit, is 50 too).
const (
	packsMany = 4
	packsMost = 50
)

// Repo is a repository's working tree.
type Repo struct {
	Dir string
	// Env: what every call in this repository adds to git's environment,
	// before a call's own (the wiki's timezone, TZ).
	Env []string
	// Sync: git syncs the packs it writes (core.fsync: syncPairs) before
	// it says it is done, as ZONE_SYNC asks (Config.Sync), and a whole
	// repository or its packs' folder can be (SyncWhole, SyncPacks).
	// Through the environment, never the repository's config, which the
	// user may share with their own git.
	Sync bool
	// syncRefs: git syncs its loose objects and refs too: for the branch
	// a repair puts back (historyMend.goBack). As it does, with Sync, in
	// each repository that isn't of the plain layout.
	syncRefs bool
	// Find: git looks for the repository itself, as it does by default:
	// from Dir up through the folders above it. Without it every call
	// names Dir's own (GIT_DIR=<Dir>/.git, GIT_WORK_TREE=<Dir>, Dir made
	// absolute), and a .git git can't read there (a garbage HEAD, an empty
	// folder) is git's "not a git repository": looking further up, git took
	// a repository around Dir for Dir's, and a wiki's reads came from it and
	// its commits and config went to it. Even a ceiling
	// (GIT_CEILING_DIRECTORIES) didn't stop that for a relative Dir, which
	// git ignores in it, or one with a ':' in its path, where git splits
	// it. For a call about another repository than Dir's own (the one a
	// folder lies in: the start's OuterRepo), one that makes it (a clone),
	// or one that names it itself (--git-dir) and asks what git makes of
	// it alone.
	Find bool
}

// env: the environment of a call in r: baseEnv, r's repository named
// (unless r is to Find it), r.Env and the call's own, a later one of a name
// winning (os/exec), and last the settings (basePairs, and syncPairs or
// syncRefPairs when r syncs), so that no Env drops one (GIT_CONFIG_COUNT=0) or puts another in
// its place. An error when Dir can't be made absolute (no working
// directory).
func (r Repo) env(call Call) ([]string, error) {
	env := slices.Clone(baseEnv)
	if !r.Find {
		dir, err := filepath.Abs(r.Dir)
		if err != nil {
			return nil, err
		}
		env = append(env, "GIT_DIR="+filepath.Join(dir, ".git"), "GIT_WORK_TREE="+dir)
	}
	env = append(append(env, r.Env...), call.Env...)
	env = slices.DeleteFunc(env, func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_CONFIG_PARAMETERS=") || strings.HasPrefix(kv, "GIT_DEFAULT_REF_FORMAT=")
	})
	pairs := basePairs
	switch {
	case r.syncRefs || r.Sync && !r.plain():
		pairs = append(slices.Clone(basePairs), syncRefPairs...)
	case r.Sync:
		pairs = append(slices.Clone(basePairs), syncPairs...)
	}
	return append(env, configEnv(pairs)...), nil
}

// Result: how a call ended. Code is git's exit code, TimedOut when it ran
// out of time or its context ended, 1 when it couldn't start.
type Result struct {
	Code           int
	Stdout, Stderr string
}

// Call: how a call runs: at most Timeout, with Input on git's stdin and
// Env after git's own environment (GIT_INDEX_FILE=…).
type Call struct {
	Timeout time.Duration
	Input   string
	Env     []string
}

// Run runs git with args in the repository. A git that can't start, runs
// out of time or is stopped with ctx counts as failed, like one that exits
// non-zero. Line ends in its output are "\n".
func (r Repo) Run(ctx context.Context, call Call, args ...string) Result {
	ctx, cancel := context.WithTimeout(ctx, call.Timeout)
	defer cancel()
	env, err := r.env(call)
	if err == nil {
		err = settingInArgs(args)
	}
	if err != nil {
		return Result{1, "", err.Error()}
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = r.Dir, env
	stopTogether(cmd)
	if call.Input != "" {
		cmd.Stdin = strings.NewReader(call.Input)
	}
	// A process git started (a hook, an alias) may hold its output open
	// after git is killed: stop waiting for it soon after.
	cmd.WaitDelay = time.Second
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err = cmd.Run()
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return Result{TimedOut, "", fmt.Sprintf("git timed out after %ds", int(call.Timeout.Seconds()))}
	case context.Canceled:
		return Result{TimedOut, "", "git was stopped: the request ended"}
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return Result{1, "", err.Error()}
	}
	return Result{code, newlines(stdout.String()), newlines(stderr.String())}
}

// Stream runs git as Run does, but hands its output to read as it comes
// instead of keeping it: for an answer too long to hold (the history from
// its start). When read returns true it has what it wanted, and git is
// stopped, which is no failure; Stdout is empty either way.
func (r Repo) Stream(ctx context.Context, call Call, read func(io.Reader) bool, args ...string) Result {
	ctx, cancel := context.WithTimeout(ctx, call.Timeout)
	defer cancel()
	env, err := r.env(call)
	if err == nil {
		err = settingInArgs(args)
	}
	if err != nil {
		return Result{1, "", err.Error()}
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir, cmd.Env = r.Dir, env
	stopTogether(cmd)
	if call.Input != "" {
		cmd.Stdin = strings.NewReader(call.Input)
	}
	cmd.WaitDelay = time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err == nil {
		err = cmd.Start()
	}
	if err != nil {
		return Result{1, "", err.Error()}
	}
	enough := read(out)
	if enough {
		_ = cmd.Cancel()
	} else {
		_, _ = io.Copy(io.Discard, out) // what read left, so that git ends
	}
	err = cmd.Wait()
	switch ctx.Err() {
	case context.DeadlineExceeded:
		return Result{TimedOut, "", fmt.Sprintf("git timed out after %ds", int(call.Timeout.Seconds()))}
	case context.Canceled:
		return Result{TimedOut, "", "git was stopped: the request ended"}
	}
	if enough {
		return Result{0, "", newlines(stderr.String())}
	}
	code := 0
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		code = exit.ExitCode()
	} else if err != nil {
		return Result{1, "", err.Error()}
	}
	return Result{code, "", newlines(stderr.String())}
}

// newlines: s with "\n" for every line end.
func newlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	return strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n")
}
