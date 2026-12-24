// zonewiki space adopt SOURCE SPACE: the history of a git repository
// outside the wiki's folder becomes a space of a wiki in format 4. Here is
// the command's frame: its options, adopt's lock, the refusals of the wiki,
// the name and the source (internal/adopt), and the exit codes; the stage is adoptstage.go's, putting it in place and the
// space's file adoptplace.go's.

package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/adopt"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

const adoptUsage = `Usage: zonewiki space adopt SOURCE SPACE [+ENTRY…] [--title TEXT] [--dry-run] [--json]
  make the git repository in the folder SOURCE, outside the wiki's folder, the space SPACE of the
  wiki in ZONE_DATA (dev, ~/alice/journal, ~/alice/home) with its history. SOURCE is only read and
  stays as it is. What the last commit of the branch its HEAD names holds is taken, with every commit
  before it. Everything else stays behind in SOURCE: files not committed, other branches, tags, and
  what a filter, ident or a sparse checkout changed in the working tree. The folder's git config
  isn't read, so its filters and a working tree kept elsewhere (core.worktree) are ignored.
  A made space takes entries as space add does (+anna:owns); a private or personal space takes none.
  First it checks the wiki, the name and SOURCE and refuses, exit 3, with every reason on a line of
  its own: refused: WORD: what refuses; so does a run while another adopt runs. Then it says who
  will read the whole history (its commits, authors and files once there and now gone), which files
  the space keeps but never shows and the pages whose links led by / now name a space. --dry-run
  ends there and changes nothing. A run then puts the history, with Zonewiki's commit on top, in the
  space's place, and last writes the space's file: until then no one reads it.
  A Zonewiki may serve the wiki meanwhile; it takes up the space without a restart.
  In a container (never mount a folder that holds the wiki's or lies in it; checkout, podman:
  Adopting a repository in docs/spec/deployment.md):
  docker compose run --rm -v /srv/notes:/source:ro zonewiki /app/zonewiki space adopt /source dev +anna:owns
  Exit: 0 adopted, or nothing refuses a dry run; 2 usage; 3 refused; 4 stopped, nothing in the wiki
  changed; 5 stopped as it was put in place (run the same command again); 1 anything else`

// The exit codes of zonewiki space adopt.
const (
	adoptExitFailed  = 1 // anything else
	adoptExitUsage   = 2
	adoptExitRefused = 3 // refused before any write
	adoptExitStopped = 4 // stopped before the space is in place: the wiki as it was
	adoptExitPlacing = 5 // stopped as it was put in place
)

// adoptRun: one run of zonewiki space adopt: what its flags asked, where
// it says things, and what its checks found. Made by adoptOptions, it
// lives as long as the command.
type adoptRun struct {
	source         string // SOURCE, absolute
	key, title     string // SPACE
	kind           string // adopt.KeyKind's, "" where the key's name refuses
	entries        []wiki.SpaceEntry
	dryRun, json   bool
	stdout, stderr io.Writer

	data    string
	sync    bool // the stage's git syncs what it writes (Config.Sync)
	started time.Time
	refused adopt.Refused
	found   adopt.Found
	cut     store.RepoMade          // the key's line where an adopt was cut off before the space's file (checkCut): this run writes that alone
	temp    *store.AdoptTemp        // the stage's folder; nil before it is made
	stop    *transferStop           // the stage's: its git calls and steps, ended by a signal (onSignal)
	unwatch func()                  // ends the signals' watch
	placing bool                    // the watch ended to put the space in place (endWatch); written under stop.running
	atStep  func(step string) error // a test's: called at each step of the stage and point after it, a stop where it returns one
}

// adoptSummary: what a run says on stdout at its end, as --json writes it.
type adoptSummary struct {
	Result       string         `json:"result"` // dry-run, adopted, refused, stopped
	Key          string         `json:"key,omitempty"`
	Source       string         `json:"source,omitempty"`
	Branch       string         `json:"branch,omitempty"`
	Head         string         `json:"head,omitempty"`    // the source's commit that is taken
	Adopted      string         `json:"adopted,omitempty"` // Zonewiki's commit on it
	Refused      []adoptRefusal `json:"refused,omitempty"`
	Seconds      float64        `json:"seconds"`
	*AdoptReport                // the stage's facts and counts (adoptreport.go), a dry run's and a real one's, its fields beside these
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
// arguments it doesn't take (2). SOURCE, SPACE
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
	fl.BoolVar(&r.json, "json", false, "say the summary as one JSON object")
	fl.Usage = func() { fmt.Fprintln(stderr, adoptUsage); printFlags(fl) }
	var words []string
	for {
		if err := fl.Parse(args); err != nil {
			return nil, adoptExitUsage
		}
		if fl.NArg() == 0 {
			break
		}
		words, args = append(words, fl.Arg(0)), fl.Args()[1:]
	}
	if why := r.takeWords(words); why != "" {
		fmt.Fprintf(stderr, "zonewiki space adopt: %s\n", why)
		return nil, adoptExitUsage
	}
	return r, 0
}

// takeWords: SOURCE, SPACE and the entries (words, the arguments that are
// no flag) taken into r; what is wrong with them, "" where nothing is.
func (r *adoptRun) takeWords(words []string) string {
	if len(words) < 2 || strings.HasPrefix(words[1], "+") {
		return "give the folder of the git repository, outside the wiki's folder, and the space it becomes: zonewiki space adopt SOURCE SPACE [+ENTRY…], as /srv/notes dev +anna:owns"
	}
	var err error
	if r.source, err = filepath.Abs(words[0]); err != nil {
		return err.Error()
	}
	r.key = words[1]
	add, remove, err := spaceChanges(words[2:])
	switch {
	case err != nil:
		return err.Error()
	case len(remove) > 0:
		return fmt.Sprintf("%q: an adopted space's entries are each +ENTRY", "-"+remove[0])
	}
	r.entries = add
	r.kind, _ = adopt.KeyKind(r.key) // a name that refuses is said with the other refusals
	if len(add) > 0 && r.kind != "" && r.kind != adopt.KindMade {
		return fmt.Sprintf("%s is a %s space's folder, which takes no entries: its user's alone", r.key, r.kind)
	}
	return ""
}

// main: the run, once its arguments are read: the wiki's folder from the
// environment, the wiki's rows (which write nothing, so a wiki adopt can't
// run in is refused before the lock makes its file), adopt's lock, what an
// adopt cut off before left finished or cleared (not for a dry run, which
// changes nothing), then the rest of the checks and the stage.
func (r *adoptRun) main(wk *wiki.Wiki, getenv func(string) string) int {
	r.started = time.Now()
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		fmt.Fprintf(r.stderr, "zonewiki space adopt: %v\n", err)
		return adoptExitFailed
	}
	_ = wk.Store.TakeFolder(c) // adopt judges the folder itself (checkWiki); a folder refused leaves the store's table refusing
	r.data, r.sync = c.Data, c.Sync
	if r.checkWiki(wk); len(r.refused) > 0 {
		return r.sayRefused()
	}
	unlock, err := r.lock()
	if err != nil {
		return r.sayRefused()
	}
	defer unlock()
	refuseFormatNotServed(wk)
	if !r.dryRun {
		if err := wk.Store.FinishAdopts(); err != nil {
			r.refuse("format", "what an adopt cut off before left can't be finished: %v", err)
			return r.sayRefused()
		}
	}
	defer func() { r.found.Close() }()
	if r.checkSource(wk); len(r.refused) > 0 {
		return r.sayRefused()
	}
	if r.kind == adopt.KindPersonal && r.cut.Key != "" {
		return r.homeFinished()
	}
	return r.stageMain(wk)
}

// lock: adopt's lock (store.AdoptLockPath) taken, not waited for, held to
// the run's end: one adopt at a time, and only its holder touches adopt's
// temp folders; where another holds it or it can't be had, the running
// refusal (never a run unlocked).
func (r *adoptRun) lock() (unlock func(), err error) {
	path := store.AdoptLockPath(r.data)
	unlock, err = store.LockFileNow(path)
	switch {
	case errors.Is(err, store.ErrLockTaken):
		r.refuse("running", "another adopt or a start runs (it holds %s): let it end, then run this one again", path)
	case err != nil:
		r.refuse("running", "adopt's lock %s can't be had (%v): adopt never runs without it", path, err)
	}
	return unlock, err
}

// folderPath: the space's place, absolute.
func (r *adoptRun) folderPath() string {
	return filepath.Join(r.data, filepath.FromSlash(place.StoreFolder(r.key)))
}

// refuse: one more reason the run refuses, its word and its text.
func (r *adoptRun) refuse(word, text string, args ...any) {
	r.refused = append(r.refused, adopt.Refusal{Word: word, Text: fmt.Sprintf(text, args...)})
}

// checkWiki: the store and format rows, each found added to r.refused,
// failing closed: the git store's build, no import that didn't finish, no
// other store's wiki, a format served (store.FormatRefusalIn, and a wiki
// there at all) and no adopt 0.9.0 was cut off in (store.AdoptCutOffIn).
// They read the wiki and write nothing, so they run
// before adopt's lock.
func (r *adoptRun) checkWiki(wk *wiki.Wiki) {
	if wk.Store.KeptWhole() {
		r.refuse("store", "this build keeps the wiki in a database, which stays one store: adopt is the git store's")
		return
	}
	for _, check := range []func() error{wk.Store.UnfinishedImport, wk.Store.OtherStoreError} {
		if err := check(); err != nil {
			r.refuse("store", "%v", err)
			return
		}
	}
	for _, check := range []func(string) error{store.FormatRefusalIn, store.AdoptCutOffIn} {
		if err := check(r.data); err != nil {
			r.refuse("format", "%v", err)
			return
		}
	}
	switch n, err := store.ReadFormatIn(r.data); {
	case err != nil:
		r.refuse("format", "%v", err)
	case n != store.ReposFormat: // FormatRefusalIn passed it: nothing of a wiki's is there
		r.refuse("format", "%s holds no wiki yet: a start on it makes one, in format %d", r.data, store.ReposFormat)
	}
}

// checkSource: the name's rows that need no registry (adopt.KeyKind)
// and, for a name that passes, the rows that read the source's files
// (adopt.Check), whose path is opened here and never again, and the registry
// (checkRegistry), each added to r.refused.
func (r *adoptRun) checkSource(wk *wiki.Wiki) {
	if _, err := adopt.KeyKind(r.key); err != nil {
		var name adopt.Refusal
		if !errors.As(err, &name) {
			name = adopt.Refusal{Word: "name", Text: err.Error()}
		}
		r.refused = append(r.refused, name)
		return
	}
	r.found, r.refused = adopt.Check(r.data, place.StoreFolder(r.key), r.source)
	r.checkRegistry(wk)
}

// checkRegistry: the rows that read the registry (Spaces.AdoptSpaceChecks),
// with the settings read from the wiki's folder and put in effect first;
// settings that can't be read refuse, as nothing is known free then; and
// where an adopt cut off left the space in place, checkCut's.
func (r *adoptRun) checkRegistry(wk *wiki.Wiki) {
	s, err := store.SettingsIn(r.data)
	if err != nil {
		r.refuse("store", "the wiki's settings can't be read (%v): adopt takes no name it can't check", err)
		return
	}
	wk.Store.StartSettings(s)
	cut, refused := wk.Spaces.AdoptSpaceChecks(r.key, r.title, r.entries, r.dryRun)
	for _, ref := range refused {
		r.refuse(ref.Word, "%s", ref.Text)
	}
	r.checkCut(wk, cut)
}

// sayRefused: the refusals, each a line on stderr, and the summary; exit 3.
func (r *adoptRun) sayRefused() int {
	for _, line := range r.refused {
		fmt.Fprintf(r.stderr, "refused: %s\n", line.Error())
	}
	r.summary(adoptSummary{Result: "refused", Key: r.key, Source: r.source, Refused: adoptRefusals(r.refused)}, "refused, for the %d reasons above; nothing was adopted", len(r.refused))
	return adoptExitRefused
}

// adoptRefusal: a refusal as --json says it.
type adoptRefusal struct {
	Word string `json:"word"`
	Text string `json:"text"`
}

// adoptRefusals: rs as --json says them, each with its word and text.
func adoptRefusals(rs adopt.Refused) []adoptRefusal {
	out := make([]adoptRefusal, len(rs))
	for i, rf := range rs {
		out[i] = adoptRefusal{rf.Word, rf.Text}
	}
	return out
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
