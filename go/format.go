// zonewiki format (design-6c): a stopped wiki in format 3, one git
// repository at its root, made one repository per space (format 4,
// store.ReposFormat). Here is the command's frame: its options, the
// refusals it makes before it writes anything (6.1), --status and the
// exit codes (9). The stage is formatstage.go's; --dry-run stages, reports
// and removes the stage. The switch, its resume and --abort are
// formatswitch.go's.

package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/reformat"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

const formatUsage = `Usage: zonewiki format [--dry-run] [--rename OLD=NEW]... [--max-time DURATION] [--json]
       zonewiki format --status [--json]
       zonewiki format --abort
  make the stopped wiki in ZONE_DATA one git repository per space (format 4). Before it writes
  anything it checks the wiki and refuses, exit 3, with every reason on a line of its own:
  refused: WORD: what refuses. --dry-run checks and reports, and changes nothing. A run cut off
  in its switch is finished by the next; --abort removes a stage cut off before the switch.
  Exit: 0 formatted, already format 4, or nothing refuses a dry run; 2 usage; 3 refused;
  4 stopped before the switch (the wiki as it was); 5 stopped in the switch (run it again);
  1 anything else`

// The exit codes of zonewiki format (design-6c section 9): what a host's
// script (6z) does next is told by them.
const (
	formatExitFailed  = 1 // anything else: --status tells which of 4 or 5 it is
	formatExitUsage   = 2
	formatExitRefused = 3 // refused before any write
	formatExitStaged  = 4 // stopped before the switch: the wiki as it was
	formatExitSwitch  = 5 // stopped in the switch: no release serves the folder
)

// formatShownMax: how many files of one kind of refusal (unreadable, a
// link leaving the wiki) are named, each a line; the rest are counted.
const formatShownMax = 20

// formatSystem: what a run asks the system, each a test's to answer in
// its place (a lock that fails, a folder on another file system, a file
// root could read): formatOS's the system's own.
type formatSystem struct {
	lock      func(dir string) (*os.File, error)
	free      func(dir string) (uint64, error)
	device    func(a, b string) (bool, error)
	canWrite  func(path string) error
	readDir   func(dir string) ([]os.DirEntry, error)
	open      func(path string) (*os.File, error)
	removeAll func(path string) error
	git       func(dir string, args ...string) store.GitResult
}

// formatOS: the system's own answers: the store's and git's.
func formatOS() formatSystem {
	return formatSystem{lock: store.LockFolder, free: store.FreeBytes, device: store.SameMount, canWrite: store.CanWrite, readDir: os.ReadDir, open: os.Open, removeAll: os.RemoveAll,
		git: func(dir string, args ...string) store.GitResult {
			return transferGit(nil, gitrepo.Repo{Dir: dir}, args...)
		}}
}

// formatRun: one run of zonewiki format: what its flags asked, where it
// says things, and what its checks found. Made by formatOptions, it lives
// as long as the command.
type formatRun struct {
	dryRun, json, status, abort bool
	renames                     map[string]string // --rename, a space's name (~user/name: a private one's) to its new one
	maxTime                     time.Duration     // --max-time; 0: none (the stage stops, exit 4, once it is up)
	stdout, stderr              io.Writer
	sys                         formatSystem

	data    string
	started time.Time
	refused reformat.Refused
	format  int
	rels    []string              // the files the wiki's head will have once P1 commits what is left: tracked or untracked, not ignored, there
	bytes   int64                 // their size together
	sizes   map[string]int64      // each one's
	zone    map[string]formatSeen // .zone's files as the run found them before it read them (seeZone)
	ignored []string              // the wiki's files git ignores, outside .zone: in no space's repository, left in the archive alone
	left    []string              // the files git status says are left uncommitted (P1 commits them into the old .git)
	plan    *reformat.Plan
	// readers, readersChanged: the readers check's answer (checkReaders,
	// formatReadersSame and its kin; "" not checked) and the files whose
	// readers would change.
	readers        string
	readersChanged []formatReadersChange

	stop           *transferStop                                                 // the stage's: its git calls and writes, ended by a signal (onInterruptExit)
	sync           bool                                                          // the stage's git syncs what it writes (Config.Sync)
	atStep         func(step string) error                                       // a test's: called at each step of the stage, a stop where it returns one
	logOld         func(ask storage.LogAsk, see func(storage.Change) bool) error // the old history's Log (Store.LogKeptWhole), for the last-change table
	committedLeft  bool                                                          // P1 committed the files left uncommitted
	committingLeft atomic.Bool                                                   // P1's add and commit run, which a signal waits for (commitLeft)
	switching      atomic.Bool                                                   // the switch begins (its guard next): a signal lets it finish (onSignal)
	resuming       bool                                                          // the wiki is in format 4 with a journal: the switch is taken on (resumeMain)
}

func formatMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	r, code := formatOptions(args, printableWriter{stdout}, printableWriter{stderr})
	if r == nil {
		return code
	}
	return r.main(wk, getenv)
}

// formatOptions: the run its flags ask for, or nil and the exit code when
// the command ends here: its usage asked for (0), flags it doesn't take
// or don't go together (2).
func formatOptions(args []string, stdout, stderr io.Writer) (*formatRun, int) {
	if store.IsHelp(firstOf(args)) {
		fmt.Fprintln(stdout, formatUsage)
		return nil, 0
	}
	r := &formatRun{renames: map[string]string{}, stdout: stdout, stderr: stderr, sys: formatOS()}
	fl := flag.NewFlagSet("zonewiki format", flag.ContinueOnError)
	fl.SetOutput(stderr)
	fl.BoolVar(&r.dryRun, "dry-run", false, "check and report what a run would do, and change nothing")
	fl.BoolVar(&r.json, "json", false, "say the summary (or --status) as one JSON object")
	fl.BoolVar(&r.status, "status", false, "say the wiki's format and how far a format got: exit 0, 4 (cut off before the switch) or 5 (in it, or anything else a start refuses)")
	fl.BoolVar(&r.abort, "abort", false, "remove a format cut off before its switch: its stage and journal")
	fl.DurationVar(&r.maxTime, "max-time", 0, "stop before the switch (exit 4) where the run would take longer than `duration`")
	fl.Func("rename", "give the space `OLD` (~user/name: a private space) the name NEW: OLD=NEW, once a space", func(v string) error {
		old, to, ok := strings.Cut(v, "=")
		if !ok || old == "" {
			return errors.New("not OLD=NEW")
		}
		if _, twice := r.renames[old]; twice {
			return fmt.Errorf("%s is renamed twice", old)
		}
		r.renames[old] = to
		return nil
	})
	fl.Usage = func() { fmt.Fprintln(stderr, formatUsage); printFlags(fl) }
	if err := fl.Parse(args); err != nil {
		return nil, formatExitUsage
	}
	if fl.NArg() > 0 {
		fl.Usage()
		return nil, formatExitUsage
	}
	if why := r.usageError(); why != "" {
		fmt.Fprintf(stderr, "zonewiki format: %s\n", why)
		return nil, formatExitUsage
	}
	return r, 0
}

// usageError: what is wrong with the flags together, "" where nothing is.
func (r *formatRun) usageError() string {
	run := r.dryRun || r.maxTime != 0 || len(r.renames) > 0 // a run's flags
	switch {
	case r.status && (run || r.abort):
		return "--status takes no other flag but --json"
	case r.abort && (run || r.json):
		return "--abort takes no other flag"
	case r.maxTime < 0:
		return "--max-time is a time to run, not a negative one"
	}
	return ""
}

// main: the run, once its flags are read: the wiki's folder from the
// environment, then --status, or the checks and what follows them.
func (r *formatRun) main(wk *wiki.Wiki, getenv func(string) string) int {
	r.started = time.Now()
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: %v\n", err)
		return formatExitFailed
	}
	_ = wk.Store.TakeFolder(c) // the format judges the folder itself (check, --status); a folder refused leaves the store's table refusing
	r.data, r.sync = c.Data, c.Sync
	if r.status {
		return r.sayStatus(wk)
	}
	lock, err := r.sys.lock(r.data)
	if err == nil {
		defer lock.Close()
	}
	if r.abort {
		return r.abortMain(wk, err)
	}
	if r.check(wk, err) {
		r.summary(formatSummary{Result: "already"}, "the wiki is in format %d already: nothing to do", store.ReposFormat)
		return 0
	}
	if len(r.refused) == 0 { // taken last, so a refused run leaves no lock file
		unlockAdopt := r.adoptExcluded()
		defer unlockAdopt()
	}
	if len(r.refused) > 0 {
		return r.sayRefused()
	}
	if r.resuming {
		return r.resumeMain(wk)
	}
	return r.stageMain(wk)
}

// adoptExcluded: adopt's lock (adopt.LockPath) taken, not waited for,
// and held to the run's end, so that no adopt stages while a format
// runs, nor a format runs while an adopt holds it (a stage open); where
// it is held or can't be had, the running refusal. What it returns
// frees it.
func (r *formatRun) adoptExcluded() (unlock func()) {
	path := adopt.LockPath(r.data)
	unlock, err := store.LockFileNow(path)
	switch {
	case errors.Is(err, store.ErrLockTaken):
		r.refuse("running", "an adopt runs (it holds %s): let it end, or zonewiki space adopt --abort a cut-off one, then format", path)
	case err != nil:
		r.refuse("running", "adopt's lock %s can't be had (%v): a format never runs beside an adopt", path, err)
	}
	if err != nil {
		return func() {}
	}
	return unlock
}

// sayRefused: the refusals, each a line on stderr, and the summary; exit 3.
func (r *formatRun) sayRefused() int {
	for _, line := range r.refused {
		fmt.Fprintf(r.stderr, "refused: %s\n", line.Error())
	}
	r.summary(formatSummary{Result: "refused", Refused: formatRefusals(r.refused)}, "refused, for the %d reasons above; nothing was changed", len(r.refused))
	return formatExitRefused
}

// check: the refusals of design-6c 6.1, each found added to r.refused,
// given what taking the folder's lock (LockFolder) returned. Every check
// fails closed: what can't be looked at refuses, never reads as "nothing
// there". True for a wiki in format 4 with no format's journal, where
// nothing refuses: formatted already. No git runs on a folder of another
// user's (as the start: its config could run their commands).
func (r *formatRun) check(wk *wiki.Wiki, lockErr error) (already bool) {
	switch {
	case errors.Is(lockErr, store.ErrFolderTaken):
		r.refuse("running", "another Zonewiki holds %s (a server, an import or a format): stop it first", r.data)
	case lockErr != nil:
		r.refuse("running", "the folder's lock can't be had (%v): a format never runs where a Zonewiki could start beside it", lockErr)
	}
	if store.OpenerInUse() != nil {
		r.refuse("store", "this build keeps the wiki in a database, which stays one store: the format is the git store's")
		return false
	}
	if err := wk.Store.OtherStoreError(); err != nil {
		r.refuse("store", "%v", err)
		return false
	}
	if r.checkFormat() {
		return len(r.refused) == 0
	}
	if err := store.FolderOwnerError(r.data); err != nil { // a switch taken on too: it asks git, and what it writes has to be the wiki's user's
		r.refuse("owner", "%v", err)
		return false
	}
	if r.resuming {
		return false
	}
	if lockErr == nil && !r.dryRun { // a guard's write cut off: no file of the wiki's, never committed or staged
		wk.Store.DropFormatTemps()
	}
	r.checkGit(wk)
	r.checkStateTracked()
	r.checkAside()
	r.checkDevice()
	r.checkNames()
	r.checkFiles()
	r.checkSpaceFiles()
	r.checkDisk()
	r.makePlan()
	return false
}

// refuse: one more reason the run refuses, its word (design-6c section 9)
// and its text.
func (r *formatRun) refuse(word, text string, args ...any) {
	r.refused = append(r.refused, reformat.Refusal{Word: word, Text: fmt.Sprintf(text, args...)})
}

// checkFormat: the wiki's format and the format's journal: refused below
// 4 beside the archive a switch leaves (with what to write, as
// store.FormatCutOffIn says: never "start it", nor "move it away" alone,
// after which a start would make the root a repository over the
// spaces'), below 3 otherwise in the start's words, with 0.8's journal there (an
// older step unfinished), above 4, with a journal past the stage or any
// journal below 3 (the tombstone lost or taken back), in 4 without a
// journal but with what a switch leaves only cut off (checkCutOff), in 3
// by .zone/format (checkOldFormatAtRoot), and a
// dry run in 4 with a journal. A real
// run in 4 with a journal takes the switch on (resuming). True for
// format 4 with no journal: nothing to do.
func (r *formatRun) checkFormat() bool {
	p, err := store.ReadFormatProgress(r.data)
	if err != nil {
		r.refuse("format", "%v", err)
		return false
	}
	r.format = p.Format
	r.checkOlderStep()
	switch {
	case p.Format == store.ReposFormat && p.Journal == store.FormatJournalNone:
		r.checkCutOff()
		return true
	case p.Format == store.ReposFormat && r.dryRun:
		r.refuse("format", "a format was cut off in its switch (its journal says %s): run zonewiki format again to finish it", p.Journal)
	case p.Format == store.ReposFormat:
		r.resuming = true
	case p.Format > store.ReposFormat:
		r.refuse("format", formatNewerWords, p.Format)
	case p.Journal == store.FormatJournalSwitch || p.Journal == store.FormatJournalDone || (p.Format < store.TabsFormat && p.Journal != store.FormatJournalNone):
		r.refuse("format", "the format's journal says %s, but the wiki's %s says %d, not the %d written before the switch: if it was lost or taken back, write %d into it, then run zonewiki format again, which finishes the switch; else check the wiki, then move %s out of the wiki's folder",
			p.Journal, store.FormatFileName, p.Format, store.ReposFormat, store.ReposFormat, r.journalPath())
	case p.Format < store.TabsFormat:
		if r.checkCutOff() {
			break
		}
		r.refuse("format", "%s", formatNotServedWords(r.data))
	default:
		if !r.checkCutOff() {
			r.checkOldFormatAtRoot()
		}
	}
	return false
}

// formatNotServedWords: why the wiki in dir, in a format before 4, isn't
// taken, in the words of a start (store.FormatRefusalIn), which refuses
// every wiki in one; a folder that is none yet passes it, and is said so.
func formatNotServedWords(dir string) string {
	if err := store.FormatRefusalIn(dir); err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%s holds no wiki yet: a start on it makes one, in format %d", dir, store.ReposFormat)
}

// checkOldFormatAtRoot: a wiki in format 3 says so in its root file alone,
// as every Zonewiki that wrote that format did: refused where .zone/format
// (written by hand) says it. The switch keeps the root file's old number in
// the archive and writes the guard over it first, beside which a
// .zone/format saying 3 would have a switch begun read as none.
func (r *formatRun) checkOldFormatAtRoot() {
	path := store.FormatPathIn(r.data)
	switch _, err := os.Lstat(path); {
	case err == nil:
		r.refuse("format", "%s says format %d, which no Zonewiki writes there: a wiki in that format says it in %s at its root. Write %d into that, move %s out of the wiki's folder, then run zonewiki format again",
			path, r.format, store.OldFormatFileName, r.format, path)
	case !errors.Is(err, fs.ErrNotExist):
		r.refuse("format", "%s can't be looked for (%v)", path, err)
	}
}

// checkOlderStep: 0.8's journal of its move into spaces/ not there (an
// older step unfinished, which only 0.8 finishes; beside a wiki in format
// 3, which 0.8 doesn't open, the folder is of no one release).
func (r *formatRun) checkOlderStep() {
	moving := filepath.Join(store.StateDirIn(r.data), "spaces-move.json")
	switch _, err := os.Lstat(moving); {
	case err == nil && r.format >= store.TabsFormat:
		r.refuse("format", "%s is there, a move into spaces/ that Zonewiki 0.8 began, beside a wiki in format %d, which 0.8 never wrote: restore the wiki's whole folder from one backup", moving, r.format)
	case err == nil:
		r.refuse("format", "%s is there, a move into spaces/ that Zonewiki 0.8 began and didn't finish: only Zonewiki 0.8 finishes it; %s", moving, store.NoUpgradeFrom08())
	case !errors.Is(err, fs.ErrNotExist):
		r.refuse("format", "%s can't be looked for (%v)", moving, err)
	}
}

// checkCutOff: what the start refuses as a switch cut off
// (store.FormatCutOffIn) refused, true then: in format 4 without a
// journal, no stage, which a switch removes only after its last rename (a
// switch cut off whose journal was lost, which the run can't finish and
// never reads as "formatted already"); below 4, no archive a switch
// leaves (the tombstone lost: the advice is to write it, never to start).
func (r *formatRun) checkCutOff() bool {
	err := store.FormatCutOffIn(r.data)
	if err != nil {
		r.refuse("format", "%v", err)
	}
	return err != nil
}

// checkGit: the history P1 commits to and the archive keeps: git
// installed, the wiki's .git there, no merge, rebase, cherry-pick or
// revert under way, git status answering; and the files the head will
// have (rels) from git ls-files.
func (r *formatRun) checkGit(wk *wiki.Wiki) {
	if !wk.Store.Cfg.Caps.Transfer {
		r.refuse("git", "git isn't installed (not on PATH), and the format commits and keeps the wiki's history with it")
		return
	}
	if _, err := os.Lstat(filepath.Join(r.data, ".git")); err != nil {
		r.refuse("git", "the wiki's .git can't be had (%v): the format keeps the wiki's history, so it needs one", err)
		return
	}
	res := r.sys.git(r.data, "rev-parse", "--absolute-git-dir")
	if res.Code != 0 {
		r.refuse("git", "git can't read the wiki's repository: %s", strings.TrimSpace(res.Stderr))
		return
	}
	gitDir := strings.TrimSpace(res.Stdout)
	for _, name := range []string{"MERGE_HEAD", "rebase-merge", "rebase-apply", "CHERRY_PICK_HEAD", "REVERT_HEAD"} {
		switch _, err := os.Lstat(filepath.Join(gitDir, name)); {
		case err == nil:
			r.refuse("git", "the wiki's repository is in the middle of a merge, a rebase, a cherry-pick or a revert (%s): finish it or abort it first", name)
		case !errors.Is(err, fs.ErrNotExist):
			r.refuse("git", "%s can't be looked for (%v)", name, err)
		}
	}
	res = r.sys.git(r.data, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames")
	if res.Code != 0 {
		r.refuse("git", "git status fails in the wiki: %s", strings.TrimSpace(res.Stderr))
		return
	}
	r.left = statusFiles(res.Stdout)
	res = r.sys.git(r.data, "ls-files", "-z", "--cached", "--others", "--exclude-standard")
	switch {
	case res.Code != 0:
		r.refuse("git", "git ls-files fails in the wiki: %s", strings.TrimSpace(res.Stderr))
		return
	case strings.TrimSpace(res.Stderr) != "": // a folder git couldn't open: its files would be left out of the stage, not "nothing there"
		r.refuse("owner", "git couldn't list all the wiki's files: %s", strings.TrimSpace(res.Stderr))
		return
	}
	rels := strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00")
	slices.Sort(rels)
	r.rels = slices.DeleteFunc(slices.Compact(rels), func(rel string) bool { return rel == "" })
	r.listIgnored()
}

// listIgnored: the wiki's files git ignores (r.ignored), but .zone's,
// which the state carries over. Those of a folder git can't open are said
// as such on stderr: the switch moves it to the archive whole all the same.
func (r *formatRun) listIgnored() {
	res := r.sys.git(r.data, "ls-files", "-z", "--others", "--ignored", "--exclude-standard")
	if res.Code != 0 {
		r.refuse("git", "the files git ignores can't be listed: %s", strings.TrimSpace(res.Stderr))
		return
	}
	if warned := strings.TrimSpace(res.Stderr); warned != "" {
		fmt.Fprintf(r.stderr, "zonewiki format: not all the files git ignores could be listed, which are left in the archive alone: %s\n", warned)
	}
	for _, rel := range strings.Split(res.Stdout, "\x00") {
		if rel != "" && !strings.HasPrefix(rel, people.StateDirName+"/") {
			r.ignored = append(r.ignored, rel)
		}
	}
	slices.Sort(r.ignored)
}

// checkStateTracked: refused where the wiki's git keeps a file of .zone/
// (the settings and their hashes among them), on the disk or not: a
// space's first commit never holds one, so the stage would stop on it.
// The commands said take them out of git and leave them on the disk.
// Nothing more where git can't say: checkGit refused it.
func (r *formatRun) checkStateTracked() {
	res := r.sys.git(r.data, "ls-files", "-z", "--cached", "--", people.StateDirName)
	names := strings.Split(strings.TrimSuffix(res.Stdout, "\x00"), "\x00")
	if res.Code != 0 || names[0] == "" {
		return
	}
	r.refuse("git", "the wiki's git keeps %s (%d in %s/), Zonewiki's own files, which go into no space's history. In the wiki's folder, "+
		"run git rm -r -q --cached .zone, then git commit -m \"Take .zone out of git\" (the files stay on the disk), and run zonewiki format again",
		strings.Join(firstOfNames(names), ", "), len(names), people.StateDirName)
}

// checkAside: the folders a failed take-back kept (.zone/aside/kept-<n>,
// gitstore's): they may hold an old file's only copy, under an old path.
func (r *formatRun) checkAside() {
	dir := filepath.Join(store.StateDirIn(r.data), "aside")
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		r.refuse("aside", "%s can't be read (%v)", dir, err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "kept-") {
			r.refuse("aside", "%s holds files a failed write couldn't put back: put them back, or move them out of the wiki's folder, first", filepath.Join(dir, e.Name()))
		}
	}
}

// checkDevice: .zone and each entry at the root (a file, a link or a
// folder: the switch moves each into .zone/archive) on the root's mount,
// and each folder one the user may write in: the switch renames between
// them, which fails across mounts (EXDEV: another file system, or a bind
// mount of the same one), for a mount point (EBUSY) and for a folder whose
// ".." the user can't change, after the switch began. The root and .zone
// are what they link to, since the renames go there.
func (r *formatRun) checkDevice() {
	root, err := filepath.EvalSymlinks(r.data)
	if err != nil {
		r.refuse("disk", "%s can't be looked at (%v)", r.data, err)
		return
	}
	zone := store.StateDirIn(r.data)
	if real, err := filepath.EvalSymlinks(zone); err != nil {
		r.refuse("disk", "%s can't be looked at (%v)", zone, err)
	} else {
		r.sameMount(real, root)
	}
	entries, err := r.sys.readDir(root)
	if err != nil {
		r.refuse("owner", "%s can't be listed (%v)", r.data, err)
		return
	}
	for _, e := range entries {
		if e.Name() == filepath.Base(zone) {
			continue
		}
		p := filepath.Join(root, e.Name())
		r.sameMount(p, root)
		if !e.IsDir() {
			continue // a file or a link is renamed as an entry of the root, which the root's own write allows
		}
		if err := r.sys.canWrite(p); err != nil {
			r.refuse("owner", "%s can't be moved by Zonewiki's user, who can't write in it (%v): give it to Zonewiki's user first", p, err)
		}
	}
}

// formatNameWords: what is said of an entry whose rename no run could take
// on from the journal (formatRenameError), after its name.
const formatNameWords = "has a backslash in its name, which no run could take on after a kill in the switch: rename it, then run zonewiki format again"

// checkNames: each entry of the root and of .zone the switch would rename
// (switchRenames) has a name a run that takes the switch on takes.
func (r *formatRun) checkNames() {
	for _, dir := range []string{"", people.StateDirName} {
		entries, err := r.sys.readDir(filepath.Join(r.data, dir))
		if err != nil {
			r.refuse("owner", "%s can't be listed (%v)", filepath.Join(r.data, dir), err)
			continue
		}
		for _, e := range entries {
			rel := path.Join(dir, e.Name())
			if formatRenameError(formatRename{rel, rel}) != nil && (dir == "" || reformat.StateKept(e.Name(), e.IsDir())) {
				r.refuse("special", "%s "+formatNameWords, rel)
			}
		}
	}
}

// sameMount: the entry p on the root's mount, else refused.
func (r *formatRun) sameMount(p, root string) {
	same, err := r.sys.device(p, root)
	switch {
	case err != nil:
		r.refuse("disk", "whether %s is on the mount of %s can't be told (%v)", p, root, err)
	case !same:
		r.refuse("disk", "%s is on another mount than %s (another file system, a bind mount or a mount point): the format moves files between them by renames, which can't cross one", p, root)
	}
}

// checkFiles: each of rels looked at and opened, so the stage can read it
// and copies nothing from outside: one that can't be refuses, and a link
// that leaves the wiki (or leads nowhere) does. A file git lists that is
// gone is one P1 commits as removed: left out of rels, but refused where
// git won't see it gone (refuseUnlooked). A folder git lists is a nested
// repository or in a file's place, and never told to be removed. Their
// sizes, for checkDisk and the report.
func (r *formatRun) checkFiles() {
	root, err := filepath.EvalSymlinks(r.data)
	if err != nil {
		r.refuse("owner", "%s can't be looked at (%v)", r.data, err)
		return
	}
	r.sizes = map[string]int64{}
	var unread, leaving, special, nested, inPlace, below, gone []string
	kept := r.rels[:0]
	for _, rel := range r.rels {
		p := filepath.Join(r.data, filepath.FromSlash(rel))
		st, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			gone = append(gone, rel)
			continue
		case errors.Is(err, syscall.ENOTDIR): // git ls-files lists it still, the file in its folder's place too
			below = append(below, rel)
		case err != nil:
			unread = append(unread, fmt.Sprintf("%s (%v)", rel, err))
		case st.Mode()&fs.ModeSymlink != 0:
			if linkLeaves(root, p) {
				leaving = append(leaving, rel)
			}
		case st.Mode().IsRegular():
			f, err := r.sys.open(p)
			if err != nil {
				unread = append(unread, fmt.Sprintf("%s (%v)", rel, err))
				break
			}
			f.Close()
			r.sizes[rel] = st.Size()
			r.bytes += st.Size()
		case st.IsDir():
			// git in it is the wiki's own where it names the folder below its top
			if res := r.sys.git(p, "rev-parse", "--show-prefix"); res.Code != 0 || strings.TrimSpace(res.Stdout) == "" {
				nested = append(nested, rel)
			} else {
				inPlace = append(inPlace, rel)
			}
		default: // a FIFO would hang the stage's copy; a socket or a device has nothing to copy
			special = append(special, rel)
		}
		kept = append(kept, rel)
	}
	r.rels = kept
	r.refuseFiles("owner", "can't be read: give it to Zonewiki's user, or remove it", unread)
	r.refuseFiles("special", "is a folder with a git repository of its own, whose history the format takes into no space: move it out of the wiki's folder", nested)
	r.refuseFiles("special", "is a folder where git has a file (or a submodule not fetched): commit that change, or move the folder out of the wiki's folder", inPlace)
	r.refuseFiles("owner", "is in git, but a file is where its folder was: commit that change, or put the folder back", below)
	r.refuseUnlooked(gone)
	r.refuseFiles("special", "is no file (a pipe, a socket or a device): the format copies only files; remove it", special)
	r.refuseFiles("owner", "is a link that leaves the wiki or leads nowhere: the format would copy what it reaches; make it a file, or remove it", leaving)
}

// refuseUnlooked: refused, those of gone (files git lists and the disk
// lacks) that git is told not to look at (git ls-files -v: S for
// skip-worktree, a small letter for assume-unchanged): the first commit
// wouldn't take them out of the history, whose files the stage then lacks.
func (r *formatRun) refuseUnlooked(gone []string) {
	if len(gone) == 0 {
		return
	}
	res := r.sys.git(r.data, "ls-files", "-v", "-z", "--cached")
	if res.Code != 0 {
		r.refuse("git", "whether git is told not to look at the files gone from the disk can't be told: %s", strings.TrimSpace(res.Stderr))
		return
	}
	marked := map[string]bool{}
	for _, line := range strings.Split(res.Stdout, "\x00") {
		if tag, rel, ok := strings.Cut(line, " "); ok && (tag == "S" || tag != strings.ToUpper(tag)) {
			marked[rel] = true
		}
	}
	r.refuseFiles("git", "is gone from the disk, and git is told not to look at it (skip-worktree or assume-unchanged): put it back (in a sparse checkout with git sparse-checkout disable); "+
		"or, where it is meant to be gone, run in the wiki's folder git update-index --no-assume-unchanged FILE, then git update-index --no-skip-worktree FILE",
		slices.DeleteFunc(gone, func(rel string) bool { return !marked[rel] }))
}

// linkLeaves: the link at p leads out of the folder root (its own links
// resolved), or nowhere.
func linkLeaves(root, p string) bool {
	to, err := filepath.EvalSymlinks(p)
	if err != nil {
		return true
	}
	within, err := filepath.Rel(root, to)
	return err != nil || within == ".." || strings.HasPrefix(within, "../")
}

// checkSpaceFiles: each entry of .zone/spaces a file, or a user's folder
// of files (~alice): the settings pass over any other entry as no space's
// file, which would format its space as one without its file (no members
// kept), so such an entry refuses rather than read as nothing there.
func (r *formatRun) checkSpaceFiles() {
	dir := filepath.Join(store.StateDirIn(r.data), people.SpaceFilesDir)
	entries, err := r.sys.readDir(dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if _, err := os.Lstat(dir); err == nil {
			r.refuse("space", "%s is a link that leads nowhere, and every space's member list is behind it: put back what it leads to first", dir)
		}
	case err != nil:
		r.refuse("space", "%s can't be listed (%v)", dir, err)
	}
	for _, e := range entries {
		p := filepath.Join(dir, e.Name())
		if !e.IsDir() || !strings.HasPrefix(e.Name(), "~") {
			r.spaceFile(p, e)
			continue
		}
		inner, err := r.sys.readDir(p)
		if err != nil {
			r.refuse("space", "%s can't be listed (%v)", p, err)
		}
		for _, f := range inner {
			r.spaceFile(filepath.Join(p, f.Name()), f)
		}
	}
}

// spaceFile: the entry e at p of .zone/spaces refused unless a file.
func (r *formatRun) spaceFile(p string, e fs.DirEntry) {
	if !e.Type().IsRegular() {
		r.refuse("space", "%s is no file (%v): the settings would pass over it; put the space's file in its place, or, where no space is called so, move it out of the wiki's folder", p, e.Type())
	}
}

// refuseFiles: a refusal of word a file of names, the first
// formatShownMax named, the rest counted, .zone's files apart from the
// others, each with the words of its own; but not the root's format file,
// which checkFormat refused in its own words: "remove it" would have an
// older Zonewiki serve the wiki. Nor is .zone or a file of it ever told to
// be removed: it may be all that says who sees a space.
func (r *formatRun) refuseFiles(word, why string, names []string) {
	names = slices.DeleteFunc(names, func(name string) bool {
		rel, _, _ := strings.Cut(name, " (") // an unread one's, with why
		return formatStaysOut(rel)
	})
	const others, ofZone = "and %d more files that %s", "and %d more files of .zone, each of which %s"
	more, last := map[string]int{}, map[string]string{others: why}
	for _, name := range names {
		say, rest := why, others
		is, _, _ := strings.Cut(why, ": ")
		switch rel, _, _ := strings.Cut(name, " ("); {
		case rel == people.StateDirName:
			say, rest = is+": the wiki's users, its spaces' member lists and its settings are in it; put the folder itself, with all it holds, in its place", ofZone
		case strings.HasPrefix(rel, people.StateDirName+"/"):
			say, rest = is+": put Zonewiki's own file or folder back in its place, from a backup where it is lost", ofZone
		}
		if more[rest]++; more[rest] <= formatShownMax {
			r.refuse(word, "%s %s", name, say)
		}
		last[rest] = say
	}
	for _, rest := range []string{ofZone, others} {
		if n := more[rest] - formatShownMax; n > 0 {
			r.refuse(word, rest, n, last[rest])
		}
	}
}

// checkDisk: room for what the stage writes (stageNeed), its parts said
// in the refusal.
func (r *formatRun) checkDisk() {
	n, err := r.stageNeed()
	if err != nil {
		r.refuse("disk", "what the stage copies of .zone can't be sized (%v)", err)
		return
	}
	free, err := r.sys.free(r.data)
	switch {
	case err != nil:
		r.refuse("disk", "the free space of %s can't be told (%v)", r.data, err)
	case free < n.total():
		r.refuse("disk", "the stage needs %d bytes free, but %s has %d: the files (%d), the objects of their first commits (%d, as much again: git's compression and reflinks can't be known ahead), .zone's files kept (%d), the objects of the files left uncommitted, committed into the old history first (%d, their size), and a tenth more (%d)",
			n.total(), r.data, free, n.files, n.objects, n.state, n.left, n.margin)
	}
}

// formatNeed: the bytes the stage writes, by part: the wiki's files, the
// git objects of each space's first commit (counted as the files' size
// again), the copy of .zone's kept entries (copyState), the objects of
// P1's commit of the files left uncommitted into the old .git (their
// size), and a tenth of these more (which covers the last-change tables
// too, a hundred bytes or so a page).
type formatNeed struct{ files, objects, state, left, margin uint64 }

func (n formatNeed) total() uint64 { return n.files + n.objects + n.state + n.left + n.margin }

// stageNeed: what the stage writes (formatNeed): the files' size from
// checkFiles, the files of .zone the stage keeps (walkKeptState) summed,
// those State sends to the archive alone too (the plan isn't made yet,
// and more is the safe side), and the sizes of the files left uncommitted
// (one removed counts nothing). An entry that can't be looked at is an
// error.
func (r *formatRun) stageNeed() (formatNeed, error) {
	n := formatNeed{files: uint64(r.bytes), objects: uint64(r.bytes)}
	for _, rel := range r.left {
		n.left += uint64(r.sizes[rel])
	}
	err := r.walkKeptState(func(_, _ string, d fs.DirEntry) error {
		if !d.Type().IsRegular() {
			return nil
		}
		st, err := d.Info()
		if err == nil {
			n.state += uint64(st.Size())
		}
		return err
	})
	n.margin = (n.files + n.objects + n.state + n.left) / 10
	return n, err
}

// makePlan: the plan (reformat.NewPlan) from the wiki's settings and
// files, with its refusals.
func (r *formatRun) makePlan() {
	s, err := store.SettingsIn(r.data)
	if err != nil {
		r.refuse("settings", "the wiki's settings can't be read (%v): mend them first", err)
		return
	}
	pl, err := reformat.NewPlan(s, r.rels, r.renames)
	var refused reformat.Refused
	switch {
	case errors.As(err, &refused):
		r.refused = append(r.refused, refused...)
		return
	case err != nil:
		r.refuse("space", "%v", err)
		return
	}
	r.plan = pl
}

// formatSummary: what the run says on stdout at its end, as --json
// writes it (design-6c section 9).
type formatSummary struct {
	Result        string            `json:"result"` // formatted, already, dry-run, refused, stopped
	Refused       []formatRefusal   `json:"refused,omitempty"`
	Spaces        []formatSpace     `json:"spaces,omitempty"`
	Orphans       []formatOrphan    `json:"orphans,omitempty"`
	Former        []string          `json:"former,omitempty"`
	Renamed       map[string]string `json:"renamed,omitempty"`
	*formatCounts                   // nil, and so left out, where the run staged nothing: it counted nothing
	// NoshareDropped: the noshare entries no folder of the new layout
	// holds (an orphan's, a space never made or ended); NoshareMoved each
	// one the format wrote as others (a spaces/ entry as each space's
	// and ~/); DraftsArchived the drafts left in the archive alone.
	NoshareDropped []string            `json:"noshare_dropped,omitempty"`
	NoshareMoved   map[string][]string `json:"noshare_moved,omitempty"`
	DraftsArchived []string            `json:"drafts_archived,omitempty"`
	Seconds        float64             `json:"seconds"`
	// Readers, ReadersChanged: the readers check's answer, in every
	// summary (unknown where it wasn't checked), and the files whose
	// readers would change (checkReaders).
	Readers        string                `json:"readers"`
	ReadersChanged []formatReadersChange `json:"readers_changed,omitempty"`
}

// formatCounts: what a run that staged the wiki counted, for its summary.
type formatCounts struct {
	Pages int `json:"pages"`
	// LinksRewritten, LinksLeft: the page links the stage rewrote, and
	// left as written (LinksLeftNamed the first formatLinksShown).
	LinksRewritten int              `json:"links_rewritten"`
	LinksLeft      int              `json:"links_left"`
	LinksLeftNamed []formatLinkLeft `json:"links_left_named,omitempty"`
	// LinksOut: the files that are links and lead out of their space's
	// new folder, or to nothing in it, copied as they are (LinksOutNamed
	// the first formatShownMax, by their old paths).
	LinksOut       int      `json:"links_out"`
	LinksOutNamed  []string `json:"links_out_named,omitempty"`
	WatchesDropped int      `json:"watches_dropped"`
	// Ignored: how many of the wiki's files git ignores, which are in no
	// space's repository and so in the archive alone (IgnoredNamed the
	// first formatShownMax).
	Ignored      int      `json:"ignored"`
	IgnoredNamed []string `json:"ignored_named,omitempty"`
	Bytes        int64    `json:"bytes_staged"`
}

// formatRefusal: a refusal as --json says it.
type formatRefusal struct {
	Word string `json:"word"`
	Text string `json:"text"`
}

// formatSpace: a row of the spaces table as --json says it: its old
// folder ("" the main space's) and its key.
type formatSpace struct {
	Old string `json:"old"`
	Key string `json:"key"`
}

// formatOrphan: a file no space keeps, left in the archive alone.
type formatOrphan struct {
	Path  string `json:"path"`
	Bytes int64  `json:"bytes"`
}

// summary: s on stdout: with
// --json one object, else the line format and args say.
func (r *formatRun) summary(s formatSummary, format string, args ...any) {
	s.Seconds = time.Since(r.started).Seconds()
	s.Readers, s.ReadersChanged = cmp.Or(r.readers, formatReadersUnknown), r.readersChanged
	if r.json {
		b, _ := json.Marshal(s)
		fmt.Fprintf(r.stdout, "%s\n", b)
		return
	}
	fmt.Fprintf(r.stdout, "format: "+format+"\n", args...)
}

// formatRefusals: rs as --json says them, each with its word and text.
func formatRefusals(rs reformat.Refused) []formatRefusal {
	out := make([]formatRefusal, len(rs))
	for i, rf := range rs {
		out[i] = formatRefusal{rf.Word, rf.Text}
	}
	return out
}

// sayRun: the report of a dry run or a formatted wiki (result) from the
// plan and the stage: its spaces, pages, orphans and renames, what the
// stage needs, and what of .zone it dropped or left in the archive alone.
func (r *formatRun) sayRun(result string, staged *formatStaged) {
	counts := &formatCounts{Bytes: r.bytes, LinksRewritten: staged.linksRewritten,
		LinksLeft: len(staged.linksLeft), LinksLeftNamed: firstOfLinks(staged.linksLeft), WatchesDropped: staged.watchesDropped,
		LinksOut: len(staged.linksOut), LinksOutNamed: firstOfNames(staged.linksOut),
		Ignored: len(r.ignored), IgnoredNamed: firstOfNames(r.ignored)}
	s := formatSummary{Result: result, Former: r.plan.Former, formatCounts: counts,
		NoshareDropped: staged.report.NoshareDropped, NoshareMoved: staged.report.NoshareMoved, DraftsArchived: staged.report.DraftsArchived}
	for _, sp := range r.plan.Spaces {
		s.Spaces = append(s.Spaces, formatSpace{sp.Old, sp.Key})
		if sp.Renamed {
			if s.Renamed == nil {
				s.Renamed = map[string]string{}
			}
			s.Renamed[sp.Old] = sp.Key
		}
	}
	var orphanBytes int64
	for _, rel := range r.plan.Orphans {
		s.Orphans = append(s.Orphans, formatOrphan{rel, r.sizes[rel]})
		orphanBytes += r.sizes[rel]
	}
	for _, rel := range r.rels {
		if _, ok := r.plan.Moved(rel); ok && formatPage(rel) {
			s.Pages++
		}
	}
	words := "dry run: %d spaces, %d pages, %d files no space keeps (%d bytes, to the archive alone), %d renamed; %d bytes to stage: " + r.readersWords()
	if result != "dry-run" {
		words = "formatted: %d spaces, %d pages, %d files no space keeps (%d bytes, in the archive alone), %d renamed; %d bytes staged; the old wiki, and anything else that was in its folder, is in " + zoneRel(formatArchiveDir)
	}
	r.summary(s, words, len(s.Spaces), s.Pages, len(s.Orphans), orphanBytes, len(s.Renamed), s.Bytes)
	if !r.json {
		r.sayLines(s)
		r.sayReaders()
	}
}

// sayLines: the summary's lines below its first, as text: each space,
// each of 0.7's folders, each noshare entry dropped or written anew, each
// draft left in the archive alone, each link that leads out of its space,
// and each file git ignores left in the archive alone.
func (r *formatRun) sayLines(s formatSummary) {
	for _, sp := range s.Spaces {
		fmt.Fprintf(r.stdout, "  %s -> %s\n", cmp.Or(sp.Old, "(the main space)"), sp.Key)
	}
	for _, top := range s.Former {
		fmt.Fprintf(r.stdout, "  %s/ (0.7's folder) -> %s/%s/\n", top, place.MainSpaceName, top)
	}
	for _, entry := range s.NoshareDropped {
		fmt.Fprintf(r.stdout, "  noshare %s dropped: no folder of the new layout holds it; add it again once its space is there\n", entry)
	}
	for _, entry := range slices.Sorted(maps.Keys(s.NoshareMoved)) {
		fmt.Fprintf(r.stdout, "  noshare %s -> %s\n", entry, strings.Join(s.NoshareMoved[entry], ", "))
	}
	for _, name := range s.DraftsArchived {
		fmt.Fprintf(r.stdout, "  draft %s left in the archive alone (expired, unreadable, an orphan's page's, or the older of two)\n", name)
	}
	const out = "that leads out of its space's folder now, or to nothing in it: copied as it is"
	for _, rel := range s.LinksOutNamed {
		fmt.Fprintf(r.stdout, "  %s is a link %s\n", rel, out)
	}
	if more := s.LinksOut - len(s.LinksOutNamed); more > 0 {
		fmt.Fprintf(r.stdout, "  and %d more links that lead out of their space's folder now, or to nothing in it\n", more)
	}
	for _, rel := range s.IgnoredNamed {
		fmt.Fprintf(r.stdout, "  %s left in the archive alone: git ignores it\n", rel)
	}
	if more := s.Ignored - len(s.IgnoredNamed); more > 0 {
		fmt.Fprintf(r.stdout, "  and %d more files left in the archive alone: git ignores them\n", more)
	}
}

// firstOfLinks: the first formatLinksShown of links.
func firstOfLinks(links []formatLinkLeft) []formatLinkLeft {
	return links[:min(len(links), formatLinksShown)]
}

// formatPage: rel is a page: a .md file in no folder of Zonewiki's own
// (_assets, .zone, .git: a name that begins with _ or .).
func formatPage(rel string) bool {
	if !strings.HasSuffix(rel, ".md") {
		return false
	}
	for name := range strings.SplitSeq(rel, "/") {
		if strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") {
			return false
		}
	}
	return true
}

// formatNewerWords: a format above 4 refused (the start refuses it too,
// store.CheckWikiFormat).
const formatNewerWords = "the wiki is in format %d, which a newer Zonewiki wrote"

// sayStatus: --status: the wiki's format and its format's journal, exit
// 0, or 5 (what the start's folder check refuses, OtherStoreError, asked
// before the format is read, so the other store's wiki gets its words alone, no
// format line; what a start refuses as a switch cut off,
// store.FormatCutOffIn: the guard or the tombstone written beside a journal, a journal past the stage,
// "done" too, the archive beside a format below 4, asked first; and a
// format above 4; its words on stderr), 4 (a stage cut off) to match; 1
// where they can't be read.
func (r *formatRun) sayStatus(wk *wiki.Wiki) int {
	if err := wk.Store.OtherStoreError(); err != nil { // what a start refuses too, asked before the format is read: the other store's wiki, ...
		fmt.Fprintf(r.stderr, "zonewiki format: %v\n", err)
		return formatExitSwitch
	}
	p, err := store.ReadFormatProgress(r.data)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki format: %v\n", err)
		return formatExitFailed
	}
	if r.json {
		b, _ := json.Marshal(p)
		fmt.Fprintf(r.stdout, "%s\n", b)
	} else {
		fmt.Fprintf(r.stdout, "format %d, journal %s\n", p.Format, p.Journal)
	}
	if err := store.FormatCutOffIn(r.data); err != nil { // what a start refuses: the tombstone beside a journal, a journal past the stage, ...
		fmt.Fprintf(r.stderr, "zonewiki format: %v\n", err)
		return formatExitSwitch
	}
	switch {
	case p.Journal == store.FormatJournalStage && p.Format < store.ReposFormat:
		return formatExitStaged
	case p.Format > store.ReposFormat:
		fmt.Fprintf(r.stderr, "zonewiki format: "+formatNewerWords+"\n", p.Format)
		return formatExitSwitch
	}
	return 0
}
