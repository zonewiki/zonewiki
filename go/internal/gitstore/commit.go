// What a Land does once its files are in place: the folders synced, the
// rels committed together as the Landing's user (git add, diff, commit),
// the drafts forgotten and the hook called, all under the commit lock
// (landPlaced); and the same for files written above the store
// (LandPaths: store.Landing's Paths, until B6.3 moves their last writer).

package gitstore

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

// Git: git run in the wiki's repository, as the wiki's store runs it:
// RunGitPaths with a pathspec that may be long, RunGitShares for a
// command that takes it only as arguments.
type Git interface {
	RunGit(args ...string) gitrepo.Result
	RunGitPaths(paths []string, args ...string) gitrepo.Result
	RunGitShares(paths []string, args ...string) gitrepo.Result
	RunGitEnv(timeout time.Duration, input string, env []string, args ...string) gitrepo.Result
}

// checkIgnoreTimeout: git check-ignore's time limit (as history.GitTimeout).
const checkIgnoreTimeout = 60 * time.Second

// LandPaths: rels, written above the store under root, landed as l's
// under the commit lock, as landPlaced lands a Land's. An error (a step's
// stop, a sync, git): the files stay as written, uncommitted, l.User's
// drafts (since a draft's own time where one is noted); one of files that
// changed before the commit is a storage.ErrPutBack, and an ErrChanged, one
// of files not synced, or that can't be looked at then, a storage.ErrUnsure.
func LandPaths(o *Options, root string, l storage.Landing, rels []string) (storage.Landed, error) {
	if err := o.landable(context.Background()); err != nil {
		return storage.Landed{}, err
	}
	l.Also = rels // all on disk already, as a Land's Also: a failed commit keeps their drafts' times
	lock := o.lock()
	lock.Lock()
	defer lock.Unlock()
	d, err := landPlaced(o, storage.NameRules{}, root, l, rels, nil, nil) // the wiki's folder: its top
	if errors.Is(err, storage.ErrPutBack) {                               // it placed nothing itself
		return putBack(err, nil, nil)
	}
	return d, err
}

// landPlaced: Land's steps once its writes are placed, under the commit
// lock: synced with the saved note's line (synced), its step commit,
// committed (commitWaiting), told (committed). The lock is held from the line
// to the commit, so no other landing's line or commit comes between them.
// One that ends before it is known committed (or to have nothing to
// commit), also by a panic, leaves rels l.User's drafts (keepDrafts; of a
// storage.ErrPutBack l.Also alone) and
// no line; a line that can't be taken out is an error too. One whose commit
// was made without its files (errMadeWithout) keeps its line, closed with that
// commit, as a power cut may take it (noteEnded). However it fails
// before git is done, it says too where its files don't lie as placed or can't
// be looked at (failedStill), or a caller would take them for in place: so
// it would files not synced, a storage.ErrUnsure however they lie (unsynced);
// without git they are looked at once, as no commit does. disturbed (nil:
// l placed nothing) is syncDue's and stillLies'.
func landPlaced(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, before map[string]draftBefore, disturbed func() (changed []string, unseen []unseenFile)) (d storage.Landed, err error) {
	var note *savedNote
	good := false
	defer func() {
		if !good {
			if errors.Is(err, storage.ErrPutBack) {
				err = o.handSynced(root, rels, err)
				rels = l.Also // what l placed there still is Land's to note
			}
			o.keepDrafts(root, l, rels, before)
			if !errors.Is(err, errMadeWithout) {
				err = errors.Join(err, note.cutBack())
			}
		}
	}()
	still := stillLies(root, l, disturbed) // before the sync, which may take long
	if note, err = synced(o, root, l, rels); err != nil {
		return d, unsynced(failedStill(err, still))
	}
	if o.Git == nil {
		own := l
		own.Also = nil // what l placed alone
		if err = stillLies(root, own, disturbed)(); err != nil {
			return d, err
		}
		good = true
		d = storage.Landed{Tells: !l.Quiet, Changed: rels}
		o.tellLanded(l, d)
		return d, nil
	}
	if err = o.step(storage.StepCommit, l); err != nil {
		return d, failedStill(err, still)
	}
	d, err = commitWaiting(o, rules, root, l, rels, still)
	if err != nil || len(d.Changed) > 0 { // one that failed may be made all the same
		o.syncDue(l, disturbed)
	}
	good = err == nil
	o.noteEnded(note, d, err)
	if err != nil {
		return storage.Landed{}, err
	}
	if d.Parent == parentUnknown {
		d.Parent = ""
	}
	committed(o, l, rels, d)
	if l.Keep && len(d.Changed) > 0 {
		return d, o.syncKept()
	}
	return d, nil
}

// noteEnded: the landing's line closed with d and NoteClosed told, where err,
// the commit's, is nil or says that d was made all the same (errMadeWithout):
// a power cut may take that commit too, and the line says what it was made on.
func (o *Options) noteEnded(note *savedNote, d storage.Landed, err error) {
	if err != nil && !errors.Is(err, errMadeWithout) {
		return
	}
	if note.close(d) && o.NoteClosed != nil {
		o.NoteClosed()
	}
}

// unsynced: err, of files whose sync failed, wherever in it (synced: what comes
// after the failure isn't synced), as a storage.ErrUnsure: a power cut may
// take their names. One that says so already, or that they were changed
// (storage.ErrPutBack), as it is.
func unsynced(err error) error {
	if errors.Is(err, storage.ErrPutBack) || errors.Is(err, storage.ErrUnsure) {
		return err
	}
	return fmt.Errorf("%w: %w", storage.ErrUnsure, err)
}

// handSynced: err, a storage.ErrPutBack of rels, once what a hand left there is
// on disk: the files' texts, then the folders that name them, so that a power
// cut after the answer doesn't bring the refused text back. One that comes
// before the sync still may. A sync that fails is said in err, which
// refuses all the same (its cause as text alone: no caller is to take
// the refusal for it).
func (o *Options) handSynced(root string, rels []string, err error) error {
	if !o.Sync {
		return err
	}
	failed := atomicfile.SyncDirsAndFiles(root, regularFiles(root, rels))
	if failed = errors.Join(failed, atomicfile.SyncDirs(root, pathsOf(root, rels)...)); failed != nil {
		return fmt.Errorf("%w; as they lie now not synced, so a power cut may bring the refused text back: %v", err, failed)
	}
	return err
}

// pathsOf: rels' paths under root.
func pathsOf(root string, rels []string) []string {
	paths := make([]string, len(rels))
	for i, rel := range rels {
		paths[i] = filepath.Join(root, filepath.FromSlash(rel))
	}
	return paths
}

// regularFiles: the paths of those of rels that are regular files: none that
// can't be looked at, nor a pipe, whose opening would wait.
func regularFiles(root string, rels []string) []string {
	var files []string
	for _, file := range pathsOf(root, rels) {
		if st, err := os.Lstat(file); err == nil && st.Mode().IsRegular() {
			files = append(files, file)
		}
	}
	return files
}

// syncDue notes (KeptUnsynced) that l's commit is to be on disk before a
// write is placed, where it may hold a text that isn't l's own: l takes in
// what lay there (Also), or Keeps one, or what it placed was disturbed (an
// edit by hand that came before git read the file) or can't be looked at. Such a text may be old,
// and the write after l finds it committed. Asked once git is done, so no
// edit it took in is missed; one after it costs a sync nobody needed. Not
// for a landing of its own writes alone that lie as it placed them.
func (o *Options) syncDue(l storage.Landing, disturbed func() (changed []string, unseen []unseenFile)) {
	due := l.Keep || len(l.Also) > 0
	if !due && disturbed != nil {
		changed, unseen := disturbed()
		due = len(changed)+len(unseen) > 0
	}
	if due {
		o.syncNext()
	}
}

// syncNext: the next Land with writes syncs the repository before it places
// any (KeptUnsynced): what is written over may be in a person's commit
// alone, which their git need not have synced.
func (o *Options) syncNext() {
	if o.Sync && o.KeptUnsynced != nil {
		*o.KeptUnsynced = true
	}
}

// syncKept: the repository whole on disk, for a landing that Keeps a text
// or one after a commit that is due (syncDue), under the commit lock: no git
// of Zonewiki's removes anything there meanwhile. An error: not known to be,
// noted (KeptUnsynced).
func (o *Options) syncKept() error {
	if !o.Sync {
		return nil
	}
	err := errors.New("nothing to sync it with")
	if o.SyncWhole != nil {
		err = o.SyncWhole()
	}
	if o.KeptUnsynced != nil {
		*o.KeptUnsynced = err != nil
	}
	if err != nil {
		return fmt.Errorf("the repository isn't known to be on disk: %w", err)
	}
	return nil
}

// keptSynced: before a Land places l's writes: syncKept where it is due
// (syncDue) or failed last, as the text committed then counts as committed
// and nobody keeps it anew. A landing that places nothing writes over none,
// so many of them (Commit all, a file each) cost one sync, the next write's.
func (o *Options) keptSynced(l storage.Landing) error {
	if len(l.Writes) == 0 || o.KeptUnsynced == nil || !*o.KeptUnsynced {
		return nil
	}
	return o.syncKept()
}

// synced: the hook's step sync, then (where o.Sync) the landing's line in
// the saved note, and synced side by side the note, rels' folders and the
// files of l.Also, which are in place already, by whatever hand: git syncs
// no text, and the texts l's own writes put are synced before they are
// placed (stage). The disk's error names the one that failed. The note is
// handed back with an error too.
func synced(o *Options, root string, l storage.Landing, rels []string) (*savedNote, error) {
	if err := o.step(storage.StepSync, l); err != nil || !o.Sync {
		return nil, err
	}
	note, err := noteSaved(o, root, rels)
	if err != nil {
		return note, fmt.Errorf("commit %q: the saved note not written: %w", l.Message, err)
	}
	files := regularFiles(root, l.Also) // commitCandidates says of one that can't be looked at
	if err := note.syncWith(root, files, pathsOf(root, rels)); err != nil {
		return note, fmt.Errorf("commit %q: not synced: %w", l.Message, err)
	}
	return note, nil
}

// commitRels: rels committed as l.User's (o.Author), under the commit
// lock (held: another's add between this add and its commit would go into
// this commit); nothing to commit is no error and no version. Of files
// l wrote, or Keeps for a write over them, a person's commit may have taken
// them in then, so it is synced next (syncNext; an unchanged save too, as
// nothing tells the two apart), but where git ignores them all. Not of a
// landing of Also alone without Keep, as an unchanged Done is one. Of a
// commit git refused a second look (toCommit) says what is left: fewer
// files, a person's commit took the others in after the first look, as they
// lie, and what is left is committed (git refuses a path it no longer has,
// as a move's old name). Where no fewer are (a hook refused) or the look
// fails, the refusal stands; of files put back meanwhile commitWaiting says
// so. A commit made is one of l's only where it holds each file as staged
// (holds), asked of git where the files no longer lie as l left them
// (still), so a landing nobody disturbed asks nothing; one that isn't is
// handed back with errMadeWithout, for the saved note.
func commitRels(o *Options, rules storage.NameRules, root string, l storage.Landing, rels []string, still func() error) (storage.Landed, error) {
	staged, err := toCommit(o.Git, rules, root, l.Message, rels, still)
	if err != nil {
		return storage.Landed{}, err
	}
	if (len(l.Writes) > 0 || l.Keep) && staged != nil && len(staged) == 0 {
		o.syncNext()
	}
	for len(staged) > 0 {
		d, err := commitChanged(o, l, slices.Sorted(maps.Keys(staged)))
		if err == nil {
			err = madeWith(o.Git, d.Version, staged, still)
		}
		if _, refused := err.(refusedError); !refused {
			return d, err
		}
		left, unseen := toCommit(o.Git, rules, root, l.Message, rels, still)
		if unseen != nil || len(left) >= len(staged) {
			return d, err
		}
		o.syncNext()
		staged = left
	}
	return storage.Landed{}, nil
}

// madeWith: nil where the commit version, just made, has the files of staged
// (holds), asked only where they no longer lie as l left them (still); else a
// storage.ErrPutBack with errMadeWithout.
func madeWith(git Git, version storage.Version, staged map[string]string, still func() error) error {
	back := still()
	if back == nil || holds(git, version, staged) {
		return nil
	}
	if !errors.Is(back, storage.ErrPutBack) { // one that can't be looked at: the commit says it was changed
		back = fmt.Errorf("%w: %v", storage.ErrPutBack, back)
	}
	return fmt.Errorf("%w; the commit %q was %w", back, version, errMadeWithout)
}

// errMadeWithout: beside storage.ErrPutBack where git made the commit all the same.
var errMadeWithout = errors.New("made, but it doesn't hold them all, or that can't be told")

// holds: the commit version has each file of staged as it was staged. git commit
// reads the files anew, so one put back or edited after still's look isn't in it
// as it was. False where git can't say.
func holds(git Git, version storage.Version, staged map[string]string) bool {
	r := git.RunGitShares(slices.Sorted(maps.Keys(staged)), "--literal-pathspecs", "ls-tree", "-z", string(version))
	if r.Code != 0 {
		return false
	}
	has := map[string]string{}
	for _, entry := range strings.Split(r.Stdout, "\x00") {
		as, f, _ := strings.Cut(entry, "\t")
		if is := strings.Fields(as); len(is) == 3 { // mode, type, id
			has[f] = is[0] + " " + is[2]
		}
	}
	for f, as := range staged {
		if has[f] != as {
			return false
		}
	}
	return true
}

// toCommit: those of rels to commit, staged as they lie (stageCandidates); none
// when the newest version has them all so, nil where git ignores them all. An error where git passed over one
// (passedOver). still, asked once git has read the files,
// also where nothing is to commit: its error ends it.
func toCommit(git Git, rules storage.NameRules, root, message string, rels []string, still func() error) (staged map[string]string, err error) {
	c, err := commitCandidates(git, rules, root, message, rels)
	if err == nil {
		staged, err = stageCandidates(git, message, c)
	}
	if err == nil {
		err = passedOver(git, root, message, slices.Concat(c.plain, c.ruled), staged)
	}
	if err == nil {
		err = still()
	}
	return staged, err
}

// committed: what follows l's commit d: the drafts of rels forgotten and the
// hook called (also for a commit git didn't name: Version ""), no hook where
// nothing was committed.
func committed(o *Options, l storage.Landing, rels []string, d storage.Landed) {
	if o.Drafts != nil {
		o.Drafts.ForgetDrafts(rels...)
	}
	if len(d.Changed) > 0 { // a commit made, named or not
		o.tellLanded(l, d)
	}
}

// tellLanded: the hook called with l, landed as d, where there is one.
func (o *Options) tellLanded(l storage.Landing, d storage.Landed) {
	if o.Hooks.Landed != nil {
		o.Hooks.Landed(l, d)
	}
}

// candidates: the rels a commit may take, by how each is staged: plain by
// git add; ruled, which a .gitignore names (the file or a folder above it)
// and git tracks all the same, as a tracked file (git add refuses one in an
// ignored folder, a removal there too); lost, gone from the index too
// (tracked), staged already.
type candidates struct{ plain, ruled, lost []string }

// commitCandidates: those of rels (under root; "." the whole wiki) a
// commit may take: those on disk, less what .gitignore names and git
// doesn't track, and those gone that git has (a deletion). An error where
// one can't be looked at, or git ls-files, diff or check-ignore fails: a
// file or a deletion that can't be told is never "nothing to commit".
func commitCandidates(git Git, rules storage.NameRules, root, message string, rels []string) (c candidates, err error) {
	var there, missing []string
	for _, rel := range rels {
		if rel != "." && !rules.CleanRel(rel) { // ".": the whole wiki
			return c, fmt.Errorf("commit %q: %s is outside the wiki", message, rel)
		}
		switch _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); {
		case err == nil:
			there = append(there, rel)
		case notThere(err):
			missing = append(missing, rel)
		default:
			return c, fmt.Errorf("commit %q: %w", message, err)
		}
	}
	gone, lost, err := tracked(git, message, missing)
	if err != nil {
		return c, err
	}
	plain, byRule, err := namedByIgnore(git, message, append(there, gone...), "--no-index")
	if err != nil {
		return c, err
	}
	ruled, out, err := inIndex(git, message, byRule)
	if err == nil { // for its error alone, which --no-index leaves out: one in a submodule isn't ignored
		_, _, err = namedByIgnore(git, message, out)
	}
	return candidates{plain, ruled, lost}, err
}

// Ignored: those of rels (files of git's repository, there or not) that no
// version takes: git ignores them and doesn't track them, so their commit
// leaves them out without an error (commitCandidates). what: whose question
// it is, for the error where git can't say.
func Ignored(git Git, what string, rels []string) ([]string, error) {
	_, byRule, err := namedByIgnore(git, what, rels, "--no-index")
	if err != nil {
		return nil, err
	}
	_, out, err := inIndex(git, what, byRule)
	if err == nil { // for its error alone, as commitCandidates
		_, _, err = namedByIgnore(git, what, out)
	}
	return out, err
}

// namedByIgnore: which of rels a .gitignore names (ruled; with --no-index in
// how, tracked ones too), and the rest; "." is never named: git add takes it
// under any rule.
func namedByIgnore(git Git, message string, rels []string, how ...string) (rest, ruled []string, err error) {
	if len(rels) == 0 {
		return nil, nil, nil
	}
	// check-ignore refuses literal pathspecs, and reads a leading ':' as
	// magic: "./" before each name.
	r := git.RunGitEnv(checkIgnoreTimeout, "./"+strings.Join(rels, "\x00./")+"\x00", []string{"GIT_LITERAL_PATHSPECS=0"},
		append([]string{"check-ignore", "-z", "--stdin"}, how...)...)
	if r.Code > 1 {
		return nil, nil, commitFailed(message, "check-ignore", r)
	}
	names := map[string]bool{}
	for _, f := range strings.Split(r.Stdout, "\x00") {
		names[strings.TrimPrefix(f, "./")] = true
	}
	for _, rel := range rels {
		if rel != "." && names[rel] {
			ruled = append(ruled, rel)
		} else {
			rest = append(rest, rel)
		}
	}
	return rest, ruled, nil
}

// tracked: those of missing that git has (a deletion: a file, or a
// folder's files), in its index (has) or, gone from there, only in the
// newest version (lost: a power cut kept the index and took the commit; a
// branch without a commit has none); an error where git fails.
func tracked(git Git, message string, missing []string) (has, lost []string, err error) {
	has, rest, err := inIndex(git, message, missing)
	if err == nil {
		lost, _, err = named(git, message, rest, "diff", "--cached", "--no-renames", "--diff-filter=D", "--name-only", "-z")
	}
	if err != nil {
		return nil, nil, err
	}
	return has, lost, nil
}

// inIndex: those of rels git tracks (named), and the rest.
func inIndex(git Git, message string, rels []string) (has, rest []string, err error) {
	return named(git, message, rels, "ls-files", "-z")
}

// named: those of rels git's answer to args names, as a file or a folder of
// one, and the rest; nothing asked for none.
func named(git Git, message string, rels []string, args ...string) (has, rest []string, err error) {
	if len(rels) == 0 {
		return nil, nil, nil
	}
	r := git.RunGitShares(rels, append([]string{"--literal-pathspecs"}, args...)...)
	if r.Code != 0 {
		return nil, nil, commitFailed(message, args[0], r)
	}
	names := map[string]bool{} // the files and their folders
	for _, f := range strings.Split(r.Stdout, "\x00") {
		for ; f != "" && f != "." && !names[f]; f = path.Dir(f) {
			names[f] = true
		}
	}
	for _, rel := range rels {
		if names[rel] {
			has = append(has, rel)
		} else {
			rest = append(rest, rel)
		}
	}
	return has, rest, nil
}

// commitFailed: git's what for message failed, as r says; a lockMetError
// where another git held the index.
func commitFailed(message, what string, r gitrepo.Result) error {
	err := fmt.Errorf("git %s for %q failed: %s", what, message, strings.TrimSpace(r.Stderr+" "+r.Stdout))
	if metLock(r) {
		return lockMetError{err}
	}
	return err
}

// stageCandidates stages c's plain and ruled (git add -u: tracked files
// alone, so an ignored one untracked meanwhile is an error, never taken) and
// says which of c changed: the commit's paths, each with its mode and blob as
// staged ("" for a removal), none when the files are as committed, nil where c
// has none.
func stageCandidates(git Git, message string, c candidates) (map[string]string, error) {
	all := slices.Concat(c.plain, c.ruled, c.lost)
	if len(all) == 0 {
		return nil, nil
	}
	for _, part := range []struct {
		rels []string
		how  string
	}{{c.plain, "-A"}, {c.ruled, "-u"}} {
		if len(part.rels) == 0 { // no pathspec would be every file
			continue
		}
		if r := git.RunGitPaths(part.rels, "--literal-pathspecs", "add", part.how); r.Code != 0 {
			return nil, commitFailed(message, "add", r)
		}
	}
	r := git.RunGitShares(all, "--literal-pathspecs", "diff", "--cached", "--no-renames", "--raw", "--no-abbrev", "-z")
	if r.Code != 0 {
		return nil, commitFailed(message, "diff", r)
	}
	staged := map[string]string{}
	parts := strings.Split(r.Stdout, "\x00") // ":mode mode id id status", path, …
	for i := 0; i+1 < len(parts); i += 2 {
		as := strings.Fields(parts[i])
		if len(as) != 5 {
			return nil, fmt.Errorf("git diff for %q answered %q", message, parts[i])
		}
		staged[parts[i+1]] = as[1] + " " + as[3]
		if as[4] == "D" {
			staged[parts[i+1]] = ""
		}
	}
	return staged, nil
}

// passedOver: an error for a file of rels that git add left out of staged and
// said nothing of, though no commit has it as it lies: one in a git repository
// of its own inside this one, or a marked one (listed) that isn't as in the
// index, or is gone. nil, and nothing asked, where staged has every file.
func passedOver(git Git, root, message string, rels []string, staged map[string]string) error {
	var there, left []string // left: there, and those gone
	for _, rel := range rels {
		if _, is := staged[rel]; is {
			continue
		}
		if len(regularFiles(root, []string{rel})) > 0 {
			there, left = append(there, rel), append(left, rel)
		} else if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel))); notThere(err) {
			left = append(left, rel)
		}
	}
	ids, marked, err := listed(git, message, left)
	if err != nil {
		return err
	}
	for _, rel := range there {
		if ids[rel] == "" {
			return fmt.Errorf("commit %q: git takes nothing of %s: it lies in a git repository of its own", message, rel)
		}
	}
	for _, rel := range marked {
		if slices.Contains(there, rel) {
			if same, err := lies(git, message, rel, ids[rel]); err != nil {
				return err
			} else if same {
				continue
			}
		}
		return fmt.Errorf("commit %q: %v", message, &storage.MarkedError{Rel: rel}) // its words alone: the file is written
	}
	return nil
}

// lies: whether the file rel, there, holds the blob id; an error where git
// can't read it.
func lies(git Git, message, rel, id string) (bool, error) {
	r := git.RunGitShares([]string{rel}, "hash-object")
	if r.Code != 0 {
		return false, commitFailed(message, "hash-object", r)
	}
	return strings.TrimSpace(r.Stdout) == id, nil
}

// MarkedAway: those of writes, by their index, that take away (remove or
// move) a marked file (listed): no version would say that it is gone, and what
// was saved there since the mark is in none. One git ls-files for them all; an
// error where git can't say, never read as "none". what: whose question it is,
// for that error.
func MarkedAway(git Git, what string, writes []storage.Write) ([]int, error) {
	gone := map[string]int{} // each write by the file it takes away
	for i, w := range writes {
		if w.From != "" {
			gone[w.From] = i
		} else if w.Removes() {
			gone[w.Rel] = i
		}
	}
	_, marked, err := listed(git, what, slices.Sorted(maps.Keys(gone)))
	if err != nil {
		return nil, err
	}
	var at []int
	for _, rel := range marked {
		if i, is := gone[rel]; is {
			at = append(at, i)
		}
	}
	return at, nil
}

// listed: the files of rels in git's index, each with its blob's id, and those
// marked, which git was told not to look at (git update-index
// --assume-unchanged, --skip-worktree); nothing asked for none.
func listed(git Git, message string, rels []string) (ids map[string]string, marked []string, err error) {
	if len(rels) == 0 {
		return nil, nil, nil
	}
	r := git.RunGitShares(rels, "--literal-pathspecs", "ls-files", "--stage", "-v", "-z")
	if r.Code != 0 {
		return nil, nil, commitFailed(message, "ls-files", r)
	}
	ids = map[string]string{}
	for _, entry := range strings.Split(r.Stdout, "\x00") { // "H mode id stage\tpath": S skip-worktree, a small letter assume-unchanged
		meta, rel, _ := strings.Cut(entry, "\t")
		if is := strings.Fields(meta); len(is) == 4 {
			ids[rel] = is[2]
			if is[0] == "S" || is[0] != strings.ToUpper(is[0]) {
				marked = append(marked, rel)
			}
		}
	}
	return ids, marked, nil
}

// committedRE: the commit git commit says it made ("[main 3b1b793] Update
// task"), as history.CommittedRE.
var committedRE = regexp.MustCompile(`^\[[^\]\n]* ([0-9a-f]{7,40})\]`)

// refusedError: a git commit that made none and ended with 1: it found
// nothing to commit, or a hook refused. One that died (128) or ran out of
// time may have made its commit.
type refusedError struct{ error }

func (e refusedError) Unwrap() error { return e.error }

// commitChanged commits the staged paths changed, by l's user: the
// version (its full sha) and its parent (HEAD before it, "" for the
// first), asked of git after the commit; where git can't say them, the
// version as git commit named it, its parent parentUnknown (the note's to
// say, no caller's), and nobody told. An error when git commit fails, a
// refusedError where it ended with 1.
func commitChanged(o *Options, l storage.Landing, changed []string) (storage.Landed, error) {
	args := []string{"--literal-pathspecs", "commit", "--allow-empty-message", "-m", l.Message}
	if o.Author != nil {
		if a := o.Author(l.User); a != "" {
			args = append(args, "--author", a)
		}
	}
	r := o.Git.RunGitPaths(changed, args...)
	if r.Code != 0 {
		err := commitFailed(l.Message, "commit", r)
		if r.Code == 1 {
			err = refusedError{err}
		}
		return storage.Landed{}, err
	}
	d := storage.Landed{Changed: changed, Tells: !l.Quiet}
	if m := committedRE.FindStringSubmatch(r.Stdout); m != nil {
		d.Version = storage.Version(m[1])
	}
	// Exit 0 and "sha parent", or "sha" alone for the first commit.
	log := o.Git.RunGit("log", "-1", "--format=%H %P", "HEAD")
	if f := strings.Fields(log.Stdout); log.Code == 0 && len(f) >= 1 && (d.Version == "" || strings.HasPrefix(f[0], string(d.Version))) {
		d.Version = storage.Version(f[0])
		if len(f) > 1 {
			d.Parent = storage.Version(f[1])
		}
	} else {
		d.Parent, d.Tells = parentUnknown, false
	}
	return d, nil
}
