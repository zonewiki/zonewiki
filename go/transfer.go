// Moving a whole wiki (Moving a wiki in docs/spec/deployment.md): zonewiki
// export writes it to one file, zonewiki import makes a wiki from such a
// file in an empty folder. The file is a clone of the wiki's git repository
// with its settings file beside it, and what each user keeps beside the wiki
// (transferstate.go: what they watch, have seen and want mailed), so a wiki
// moves with its history and with its users, who sign in as before
// (internal/wikiarchive).
//
// An export reads the wiki as a git client would, so it works while Zonewiki
// runs. An import takes the file for what anyone may have made (a hosted
// Zonewiki imports its customers' uploads): it reads the history's objects and
// refs, the settings file and the users' files, fetches the history into a repository of its
// own and checks the files out of that, so the archive's hooks, git config
// and work tree are never used.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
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

const importUsage = `Usage: zonewiki import [--max-size SIZE] [--users-only] [--work FOLDER] FILE
  make the wiki in ZONE_DATA from a file zonewiki export wrote (-: read it from stdin).
  ZONE_DATA must be an empty folder: an import makes a whole wiki and never adds to one.
  The settings that are a host's (hosts, base-url, git-remote, trusted-proxies, storage-max)
  stay in the file; everyone signs in again, with the password they had.`

// transferTimeout: how long one git call of an export or an import may
// take: the clone, the fetch or the checkout of a whole wiki.
const transferTimeout = time.Hour

// transferGit runs git in repo (gitrepo.Repo{Dir: dir} names dir's
// repository: never one around dir), for as long as a whole wiki takes,
// or until the command is stopped (stop, onInterrupt's; nil: never).
// Ended by the stop, it waits for the stop's exit rather than go on to
// the next step (unlessStopped).
func transferGit(stop *transferStop, repo gitrepo.Repo, args ...string) store.GitResult {
	var res store.GitResult
	stop.unlessStopped(func() { res = repo.Run(stop.context(), gitrepo.Call{Timeout: transferTimeout}, args...) })
	return res
}

// transferStop: what onInterrupt hands a command for its git calls
// (transferGit): ctx, ended when the command is stopped, and running,
// held by the git call that runs, which the stop waits for.
type transferStop struct {
	ctx     context.Context
	running sync.Mutex
}

// context: what ends the command's git calls; a nil stop's never ends.
func (stop *transferStop) context() context.Context {
	if stop == nil {
		return context.Background()
	}
	return stop.ctx
}

// unlessStopped runs do, which the stop waits for before its cleanup, so
// do is short or ends with stop.ctx; once the command is stopped it doesn't
// run it, but waits for the stop's exit. A nil stop is never stopped.
func (stop *transferStop) unlessStopped(do func()) {
	if stop == nil {
		do()
		return
	}
	stop.running.Lock()
	if stop.ctx.Err() == nil {
		do()
	}
	stop.running.Unlock()
	if stop.ctx.Err() != nil {
		select {}
	}
}

// onInterrupt runs cleanup and exits when the command is stopped (^C, a
// kill), after it has ended the git the command runs (transferGit, with
// what it returns) and waited for it: git runs in a process group of its
// own (gitrepo), which the terminal's ^C doesn't reach, and went on
// writing into the folder cleanup removes. The returned function ends
// that, once the command is done.
func onInterrupt(cleanup func()) (*transferStop, func()) {
	return onInterruptExit(130, cleanup, os.Interrupt, syscall.SIGTERM)
}

// onInterruptExit: onInterrupt, its exit code code, on the signals sigs.
// A command that writes files of its own between its git calls holds
// stop.running while it writes each, so that cleanup never runs beside
// such a write.
func onInterruptExit(code int, cleanup func(), sigs ...os.Signal) (*transferStop, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	stop := &transferStop{ctx: ctx}
	ch, done := make(chan os.Signal, 1), make(chan struct{})
	signal.Notify(ch, sigs...)
	go func() {
		select {
		case <-ch:
			cancel() // gitrepo kills git's group
			stop.running.Lock()
			cleanup()
			os.Exit(code)
		case <-done:
		}
	}()
	return stop, func() { signal.Stop(ch); close(done) }
}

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
	if r.listed, err = listedRepos(wk, repos); err != nil {
		return err
	}
	return noMoveOpen(wk) // asked again once the copies are made (wholeCut), which may take an hour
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

// leftOutHead: how the archive's list of what it is without begins
// (addLeftOut).
const leftOutHead = "What this export of the wiki left out, or an import of this archive will leave out: the texts and files named below, each as it says there.\n\n"

// leftOutKind: one kind of thing the archive is without: a line for stderr
// (short), which names the first three and counts the rest, and for the
// archive's list, which names each, the sentence they stand under (whole)
// and all their names; untold where something couldn't be read or looked
// into, so that these may not be all.
type leftOutKind struct {
	short, whole string
	names        []string
	untold       bool
}

// asUntold: k, of what couldn't be read or looked into.
func (k leftOutKind) asUntold() leftOutKind { k.untold = true; return k }

// leftOutNames: the kind that says is said of names, with what to do about
// them; more is said after the short form's names alone.
func leftOutNames(says string, names []string, more, todo string) leftOutKind {
	return leftOutKind{short: says + ": " + shownNames(names) + more + ". " + todo, whole: says + ". " + todo, names: names}
}

// addLeftOut: what the archive is without (leftOutKinds), for stderr once
// it is written (report) and, every name of it, as a file in it, for
// whoever gets the archive alone: a hosted wiki's owner, who may delete the
// wiki next. No file where nothing was left out. The file says no path of
// this computer (withoutHostPaths), as the archive doesn't (cloneWiki). It
// isn't cut: git's answer, held whole already, is as long.
func (r *exportRun) addLeftOut(wk *wiki.Wiki) error {
	var err error
	if r.leftOut, err = r.leftOutKinds(wk); err != nil {
		return err
	}
	var list strings.Builder
	for _, left := range r.usersOut { // stderr has it already, as the log
		fmt.Fprintf(&list, "Zonewiki: %s\n", oneLine(withoutHostPaths(wk.Store.Cfg.Data, left)))
	}
	for _, kind := range r.leftOut {
		fmt.Fprintf(&list, "zonewiki export: %s\n", kind.whole)
		for _, name := range kind.names {
			fmt.Fprintf(&list, "  %s\n", oneLine(name))
		}
	}
	if list.Len() == 0 {
		return nil
	}
	if err := atomicfile.WriteOwnerOnly(filepath.Join(r.clone, wikiarchive.LeftOutName), leftOutHead+oplog.Printable(list.String())); err != nil {
		return fmt.Errorf("the archive's list of what isn't in it couldn't be written: %w", err)
	}
	return nil
}

// quotedPathRE: a path from the root as git quotes one in what it says,
// and in it the last name.
var quotedPathRE = regexp.MustCompile(`'/(?:[^']*/)?([^'/]+)/?'`)

// withoutHostPaths: said, an error of git's or of a read, with what is in
// the wiki's folder data named from there, and of any other path git
// quotes (a git store kept elsewhere) the last name alone.
func withoutHostPaths(data, said string) string {
	said = strings.NewReplacer("'"+data+"/", "'", " "+data+"/", " ").Replace(said)
	return quotedPathRE.ReplaceAllString(said, "'$1'")
}

// leftOutKinds: what the archive is without, or an import of it will be:
// none where that is nothing. An error where the copy itself can't be read.
func (r *exportRun) leftOutKinds(wk *wiki.Wiki) ([]leftOutKind, error) {
	// In this order: a draft its user saves meanwhile is a change git is asked
	// about after it, and that one committed meanwhile committedSince's.
	kinds := draftKinds(wk)
	kinds = append(kinds, notInGitKinds(wk, r.stop, r.tmp)...)
	since, err := r.committedSinceKinds(wk)
	if err != nil {
		return nil, err
	}
	kinds = append(kinds, since...)
	if n := len(r.tooBig); n > 0 {
		kinds = append(kinds, leftOutKind{
			short: fmt.Sprintf("%s %s too big to take along, and isn't in the export: copy it by hand.",
				shownNames(r.tooBig), map[bool]string{true: "is", false: "are"}[n == 1]),
			whole: history.Counted(n, "file is", "files are") + " too big to take along, and not in the export. Copy such a file by hand.",
			names: r.tooBig})
	}
	plain := func(before, after string) { // around the archive's word: in the list "this file" would be the list
		kinds = append(kinds, leftOutKind{short: before + " this file " + after, whole: before + " this archive " + after})
	}
	if slices.Contains(r.tooBig, people.SpaceFileName(place.MainSpaceFile)) {
		plain("where", "is imported, the main space is no one's until an admin says who is in it.")
	}
	for _, left := range r.behind {
		plain("an import of", "leaves out "+left+".")
	}
	return kinds, nil
}

// draftKinds: the texts users left in the editor that still wait for them
// (WaitingDrafts), each by its file, its user and its page, and the folders
// of such texts that can't be looked into.
func draftKinds(wk *wiki.Wiki) (kinds []leftOutKind) {
	drafts, unread := wk.WaitingDrafts()
	var names []string
	damaged := false
	for _, d := range drafts {
		says := "of the page " + d.Page
		if d.User != "" {
			says = d.User + "'s, " + says
		}
		if d.Unread != "" {
			says += "; it can't be read: " + d.Unread
			damaged = true
		}
		names = append(names, d.File+" ("+says+")")
	}
	if n := len(names); n > 0 {
		kind := leftOutNames(
			history.Counted(n, "text left unsaved in the editor isn't", "texts left unsaved in the editor aren't")+" in the export", names, "",
			"Whose text it is opens the page's editor, which offers it: Keep mine or Merge by hand puts it into the page, Reload theirs into the page's history. Then export again, or copy the file by hand.")
		kind.untold = damaged
		kinds = append(kinds, kind)
	}
	if len(unread) > 0 {
		kinds = append(kinds, leftOutNames("whether more texts were left unsaved in the editor can't be told, and none of these folders is in the export", unread, "",
			"Make them readable (a link: put what it leads to in its place) and export again, or copy them by hand.").asUntold())
	}
	return kinds
}

// notInGitKinds: which files of the wiki the archive is without, as git
// doesn't hold them (notInGit, which has stop and tmp): those to commit, those whose
// changes git was told not to look at, and those no commit brings along, as
// git ignores them or they are another repository's.
func notInGitKinds(wk *wiki.Wiki, stop *transferStop, tmp string) (kinds []leftOutKind) {
	held, err := notInGit(wk, stop, tmp)
	if err != nil {
		says := "which files git doesn't hold (changes not committed yet, files git ignores), and so aren't in the export, can't all be told"
		kinds = append(kinds, leftOutKind{says + ": " + err.Error(), says + ":", held.untold, true})
	}
	if n := len(held.pending); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file holds changes", "files hold changes")+" that aren't committed yet, and those changes aren't in the export",
			held.pending, "",
			"Zonewiki commits a page's text at Done or at its next change: open and save what should come along, then export again."))
	}
	if n := len(held.marked); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file holds changes", "files hold changes")+" that git was told not to look at (assume-unchanged, skip-worktree), and those changes aren't in the export",
			held.marked, "",
			"To take them along, take the marks off in the space's folder (git update-index --no-assume-unchanged FILE, then git update-index --no-skip-worktree FILE), commit the file and export again, or copy it by hand."))
	}
	if n := len(held.ignored); n > 0 {
		more := ""
		if n > 3 {
			more = " (git status --ignored in a space's folder lists them)"
		}
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file that git ignores (.gitignore) isn't", "files that git ignores (.gitignore) aren't")+" in the export, and committing (Done) won't change that",
			held.ignored, more,
			"To take such a file along, take the line that names it out of .gitignore (git check-ignore -v FILE says which line, and where a rule is kept elsewhere), commit the file and export again, or copy it by hand."))
	}
	if n := len(held.repos); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "git repository is", "git repositories are")+" inside a space's folder, and committing takes none of the files there, so they aren't in the export",
			held.repos, "",
			"Copy such a folder by hand, or move its files to a folder of the space that is no repository, commit them and export again."))
	}
	return kinds
}

// committedSinceKinds: the files committed since the copy was made
// (committedSince), which the archive has as they were then, or not at all.
func (r *exportRun) committedSinceKinds(wk *wiki.Wiki) (kinds []leftOutKind, err error) {
	files, untold, err := r.committedSince(wk.Store.Cfg.Data)
	if err != nil {
		return nil, err
	}
	if len(untold) > 0 {
		kinds = append(kinds, leftOutNames("which files changed while the export was made can't all be told", untold, "", "Export again.").asUntold())
	}
	if n := len(files); n > 0 {
		kinds = append(kinds, leftOutNames(
			history.Counted(n, "file", "files")+" changed while the export was made, and those changes aren't in it", files, "",
			"Export again to take them along, best when fewer people write in the wiki."))
	}
	return kinds, nil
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

// notHeld: the wiki's files a clone, and so an export, is without, each
// named from the wiki's folder: pending, with changes not committed yet (an
// auto-save, an edit on disk, a new file); ignored, those git ignores and
// doesn't track, of what may be content (ignoredTold); repos, the git
// repositories inside a space's folder, none of whose files a commit takes
// (at most a gitlink, the name of a commit of theirs); marked, with changes
// git was told not to look at (unmarkedIndex); untold, a line for
// each reason why these aren't all, without this computer's paths.
type notHeld struct{ pending, ignored, repos, marked, untold []string }

// notInGit: what of the wiki git doesn't hold as it is, in each of its
// repositories. Read without taking git's locks (no git call does:
// gitrepo), which a running Zonewiki's commits need; an index of its own,
// where it needs one (unmarkedIndex), is in the folder tmp ("": the
// system's for such files) as long as it runs. An error where the
// repositories can't be told, or git couldn't look everywhere, beside the
// files it found: never "none".
func notInGit(wk *wiki.Wiki, stop *transferStop, tmp string) (notHeld, error) {
	var held notHeld
	repos, err := exportRepos(wk)
	if err != nil {
		held.untold = []string{err.Error()}
		return held, err
	}
	var failed []error
	for _, repo := range repos {
		// said: what git said against its answer r to the command.
		said := func(command string, r store.GitResult) {
			why := strings.TrimSpace(r.Stderr)
			if r.Code != 0 && why == "" {
				why = fmt.Sprintf("exit code %d", r.Code)
			}
			if why == "" { // with exit code 0 too: a folder it couldn't open is only a warning
				return
			}
			failed = append(failed, fmt.Errorf("git %s in %s: %s", command, repo.dir, shownNames(strings.Split(why, "\n"))))
			for _, line := range strings.Split(withoutHostPaths(wk.Store.Cfg.Data, why), "\n") {
				held.untold = append(held.untold, fmt.Sprintf("git %s in %s: %s", command, cmp.Or(repo.folder, "the wiki's folder"), line))
			}
		}
		folder := ""
		if repo.folder != "" {
			folder = repo.folder + "/"
		}
		// -z: each name as it is, never git's quoted text ("K\303\274ndigung.md").
		listed := transferGit(stop, gitrepo.Repo{Dir: repo.dir}, "ls-files", "--stage", "-v", "-z")
		said("ls-files", listed)
		marked := held.addListed(folder, repo.dir, listed.Stdout)
		asked := gitrepo.Repo{Dir: repo.dir}
		if listed.Code == 0 && slices.Contains(slices.Collect(maps.Values(marked)), true) { // of a list cut short the rest would look deleted
			var index string
			var r store.GitResult
			stop.unlessStopped(func() { index, r = unmarkedIndex(stop.context(), repo.dir, tmp, listed.Stdout) })
			said("update-index", r)
			if r.Code == 0 {
				asked.Env = []string{"GIT_INDEX_FILE=" + index}
				defer os.RemoveAll(filepath.Dir(index))
			}
		}
		// No renames, so each entry is one name; each ignored file, not its folder.
		status := transferGit(stop, asked, "status", "--porcelain", "-z", "--untracked-files=all", "--no-renames", "--ignored=traditional")
		said("status", status)
		rules := wk.Access.SpaceStoreRules(string(repo.key))
		for _, entry := range strings.Split(status.Stdout, "\x00") {
			held.addStatus(folder, rules, marked, entry)
		}
	}
	return held, errors.Join(failed...)
}

// addListed adds the repositories that git ls-files --stage -v names in the
// repository dir at folder ("H 160000 <commit> 0\t<path>": one committed as a
// gitlink is no change to git status). marked: the files git was told not to
// look at, by name; false for one marked skip-worktree that isn't in the
// folder: a sparse checkout's, which the history holds.
func (h *notHeld) addListed(folder, dir, listed string) (marked map[string]bool) {
	marked = map[string]bool{}
	for _, entry := range strings.Split(listed, "\x00") {
		meta, name, ok := strings.Cut(entry, "\t")
		tag, meta, _ := strings.Cut(meta, " ")
		skipped := strings.EqualFold(tag, "S") // skip-worktree; a small letter: assume-unchanged
		switch {
		case !ok:
		case strings.HasPrefix(meta, "160000 "):
			h.repos = append(h.repos, folder+name+"/")
		case skipped || tag != strings.ToUpper(tag):
			_, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(name)))
			gone := errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR)
			marked[name] = !skipped || !gone
		}
	}
	return marked
}

// unmarkedIndex: an index of the repository dir, in a folder of its own in
// tmp, with the files listed (git ls-files --stage -v -z) and no mark on any,
// so that git status looks at them all; the repository's own keeps the marks.
// r: git's answer, no index where its Code isn't 0. It writes into tmp, which
// a stop removes: run by unlessStopped, and ended by ctx.
func unmarkedIndex(ctx context.Context, dir, tmp, listed string) (index string, r store.GitResult) {
	own, err := os.MkdirTemp(tmp, "zonewiki-index-")
	if err != nil { // without tmp's path: the archive's list says it too
		return "", store.GitResult{Code: 1, Stderr: "no folder for an index of the export's own: " + atomicfile.WithoutPath(err).Error()}
	}
	index, err = filepath.Abs(filepath.Join(own, "index")) // git runs in dir
	if err != nil {
		os.RemoveAll(own)
		return "", store.GitResult{Code: 1, Stderr: err.Error()}
	}
	var entries strings.Builder
	for _, entry := range strings.SplitAfter(listed, "\x00") {
		_, untagged, _ := strings.Cut(entry, " ")
		entries.WriteString(untagged)
	}
	// An entry put in has no mark, unless the user's settings give it one; nor
	// is a part of the index split off, into the repository.
	r = gitrepo.Repo{Dir: dir, Env: []string{"GIT_INDEX_FILE=" + index}}.Run(ctx,
		gitrepo.Call{Timeout: transferTimeout, Input: entries.String()},
		"-c", "core.ignoreStat=false", "-c", "core.splitIndex=false", "update-index", "-z", "--index-info")
	if r.Code != 0 {
		os.RemoveAll(own)
	}
	return index, r
}

// addStatus adds what an entry of git status names, in a store held to
// rules at folder ("" or ending in "/"), whose files marked git was told not
// to look at (addListed).
func (h *notHeld) addStatus(folder string, rules storage.NameRules, marked map[string]bool, entry string) {
	if len(entry) <= 3 {
		return
	}
	name, isIgnored := entry[3:], entry[0] == '!'
	there, isMarked := marked[name]
	switch {
	case isMarked && !there && entry[:2] == " D": // a sparse checkout's
	case isIgnored && !ignoredTold(rules, name):
	case strings.HasSuffix(name, "/"): // a repository, which git doesn't look into
		h.repos = append(h.repos, folder+name)
	case isIgnored:
		h.ignored = append(h.ignored, folder+name)
	case isMarked:
		h.marked = append(h.marked, folder+name)
	default:
		h.pending = append(h.pending, folder+name)
	}
}

// ignoredTold: the ignored file name of a store held to rules is one an
// export names: a page, an upload or a task file, as the store tells them,
// or a markdown file whose name the wiki refuses as a page's
// (refusedPage), a text all the same; no editor's backup, temp file or
// other file put there by hand. A name that
// ends in "/" is a repository inside the store, which git doesn't look
// into: told as a markdown file in it would be.
func ignoredTold(rules storage.NameRules, name string) bool {
	if strings.HasSuffix(name, "/") {
		name += "page.md"
	}
	kind := storage.KindOf(rules, name)
	return kind == storage.KindPage || kind != storage.KindOther && rules.FileOK(name) || refusedPage(rules, name)
}

// refusedPage: name is a markdown file's, whatever the page rule says of
// it (a folder "_old", a "\" in it, ".MD"), and not in what the store or
// git keeps for itself (CleanRel, which refuses a "\" anywhere too).
func refusedPage(rules storage.NameRules, name string) bool {
	return strings.EqualFold(filepath.Ext(name), ".md") && rules.CleanRel(strings.ReplaceAll(name, `\`, "_"))
}

// printableWriter: what the host's commands say (export, import),
// with names read from files in it (a folder's, an archive's entries and
// lines), as a terminal may be shown it (oplog.Printable): such a name
// can't clear the screen or set the window's title. Each write is a whole
// message, as fmt writes one; never the archive itself.
type printableWriter struct{ w io.Writer }

func (p printableWriter) Write(b []byte) (int, error) {
	if _, err := io.WriteString(p.w, oplog.Printable(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

// shownNames: the first three of names, and how many more there are, on
// one line: a line break in a name can't begin one that looks Zonewiki's.
func shownNames(names []string) string {
	shown := strings.Join(names[:min(len(names), 3)], ", ")
	if len(names) > 3 {
		shown += fmt.Sprintf(" and %d more", len(names)-3)
	}
	return oneLine(shown)
}

// oneLine: s with each line break in it, Unicode's own two too, written as
// Go escapes it.
func oneLine(s string) string {
	return strings.NewReplacer("\n", `\n`, "\u2028", `\u2028`, "\u2029", `\u2029`).Replace(s)
}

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

// tooBig: the refusal of a wiki bigger than --max-size.
func (r *importRun) tooBig() error {
	return fmt.Errorf("the wiki in the archive takes more than %s (--max-size).", store.FormatSize(r.max))
}

// historyError: the refusal of a history git couldn't read.
func historyError(res store.GitResult) error {
	return fmt.Errorf("the archive's history can't be read: %s", strings.TrimSpace(res.Stderr))
}

// unpack: the archive unpacked, its repositories at a wiki's places
// (archivePlaces), and the branch each had checked out. With the one at
// the top the users' files are those at wiki/.zone/ (readUserFiles).
func (r *importRun) unpack(in io.Reader) error {
	found, err := wikiarchive.Read(in, r.unpacked, r.max)
	if errors.Is(err, wikiarchive.ErrTooBig) && r.max > 0 {
		return r.tooBig()
	} else if err != nil {
		return err
	}
	r.found = found
	if err := archivePlaces(found.Repos); err != nil {
		return err
	}
	r.src = filepath.Join(r.unpacked, wikiarchive.Top)
	r.branches = map[string]string{}
	for _, folder := range found.Repos {
		branch, err := archiveBranch(filepath.Join(r.src, filepath.FromSlash(folder), ".git", "HEAD"))
		if err != nil {
			return inArchiveRepo(folder, err)
		}
		r.branches[folder] = branch
	}
	return nil
}

// archivePlaces: the archive's repositories are where a wiki keeps
// them: one at its top (a wiki kept whole), or each at a store's place
// (place.IsStoreKey: main, a space's name, ~/<user>/<space>) in a
// wiki kept in a store per space. Any other is refused: a repository
// beside the top's, or at no store's place, would land where no store
// reads it, and the wiki would be imported without it.
func archivePlaces(folders []string) error {
	if slices.Equal(folders, []string{""}) {
		return nil
	}
	var shown []string
	for _, folder := range folders {
		shown = append(shown, cmp.Or(folder, "its top"))
	}
	for i, folder := range folders {
		if !place.IsStoreKey(folder) {
			return fmt.Errorf("the wiki in the archive is kept in %s (%s), and %s is no place a wiki keeps a repository at "+
				"(main, a space's name and ~/<user>/<space>): no Zonewiki (%s) would read it there.",
				history.Counted(len(folders), "git repository", "git repositories"), shownNames(shown), shown[i], store.Version)
		}
	}
	return nil
}

// inArchiveRepo: err of the archive's repository in folder, which it
// names where the archive has repositories a space ("": the top's).
func inArchiveRepo(folder string, err error) error {
	if folder == "" {
		return err
	}
	return fmt.Errorf("%s: %w", folder, err)
}

// repoDir: where the repository of the archive in folder is made in the
// stage.
func (r *importRun) repoDir(folder string) string {
	return filepath.Join(r.wiki, filepath.FromSlash(folder))
}

// readSettings: the archive's settings file as the import writes it, and
// what the users kept beside the wiki.
func (r *importRun) readSettings() error {
	if r.found.Config {
		b, err := os.ReadFile(filepath.Join(r.src, people.StateDirName, "config"))
		if err != nil {
			return err
		}
		if r.config, r.users, r.left, err = importedSettings(string(b), r.usersOnly); err != nil {
			return fmt.Errorf("the archive's settings file: %v", err)
		}
	}
	// What the users kept beside the wiki, read now (the unpacked archive
	// goes before the wiki's files come) and written with the settings.
	r.theirs = readUserFiles(r.src, r.users)
	r.spaces = readSpaceFiles(r.src, r.config)
	return nil
}

// archiveFormat: the format of the archive's wiki, judged before
// anything is fetched. One above what this Zonewiki knows a newer Zonewiki
// wrote: refused. Kept in a store per space it is ReposFormat, the one
// format that keeps a repository a space: a list of format 2, from before
// the list said it, is of that one; a list saying another is refused. Kept
// whole, one repository at its top, it is an older wiki's, refused
// (olderWikiError). A format file in the archive's .zone refuses
// (formatFileInState).
func (r *importRun) archiveFormat() error {
	if err := r.formatFileInState(); err != nil {
		return err
	}
	switch n := r.found.WikiFormat; {
	case n > store.WikiFormat:
		return newerFormatError(n, "its list of repositories")
	case slices.Equal(r.found.Repos, []string{""}):
		return r.olderWikiError()
	case r.found.HasWikiFormat && n != store.ReposFormat:
		return fmt.Errorf("the archive says the wiki's files are in format %d, and keeps them in a repository per space, "+
			"which only format %d does: it can't be read as either. Export the wiki again.", n, store.ReposFormat)
	}
	return nil
}

// formatFileInState: the archive's .zone/format (wikiarchive's
// StateFormat), which an export never writes there (its list says the
// format), refused with the format it says, never passed by (one that
// can't be read Read refused).
func (r *importRun) formatFileInState() error {
	name := ".zone/" + wikiarchive.StateFormatName
	switch n := r.found.StateFormat; {
	case n == 0:
		return nil
	case n > store.WikiFormat:
		return newerFormatError(n, name)
	default:
		return fmt.Errorf("the archive holds %s (format %d), which zonewiki export doesn't write there: "+
			"export the wiki again.", name, n)
	}
}

// olderWikiError: why the archive of a wiki kept whole, one repository at
// its top, isn't imported, by the format its list says: format 3, which
// Zonewiki 0.9 imports and changes; an older one, Zonewiki 0.8's; or none
// said, as in an archive from before the list did, which may be either.
func (r *importRun) olderWikiError() error {
	const by09 = "import it with Zonewiki 0.9, run its zonewiki format on it there, and export it again"
	switch n := r.found.WikiFormat; {
	case !r.found.HasWikiFormat:
		return fmt.Errorf("the wiki in the archive is kept in one git repository, as before format %d, which this Zonewiki doesn't import: "+
			"if its %s says %d, %s; if it says less or isn't there, the wiki is of Zonewiki 0.8 or older, whose own zonewiki import takes the archive.",
			store.ReposFormat, store.OldFormatFileName, store.TabsFormat, by09)
	case n == store.ReposFormat:
		return fmt.Errorf("the archive says the wiki's files are in format %d, and keeps them in one repository, "+
			"which only older formats do: it can't be read as either. Export the wiki again.", n)
	case n == store.TabsFormat:
		return fmt.Errorf("the wiki in the archive is in format %d, and this Zonewiki imports format %d only: %s.", n, store.ReposFormat, by09)
	case n == 0:
		return importNoUpgrade(fmt.Sprintf("has no format file, as one of Zonewiki 0.8 or older from before %s", store.OldFormatFileName))
	default:
		return importNoUpgrade(fmt.Sprintf("is in format %d (%s), from Zonewiki 0.8 or older", n, store.OldFormatFileName))
	}
}

// importNoUpgrade: why the archive of a wiki of Zonewiki 0.8 or older, as
// from says, isn't imported: neither this release nor 0.9 opens it.
func importNoUpgrade(from string) error {
	return fmt.Errorf("the wiki in the archive %s: %s, whose own zonewiki import takes the archive.", from, store.NoUpgradeFrom08())
}

// newerFormatError: an archive's wiki in format n, which a newer Zonewiki
// wrote, as where (in the archive) says.
func newerFormatError(n int, where string) error {
	return fmt.Errorf("the wiki in the archive is in format %d (%s), which a newer Zonewiki wrote; this one (%s) knows format %d "+
		"and would misread it. Import it with the newer Zonewiki.", n, where, store.Version, store.WikiFormat)
}

// checkRepoOwners: each of the archive's repositories is one its settings
// and spaces' files list, and none of those files leaves untold whether
// its space is closed (spaceFiles.reposKnown).
func (r *importRun) checkRepoOwners() error { return r.spaces.reposKnown(r.found.Repos, r.users) }

// fetchHistory: each repository's history fetched into one made here
// at its folder (fetchRepo). The size of all of them is checked before
// any files are checked out, and the unpacked archive in the stage goes
// after. A failure in any leaves the stage, which giveUp removes whole:
// never some repositories of the wiki without the rest.
func (r *importRun) fetchHistory() error {
	r.wiki = filepath.Join(r.stage, wikiarchive.Top)
	if err := os.Mkdir(r.wiki, 0o777); err != nil {
		return err
	}
	var files int64
	for _, folder := range r.found.Repos {
		if err := r.fetchRepo(folder); err != nil {
			return inArchiveRepo(folder, err)
		}
		if r.max == 0 {
			continue
		}
		n, err := checkedOutSize(r.stop, r.repoDir(folder))
		if err != nil {
			return inArchiveRepo(folder, err)
		}
		if files += n; r.found.Bytes+files > r.max {
			return r.tooBig()
		}
	}
	for _, folder := range r.found.Repos {
		if res := transferGit(r.stop, gitrepo.Repo{Dir: r.repoDir(folder)}, "reset", "--hard", "--quiet"); res.Code != 0 {
			return inArchiveRepo(folder, historyError(res))
		}
	}
	if r.work == "" {
		_ = os.RemoveAll(r.unpacked) // its room, before the wiki's own files take theirs
	}
	return nil
}

// fetchRepo: the history of the archive's repository in folder fetched
// into one made here, at its folder in the stage: what git runs and reads
// is this one's config, never the archive's.
func (r *importRun) fetchRepo(folder string) error {
	dir, branch := r.repoDir(folder), r.branches[folder]
	if err := os.MkdirAll(dir, 0o777); err != nil {
		return err
	}
	for _, step := range [][]string{
		{"init", "--quiet"},
		// A link in the history is checked out as a file that names its
		// target: nothing in the wiki's folder points out of it.
		{"config", "core.symlinks", "false"},
		{"check-ref-format", branch},
		{"-c", "transfer.fsckObjects=true", "fetch", "--quiet", "--no-tags", "--update-head-ok",
			filepath.Join(r.src, filepath.FromSlash(folder), ".git"), "+refs/heads/*:refs/heads/*", "+refs/tags/*:refs/tags/*"},
		{"rev-parse", "--verify", "--quiet", branch + "^{commit}"},
		{"symbolic-ref", "HEAD", branch},
	} {
		if res := transferGit(r.stop, gitrepo.Repo{Dir: dir}, step...); res.Code != 0 {
			if step[0] == "rev-parse" {
				return fmt.Errorf("the archive's repository has no commit on its branch %s.", strings.TrimPrefix(branch, "refs/heads/"))
			}
			return historyError(res)
		}
	}
	// Before the checkout: a .gitattributes in the history does nothing,
	// so a file takes the room checkedOutSize counts, and no filter of the
	// host's git config runs on it.
	return history.KeepFilesAsStored(dir, false)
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
	if n := len(r.spaces.private); n > 0 {
		fmt.Fprintf(r.stdout, "Private spaces came along (%s).\n", history.Counted(n, "private space", "private spaces"))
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

// headRE: what .git/HEAD says when a branch is checked out.
var headRE = regexp.MustCompile(`^ref: (refs/heads/[^\s]+)\s*$`)

// archiveBranch: the branch the archive's repository had checked out, as a
// ref: the one whose files become the wiki's.
func archiveBranch(head string) (string, error) {
	b, err := os.ReadFile(head)
	if err != nil {
		return "", err
	}
	m := headRE.FindStringSubmatch(string(b))
	if m == nil || len(b) > 1024 {
		return "", errors.New("the archive's repository has no branch checked out (its HEAD names none)")
	}
	return m[1], nil
}

// checkedOutSize: how many bytes the files of the commit at HEAD take once
// they are checked out, asked before they are: a history compresses, so a
// small one can hold files far bigger than itself.
func checkedOutSize(stop *transferStop, wiki string) (int64, error) {
	r := transferGit(stop, gitrepo.Repo{Dir: wiki}, "ls-tree", "-r", "-l", "HEAD")
	if r.Code != 0 {
		return 0, fmt.Errorf("the archive's history can't be read: %s", strings.TrimSpace(r.Stderr))
	}
	var total int64
	for _, line := range strings.Split(r.Stdout, "\n") {
		// "<mode> blob <sha> <size>\t<path>"; a submodule's line has "-".
		meta, _, _ := strings.Cut(line, "\t")
		if f := strings.Fields(meta); len(f) == 4 {
			if n, err := strconv.ParseInt(f[3], 10, 64); err == nil {
				total += n
			}
		}
	}
	return total, nil
}

// importedSettings: the settings file an import writes, from the archive's
// text: without the settings that are a host's (HostKeys), and with
// usersOnly without any but the users, the groups and UsersOnlyKeys. Also
// the users' names and the keys left out. An error for a file Zonewiki
// wouldn't start with, as it stands after that.
func importedSettings(text string, usersOnly bool) (out string, users, left []string, err error) {
	f, err := people.ParseConfig(text)
	if err != nil {
		return "", nil, nil, err
	}
	for _, key := range people.ConfigKeys {
		if _, set := f.Top[key]; !set {
			continue
		}
		if slices.Contains(people.HostKeys, key) || usersOnly && !slices.Contains(people.UsersOnlyKeys, key) {
			f.Unset("", key)
			left = append(left, key)
		}
	}
	if usersOnly {
		// A user's address counts as not confirmed on the host a wiki moves
		// to, which answers for the mail it sends: its owner confirms it
		// there (email.go).
		for _, u := range f.Users {
			if email := u.Values["email"].Value; email != "" {
				f.Unset(u.Name, "email")
				f.Set(u.Name, "email-pending", email)
			}
		}
	}
	out = f.Text()
	if f, err = people.ParseConfig(out); err == nil {
		_, err = people.LoadSettings(f)
	}
	if err != nil {
		return "", nil, nil, err
	}
	for _, u := range f.Users {
		users = append(users, u.Name)
	}
	return out, users, left, nil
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
