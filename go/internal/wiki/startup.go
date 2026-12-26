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
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// OpenFolder: the settings (the environment's and the wiki's settings
// file), then the folder taken (TakeFolder, which only reads) and its
// lock (lockFolder) before anything is said of it or written there, then
// the folder checked (startRefusal); it returns the settings file.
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
	if err := wk.startRefusal(taken); err != nil {
		Fatal(err)
	}
	return s
}

// startRefusal: why the start doesn't open the folder: taken,
// TakeFolder's refusal, then the start's own checks (folderError); a
// taking refused for an older format (store.IsOlderFormat) after them, as
// a move into spaces/ cut off there is told first.
func (wk *Wiki) startRefusal(taken error) error {
	if taken != nil && !store.IsOlderFormat(taken) {
		return taken
	}
	if err := wk.folderError(); err != nil {
		return err
	}
	return taken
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
// Zonewiki on the folder, or Zonewiki 0.9's zonewiki format running there, stops the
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
// only format 4, or none for a new wiki, goes on), then the start's
// (StartFolderError: a new wiki's folder git can't use, the other store's
// wiki there, a .git at the root, an import cut off, a new wiki's files).
// The store's own check (storesCheck) comes once its stores are read
// (StartFromSettings).
func (wk *Wiki) folderError() error {
	if err := wk.cutOffMove(); err != nil {
		return err
	}
	if err := store.FormatRefusalIn(wk.Store.Cfg.Data); err != nil {
		return err // a folder refused by its format stays as it was, cut-off temp files too
	}
	wk.Store.DropFormatTemps()
	return wk.Store.StartFolderError()
}

// storesCheck: the store's own check of the wiki's folder (Upkeep's
// Check: the git store's WikiFolderError, each of its repositories'),
// asked before git is set up in them.
func (wk *Wiki) storesCheck() error {
	up, err := wk.upkeep()
	if err != nil || up == nil {
		return err
	}
	return up.Check(context.Background())
}

// StartFromSettings: the wiki's stores read from its folders by the
// settings, a new wiki made format 4 with its main store first
// (StartFolder: a scan that fails stops the start), its repositories
// asked for (storesCheck), before anything mends in one, the wiki's format and
// what the start does with its users (startKind: a wiki whose users were
// lost stops it), before git is set up; and a reset stopped halfway
// finished (EndResetConnections), and the links of admins demoted
// and the connections of users removed while Zonewiki was down ended
// where it has users (where it is named now, every user's, and a sweep
// that fails stops the start). It returns what MakeReady does with its
// users. OpenFolder took the folder's lock
// and checked it before.
func (wk *Wiki) StartFromSettings(s *Settings) store.StartKind {
	if err := wk.Store.StartFolder(s); err != nil { // the folders no one's: logged, left as they are
		Fatal(err)
	}
	wk.Store.WarnNoLoginIgnored(nil, s)
	// Its stores read now: folderError left them. Before startKind repairs
	// in one, which goes by this answer and doesn't ask again.
	if err := wk.storesCheck(); err != nil {
		Fatal(err)
	}
	kind, err := wk.startKind()
	if err != nil {
		Fatal(err)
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
		return kind
	}
	// Demoted or removed while Zonewiki was down. At a naming a failed
	// sweep stops the start, before the wiki is named: every start of a
	// named one sweeps only who went while it was down.
	resetsErr := wk.Spaces.EndResetConnections() // a reset stopped halfway; first, as its record is a link
	linksErr := wk.Spaces.EndFormerAdminsLinks(before, s)
	grantsErr := wk.Access.EndGoneUsersGrants(before, s)
	if err := errors.Join(resetsErr, linksErr, grantsErr); err != nil && kind == store.NameNow {
		Fatal(fmt.Errorf("the wiki is named at this start, which first ends every connection and admin link from a time it had users, "+
			"and that failed (%v): mend that (the file, its folder, its owner, the disk) and start again", err))
	}
	return kind
}

// settingsTaken: what changes with the settings beyond reading them and
// saying that git-remote is ignored (SettingsTaken, from tookRest): the
// connections of who is no user any more, however they went (the admin page ends them too, at once), else
// one came alive again for a user later made under that name; those of who
// got a new password while a reset link was open (EndResetConnections);
// the links of who is no admin and the invites of who is a user; My tasks' tabs given to who has none yet
// (SeedMineTabs); and the morning's mail, whose loop looks again now
// (who has an address, and the wiki's timezone, say when it is due) and
// says so in .zone/wake.
func (wk *Wiki) settingsTaken(old, s *Settings) {
	_ = wk.Access.EndGoneUsersGrants(old, s) // logged
	_ = wk.Spaces.EndResetConnections()      // logged; first, as its record is a link
	_ = wk.Spaces.EndFormerAdminsLinks(old, s)
	wk.Tasks.SeedMineTabs() // a user enabled, or made an editor, whose home is there already (homesMade: a new one's)
	wk.newsHooks.KickDigests()
}

// homesMade: what follows a user's home made while the wiki is served
// (HomesMade, from the store's maker), whichever request's round made it:
// its user has My tasks' tabs before their first visit (SeedMineTabs).
func (wk *Wiki) homesMade() { wk.Tasks.SeedMineTabs() }

// committed: what a commit git made does beyond git (Committed, from
// the store's Land, under CommitMu): the mark of the task files follows it
// (NoteTaskCommit), and with Tells who its pages name anew, and its parent
// didn't, is told (news's TellCommit).
func (wk *Wiki) committed(c store.Commit) {
	if c.Sha.ID != "" {
		wk.Tasks.NoteTaskCommit(c.Changed, c.Sha)
	}
	wk.newsHooks.TellCommit(c)
}

// processStart: when this process started (as its package was set up):
// a temp file older than that is no write's of this process (SweepAtStart).
var processStart = time.Now()

// taskWritten: what a task write does beyond its files (Hooks.TaskWritten,
// handed to content.New by NewWiki): news tells who it concerns
// (TaskWritten). Start's own, as committed and settingsTaken are, so the
// hook is bound to the wiki, whose News is made after its Content.
func (wk *Wiki) taskWritten(writes ...tasks.TaskWrite) {
	wk.newsHooks.TaskWritten(writes...)
}

// MakeReady: the wiki made ready to serve: .zone kept out of a repository
// around the wiki (IgnoreState), the session key, the store's
// own start (Upkeep's AtStart: the git store's repositories; then the
// sequences across stores an earlier run
// left open: finishSequences), then, on any store, the spaces' deletions it
// left open (FinishSpaceMove), what a power cut left without its commit
// (commitSaved) and the task files an earlier run left uncommitted
// (CommitLeftTaskFiles), its users as StartFromSettings found them
// (NameAtStart: the wiki named), the repositories of spaces that have none
// yet (KeepStoresMade), the home page, what an earlier run left (drafts,
// imports, and where the store has upkeep staged copies and cut-off writes' temp files; the start's warning
// of "~" in names), then My tasks' tabs (SeedMineTabs), the task files and
// the store's work for later (Upkeep's Soon: the git store's packing).
func (wk *Wiki) MakeReady(kind store.StartKind) {
	wk.Store.IgnoreState()
	wk.SessionKey = store.SecretKey(wk.Store.Cfg.Data)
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
	// A space's deletion for good an earlier run left open, finished, before
	// any task file is committed; on a store without upkeep too. The search
	// has nothing loaded yet and no semantic index (StartSemantic): what it
	// keeps of the space goes from its files, before any is read.
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { wk.Spaces.FinishSpaceMove(ph, wk.Search.DropSpace) })
	wk.Shared.WithPagesLocked(wk.commitSaved)
	// A task file an earlier run left uncommitted, in Zonewiki's name,
	// before the naming's landing could take it in; on a store without
	// upkeep too.
	wk.Tasks.CommitLeftTaskFiles()
	if err := wk.Spaces.NameAtStart(kind); err != nil {
		Fatal(err)
	}
	// The repositories of the spaces and users that have none yet (added
	// while Zonewiki didn't run, or their making cut off), before the start
	// writes in one, and after the naming: one that fails leaves nothing of
	// a user's in a wiki not named. From here on each is made with its space.
	wk.Store.KeepStoresMade()
	wk.keepUnsaved()
	wk.Tasks.SeedMineTabs() // My tasks' tabs, to who has none yet (mineseed.go)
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

// WaitingDrafts: the pages' (Pages.WaitingDrafts), for the host's export,
// which leaves them behind and says so. No door of a user's: it names
// everyone's.
func (wk *Wiki) WaitingDrafts() (drafts []pages.WaitingDraft, unread []string) {
	return wk.Pages.WaitingDrafts()
}

// finishSequences: the sequences an earlier run left open finished
// forward (store.FinishSequences; with one store too: the stores listed
// now needn't be those a sequence was written with), under the page
// writes' lock (held) and then the task files', as a sequence lands. The
// stores are asked of the page store first (HistoryKeys), which opens it
// for FinishSequences to read the parts' files through. An error where
// the open sequences can't be listed: the start stops (a loss left
// pending unsaid would keep a moved page at its old place).
func (wk *Wiki) finishSequences(shared.PagesHeld) error {
	wk.Access.HistoryKeys()
	wk.Access.TaskFiles.Lock()
	defer wk.Access.TaskFiles.Unlock()
	if err := wk.Store.FinishSequences(context.Background()); err != nil {
		return fmt.Errorf("%v: mend that and start again", err)
	}
	return nil
}

// commitSaved: what was saved and lost its commit in a power cut committed,
// in the stores this start checked, and these marked as checked
// (store.CommitSaved), under the page writes' lock (held) and then the task
// files'. Before any other commit of the start's, which would take a file
// of it in under its own words; after the sequences and the spaces'
// deletions left open, whose files it leaves alone.
func (wk *Wiki) commitSaved(shared.PagesHeld) {
	wk.Access.TaskFiles.Lock()
	defer wk.Access.TaskFiles.Unlock()
	wk.Store.CommitSaved()
}

// keepUnsaved: the claims of new tasks' ids an earlier run left looked at
// (Access.KeepUnsaved), under the task files' lock.
func (wk *Wiki) keepUnsaved() {
	wk.Access.TaskFiles.Lock()
	defer wk.Access.TaskFiles.Unlock()
	wk.Access.KeepUnsaved()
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
// main/index.md, committed: "/" opens it, and it can't be renamed or deleted. Made as
// any home (MakeHomeOp, by no one): whole or not at all, so a crash
// halfway leaves no cut-off home, which, being there, would never be
// written again; a look that fails makes none, said in the log.
func (wk *Wiki) ensureHomePage(ph shared.PagesHeld) {
	home := place.Everyone().Home()
	if _, err := wk.Pages.MakeHomeOp(ph, access.Asker{}, home, "# Home\n\n"); err != nil {
		oplog.Logf("the wiki's home page %s.md: %v", home, err)
	}
}

// startKind: what StartFromSettings asks of the wiki before git is set
// up: its format (CheckWikiFormat) and what the start is to do with its
// users (StartKind); an error stops the start.
func (wk *Wiki) startKind() (store.StartKind, error) {
	if _, err := wk.Store.CheckWikiFormat(); err != nil {
		return store.NotNamed, err
	}
	return wk.Store.StartKind()
}

// cutOffMove: why a start won't go on where Zonewiki 0.8's move into
// spaces/ was cut off (its journal is there, whatever the format says):
// only 0.8 finishes it, and runs the wiki on. An error too where the journal can't be looked at.
func (wk *Wiki) cutOffMove() error {
	_, err := os.Lstat(wk.spacesJournal())
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked at, to see whether a move into spaces/ was cut off: %v", wk.spacesJournal(), err)
	}
	return fmt.Errorf("a move of private/ and groups/ into spaces/ was cut off (%s is there): only Zonewiki 0.8 finishes it; "+
		"%s", wk.spacesJournal(), store.NoUpgradeFrom08())
}

// spacesJournal: the file in .zone/ where Zonewiki 0.8 kept what a move
// into spaces/ that had begun does, until its commit was there; a start
// that finds it is refused (cutOffMove).
func (wk *Wiki) spacesJournal() string { return wk.Store.StatePath("spaces-move.json") }
