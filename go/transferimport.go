// zonewiki import: its usage, flags and steps in their order, the empty
// folder and the stage the wiki is put together in, what is written beside
// the pages, the move into place (the list of what is moved:
// transfermove.go) and the report. Reading the archive is
// transferarchive.go's.

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
)

const importUsage = `Usage: zonewiki import [--max-size SIZE] [--users-only] [--work FOLDER] FILE
  make the wiki in ZONE_DATA from a file zonewiki export wrote (-: read it from stdin).
  ZONE_DATA must be an empty folder: an import makes a whole wiki and never adds to one.
  The settings that are a host's (hosts, base-url, git-remote, trusted-proxies, storage-max)
  stay in the file; everyone signs in again, with the password they had.`

// importRun: one run of zonewiki import: what its flags asked, where it
// says things, and what each of its steps hands on to the next. It is made
// by importOptions and lives as long as the command.
type importRun struct {
	max       int64  // the most the wiki may take (--max-size); 0: no limit
	usersOnly bool   // of the settings file, the users and their like only (--users-only)
	work      string // the folder to unpack the archive in (--work); "": in the stage
	file      string // the archive's file; "-": stdin
	stdin     io.Reader
	stdout    io.Writer
	stderr    io.Writer
	stop      *transferStop // for its git calls: ended when the command is stopped (onInterrupt)

	sync     bool   // the wiki syncs what it writes (Config.Sync): what is moved into place too
	stage    string // the folder in ZONE_DATA the wiki is put together in (ImportDirName)
	moving   bool   // the wiki is being moved into place: a failure keeps the stage
	unpacked string // the folder the archive is unpacked in
	found    wikiarchive.Found
	src      string            // the wiki in the unpacked archive
	branches map[string]string // by repository's folder: the branch it had checked out, as a ref
	config   string            // the settings file to write, as importedSettings made it
	users    []string
	left     []string   // the settings left out of it
	theirs   userFiles  // what the users kept beside the wiki
	spaces   spaceFiles // who is in each space, and the log of its changes
	wiki     string     // the wiki made in the stage
	pages    int
}

func importMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	stdout, stderr = printableWriter{stdout}, printableWriter{stderr}
	r, code, err := importOptions(args, stdin, stdout, stderr)
	if r == nil && err == nil {
		return code
	}
	if err == nil {
		err = importWiki(wk, r, getenv)
	}
	if err != nil {
		fmt.Fprintf(stderr, "zonewiki import: %v\n", err)
		return 1
	}
	return 0
}

// importOptions: the run its flags ask for, or nil and the exit code when
// the command ends here: its usage asked for (0), flags it doesn't take (2).
// An error for a --max-size that isn't a size.
func importOptions(args []string, stdin io.Reader, stdout, stderr io.Writer) (*importRun, int, error) {
	if store.IsHelp(firstOf(args)) {
		fmt.Fprintln(stdout, importUsage)
		return nil, 0, nil
	}
	fl := flag.NewFlagSet("zonewiki import", flag.ContinueOnError)
	fl.SetOutput(stderr)
	maxSize := fl.String("max-size", "", "the most the wiki may take on disk, its history and its files, as a `size` (1GB); more is refused")
	usersOnly := fl.Bool("users-only", false, "of the settings file, take the users, the groups, locale, date-format, timezone and noshare only (a host that sets the rest itself)")
	work := fl.String("work", "", "the `folder` to unpack the archive in (default: in ZONE_DATA)")
	fl.Usage = func() { fmt.Fprintln(stderr, importUsage); printFlags(fl) }
	if err := fl.Parse(args); err != nil || fl.NArg() != 1 {
		if err == nil {
			fl.Usage()
		}
		return nil, 2, nil
	}
	r := &importRun{usersOnly: *usersOnly, work: *work, file: fl.Arg(0), stdin: stdin, stdout: stdout, stderr: stderr}
	if *maxSize != "" {
		n, err := people.ParseSize(*maxSize)
		if err != nil {
			return nil, 1, fmt.Errorf("--max-size %s isn't a size (500MB, 1GB).", *maxSize)
		}
		r.max = n
	}
	return r, 0, nil
}

// importWiki does the import's steps in their order. An error's text is
// what the command says after "zonewiki import: ". What is cleaned up when
// a step fails or the command is stopped is set up here, around the steps
// it covers.
func importWiki(wk *wiki.Wiki, r *importRun, getenv func(string) string) error {
	if err := r.openWiki(wk, getenv); err != nil {
		return err
	}
	// The folder's lock, as a start takes it, held to the end: an import
	// beside a Zonewiki running on the folder is refused, and a Zonewiki
	// started during the import is. Where it can't be had at all (no
	// flock), the import goes on, said as the start says it.
	switch lock, err := store.LockFolder(wk.Store.Cfg.Data); {
	case errors.Is(err, store.ErrFolderTaken):
		return fmt.Errorf("another Zonewiki is running on %s: stop it first, an import makes a whole wiki and never adds to one.", wk.Store.Cfg.Data)
	case err != nil:
		fmt.Fprintf(r.stderr, "zonewiki import: the wiki folder's lock can't be had (%v): importing without it\n", err)
	default:
		defer lock.Close()
	}
	in := r.stdin
	if r.file != "-" {
		f, err := os.Open(r.file)
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}
	if err := r.makeStage(wk); err != nil {
		return err
	}
	defer r.giveUp()
	if err := r.makeUnpacked(); err != nil {
		return err
	}
	if r.work != "" {
		defer os.RemoveAll(r.unpacked)
	}
	var end func()
	r.stop, end = onInterrupt(func() { r.giveUp(); os.RemoveAll(r.unpacked) })
	defer end()
	for _, step := range []func() error{
		func() error { return r.unpack(in) },
		r.archiveFormat,
		r.readSettings,
		r.checkRepoOwners,
		r.fetchHistory,
		r.writeState,
		func() error { return r.moveIntoPlace(wk) },
	} {
		if err := step(); err != nil {
			return err
		}
	}
	r.report(wk)
	return nil
}

// openWiki: the wiki in ZONE_DATA, which an import needs git for. A
// ZONE_DATA that isn't there is made: an import is how a wiki comes to be
// here. Its folder must be there, as for any wiki. The wiki's folder is
// taken here (TakeFolder), so a command run twice (the tests) works on the folder it was given
// the second time.
func (r *importRun) openWiki(wk *wiki.Wiki, getenv func(string) string) error {
	if d := getenv("ZONE_DATA"); d != "" {
		if _, err := os.Stat(d); errors.Is(err, fs.ErrNotExist) {
			if err := os.Mkdir(d, 0o777); err != nil {
				return err
			}
		}
	}
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		return err
	}
	wk.Store.Importing = true
	if err := wk.Store.TakeFolder(c); err != nil { // as the start, but an unfinished import's folder, which makeStage empties
		return err
	}
	if !wk.Store.Cfg.Caps.Transfer {
		return errors.New("git isn't installed (not on PATH), and an import reads the wiki's history with it.")
	}
	// Before any git, as the start (WikiFolderError): a wiki imported into
	// another user's folder is one the start would refuse.
	return wk.Store.OwnerError()
}

// makeStage: the stage, made in the wiki's folder. Only into an empty
// folder (a lock's file aside: writtenBeside); one an import didn't finish
// in is emptied where all it holds is that import's (notMovedIn).
func (r *importRun) makeStage(wk *wiki.Wiki) error {
	r.stage, r.sync = filepath.Join(wk.Store.Cfg.Data, store.ImportDirName), wk.Store.Cfg.Sync
	others, unfinished, err := writtenBeside(wk.Store.Cfg.Data)
	if err != nil {
		return err
	}
	if theirs := notMovedIn(r.stage, others); len(theirs) > 0 && unfinished {
		return fmt.Errorf("%s isn't empty (it holds %s), and an import didn't finish there; that may be somebody's and not the import's. "+
			"Move that away, then run the import again, or set ZONE_DATA to a new folder.", wk.Store.Cfg.Data, shownNames(theirs))
	} else if len(theirs) > 0 {
		return fmt.Errorf("%s isn't empty (it holds %s). An import makes a whole wiki and never adds to one: "+
			"empty the folder, or set ZONE_DATA to a new one.", wk.Store.Cfg.Data, shownNames(theirs))
	}
	if unfinished {
		fmt.Fprintf(r.stderr, "zonewiki import: an import didn't finish in %s: starting over.\n", wk.Store.Cfg.Data)
		if err := startOver(wk.Store.Cfg.Data, others); err != nil {
			return err
		}
	}
	return os.Mkdir(r.stage, 0o700)
}

// giveUp: what a failure leaves. Until the wiki is moved into place, the
// folder empty again; after that, the stage marks what is left as
// unfinished. The stop's cleanup calls it beside the move, which begins
// only where that hasn't run (unlessStopped).
func (r *importRun) giveUp() {
	if !r.moving {
		os.RemoveAll(r.stage)
	}
}

// makeUnpacked: the folder the archive is unpacked in, in --work or in the
// stage.
func (r *importRun) makeUnpacked() error {
	if r.work != "" {
		unpacked, err := os.MkdirTemp(r.work, ".zonewiki-import-")
		if err != nil {
			return err
		}
		r.unpacked = unpacked
		return nil
	}
	r.unpacked = filepath.Join(r.stage, "archive")
	return os.Mkdir(r.unpacked, 0o700)
}

// writeState: what Zonewiki keeps beside the pages written into the stage:
// the format file, by the archive's list whether the wiki was named, the settings file, the users' files,
// what git leaves out and the note that the wiki was imported.
func (r *importRun) writeState() error {
	writeFormat := store.WriteFormatIn
	if r.found.Unnamed {
		writeFormat = store.WriteUnnamedIn
	}
	if err := writeFormat(r.wiki); err != nil {
		return err
	}
	if r.found.Config {
		if err := settingsfile.Write(filepath.Join(r.wiki, people.StateDirName, "config"), r.config); err != nil {
			return err
		}
	}
	if err := r.theirs.write(r.wiki); err != nil {
		return err
	}
	if err := r.spaces.write(r.wiki); err != nil {
		return err
	}
	if err := store.ListImported(r.wiki, r.found.Repos); err != nil { // the start opens only the repositories on its list
		return err
	}
	for _, folder := range r.found.Repos {
		history.ExcludeState(r.repoDir(folder))
		history.NoDeltaForUploadsIn(r.repoDir(folder), place.UploadFolderGlobs(), folder, false)
	}
	note := fmt.Sprintf("Imported by Zonewiki %s on %s.\n", store.Version, time.Now().UTC().Format(time.RFC3339))
	if err := os.MkdirAll(filepath.Join(r.wiki, people.StateDirName), 0o777); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(r.wiki, people.StateDirName, store.ImportedName), []byte(note), 0o666); err != nil {
		return err
	}
	r.pages = countPages(r.wiki)
	return nil
}

// moveIntoPlace: the wiki moved from the stage into its folder, and the
// stage after it, so a folder without the stage
// holds the whole wiki. Under the settings lock (LockSettings, which makes
// .zone/config.lock in the folder: its .zone is then moved in entry by
// entry), as every writer of .zone/config and .zone/spaces/ takes it: a
// settings command run beside the import waits, and then finds the
// imported file, not the one it read. A failure before the first rename
// takes the stage away (giveUp), so what somebody wrote beside it is never
// taken for the import's; one after it, and a stop, keeps the stage, on
// which no Zonewiki starts, with the list of what is moved, by which the
// next import starts over (notMovedIn).
func (r *importRun) moveIntoPlace(wk *wiki.Wiki) error {
	h, err := wk.Store.LockSettings()
	if err != nil {
		return fmt.Errorf("%v. Run the import again.", err)
	}
	defer h.Unlock()
	if others, _, err := writtenBeside(wk.Store.Cfg.Data); err != nil {
		return err
	} else if len(others) > 0 {
		return fmt.Errorf("something wrote into %s during the import (%s). Move that away, or set ZONE_DATA to a new folder, "+
			"then run the import again.", wk.Store.Cfg.Data, shownNames(others))
	}
	names, err := r.toMove()
	if err != nil {
		return err
	}
	// Not beside the stop's cleanup, which else takes the stage away while
	// the move goes on; a stop later waits for nothing, and leaves what the
	// next import starts over from.
	r.stop.unlessStopped(func() { err = r.beginMove(wk.Store.Cfg.Data, names) })
	if err != nil {
		return err
	}
	for _, step := range r.moveSteps(wk.Store.Cfg.Data, names) {
		if err := step(); err != nil {
			return fmt.Errorf("%v. Run the import again.", err)
		}
	}
	return nil
}

// moveOrder: the order the stage's entries are moved into place in. Its
// .zone first, which holds the format file: an import run again over what a failure while
// moving left takes the folder by it (TakeFolder), where repositories a
// space without it are a folder refused.
func moveOrder(entries []os.DirEntry) []string {
	names := []string{}
	for _, e := range entries {
		switch e.Name() {
		case people.StateDirName:
			names = append([]string{e.Name()}, names...)
		default:
			names = append(names, e.Name())
		}
	}
	return names
}

// writtenBeside: what the folder holds besides the stage and, in its
// .zone, the lock files and the start's .gitignore (store.StateIgnoreName,
// which no stage has): what a command wrote during the import, which
// moving in would silently replace; and whether a stage is there. An error
// where the folder or its .zone can't be listed, never read as empty.
func writtenBeside(data string) (others []string, stage bool, err error) {
	entries, err := os.ReadDir(data)
	if err != nil {
		return nil, false, err
	}
	for _, e := range entries {
		switch e.Name() {
		case store.ImportDirName:
			stage = true
		case people.StateDirName:
			inner, err := os.ReadDir(filepath.Join(data, e.Name()))
			if err != nil {
				return nil, false, err
			}
			for _, f := range inner {
				if !strings.HasSuffix(f.Name(), ".lock") && f.Name() != store.StateIgnoreName {
					others = append(others, e.Name()+"/"+f.Name())
				}
			}
		default:
			others = append(others, e.Name())
		}
	}
	return others, stage, nil
}

// report: what the command says when the wiki is in place.
func (r *importRun) report(wk *wiki.Wiki) {
	said := fmt.Sprintf("Imported the wiki into %s: %s, in format %d", wk.Store.Cfg.Data, history.Counted(r.pages, "page", "pages"), store.ReposFormat)
	switch {
	case len(r.users) > 0:
		said += fmt.Sprintf(", with %s (%s).", history.Counted(len(r.users), "user", "users"), shownNames(r.users))
	case r.found.Config:
		said += ", with its settings and no users."
	default:
		said += ". The archive held no settings file, so no users."
	}
	if len(r.users) == 0 && !r.found.Unnamed { // not named yet: its first user comes after its start
		said += " A wiki in this format had users, and Zonewiki doesn't start on it without one: " +
			"restore its settings file, or add a user (zonewiki user add NAME)."
	}
	fmt.Fprintln(r.stdout, said)
	if len(r.left) > 0 {
		fmt.Fprintf(r.stdout, "Not taken from its settings file, as this host has its own: %s (zonewiki config set KEY VALUE).\n",
			strings.Join(r.left, ", "))
	}
	if r.found.LeftOut {
		fmt.Fprintf(r.stdout, "The archive holds a list of what its export left out (%s/%s), which isn't in this wiki, nor is the list: read it in the archive.\n",
			wikiarchive.Top, wikiarchive.LeftOutName)
	}
	if n := r.theirs.users(); n > 0 {
		fmt.Fprintf(r.stdout, "What they watch, have read and want mailed came along (%s).\n", history.Counted(n, "user", "users"))
	}
	if n := len(r.spaces.files); n > 0 {
		fmt.Fprintf(r.stdout, "Who is in each space came along (%s).\n", history.Counted(n, "space", "spaces"))
	}
	if n := r.spaces.privateSpaces(); n > 0 {
		fmt.Fprintf(r.stdout, "Private spaces came along (%s).\n", history.Counted(n, "private space", "private spaces"))
	}
	if r.spaces.nobody {
		fmt.Fprintln(r.stdout, "Nobody is in the main space, as in the archive (an export leaves a list over 1 MB so): an admin says who is in it on Spaces.")
	}
	for _, l := range r.spaces.left {
		fmt.Fprintf(r.stdout, "Left out: %s.\n", l)
	}
	if r.spaces.logMissing {
		fmt.Fprintf(r.stdout, "The archive holds no log of the changes to its spaces (%s/%s): who is in each space is as its file says, "+
			"but who was put in or taken out before, when and by whom, isn't known here. Where the wiki it came from still has the file, "+
			"keep a copy.\n", people.StateDirName, wikiarchive.SpacesLog)
	}
	r.reportNoLists()
	if len(r.users) > 0 {
		fmt.Fprintln(r.stdout, "Everyone signs in again, with the password they had. An assistant that was connected by "+
			"signing in connects again; an MCP token works as before, at this Zonewiki's address.")
	}
	fmt.Fprintln(r.stdout, "Start Zonewiki on it now.")
}

// reportNoLists: what report says of an archive without the main space's
// list, or without any: who gets in there now.
func (r *importRun) reportNoLists() {
	if r.found.Unnamed && !r.spaces.hasMain() {
		fmt.Fprintf(r.stdout, "The archive holds no member list of the main space, as a wiki without users may have none: every user it gets "+
			"may read and write there. If the wiki it came from had a list (an older export left one over 1 MB out), "+
			"write it into %s before you start Zonewiki.\n", people.SpaceFileName(place.MainSpaceFile))
	}
	if len(r.users) > 0 && len(r.spaces.files) == 0 && !r.spaces.hasMain() && !r.found.Unnamed { // the naming writes the main space's
		fmt.Fprintln(r.stdout, "The archive holds no space's member list: every made space and the main space are no one's until an "+
			"admin says who is in them (zonewiki space list; docs/spec/users.md).")
	}
}

// countPages: the pages in the wiki at dir, for what an import says: its
// .md files, outside the folders Zonewiki keeps for itself (_assets/, _tasks/,
// hidden ones) and those IterPages skips for a "~" where only the users'
// folder has one (notes/~x/, spaces/~alice/: UserMarkPlaced).
func countPages(dir string) int {
	n := 0
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		name := d.Name()
		rel, _ := filepath.Rel(dir, path)
		if d.IsDir() && path != dir && (strings.HasPrefix(name, "_") || strings.HasPrefix(name, ".") || !place.UserMarkPlaced(filepath.ToSlash(rel))) {
			return filepath.SkipDir
		}
		if !d.IsDir() && strings.HasSuffix(name, ".md") {
			n++
		}
		return nil
	})
	return n
}
