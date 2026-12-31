// zonewiki export: its usage and exit codes, its flags and its steps, from
// the wiki opened over the clone of each of its repositories and the users'
// files to the archive written and reported. What the archive is without is
// transferleftout.go's, the check that the copies are of one moment
// transfercut.go's.

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wikiarchive"
)

const exportUsage = `Usage: zonewiki export [--output FILE] [--work FOLDER]
  write the whole wiki in ZONE_DATA to one file, to move it to another Zonewiki (zonewiki import):
  its pages, uploads, tasks and history, its settings file with the users, and what each of them
  watches, has read and wants mailed.
  It works while Zonewiki runs. The file is as private as the wiki: it holds every user's
  private pages and the hashes of their passwords.
  Exit code: 0 the file holds all of the wiki; 3 the file is written, but texts or files named
  on stderr aren't in it (every one of them: NOT-IN-THIS-EXPORT.txt in the file); 4 the file is
  written, but something couldn't be read, so it isn't in it or what isn't couldn't all be told;
  1 the export failed: there is no file to use; 2 wrong options.
  Delete the wiki only after 0. What never moves isn't named and doesn't count: keys, open links,
  search's indexes, and files git ignores that are no page, markdown file, upload or task file.`

// The exit codes of a zonewiki export that wrote its file, where the file
// is without something: exportLeftOut where all of that is named,
// exportUntold where it can't all be told or read, whatever else is named.
// 1 is a failure's alone: no file, or none to use.
const (
	exportLeftOut = 3
	exportUntold  = 4
)

// exportRun: one run of zonewiki export: what its flags asked, where it
// says things, and what each of its steps hands on to the next. It is made
// by exportOptions and lives as long as the command.
type exportRun struct {
	output   string // the file to write (--output), absolute once destination has run; "-": stdout
	toStdout bool   // the archive goes to stdout
	work     string // the folder to put the export together in (--work); "": the default
	stdout   io.Writer
	stderr   io.Writer
	said     io.Writer     // what the command says: not into the archive
	stop     *transferStop // for its git calls: ended when the command is stopped (onInterrupt)

	tmp       string // the folder the export is put together in, removed at the end
	halfFile  string // the archive while it is written, beside output; set with stop.running held (writeArchiveFile)
	clone     string // the folder in tmp the wiki's repositories are cloned in: what the archive holds
	repos     []exportRepo
	config    string           // the settings file's text, as copied (copySettings)
	hasConfig bool             // the settings file came along
	withFiles int              // of how many users their own files came along
	spaces    int              // how many spaces' files came along
	closed    int              // how many of the spaces that came along are closed
	tooBig    []string         // the spaces' and the users' files left out for their size
	usersOut  []string         // what the log said of the users' files that can't be read (exportUserFiles)
	leftOut   []leftOutKind    // what the archive is without (addLeftOut)
	size      int64            // the size of the file written; 0 for stdout
	format    int              // of the wiki's files, which the archive says (readFormat)
	unnamed   bool             // the wiki is not named yet, which the archive says too (readFormat)
	listed    []store.RepoMade // the wiki's spaces before the copy (listedRepos), which it is held against
	behind    []string         // what an import leaves out, as the settings name no users (checkSpaces)
}

func exportMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	stderr = printableWriter{stderr}
	r, code := exportOptions(args, stdout, stderr)
	if r == nil {
		return code
	}
	if err := exportWiki(wk, r, getenv); err != nil {
		fmt.Fprintf(stderr, "zonewiki export: %v\n", err)
		return 1
	}
	return r.leftOutCode()
}

// exportOptions: the run its flags ask for, or nil and the exit code when
// the command ends here: its usage asked for (0), flags it doesn't take (2).
func exportOptions(args []string, stdout, stderr io.Writer) (*exportRun, int) {
	if store.IsHelp(firstOf(args)) {
		fmt.Fprintln(stdout, exportUsage)
		return nil, 0
	}
	fl := flag.NewFlagSet("zonewiki export", flag.ContinueOnError)
	fl.SetOutput(stderr)
	output := fl.String("output", "", "the `file` to write (default: zonewiki-YYYY-MM-DD.tar.gz in this folder; -: stdout)")
	work := fl.String("work", "", "the `folder` to put the export together in (default: the file's; for stdout, the wiki's .zone/)")
	fl.Usage = func() { fmt.Fprintln(stderr, exportUsage); printFlags(fl) }
	if err := fl.Parse(args); err != nil || fl.NArg() != 0 {
		if err == nil {
			fl.Usage()
		}
		return nil, 2
	}
	return &exportRun{output: *output, toStdout: *output == "-", work: *work, stdout: stdout, stderr: stderr}, 0
}

// exportWiki does the export's steps in their order. An error's text is
// what the command says after "zonewiki export: ". The folder the export is
// put together in goes at the end, and when the command is stopped.
func exportWiki(wk *wiki.Wiki, r *exportRun, getenv func(string) string) error {
	if err := r.openWiki(wk, getenv); err != nil {
		return err
	}
	return r.archiveWiki(wk)
}

// removeWhenStopped: a stop of the command from here on removes what the
// export made so far, the archive half written too (onInterrupt).
func (r *exportRun) removeWhenStopped() (end func()) {
	r.stop, end = onInterrupt(func() {
		os.RemoveAll(r.tmp)
		if r.halfFile != "" {
			os.Remove(r.halfFile)
		}
	})
	return end
}

// archiveWiki: exportWiki's steps once the wiki is opened (openWiki).
func (r *exportRun) archiveWiki(wk *wiki.Wiki) error {
	if err := r.destination(wk); err != nil {
		return err
	}
	if err := r.makeTmp(wk); err != nil {
		return err
	}
	defer os.RemoveAll(r.tmp)
	defer r.removeWhenStopped()()
	if err := r.cloneWiki(wk); err != nil {
		return err
	}
	if err := r.readFormat(wk); err != nil {
		return err
	}
	if err := r.addUserFiles(wk); err != nil {
		return err
	}
	if err := r.addLeftOut(wk); err != nil {
		return err
	}
	if err := r.writeArchive(); err != nil {
		return err
	}
	r.report()
	return nil
}

// openWiki: the wiki in ZONE_DATA, which an export needs git and a
// repository for, in a format this Zonewiki serves
// (refuseFormatNotServed). The wiki's folder is taken here (TakeFolder, as the
// start: the other store's wiki refused) and its stores read (takeStores;
// a new folder has none, and nothing to export), so a command run twice (the
// tests) works on the folder it was given the second time.
func (r *exportRun) openWiki(wk *wiki.Wiki, getenv func(string) string) error {
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		return err
	}
	refuseFormatNotServed(wk)
	if err := wk.Store.TakeFolder(c); err != nil {
		return err
	}
	if err := noSpaceUnderway(wk); err != nil { // before takeStores, which a space half moved would puzzle
		return err
	}
	fresh, err := newFolder(wk) // no wiki yet: its settings, if any, aren't asked
	if err != nil {
		return err
	}
	if !fresh {
		if err := takeStores(wk); err != nil {
			return err
		}
	}
	if !wk.Store.Cfg.Caps.Transfer {
		return errors.New("git isn't installed (not on PATH), and an export is a copy of the wiki's git repository.")
	}
	ownerError := wk.Store.ReposOwnerError // before any git, as the start (WikiFolderError)
	if fresh {
		ownerError = wk.Store.OwnerError
	}
	if err := ownerError(); err != nil {
		return err
	}
	if fresh {
		return noHistory(wk.Store.Cfg.Data)
	}
	repos, err := reposWithHistory(wk)
	if err != nil {
		return err
	}
	r.listed, err = listedRepos(wk, repos)
	return err
}

// newFolder: the folder taken is no wiki yet: it has no format file, and
// the git store keeps it (an export of any other is refused as git's).
func newFolder(wk *wiki.Wiki) (bool, error) {
	n, err := store.ReadFormatIn(wk.Store.Cfg.Data)
	return n == 0 && !wk.Store.KeptWhole(), err
}

// reposWithHistory: exportRepos, each with its history; an error where
// one has none, or there is no repository: never an archive of none.
func reposWithHistory(wk *wiki.Wiki) ([]exportRepo, error) {
	repos, err := exportRepos(wk)
	if err != nil {
		return nil, err
	}
	if len(repos) == 0 {
		return nil, noHistory(wk.Store.Cfg.Data)
	}
	for _, repo := range repos {
		if none, err := wk.Store.NoRepository(repo.key); err != nil {
			return nil, err
		} else if none {
			return nil, noHistory(repo.dir)
		}
	}
	return repos, nil
}

// noHistory: why the folder dir isn't exported: it has no repository.
func noHistory(dir string) error {
	return fmt.Errorf("%s keeps no history (it is no git repository), so there is nothing to export but the folder: "+
		"copy it, with Zonewiki stopped.", dir)
}

// listedRepos: the wiki's spaces (Store.ListedRepos), each that Zonewiki
// made a repository for among repos, those to clone, or an error naming
// it: it was made or moved since the stores were read, and the archive
// would hold its file without its pages. One whose folder is away is among
// repos, and refused before (NoRepository).
func listedRepos(wk *wiki.Wiki, repos []exportRepo) ([]store.RepoMade, error) {
	listed, err := wk.Store.ListedRepos()
	if err != nil {
		return nil, err
	}
	for _, m := range listed {
		if m.How != "" && !slices.ContainsFunc(repos, func(r exportRepo) bool { return string(r.key) == m.Key }) {
			return nil, fmt.Errorf("The spaces changed as the export began (%s was made or moved): export again.", m.Key)
		}
	}
	return listed, nil
}

// noSpaceUnderway: no space is halfway through a deletion for
// good (Store.SpaceUnderway), or an error: a copy made now would hold
// part of it, or what is being erased.
func noSpaceUnderway(wk *wiki.Wiki) error {
	underway, err := wk.Store.SpaceUnderway()
	if err != nil {
		return fmt.Errorf("whether a space is being deleted for good can't be told: %w", err)
	}
	if underway {
		return errors.New("A space is being deleted for good. Start Zonewiki once to finish it, then export again.")
	}
	return nil
}

// takeStores: the wiki's stores read from its folders, judged by its settings put in effect (Store.StartStores;
// the registry: which folders are its spaces). Settings that can't be
// read refuse, as a scan that fails does, and so do folders holding a
// repository no space or user in the settings has, or that isn't on
// the list of those Zonewiki made (.zone/repos), which the archive
// would leave out: never a wiki of fewer stores than it has; of a
// removed user's it says who can delete them.
func takeStores(wk *wiki.Wiki) error {
	s, err := store.SettingsIn(wk.Store.Cfg.Data)
	if err != nil {
		return fmt.Errorf("the wiki's settings can't be read (%v), and they say which of its folders are its spaces", err)
	}
	noOnes, err := wk.Store.StartStores(s)
	if err != nil {
		return err
	}
	if len(noOnes) > 0 {
		removed := ""
		if slices.ContainsFunc(noOnes, func(key string) bool {
			owner, _ := place.FolderOwner(key)
			user, mine := owner.User()
			return mine && s.Users[user] == nil
		}) {
			removed = ". An admin can delete a removed user's spaces for good under Closed on the Spaces page"
		}
		return fmt.Errorf("%s in %s: a git repository of no space or user listed in the wiki's settings, or one Zonewiki "+
			"didn't make (not in %s/%s), which the archive would leave out. Put back the settings or space files that "+
			"list it, or move it out of the wiki's folder (zonewiki space adopt THAT-FOLDER dev then takes its history in; "+
			"where an adopt of it was cut off, leave it and run the same command again), then export again (the log names which)%s", strings.Join(noOnes, ", "), wk.Store.Cfg.Data, people.StateDirName,
			store.ReposListName, removed)
	}
	return nil
}

// destination: where the archive goes and where the command speaks: a
// file that isn't there yet, named for the day in the wiki's zone unless
// --output names it, or stdout when that isn't a terminal (and then what
// it says goes to stderr).
func (r *exportRun) destination(wk *wiki.Wiki) error {
	if r.output == "" {
		r.output = "zonewiki-" + wk.Pages.FmtDate(time.Now()) + ".tar.gz"
	}
	r.said = printableWriter{r.stdout}
	if r.toStdout {
		r.said = r.stderr
		if f, ok := r.stdout.(*os.File); ok {
			if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
				return errors.New("--output - writes the archive to stdout, which is a terminal: send it to a file (> wiki.tar.gz).")
			}
		}
		return nil
	}
	out, err := filepath.Abs(r.output)
	if err != nil {
		return err
	}
	r.output = out
	if _, err := os.Lstat(out); err == nil {
		return fmt.Errorf("%s is there already: an export doesn't write over a file.", out)
	}
	return nil
}

// makeTmp: the folder the export is put together in, in --work, beside
// the file, or for stdout in the wiki's .zone/.
func (r *exportRun) makeTmp(wk *wiki.Wiki) error {
	parent := r.work
	if parent == "" && r.toStdout {
		parent = store.StateDirIn(wk.Store.Cfg.Data)
		if err := os.MkdirAll(parent, 0o777); err != nil {
			return err
		}
	} else if parent == "" {
		parent = filepath.Dir(r.output)
	}
	tmp, err := os.MkdirTemp(parent, ".zonewiki-export-")
	if err != nil {
		return err
	}
	r.tmp = tmp
	return nil
}

// exportRepo: one git repository of the wiki an export writes: its folder
// relative to ZONE_DATA ("": the top), as the archive names it, the
// folder it is in, and its store's key.
type exportRepo struct {
	folder, dir string
	key         storage.StoreKey
}

// exportRepos: the wiki's repositories (store.Repositories), each store's
// at its folder; an error where the store can't tell them (never none).
func exportRepos(wk *wiki.Wiki) ([]exportRepo, error) {
	var out []exportRepo
	repos, err := wk.Store.Repositories()
	if err != nil {
		return nil, err
	}
	for _, r := range repos {
		out = append(out, exportRepo{folder: r.Folder, dir: r.Dir, key: r.Key})
	}
	return out, nil
}

// cloneWiki: the wiki's repositories cloned into the export's folder, each
// at its folder, the top's first, and all of them as they stood at one
// moment, with the settings of then (wholeCut).
func (r *exportRun) cloneWiki(wk *wiki.Wiki) error {
	r.clone = filepath.Join(r.tmp, wikiarchive.Top)
	repos, err := exportRepos(wk)
	if err != nil {
		return err
	}
	r.repos = repos
	for _, repo := range r.repos {
		// --no-local: as a client fetches it, not a copy of the repository's
		// files, which Zonewiki packs and prunes while it runs. The clone's
		// files are plain ones (a link in the history is a file that names
		// its target), as an import's are, each as git stores it
		// (KeepFilesAsStored, before the checkout). The clone makes the repository,
		// so the call names none (gitrepo.Repo.Find); git takes repo.dir for
		// the repository's own folder and looks no further up.
		clone := r.cloneDir(repo)
		if res := transferGit(r.stop, gitrepo.Repo{Dir: r.tmp, Find: true},
			"clone", "--quiet", "--no-local", "--no-checkout", "-c", "core.symlinks=false", repo.dir, clone); res.Code != 0 {
			return fmt.Errorf("the wiki's repository couldn't be copied: %s", strings.TrimSpace(res.Stderr))
		}
		if err := history.KeepFilesAsStored(clone, false); err != nil {
			return fmt.Errorf("the copy of the repository couldn't be finished: %w", err)
		}
		if res := transferGit(r.stop, gitrepo.Repo{Dir: clone}, "reset", "--hard", "--quiet"); res.Code != 0 {
			return fmt.Errorf("the files of the copy couldn't be written: %s", strings.TrimSpace(res.Stderr))
		}
		// origin would name the folder the wiki was in.
		if res := transferGit(r.stop, gitrepo.Repo{Dir: clone}, "remote", "remove", "origin"); res.Code != 0 {
			return fmt.Errorf("the copy of the repository couldn't be finished: %s", strings.TrimSpace(res.Stderr))
		}
		history.ExcludeState(clone)
		if err := dropClonedState(clone); err != nil {
			return err
		}
	}
	return r.wholeCut(wk)
}

// readFormat: the format of the wiki's files, which the archive says:
// its root's format file (none: 0), with its word that the wiki is not
// named yet (store.FormatSaidIn). One that can't be read refuses.
func (r *exportRun) readFormat(wk *wiki.Wiki) error {
	format, unnamed, err := store.FormatSaidIn(wk.Store.Cfg.Data)
	if err != nil {
		return fmt.Errorf("the wiki's %s can't be read (%v), and the archive says which format its files are in and whether the wiki is named.",
			store.FormatFileName, err)
	}
	r.format, r.unnamed = format, unnamed
	return nil
}

// archivedRepos: the folders of the repositories the export writes, for
// its archive's list.
func (r *exportRun) archivedRepos() []string {
	var folders []string
	for _, repo := range r.repos {
		folders = append(folders, repo.folder)
	}
	return folders
}

// addUserFiles: what the users of the settings copied keep beside the wiki
// into the clone, and, once the copy is checked (checkSpaces: of what an
// import finds), the last-change table. An error where an import would refuse
// the settings copied, or make a wiki without its users of them (a slip,
// mended since): then the archive would be broken, not only without
// something.
func (r *exportRun) addUserFiles(wk *wiki.Wiki) error {
	config, names, _, err := importedSettings(r.config, false)
	if err != nil {
		return fmt.Errorf("the settings can't be read as they were copied, and an import would refuse the archive "+
			"(where that is still so, correct it; then export again): %w", err)
	}
	if len(names) == 0 && wk.Store.Settings().Users != nil { // emptied or gone for a moment, as no reload takes them (loginTakenAway)
		return fmt.Errorf("the settings (%s) named users when the export began, but name no users as copied: the archive would be without them. "+
			"Where that is still so, put them back; then export again.", people.ConfigName())
	}
	// Of users the file doesn't name (one removed since) nothing. The
	// archive keeps them a repository, at its folder
	// (wiki/<folder>/.zone/): today the top's, from where Zonewiki keeps
	// them.
	var tooBig []string
	if r.withFiles, r.usersOut, tooBig, err = exportUserFiles(wk, r.clone, names); err != nil {
		return err
	}
	r.tooBig = append(r.tooBig, tooBig...)
	if err := r.checkSpaces(wk, config, names); err != nil {
		return err
	}
	// Who changed each page before the format: a formatted wiki's pages
	// would name no one where it moves to (O2 a).
	return exportLastChange(wk, r.clone)
}

// checkSpaces: the copy holds whole spaces an import of it takes: none
// moved, was deleted, came or was first written in while it was made
// (Zonewiki may be running), whether that is still under way or done
// (ListedRepos, read after the spaces' files), and each repository has its
// user, among users of the settings copied (config, as an import writes
// them), and its file (reposKnown, the import's own check); how many of the
// spaces are closed; and without users what an import leaves out.
func (r *exportRun) checkSpaces(wk *wiki.Wiki, config string, users []string) error {
	if err := noSpaceUnderway(wk); err != nil {
		return err
	}
	if now, err := wk.Store.ListedRepos(); err != nil {
		return err
	} else if !slices.Equal(now, r.listed) {
		return errors.New("The spaces changed while the copy was made (one moved, was made or deleted, or got its first page): export again.")
	}
	files := readSpaceFiles(r.clone, config)
	r.closed = files.closed
	if len(users) == 0 {
		r.behind, r.spaces = files.left, 0
	}
	return files.reposKnown(r.archivedRepos(), users)
}

// writeArchive: the archive of the clone, to stdout or as the new file.
func (r *exportRun) writeArchive() error {
	if r.toStdout {
		return wikiarchive.Write(r.stdout, r.clone, r.archivedRepos(), r.format, r.unnamed)
	}
	size, err := r.writeArchiveFile()
	r.size = size
	return err
}

// report: what the command says when the archive is written: what it is
// without, on stderr (addLeftOut), what it holds, and the exit code.
func (r *exportRun) report() {
	for _, kind := range r.leftOut {
		fmt.Fprintf(r.stderr, "zonewiki export: %s\n", kind.short)
	}
	what := "its pages, uploads, tasks and history"
	private := "every user's private pages"
	if r.hasConfig {
		what += ", and its settings file with the users"
		if r.withFiles > 0 {
			what += ", and what they watch, have read and want mailed"
		}
		if r.spaces > 0 {
			what += ", and who is in each space"
		}
		if r.closed > 0 {
			what += fmt.Sprintf(" (%s, still closed)", history.Counted(r.closed, "closed space", "closed spaces"))
		}
		private += " and the hashes of their passwords"
	}
	where := "to stdout"
	if !r.toStdout {
		where = fmt.Sprintf("to %s (%s)", r.output, store.FormatSize(r.size))
	}
	fmt.Fprintf(r.said, "Exported the wiki %s: %s.\nKeep the file as private as the wiki: it holds %s.\n", where, what, private)
	// Last, as r.said may be stderr too: the line that says what the code means.
	switch code := r.leftOutCode(); code {
	case exportLeftOut:
		fmt.Fprintf(r.stderr, "zonewiki export: The file is written, without what is named above; %s in it names all of that (exit code %d).\n", wikiarchive.LeftOutName, code)
	case exportUntold:
		fmt.Fprintf(r.stderr, "zonewiki export: The file is written, but what isn't in it couldn't all be read or told, as said above and in its %s (exit code %d).\n", wikiarchive.LeftOutName, code)
	}
}

// leftOutCode: the exit code of an export that wrote its file: 0 only
// where the file has no list of what it is without (addLeftOut).
func (r *exportRun) leftOutCode() int {
	switch {
	case len(r.usersOut) > 0 || slices.ContainsFunc(r.leftOut, func(k leftOutKind) bool { return k.untold }):
		return exportUntold
	case len(r.leftOut) > 0:
		return exportLeftOut
	}
	return 0
}

// writeArchiveFile writes the archive of the clone as the new file output,
// for its owner alone, and returns its size. The file is there whole or not at
// all, and one that appeared meanwhile isn't written over.
func (r *exportRun) writeArchiveFile() (int64, error) {
	path := r.output
	var tmp *os.File
	var err error
	r.stop.unlessStopped(func() {
		if tmp, err = os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*"); err == nil { // mode 0600
			r.halfFile = tmp.Name()
		}
	})
	if err != nil {
		return 0, err
	}
	defer os.Remove(tmp.Name())
	if err = wikiarchive.Write(tmp, r.clone, r.archivedRepos(), r.format, r.unnamed); err == nil {
		err = tmp.Sync()
	}
	st, serr := tmp.Stat()
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = serr
	}
	if err != nil {
		return 0, err
	}
	// A link fails where the file is there by now; a filesystem without
	// links gets a rename.
	if err := os.Link(tmp.Name(), path); errors.Is(err, fs.ErrExist) {
		return 0, fmt.Errorf("%s is there already: an export doesn't write over a file.", path)
	} else if err != nil {
		if err := os.Rename(tmp.Name(), path); err != nil {
			return 0, err
		}
	}
	return st.Size(), nil
}
