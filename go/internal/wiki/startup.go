// A wiki's start: its settings and folder opened and checked, the settings
// file taken and the wiki's format checked, the wiki made ready (git, the
// users' folders, the home page, what an earlier run left, the task
// files), the semantic index started; and what stops a start (fatal).
// main calls them in that order before it makes the server (server.go).

package wiki

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
)

// OpenFolder: the settings (the environment's and the wiki's settings file),
// then the wiki's folder checked before Zonewiki writes anything in it, and
// the uploads' folder made; it returns the settings file.
func (wk *Wiki) OpenFolder(initWiki bool) *Settings {
	c, s, err := wk.LoadConfig(store.Environ)
	if err != nil {
		Fatal(err)
	}
	wk.Cfg = c
	wk.Cfg.Init = wk.Cfg.Init || initWiki
	// Before Zonewiki writes anything in the wiki's folder (.zone/, _assets/):
	// a folder it won't use is left as it was.
	for _, check := range []func() error{wk.WikiFolderError, wk.UnfinishedImport, wk.NewWikiError} {
		if err := check(); err != nil {
			Fatal(err)
		}
	}
	_ = os.Mkdir(wk.Cfg.Uploads, 0o777)
	return s
}

// StartFromSettings: the settings file taken, the wiki's format checked
// (a newer one stops the start), and the links of admins demoted and the
// connections of users removed while Zonewiki was down ended (neither with
// the users of a wiki that had them lost, their file gone or emptied:
// MissingUsers); it returns the format the wiki was in.
func (wk *Wiki) StartFromSettings(s *Settings) int {
	wk.StartSettings(s)
	if s.AuthOn() && s.NoLogin { // a file from before no write kept them together (SaveConfig)
		oplog.Logf("%s says no-login = yes beside its users or password: it changes nothing now, but would open the wiki "+
			"if they were lost. Remove the line no-login = yes from %s.", people.ConfigName(), people.ConfigName())
	}
	format, err := wk.CheckWikiFormat() // a wiki a newer Zonewiki wrote isn't touched (wikiformat.go)
	if err != nil {
		Fatal(err)
	}
	// Lost users stop the start (MakeReady): their file restored, they are
	// its users' still. No set before here (nil): a name gone and back
	// while Zonewiki was down, its sweep having failed, isn't seen as new.
	if wk.MissingUsers() == nil {
		wk.endFormerAdminsLinks(nil, s) // demoted or removed while Zonewiki was down
		wk.EndGoneUsersGrants(nil, s)   // removed while Zonewiki was down
	}
	return format
}

// settingsTaken: what changes with the settings beyond reading them and
// the git remote (SettingsTaken, from tookSettings): the connections of
// who is no user any more, however they went (the admin page ends them
// too, at once), else one came alive again for a user later made under
// that name; content's caches (ForgetSettingsCaches); the links of who
// is no admin; and the morning's mail, whose loop looks again now (who has
// an address, and the wiki's timezone, say when it is due) and says so in
// .zone/wake.
func (wk *Wiki) settingsTaken(old, s *Settings) {
	wk.EndGoneUsersGrants(old, s)
	wk.ForgetSettingsCaches()
	wk.endFormerAdminsLinks(old, s)
	wk.kickDigests()
}

// committed: what a commit git made does beyond git (Committed, from
// commitChanged, under CommitMu): the mark of the task files follows it
// (NoteTaskCommit), and with Tells who its pages name anew, and its parent
// didn't, is told (mentionsBefore, tellMentions).
func (wk *Wiki) committed(c store.Commit) {
	if c.Sha != "" {
		wk.NoteTaskCommit(c.Changed, c.Sha)
	}
	if !c.Tells {
		return
	}
	if pages, before, tells := wk.mentionsBefore(c.User, c.Changed, c.Parent); tells {
		wk.tellMentions(c.User, c.Sha, pages, before)
	}
}

// MakeReady: the wiki made ready to serve: the session key, git, the
// users' folders, the excludes, a new wiki's main space's file, the users'
// and groups' folders moved into
// spaces/ (MoveToSpaces), .zone/ out of git, the home page, what an earlier run left (drafts,
// imports), the task files, the format note and the packing.
func (wk *Wiki) MakeReady(format int) {
	wk.SessionKey = store.SecretKey(wk.Cfg.Data)
	if err := wk.GitSetup(); err != nil {
		Fatal(err)
	}
	if err := wk.MissingUsers(); err != nil {
		Fatal(err)
	}
	history.ExcludeState(wk.Cfg.Data) // .zone/: the settings file, the secret key, the caches
	history.NoDeltaForUploads(wk.Cfg.Data)
	wk.mainSpaceOfNewWiki(format)
	// private/ and groups/ into spaces/, before anything is written there
	// (upgrade_spaces.go); what stops it says what to rename.
	format, err := wk.MoveToSpaces(format)
	if err != nil {
		Fatal(err)
	}
	// After the move, which reads the last commit's subject to resume.
	wk.UntrackState() // what git still tracks in .zone/ (gitstore.go)
	if wk.Settings().Users != nil {
		_, _ = wk.MixedPast() // the past of the tasks' files kept apart, before anything is committed there
	}
	wk.MendTaskFiles()    // a task's files outside its space's folder go there (taskfilesmend.go)
	wk.DropStagedCopies() // a moved page's copies its move left unplaced (moveuploads.go)
	wk.ensureHomePage()
	wk.CleanLeftDrafts()
	wk.clearImports() // what waited when Zonewiki stopped (imports.go)
	wk.SetUpTasks()   // the task files as this Zonewiki keeps them (tasksetup.go)
	wk.NoteWikiFormat(format)
	wk.PackAtStart() // the repository's loose objects, in the background (gitstore.go)
}

// mainSpaceOfNewWiki: a wiki made new with users (no .zone-format yet:
// format 0) gets the main space's first list (WriteMainSpace), so that
// its first users are in it; one that can't be written is said in the log
// and leaves the main space no one's, as a missing file does. A wiki
// without users needs none (everything is everyone's), and a wiki from
// before the main space had a list gets it at its upgrade.
func (wk *Wiki) mainSpaceOfNewWiki(format int) {
	if format != 0 || wk.Settings().Users == nil {
		return
	}
	if err := wk.WriteMainSpaceAtStart("", true); err != nil { // format 0: this start makes the wiki
		oplog.Logf("%s can't be written (%v): the main space is no one's until it is", people.SpaceFileName(place.MainSpaceFile), err)
	}
}

// StartSemantic: the semantic index, the tests' (--semantic-test) or the
// one ZONE_SEMANTIC_SEARCH asks for, with its worker started.
func (wk *Wiki) StartSemantic(spec string) {
	var err error
	if spec != "" {
		if wk.Semantic, err = wk.semanticForTest(spec); err != nil {
			Fatal(fmt.Errorf("--semantic-test: %w", err))
		}
	} else if wk.Semantic = wk.SemanticFromEnv(store.Environ); wk.Semantic != nil {
		wk.Semantic.Start()
	}
}

// Fatal says what stops Zonewiki from starting (or serving), and exits.
func Fatal(err error) {
	fmt.Fprintln(os.Stderr, "Zonewiki:", err)
	os.Exit(1)
}

// ensureHomePage gives a wiki without index.md (a new one) its home page,
// committed: "/" opens it, and it can't be renamed or deleted.
func (wk *Wiki) ensureHomePage() {
	path := filepath.Join(wk.Cfg.Data, "index.md")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		// Atomic: a crash halfway leaves no cut-off home, which, being
		// there, would never be written again.
		if pagefiles.WriteText(path, "# Home\n\n", wk.Cfg.Sync) == nil {
			wk.Land(store.Landing{User: "", Message: commitwords.PageCreated.Say("index"), Paths: []string{path}})
		}
	}
}
