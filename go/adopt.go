// zonewiki space adopt FOLDER (design-8): a folder of a wiki in format 4
// holding a git repository Zonewiki didn't make becomes that space, its
// history kept. Here is the command's frame: its options, the adopt
// lock, the refusals of A0 (the wiki) and A1 (the name, the folder's
// files: internal/adopt), --status, --abort and the exit codes, which
// are the format's; the stage is adoptstage.go's, the switch and the
// space's file adoptswitch.go's.

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"sync/atomic"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/place"
	"zonewiki/internal/reformat"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

const adoptUsage = `Usage: zonewiki space adopt FOLDER [+ENTRY…] [--title TEXT] [--dry-run] [--json]
       zonewiki space adopt --status [--json]
       zonewiki space adopt --abort
  make FOLDER of the wiki in ZONE_DATA (dev, ~/alice/journal, ~/alice/home), a folder holding a
  git repository Zonewiki didn't make, that space with its history. Before it writes anything it
  checks the wiki and the folder and refuses, exit 3, with every reason on a line of its own:
  refused: WORD: what refuses; so does a run while another adopt runs. --dry-run checks and
  reports, and changes nothing: first who will read the whole history (its commits, authors and
  files once there and now gone), then the files the space keeps but never shows and the pages
  whose links led by / now name a space. A made space takes entries as space add does (+anna:owns); a
  private or personal space takes none. A run moves FOLDER into .zone/archive/adopted/, puts its
  history with Zonewiki's commit on top in its place, lists it and writes the space's file: a made
  space's entries and title (and a line in .zone/spaces.log), a private space's title, a personal
  space nothing more; a file there already is left as it is, and said.
  --status says whether an adopt was cut off: exit 0 (none), 4 (before its switch), 5 (in it), or
  3 refused (another adopt runs, or the wiki is no git store in format 4), --json then writing the
  refused summary ({"result":"refused","refused":[{"word","text"}],...}) instead of {"journal","key"}.
  Exit: 0 adopted, or nothing refuses a dry run; 2 usage; 3 refused; 4 stopped before the switch
  (the folder as it was); 5 stopped in the switch (run it again); 1 anything else`

// adoptRun: one run of zonewiki space adopt: what its flags asked, where
// it says things, and what its checks found. Made by adoptOptions, it
// lives as long as the command.
type adoptRun struct {
	key, title                  string
	kind                        string // adopt.KeyKind's, "" where the key's name refuses
	entries                     []wiki.SpaceEntry
	dryRun, json, status, abort bool
	stdout, stderr              io.Writer

	data    string
	sync    bool // the stage's git syncs what it writes (Config.Sync)
	started time.Time
	refused reformat.Refused
	found   adopt.Found
	journal adopt.Journal           // the stage's, written by the holder of adopt's lock alone
	stale   *adopt.Journal          // a stage of the same key cut off before (checkJournal): removed, its date taken on
	resume  *adopt.Journal          // a switch of the same key cut off before (checkJournal): finished (resumeMain)
	stop    *transferStop           // the stage's: its git calls and steps, ended by a signal (onSignal)
	atStep  func(step string) error // a test's: called at each step of the stage and point of the switch, a stop where it returns one

	gitignoreAdded bool        // the stage added the top .gitignore (commitAdopted), which Compare passes over
	switching      atomic.Bool // the journal says switch: a signal lets the switch finish (signalInSwitch)
	resuming       bool        // a rerun finishing a switch: a signal before it has the lock changes nothing
}

// adoptSummary: what a run says on stdout at its end, as --json writes it.
type adoptSummary struct {
	Result       string          `json:"result"` // dry-run, adopted, refused, stopped
	Key          string          `json:"key,omitempty"`
	Branch       string          `json:"branch,omitempty"`
	Head         string          `json:"head,omitempty"`
	Adopted      string          `json:"adopted,omitempty"` // Zonewiki's commit on the staged history
	Archive      string          `json:"archive,omitempty"` // where the folder as it was is kept, from the wiki's folder
	Refused      []formatRefusal `json:"refused,omitempty"`
	Seconds      float64         `json:"seconds"`
	*AdoptReport                 // the stage's facts and counts (adoptreport.go), a dry run's and a real one's, its fields beside these
}

func adoptMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	r, code := adoptOptions(args, printableWriter{stdout}, printableWriter{stderr})
	if r == nil {
		return code
	}
	return r.main(wk, getenv)
}

// adoptOptions: the run its arguments ask for, or nil and the exit code
// when the command ends here: its usage asked for (0), flags or
// arguments it doesn't take (2). FOLDER
// and the entries may stand among the flags.
func adoptOptions(args []string, stdout, stderr io.Writer) (*adoptRun, int) {
	if store.IsHelp(firstOf(args)) {
		fmt.Fprintln(stdout, adoptUsage)
		return nil, 0
	}
	r := &adoptRun{stdout: stdout, stderr: stderr}
	fl := flag.NewFlagSet("zonewiki space adopt", flag.ContinueOnError)
	fl.SetOutput(stderr)
	fl.StringVar(&r.title, "title", "", "the space's title (empty: its name)")
	fl.BoolVar(&r.dryRun, "dry-run", false, "check and report what a run would do, and change nothing")
	fl.BoolVar(&r.json, "json", false, "say the summary (or --status) as one JSON object")
	fl.BoolVar(&r.status, "status", false, "say whether an adopt was cut off: exit 0 (none), 4 (before its switch) or 5 (in it); 3 refused (another adopt runs, or no git store in format 4)")
	fl.BoolVar(&r.abort, "abort", false, "remove an adopt cut off before its switch")
	fl.Usage = func() { fmt.Fprintln(stderr, adoptUsage); printFlags(fl) }
	var words []string
	for {
		if err := fl.Parse(args); err != nil {
			return nil, formatExitUsage
		}
		if fl.NArg() == 0 {
			break
		}
		words, args = append(words, fl.Arg(0)), fl.Args()[1:]
	}
	if why := r.takeWords(words); why != "" {
		fmt.Fprintf(stderr, "zonewiki space adopt: %s\n", why)
		return nil, formatExitUsage
	}
	return r, 0
}

// takeWords: FOLDER and the entries (words, the arguments that are no
// flag) taken into r; what is wrong with them and the flags together, ""
// where nothing is.
func (r *adoptRun) takeWords(words []string) string {
	if why, done := r.flagsError(len(words) > 0); done {
		return why
	}
	r.key = words[0]
	add, remove, err := spaceChanges(words[1:])
	switch {
	case err != nil:
		return err.Error()
	case len(remove) > 0:
		return fmt.Sprintf("%q: an adopted space's entries are each +ENTRY", "-"+remove[0])
	}
	r.entries = add
	r.kind, _ = adopt.KeyKind(r.key) // a name that refuses is said with the other refusals (A1)
	if len(add) > 0 && r.kind != "" && r.kind != adopt.KindMade {
		return fmt.Sprintf("%s is a %s space's folder, which takes no entries: its user's alone", r.key, r.kind)
	}
	return ""
}

// flagsError: what is wrong with --status or --abort beside the rest
// (words: FOLDER or entries given), or with FOLDER missing; done where
// that is all there is to check.
func (r *adoptRun) flagsError(words bool) (why string, done bool) {
	given := words || r.title != "" || r.dryRun
	switch {
	case r.status && (given || r.abort):
		return "--status takes no other flag but --json", true
	case r.abort && (given || r.json):
		return "--abort takes no other flag", true
	case r.status || r.abort:
		return "", true
	case !words:
		return "FOLDER is missing: the folder to adopt, as dev, ~/alice/journal or ~/alice/home", true
	}
	return "", false
}

// main: the run, once its arguments are read: the wiki's folder from the
// environment, A0's store and format rows (which write nothing, so a
// wiki adopt can't run in is refused before the lock makes its file,
// --status and --abort too), adopt's lock, then --status, --abort or the
// rest of the checks.
func (r *adoptRun) main(wk *wiki.Wiki, getenv func(string) string) int {
	r.started = time.Now()
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: %v\n", err)
		return formatExitFailed
	}
	_ = wk.Store.TakeFolder(c) // as the format's: adopt judges the folder itself (checkWiki); a folder refused leaves the store's table refusing
	r.data, r.sync = c.Data, c.Sync
	if r.checkWiki(wk); len(r.refused) > 0 {
		return r.sayRefused()
	}
	unlock, err := r.lock()
	if err != nil {
		return r.sayRefused()
	}
	defer unlock()
	if r.status {
		return r.sayStatus()
	}
	if r.abort {
		return r.abortMain()
	}
	if r.checkJournal(); r.resume != nil {
		return r.resumeMain(wk, *r.resume)
	}
	r.checkFolder(wk)
	if len(r.refused) > 0 {
		return r.sayRefused()
	}
	if r.stale != nil {
		r.journal = *r.stale
		if removed, ok := r.unstage(); !ok {
			r.refuse("format", "the stage of an adopt of %s cut off before can't be removed: %s", r.key, removed)
			return r.sayRefused()
		}
	}
	if err := r.newJournal(r.stale); err != nil {
		r.refuse("format", "adopt's stages in %s can't be read (%v)", adopt.StageDir(r.data, 0), err)
		return r.sayRefused()
	}
	return r.stageMain(wk)
}

// lock: adopt's lock (adopt.LockPath, check F1) taken, not waited for,
// held from A0's journal row to the run's end, --status and --abort too: one adopt at
// a time, and only its holder writes the journal; where another holds it or it
// can't be had, the running refusal (never a run unlocked).
func (r *adoptRun) lock() (unlock func(), err error) {
	path := adopt.LockPath(r.data)
	unlock, err = store.LockFileNow(path)
	switch {
	case errors.Is(err, store.ErrLockTaken):
		r.refuse("running", "another adopt or a format runs (it holds %s): let it end, then run this one again", path)
	case err != nil:
		r.refuse("running", "adopt's lock %s can't be had (%v): adopt never runs without it", path, err)
	}
	return unlock, err
}

// folderRel: the key's folder, from the wiki's folder in slash form.
func (r *adoptRun) folderRel() string { return place.StoreFolder(r.key) }

// folderPath: the key's folder, absolute.
func (r *adoptRun) folderPath() string {
	return filepath.Join(r.data, filepath.FromSlash(r.folderRel()))
}

// refuse: one more reason the run refuses, its word and its text.
func (r *adoptRun) refuse(word, text string, args ...any) {
	r.refused = append(r.refused, reformat.Refusal{Word: word, Text: fmt.Sprintf(text, args...)})
}

// checkWiki: A0's store and format rows (design-8 4.1), each found
// added to r.refused, failing closed: the git store's build, no import
// that didn't finish, no other store's wiki, format 4 with no format's journal and no format cut off
// (store.FormatCutOffIn). They read the wiki and write nothing, so they
// run before adopt's lock.
func (r *adoptRun) checkWiki(wk *wiki.Wiki) {
	if store.OpenerInUse() != nil {
		r.refuse("store", "this build keeps the wiki in a database, which stays one store: adopt is the git store's")
		return
	}
	for _, check := range []func() error{wk.Store.UnfinishedImport, wk.Store.OtherStoreError} {
		if err := check(); err != nil {
			r.refuse("store", "%v", err)
			return
		}
	}
	p, err := store.ReadFormatProgress(r.data)
	switch {
	case err != nil:
		r.refuse("format", "%v", err)
	case p.Format > store.ReposFormat:
		r.refuse("format", formatNewerWords, p.Format)
	case p.Format != store.ReposFormat:
		r.refuse("format", "the wiki is in format %d: adopt makes a space a repository of its own, which needs format %d (zonewiki format)", p.Format, store.ReposFormat)
	case p.Journal != store.FormatJournalNone:
		r.refuse("format", "a format's journal is there (it says %s): run zonewiki format again to finish it", p.Journal)
	default:
		if err := store.FormatCutOffIn(r.data); err != nil {
			r.refuse("format", "%v", err)
		}
	}
}

// checkJournal: A0's last row, under adopt's lock: no other adopt's
// journal (one that can't be read refuses too), added to r.refused. A
// journal of the same key cut off in its stage is no other's: its stage
// is removed and staged again (r.stale), as design-8's A2 row says; one
// cut off in its switch is finished (r.resume, A10's row).
func (r *adoptRun) checkJournal() {
	switch j, there, err := adopt.ReadJournal(r.data); {
	case err != nil:
		r.refuse("format", "adopt's journal can't be read (%v): no adopt runs beside a journal Zonewiki can't read", err)
	case there && j.Step == adopt.JournalStage && j.Key == r.key:
		r.stale = &j
	case there && j.Step == adopt.JournalSwitch && j.Key == r.key:
		r.resume = &j
	case there && j.Step == adopt.JournalSwitch:
		r.refuse("format", "an adopt of %s was cut off in its switch (its journal %s): run zonewiki space adopt %s again to finish it, then this one", j.Key, adopt.JournalPath(r.data), j.Key)
	case there:
		r.refuse("format", "an adopt of %s was cut off (its journal %s says %s): zonewiki space adopt --status says more", j.Key, adopt.JournalPath(r.data), j.Step)
	}
}

// checkFolder: A1, the name's rows that need no registry (adopt.KeyKind)
// and, for a name that passes, the rows that read the folder's files
// (adopt.Check) and the registry (checkRegistry), each added to
// r.refused.
func (r *adoptRun) checkFolder(wk *wiki.Wiki) {
	if _, err := adopt.KeyKind(r.key); err != nil {
		var name reformat.Refusal
		if !errors.As(err, &name) {
			name = reformat.Refusal{Word: "name", Text: err.Error()}
		}
		r.refused = append(r.refused, name)
		return
	}
	found, refused := adopt.Check(r.data, r.folderPath())
	r.refused = append(r.refused, refused...)
	r.found = found
	r.checkRegistry(wk)
}

// checkRegistry: A1's rows that read the registry (Spaces.AdoptSpaceChecks),
// with the settings read from the wiki's folder and put in effect first;
// settings that can't be read refuse, as nothing is known free then. A
// rerun finishing a switch is judged by its journal (read whole, or the
// run refused at checkJournal): its key is no other maker's, and once
// the journal says Listed the list's line and the space's file are the
// adopt's own (spaces.AdoptListing).
func (r *adoptRun) checkRegistry(wk *wiki.Wiki) {
	s, err := store.SettingsIn(r.data)
	if err != nil {
		r.refuse("store", "the wiki's settings can't be read (%v): adopt takes no name it can't check", err)
		return
	}
	wk.Store.StartSettings(s)
	at := spaces.AdoptFirst
	switch {
	case r.resuming && r.journal.Listed:
		at = spaces.AdoptListing
	case r.resuming:
		at = spaces.AdoptInSwitch
	}
	for _, ref := range wk.Spaces.AdoptSpaceChecks(r.key, r.title, r.entries, at) {
		r.refused = append(r.refused, reformat.Refusal{Word: ref.Word, Text: ref.Text})
	}
}

// sayRefused: the refusals, each a line on stderr, and the summary; exit 3.
func (r *adoptRun) sayRefused() int {
	for _, line := range r.refused {
		fmt.Fprintf(r.stderr, "refused: %s\n", line.Error())
	}
	r.summary(adoptSummary{Result: "refused", Key: r.key, Refused: formatRefusals(r.refused)}, "refused, for the %d reasons above; nothing was changed", len(r.refused))
	return formatExitRefused
}

// summary: s on stdout: with --json one object, else the line format and
// args say.
func (r *adoptRun) summary(s adoptSummary, format string, args ...any) {
	s.Seconds = time.Since(r.started).Seconds()
	if r.json {
		b, _ := json.Marshal(s)
		fmt.Fprintf(r.stdout, "%s\n", b)
		return
	}
	fmt.Fprintf(r.stdout, "adopt: "+format+"\n", args...)
}

// adoptStatus: --status --json's object: the journal's step (none,
// stage, switch) and the key it adopts. A --status refused (exit 3)
// writes adoptSummary instead, its result refused.
type adoptStatus struct {
	Journal string `json:"journal"`
	Key     string `json:"key"`
}

// sayStatus: --status: how far an adopt cut off got, by its journal:
// exit 0 (none), 4 (in its stage: the folder as it was), 5 (in its
// switch: run it again); 1 where the journal can't be read.
func (r *adoptRun) sayStatus() int {
	j, there, err := adopt.ReadJournal(r.data)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: adopt's journal can't be read: %v\n", err)
		return formatExitFailed
	}
	s := adoptStatus{Journal: store.FormatJournalNone, Key: j.Key}
	if there {
		s.Journal = j.Step
	}
	if r.json {
		b, _ := json.Marshal(s)
		fmt.Fprintf(r.stdout, "%s\n", b)
	} else if there {
		fmt.Fprintf(r.stdout, "an adopt of %s was cut off in its %s\n", j.Key, j.Step)
	} else {
		fmt.Fprintln(r.stdout, "no adopt was cut off")
	}
	switch s.Journal {
	case adopt.JournalStage:
		return formatExitStaged
	case adopt.JournalSwitch:
		return formatExitSwitch
	}
	return 0
}

// abortMain: --abort: with no adopt cut off, nothing to do (exit 0);
// one cut off in its stage is removed, its stage and journal (exit 0, 1
// where they can't be); one cut off in its switch is refused (run it
// again), as is a journal that can't be read.
func (r *adoptRun) abortMain() int {
	j, there, err := adopt.ReadJournal(r.data)
	switch {
	case err != nil:
		r.refuse("format", "adopt's journal can't be read (%v): nothing is removed beside a journal Zonewiki can't read", err)
	case !there:
		fmt.Fprintln(r.stdout, "adopt: nothing to abort: no adopt was cut off")
		return 0
	case j.Step == adopt.JournalSwitch:
		r.refuse("format", "the adopt of %s was cut off in its switch, from which the command has no way back: run zonewiki space adopt %s again to finish it", j.Key, j.Key)
	default:
		r.journal = j
		if removed, ok := r.unstage(); !ok {
			fmt.Fprintf(r.stderr, "zonewiki space adopt: %s\n", removed)
			return formatExitFailed
		}
		fmt.Fprintf(r.stdout, "adopt: the adopt of %s cut off in its stage is removed; its folder is as it was\n", j.Key)
		return 0
	}
	return r.sayRefused()
}
