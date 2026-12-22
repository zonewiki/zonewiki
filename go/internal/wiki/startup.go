// A wiki's start: its settings and folder opened and checked, the settings
// file taken and the wiki's format checked, the wiki made ready (git, the
// users' folders, the home page, what an earlier run left, the task
// files), the semantic index started; and what stops a start (fatal).
// main calls them in that order before it makes the server (server.go).

package wiki

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"time"
	"zonewiki/internal/tasks"

	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// OpenFolder: the settings (the environment's and the wiki's settings
// file), then the folder taken (TakeFolder, which only reads) and its
// lock (lockFolder) before anything is said of it or written there, then
// the folder checked (folderError); it returns the settings file.
func (wk *Wiki) OpenFolder(initWiki bool) *Settings {
	c, s, err := wk.Store.LoadConfig(store.Environ)
	if err != nil {
		Fatal(err)
	}
	c.Init = c.Init || initWiki
	taken := wk.Store.TakeFolder(c) // sets Cfg, which names the folder the lock is of
	wk.lockFolder()
	if c.Init { // before the format's check, which refuses a folder of files (P3 b)
		if err := wk.Store.InitFolder(initAsk(os.Stdin, os.Stderr)); err != nil {
			Fatal(err)
		}
		taken = wk.Store.TakeFolder(c)
	}
	if taken != nil {
		Fatal(taken)
	}
	if err := wk.folderError(); err != nil {
		Fatal(err)
	}
	return s
}

// initAsk: InitFolder's question asked on out and answered on in, both
// terminals (isTerminal): y or yes is yes, anything else (Enter too) no;
// where either is none (a pipe, a file, the null device of a service,
// another device, a log), no one is asked.
func initAsk(in, out *os.File) store.InitAsk {
	return func(question string) (bool, bool) {
		if !isTerminal(in) || !isTerminal(out) {
			return false, false
		}
		fmt.Fprint(out, question)
		line, _ := bufio.NewReader(in).ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		return answer == "y" || answer == "yes", true
	}
}

// lockFolder: the folder's lock (TakeFolderLock), first of all: a second
// Zonewiki on the folder, or a zonewiki format running there, stops the
// start here, before it mends or writes anything beside it; so does a
// lock that can't be had, but on a system without file locks, where the
// start goes on without it, logged (F14).
func (wk *Wiki) lockFolder() {
	switch err := wk.Store.TakeFolderLock(); {
	case errors.Is(err, store.ErrFolderTaken):
		Fatal(fmt.Errorf("another Zonewiki is running on %s (it holds the folder's lock): one Zonewiki per folder, stop that one first", wk.Store.Cfg.Data))
	case err != nil:
		Fatal(err)
	}
}

// folderError: why Zonewiki doesn't use the wiki's folder, asked under
// its lock before it writes anything there but the cut-off temp files of
// .zone/format it drops (design-6e section 2, S3 and S4): a move into
// spaces/ cut off (cutOffMove), then the format (store.FormatRefusalIn:
// only format 4, or none for a new wiki, goes on), then for a new wiki,
// one store until its start makes it format 4, the store's own check
// (storesCheck; under SpaceStores once its stores are read,
// StartFromSettings), then the start's (StartFolderError: the other
// store's wiki there, a .git at the root, an import cut off, a new
// wiki's files).
func (wk *Wiki) folderError() error {
	wk.Store.DropFormatTemps()
	if err := wk.cutOffMove(); err != nil {
		return err
	}
	if err := store.FormatRefusalIn(wk.Store.Cfg.Data); err != nil {
		return err
	}
	if wk.Store.Layout() != place.SpaceStores {
		if err := wk.storesCheck(); err != nil {
			return err
		}
	}
	return wk.Store.StartFolderError()
}

// storesCheck: the store's own check of the wiki's folder (Upkeep's
// Check: the git store's WikiFolderError, each of its repositories'),
// asked before anything is written there.
func (wk *Wiki) storesCheck() error {
	up, err := wk.upkeep()
	if err != nil || up == nil {
		return err
	}
	return up.Check(context.Background())
}

// StartFromSettings: the wiki's stores read from its folders by the
// settings, a new wiki made format 4 with its main store first
// (StartFolder: a scan that fails stops the start), the wiki's format and
// what the start does with its users (startKind: a wiki whose users were
// lost stops it), before git is set up; and the links of admins demoted
// and the connections of users removed while Zonewiki was down ended
// where it has users (where it is named now, every user's, and a sweep
// that fails stops the start). It returns the format the wiki is in and
// what MakeReady does with its users. OpenFolder took the folder's lock
// and checked it before.
func (wk *Wiki) StartFromSettings(s *Settings) (int, store.StartKind) {
	if err := wk.Store.StartFolder(s); err != nil { // the folders no one's: logged, left as they are
		Fatal(err)
	}
	wk.Store.WarnNoLoginIgnored(nil, s)
	format, kind, err := wk.startKind()
	if err != nil {
		Fatal(err)
	}
	if wk.Store.Layout() == place.SpaceStores { // its stores read now: folderError left them
		if err := wk.storesCheck(); err != nil {
			Fatal(err)
		}
	}
	// No set before here (nil): a name gone and back while Zonewiki was
	// down, its sweep having failed, isn't seen as new. A wiki named now
	// had no user before (a set without any): every user's connection and
	// admin link from a time it had some ends, as at a naming at /setup
	// (settingsTaken), else one came alive again for a user named the
	// same now; before the naming, whose end takes away the format file's
	// word that the wiki isn't named (store.UnnamedIn), so a start stopped
	// in between is swept again by the next.
	var before *Settings
	if kind == store.NameNow {
		if before, err = people.LoadSettings(nil); err != nil { // an empty file's: no user
			Fatal(err)
		}
	}
	if kind == store.NotNamed {
		return format, kind
	}
	// Demoted or removed while Zonewiki was down. At a naming a failed
	// sweep stops the start, before the wiki is named: every start of a
	// named one sweeps only who went while it was down.
	linksErr := wk.Spaces.EndFormerAdminsLinks(before, s)
	grantsErr := wk.Access.EndGoneUsersGrants(before, s)
	if err := errors.Join(linksErr, grantsErr); err != nil && kind == store.NameNow {
		Fatal(fmt.Errorf("the wiki is named at this start, which first ends every connection and admin link from a time it had users, "+
			"and that failed (%v): mend that (the file, its folder, its owner, the disk) and start again", err))
	}
	return format, kind
}

// settingsSwapped: what goes with the old settings, forgotten in the step
// that puts new ones in effect (SettingsSwapped, from swapSettings, under
// the store's FlightMu): content's caches (ForgetSettingsCaches), else a
// page asked before settingsTaken ran (while git is told of a new remote)
// was answered by the old noshare tags.
func (wk *Wiki) settingsSwapped() { wk.Pages.ForgetSettingsCaches() }

// settingsTaken: what changes with the settings beyond reading them and
// the git remote (SettingsTaken, from tookSettings): the connections of who is no user any
// more, however they went (the admin page ends them too, at once), else
// one came alive again for a user later made under that name; the links
// of who is no admin; My tasks' tabs given to who has none yet
// (SeedMineTabs); and the morning's mail, whose loop looks again now
// (who has an address, and the wiki's timezone, say when it is due) and
// says so in .zone/wake.
func (wk *Wiki) settingsTaken(old, s *Settings) {
	_ = wk.Access.EndGoneUsersGrants(old, s) // logged
	_ = wk.Spaces.EndFormerAdminsLinks(old, s)
	wk.Tasks.SeedMineTabs() // a user added has My tasks' tabs before their first visit (mineseed.go)
	wk.News.KickDigests()
}

// committed: what a commit git made does beyond git (Committed, from
// the store's Land, under CommitMu): the mark of the task files follows it
// (NoteTaskCommit), and with Tells who its pages name anew, and its parent
// didn't, is told (news's TellCommit).
func (wk *Wiki) committed(c store.Commit) {
	if c.Sha.ID != "" {
		wk.Tasks.NoteTaskCommit(c.Changed, c.Sha)
	}
	wk.News.TellCommit(c)
}

// processStart: when this process started (as its package was set up):
// a temp file older than that is no write's of this process (SweepAtStart).
var processStart = time.Now()

// taskWritten: what a task write does beyond its files (Hooks.TaskWritten,
// handed to content.New by NewWiki): news tells who it concerns
// (TaskWritten). Start's own, as committed and settingsTaken are, so the
// hook is bound to the wiki, whose News is made after its Content.
func (wk *Wiki) taskWritten(w tasks.TaskWrite) {
	wk.News.TaskWritten(w)
}

// MakeReady: the wiki made ready to serve: the session key, the store's
// own start (Upkeep's AtStart: the git store's repository, its excludes,
// .zone/ out of git; then the sequences across stores an earlier run
// left open: finishSequences), then, on any store, the space's move it
// left open (FinishSpaceMove) and the task files it left uncommitted
// (CommitLeftTaskFiles), its users as StartFromSettings found them
// (NameAtStart: the wiki named, or a new one noted as format 1), the home
// page, what an earlier run left (drafts, imports, and where the store has
// upkeep staged copies and cut-off writes' temp files; the start's warning
// of "~" in names), the step to format 3 (stepToTabs), then My tasks' tabs
// (SeedMineTabs), the task files and the store's work for later
// (Upkeep's Soon: the git store's packing).
func (wk *Wiki) MakeReady(format int, kind store.StartKind) {
	wk.SessionKey = store.SecretKey(wk.Store.Cfg.Data)
	if line := wk.adoptCutOffLine(); line != "" {
		oplog.Logf("%s", line)
	}
	up, err := wk.upkeep()
	if err != nil {
		Fatal(err)
	}
	if up != nil {
		warnings, err := up.AtStart(context.Background())
		if err != nil {
			Fatal(err)
		}
		for _, w := range warnings {
			oplog.Logf("%s", w)
		}
		var finished error
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { finished = wk.finishSequences(ph) })
		if finished != nil {
			Fatal(finished)
		}
	}
	// A space's move an earlier run left open (Share…, Make private),
	// finished from the stage it reached before any user's landing; on a
	// store without upkeep too.
	wk.Shared.WithPagesLocked(wk.Spaces.FinishSpaceMove)
	// A task file an earlier run left uncommitted, in Zonewiki's name,
	// before the naming's and MendTaskFiles' landings could take it in; on
	// a store without upkeep too.
	wk.Tasks.CommitLeftTaskFiles()
	if err := wk.Spaces.NameAtStart(format, kind); err != nil {
		Fatal(err)
	}
	wk.Tasks.MendTaskFiles() // a task's files outside its space's folder go there (taskfilesmend.go)
	var stepped error
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { stepped = wk.stepToTabs(ph, format) })
	if stepped != nil {
		Fatal(stepped)
	}
	wk.Tasks.SeedMineTabs() // My tasks' tabs, to who has none yet, after the step's (mineseed.go)
	if up != nil {
		wk.Pages.DropStagedCopies() // a moved page's copies its move left unplaced (moveuploads.go)
		// The start's one walk of the wiki: the temp files of writes a kill
		// cut off, and the pages with a "~" where none may be; before it the
		// old files the landings a stop cut off set aside (cuttemps.go).
		if line := wk.Access.StrayMarksLine(wk.Pages.SweepAtStart(processStart)); line != "" {
			oplog.Logf("%s", line)
		}
	}
	// The one page the start writes, under the page writes' lock as
	// every other page write is.
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.ensureHomePage(ph) })
	wk.Pages.CleanLeftDrafts()
	wk.clearImports()     // what waited when Zonewiki stopped (imports.go)
	wk.Tasks.SetUpTasks() // the task files as this Zonewiki keeps them (tasksetup.go)
	if up != nil {
		up.Soon() // the git store's loose objects, packed in the background (gitstore.go)
	}
}

// finishSequences: where the wiki has several stores, or is kept in
// space stores (place.SpaceStores, with one key too: the stores listed
// now needn't be those a sequence was written with), the sequences an
// earlier run left open finished forward (store.FinishSequences), under
// the page writes' lock (held) and then the task files', as a sequence
// lands; with the one store of a wiki kept whole none was ever written,
// and nothing is looked at. The stores are asked of the page store (HistoryKeys), which opens it
// for FinishSequences to read the parts' files through. An error where
// the open sequences can't be listed: the start stops (a loss left
// pending unsaid would keep a moved page at its old place).
func (wk *Wiki) finishSequences(shared.PagesHeld) error {
	if len(wk.Access.HistoryKeys()) < 2 && wk.Store.Layout() != place.SpaceStores {
		return nil
	}
	wk.Access.TaskFiles.Lock()
	defer wk.Access.TaskFiles.Unlock()
	if err := wk.Store.FinishSequences(context.Background()); err != nil {
		return fmt.Errorf("%v: mend that and start again", err)
	}
	return nil
}

// stepToTabs: the step to format 3 (tasks.StepToTabs) at a start of a
// wiki below it, after the naming (NameAtStart) and MendTaskFiles, before
// My tasks' seed and SetUpTasks, under the pages' lock (ph) MakeReady
// takes for it, the task files' taken by the step. format: the wiki's
// before the naming, whose rules the step follows (Full from format 2);
// the naming's own (2) asks for format 3 to be noted after it, in a
// commit of its own, once every place landed. A wiki below 2 not named
// takes the step at every start, its format left. An error: the start
// stops, the format as it was, for the next start to do the rest.
func (wk *Wiki) stepToTabs(ph shared.PagesHeld, format int) error {
	now, err := wk.Store.ReadWikiFormat()
	if err != nil {
		return fmt.Errorf("%s can't be read (%v): mend it and start again", store.FormatFileName, err)
	}
	if now >= store.TabsFormat {
		return nil
	}
	if err := wk.Tasks.StepToTabs(ph, format >= store.SpacesFormat); err != nil {
		return fmt.Errorf("the step to format %d of the wiki's files stopped (%v): mend that and start again", store.TabsFormat, err)
	}
	if now < store.SpacesFormat {
		return nil
	}
	return wk.Store.NoteFormat(store.TabsFormat)
}

// upkeep: the store's own work at a start (storage.Upkeep), where its
// Caps say it has some (upkeepOf); nil where they say none.
func (wk *Wiki) upkeep() (storage.Upkeep, error) { return upkeepOf(wk.Store.Cfg.Caps, wk.Store.Side()) }

// StoreBusy: the store's own work in the background runs now (Upkeep's
// Busy: the git store's pack or join), so the process doesn't exit when
// idle (web's idleLongEnough); false for a store without upkeep.
func (wk *Wiki) StoreBusy() bool {
	up, err := wk.upkeep()
	return err == nil && up != nil && up.Busy()
}

// upkeepOf: side's Upkeep where caps say the store has upkeep, nil where
// they say none. Caps saying it has some and side having none is an error
// that stops the start: else the git store's checks and setup would be
// passed over unsaid.
func upkeepOf(caps storage.Caps, side any) (storage.Upkeep, error) {
	if !caps.Upkeep {
		return nil, nil
	}
	up, ok := storage.UpkeepOf(side)
	if !ok {
		return nil, errors.New("the wiki's store says it has work at a start (its folder's check, its setup) and has none to do: " +
			"this build of Zonewiki is broken, use another")
	}
	return up, nil
}

// StartSemantic: the semantic index, the tests' (--semantic-test) or the
// one ZONE_SEMANTIC_SEARCH asks for, with its worker started.
func (wk *Wiki) StartSemantic(spec string) {
	var err error
	if spec != "" {
		if wk.Search.Semantic, err = wk.Search.SemanticForTest(spec); err != nil {
			Fatal(fmt.Errorf("--semantic-test: %w", err))
		}
	} else if wk.Search.Semantic = wk.Search.SemanticFromEnv(store.Environ); wk.Search.Semantic != nil {
		wk.Search.Semantic.Start()
	}
}

// Fatal says what stops Zonewiki from starting (or serving), and exits.
func Fatal(err error) {
	fmt.Fprintln(os.Stderr, "Zonewiki:", err)
	os.Exit(1)
}

// ensureHomePage gives a wiki without its home page (a new one) one,
// where the wiki's layout keeps it (index.md, or main/index.md with a
// repository per space), committed: "/" opens it, and it can't be renamed or deleted. Made as
// any home (MakeHomeOp, by no one): whole or not at all, so a crash
// halfway leaves no cut-off home, which, being there, would never be
// written again; a look that fails makes none, said in the log.
func (wk *Wiki) ensureHomePage(ph shared.PagesHeld) {
	home := wk.Store.Layout().Home(place.Everyone())
	if _, err := wk.Pages.MakeHomeOp(ph, access.Asker{}, home, "# Home\n\n"); err != nil {
		oplog.Logf("the wiki's home page %s.md: %v", home, err)
	}
}

// startKind: what StartFromSettings asks of the wiki before git is set
// up: its format (CheckWikiFormat) and what the start is to do with its
// users (StartKind); an error stops the start.
func (wk *Wiki) startKind() (int, store.StartKind, error) {
	format, err := wk.Store.CheckWikiFormat()
	if err != nil {
		return format, store.NotNamed, err
	}
	kind, err := wk.Store.StartKind()
	return format, kind, err
}

// cutOffMove: why a start won't go on where Zonewiki 0.8's move into
// spaces/ was cut off (its journal is there, whatever the format says):
// only 0.8 finishes it. An error too where the journal can't be looked at.
func (wk *Wiki) cutOffMove() error {
	_, err := os.Lstat(wk.spacesJournal())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked at, to see whether a move into spaces/ was cut off: %v", wk.spacesJournal(), err)
	}
	return fmt.Errorf("a move of private/ and groups/ into spaces/ was cut off (%s is there): start the wiki once with Zonewiki 0.8, "+
		"which finishes it, then this release", wk.spacesJournal())
}

// adoptCutOffLine: the start's one line about zonewiki space adopt
// (design-8 S3): an adopt cut off in its switch, whose key's folder may
// lie in the archive until a rerun finishes it, or a journal that can't
// be read; "" where neither. Adopt's journal, stage and archive are the
// command's: the start serves beside them and touches none.
func (wk *Wiki) adoptCutOffLine() string {
	switch key, err := wk.Store.AdoptSwitchKey(); {
	case err != nil:
		return err.Error()
	case key != "":
		return fmt.Sprintf("an adopt of %s was cut off: run it again (zonewiki space adopt %s)", key, key)
	}
	return ""
}

// spacesJournal: the file in .zone/ where Zonewiki 0.8 kept what a move
// into spaces/ that had begun does, until its commit was there; a start
// that finds it is refused (cutOffMove).
func (wk *Wiki) spacesJournal() string { return wk.Store.StatePath("spaces-move.json") }
