// Zonewiki's deployment settings: from the environment (.env through run.sh),
// and the wiki's directories, read once at start, with what a start checks
// of the wiki's folder before it writes there (UnfinishedImport,
// NewWikiError). The wiki's own settings are in its settings file
// (configfile.go).

package store

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strings"
	"time"
	"zonewiki/internal/gitrepo"
	"zonewiki/internal/history"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/storage"
)

// AppName: Zonewiki's name where it is said to people: a mail's subject
// and text, the layout's title, OAuth's resource name.
// Open to the doors as a constant, which says nothing of a wiki.
//
//zone:door
const AppName = history.OwnName

// Zonewiki's version (semver), bumped by hand when a change is worth a number:
// before 1.0 the minor one for a new feature or when something people rely on changes,
// the patch for fixes. Between releases it carries "-dev" and names the next one
// ("0.10.0-dev"); the release commit drops the suffix and gets the tag, the next commit
// starts the next "-dev".
// Open to the doors as a constant, which says nothing of a wiki.
//
//zone:door
const Version = "0.12.0-dev"

// Where this version's source is, linked from the shortcuts dialog. The AGPL has
// whoever runs a changed Zonewiki for others offer them its source: a fork changes this.
// Open to the doors as a constant, which says nothing of a wiki.
//
//zone:door
const SourceURL = "https://github.com/zonewiki/zonewiki"

// Environ: the environment Zonewiki reads its deployment settings from,
// os.Getenv. A function, as the package exports no variable: nothing
// outside can point it elsewhere.
//
//zone:door
func Environ(key string) string { return os.Getenv(key) }

// A public wiki (ZONE_PUBLIC in the deployment's settings, once named;
// docs/spec/security.md, Public wikis): whoever isn't signed in is a
// visitor, who reads the shared pages (PublicView) or edits them too
// (PublicEdit). A visitor reaches only the routes in visitorRoutes
// (server.go), sees no task and no private page, and makes no notes, tasks
// or uploads. The checks give such a request the user visitor, which is no
// user's name (a name has no '_'), so every rule in access.go that asks who
// a user is answers for a visitor as for a stranger.
const (
	// PublicView: ZONE_PUBLIC's word (Config.Public) by which a visitor reads
	// the shared pages. Open to the doors as a constant.
	//
	//zone:door
	PublicView = "view"
	// PublicEdit: ZONE_PUBLIC's word (Config.Public) by which a visitor edits
	// the shared pages too. Open to the doors as a constant.
	//
	//zone:door
	PublicEdit = "edit"
	// Visitor: the user a visitor's request is given, no user's name. Open to
	// the doors as a constant.
	//
	//zone:door
	Visitor = "_visitor"
)

// Config: what is fixed for the process, from the environment. What the
// wiki's settings file can set, and Zonewiki reloads, is Settings
// (configfile.go).
// Open to the doors as a type they are handed or fill.
//
//zone:door
type Config struct {
	Build       string // what Zonewiki was built from, as the start's line and the shortcuts dialog show it (BuildOf)
	HostData    string // the wiki folder as the host sees it
	AllowRemote bool   // listen on the LAN: no Host check unless Hosts is set
	// PortMapped: compose publishes Zonewiki's port (ZONE_BIND is set), maybe
	// as another one (compose.yaml: ZONE_PORT), so the address Zonewiki listens
	// on isn't the one to open it at (openURL).
	PortMapped bool
	// IdleExit: Zonewiki exits after this long without a request, when it
	// listens on a socket it was handed (--addr fd:3), which whoever
	// handed it starts Zonewiki on again; 0: never (ZONE_IDLE_EXIT).
	IdleExit time.Duration
	Data     string // the wiki (ZONE_DATA)
	// Caps: what the wiki's store can do beyond keeping pages
	// (storage.Caps), set here once (gitCaps): the git store's history,
	// remote and transfer where git is on the PATH; without them no
	// commit, history or undo.
	Caps   storage.Caps
	Init   bool   // --init, zonewiki init: the folder becomes a wiki though it holds files already (NewWikiError)
	Signup bool   // ZONE_SIGNUP: people may make an account themselves (signup.go)
	Public string // ZONE_PUBLIC: who isn't signed in reads the wiki (PublicView) or edits its pages too (PublicEdit); "": signs in first
	// ShareLinks: links that show a page or a folder to who has no account
	// (ZONE_SHARE_LINKS, off unless on); off, a start ends every one.
	ShareLinks bool
	Mail       MailConfig // ZONE_SMTP_HOST …, ZONE_MAIL_FROM, or ZONE_MAIL_SPOOL: how Zonewiki sends mail (mail.go); neither: it sends none
	// Sync: a write is on disk before Zonewiki says it is done (ZONE_SYNC,
	// on unless off): each file's bytes synced where it is written
	// (atomicfile.WriteSynced), its folders and its line in the
	// saved note by Land, git's packs by git (gitrepo.Repo.Sync). Its
	// commit isn't: a start makes up for one a power cut took (CommitSaved).
	// Off, a power cut can lose saves Zonewiki called saved for good.
	Sync bool
}

// StateDirIn: Zonewiki's folder in the wiki data.
// Open to the doors as a pure function.
//
//zone:door
func StateDirIn(data string) string { return filepath.Join(data, people.StateDirName) }

// HasStateDir: something of the name of Zonewiki's folder lies in dir, a
// link too, wherever it leads; err where it can't be told.
// Open to main for eval --sample, which asks it of a folder that is no
// wiki yet.
//
//zone:door main
func HasStateDir(dir string) (bool, error) {
	_, err := os.Lstat(StateDirIn(dir))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// StatePath: a file in Zonewiki's folder of the wiki (StateDirIn).
// Open to main and web as a path, no page, to the helpers for a test's
// files there.
//
//zone:door main web wikitest storetest accesstest
func (st *Store) StatePath(parts ...string) string {
	return filepath.Join(append([]string{StateDirIn(st.Cfg.Data)}, parts...)...)
}

// IsHelp: whether arg asks for a command's usage.
// Open to the doors as a pure function.
//
//zone:door
func IsHelp(arg string) bool {
	return arg == "-h" || arg == "-help" || arg == "--help" || arg == "help"
}

// LoadConfig reads the settings, the deployment's from the environment and
// the wiki's from its settings file and the spaces' files, or says what is
// wrong with them: a typo shouldn't leave Zonewiki running on a default (a
// space's file that can't be read leaves that space no one's).
// Open as a setting, no page.
//
//zone:door main
func (st *Store) LoadConfig(getenv func(string) string) (*Config, *Settings, error) {
	c, err := st.LoadWiki(getenv)
	if err != nil {
		return nil, nil, err
	}
	s, err := SettingsIn(c.Data)
	if err != nil {
		return nil, nil, err
	}
	return c, s, nil
}

// SettingsIn: the wiki's settings in the data folder data, from its
// settings file and the spaces' files, or what is wrong with them; no
// store asked, so a command reads a stopped wiki's as a start does.
// For the commands alone: it reads past the access layer (users, password
// hashes).
//
//zone:door main
func SettingsIn(data string) (*Settings, error) {
	dir := StateDirIn(data)
	f, err := people.ReadConfigFile(filepath.Join(dir, "config"))
	if err != nil {
		return nil, err
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		return nil, err
	}
	return s.WithSpaceBook(people.LoadSpaceBook(filepath.Join(dir, people.SpaceFilesDir), nil)), nil
}

// NeedsEmail: the user u is asked for a mail address before they use the
// wiki in the browser, by the settings s: the wiki requires one
// (require-email), u has none confirmed (one that waits isn't) and isn't
// a shared account (whose address is the host's; a nil u, no such user,
// needs none), and the deployment sends mail. Without mail no
// one could confirm an address, so the setting holds no one
// (WarnRequireEmailIdle says so). The one question the gate, the
// Notifications tab and the Users tab ask.
// Open to web for its mail, no page.
//
//zone:door web
func (st *Store) NeedsEmail(s *Settings, u *User) bool {
	return s.RequireEmail && s.Users != nil && u != nil && u.Email == "" && !u.Shared && st.Cfg != nil && st.Cfg.Mail.On()
}

// WarnRequireEmailIdle logs, where the settings s set require-email, that
// it does nothing: in a wiki not named yet, which has no one to ask, or
// where the deployment sends no mail (NeedsEmail). At the start (before
// nil), and at a reload only when why it does nothing changed against the
// settings before, not again at each write of the server's (they reload).
// Open to web for its mail, no page.
//
//zone:door web
func (st *Store) WarnRequireEmailIdle(before, s *Settings) {
	if why := st.requireEmailIdle(s); why != "" && (before == nil || st.requireEmailIdle(before) != why) {
		oplog.Logf("%s", why)
	}
}

// WarnNoLoginIgnored logs, where the settings s come from a file with a
// no-login line (of Zonewiki 0.8) and those before (nil at a start)
// didn't, that it is ignored: a wiki not named yet shows its setup page,
// the line or not. The next write of the file drops it (SaveConfig).
func (st *Store) WarnNoLoginIgnored(before, s *Settings) {
	if s.NoLoginLine && (before == nil || !before.NoLoginLine) {
		oplog.Logf("%s has a no-login line, which is ignored: a named wiki asks for a sign-in, but where ZONE_PUBLIC=view "+
			"(or edit) lets visitors read (or edit) its main space without one; one not named yet shows only its setup page "+
			"(/setup), where its first user, an admin, names it (or zonewiki user add NAME). "+
			"The next change of the settings removes the line; or remove it now", people.ConfigName())
	}
}

// requireEmailIdle: why require-email does nothing with the settings s, ""
// where it is off or does something (WarnRequireEmailIdle).
func (st *Store) requireEmailIdle(s *Settings) string {
	switch {
	case !s.RequireEmail:
		return ""
	case s.Users == nil:
		return "require-email = yes does nothing yet: it asks a wiki's users for a mail address, and this one has none " +
			"(zonewiki user add NAME)"
	case st.Cfg == nil || !st.Cfg.Mail.On():
		return "require-email = yes does nothing without mail, for the link that confirms an address: no one is asked for one. " +
			"Set ZONE_SMTP_HOST and ZONE_MAIL_FROM, or ZONE_MAIL_SPOOL (see .env.example), or take require-email out"
	}
	return ""
}

// wikiFolderThere: an error where data, the folder ZONE_DATA names, isn't
// there or can't be looked at (a folder on its way that can't be entered):
// then it may be there, so the reason is said, not to create it.
func wikiFolderThere(data string) error {
	fi, err := os.Stat(data)
	switch {
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("the wiki's folder can't be looked at (%w). Put that right, or set ZONE_DATA to your wiki.", err)
	case err != nil || !fi.IsDir():
		return fmt.Errorf("no wiki at %s. Create the folder, or set ZONE_DATA to your wiki.", data)
	}
	return nil
}

// LoadWiki: the settings fixed for the process (Config), the wiki first.
// Open as a setting, no page.
//
//zone:door main web
func (st *Store) LoadWiki(getenv func(string) string) (*Config, error) {
	c := &Config{
		Build:       st.BuildOf(getenv),
		HostData:    strings.TrimRight(strings.TrimSpace(getenv("ZONE_HOST_DATA")), "/"),
		AllowRemote: people.Truthy(getenv("ZONE_ALLOW_REMOTE")),
		PortMapped:  strings.TrimSpace(getenv("ZONE_BIND")) != "",
	}
	// A ZONE_DATA that is set must exist: Zonewiki doesn't make a wiki where a
	// mistyped one points. Unset, the wiki is ~/zonewiki, made if need be.
	if c.Data = getenv("ZONE_DATA"); c.Data == "" {
		data, err := defaultData(getenv)
		if err != nil {
			return nil, err
		}
		c.Data = data
	} else if err := wikiFolderThere(c.Data); err != nil {
		return nil, err
	}
	c.Data, _ = filepath.Abs(c.Data)
	if real, err := filepath.EvalSymlinks(c.Data); err == nil {
		c.Data = real // pages' paths are resolved too (SafePath)
	}
	git, err := gitOnPath()
	if err != nil {
		return nil, err
	}
	if c.Caps = gitCaps(git); openStore != nil {
		c.Caps = openStore.Caps
	}
	if c.Mail, err = LoadMail(getenv); err != nil {
		return nil, err
	}
	switch p := strings.ToLower(strings.TrimSpace(getenv("ZONE_PUBLIC"))); p {
	case "", "off", "no", "0", "false":
	case PublicView, PublicEdit:
		c.Public = p
	default:
		return nil, fmt.Errorf("ZONE_PUBLIC is %q: it is view (anyone reads the wiki without signing in), "+
			"edit (anyone edits its pages too) or off", p)
	}
	if c.ShareLinks, err = shareLinksOf(getenv); err != nil {
		return nil, err
	}
	if c.IdleExit, err = idleExitOf(getenv); err != nil {
		return nil, err
	}
	if c.Sync, err = syncOf(getenv); err != nil {
		return nil, err
	}
	if c.Signup = people.Truthy(getenv("ZONE_SIGNUP")); c.Signup && !c.Mail.On() {
		return nil, fmt.Errorf("ZONE_SIGNUP needs mail, for the link that confirms an address: " +
			"set ZONE_SMTP_HOST and ZONE_MAIL_FROM, or ZONE_MAIL_SPOOL (see .env.example)")
	}
	return c, nil
}

// shareLinksOf: ZONE_SHARE_LINKS, off unless it says on; anything else is
// refused, as off ends the links there are (Config.ShareLinks).
func shareLinksOf(getenv func(string) string) (bool, error) {
	switch v := strings.ToLower(strings.TrimSpace(getenv("ZONE_SHARE_LINKS"))); v {
	case "on", "yes", "1", "true":
		return true, nil
	case "", "off", "no", "0", "false":
		return false, nil
	default:
		return false, fmt.Errorf("ZONE_SHARE_LINKS is %q: it is on (a page or a folder can be shown by a link to who has no account) "+
			"or off (no such link opens, and a start ends those there are)", v)
	}
}

// idleExitOf: ZONE_IDLE_EXIT, 0 when unset or off (Config.IdleExit).
func idleExitOf(getenv func(string) string) (time.Duration, error) {
	v := strings.TrimSpace(getenv("ZONE_IDLE_EXIT"))
	if v == "" || v == "off" || v == "0" {
		return 0, nil
	}
	if d, err := time.ParseDuration(v); err == nil && d >= time.Second {
		return d, nil
	}
	return 0, fmt.Errorf("ZONE_IDLE_EXIT is %q: it is how long Zonewiki waits without a request before it exits, "+
		"as 15m or 1h (a second at least), or off", v)
}

// gitOnPath: whether git is on PATH; an error when it is one that runs
// hooks Zonewiki can't turn off (gitrepo.CheckHooks).
func gitOnPath() (bool, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return false, nil
	}
	return true, gitrepo.CheckHooks(context.Background())
}

// gitCaps: the git store's capabilities (Config.Caps): with git on the
// PATH it keeps the history and transfers repositories;
// its upkeep (setup, packing, the start's sweeps) runs either way.
func gitCaps(git bool) storage.Caps {
	return storage.Caps{History: git, Transfer: git, Upkeep: true}
}

// syncOf: ZONE_SYNC, on unless it says off; anything else is refused, as
// a typo shouldn't leave the wiki unsynced (Config.Sync).
func syncOf(getenv func(string) string) (bool, error) {
	switch v := strings.ToLower(strings.TrimSpace(getenv("ZONE_SYNC"))); v {
	case "", "on", "yes", "1", "true":
		return true, nil
	case "off", "no", "0", "false":
		return false, nil
	default:
		return false, fmt.Errorf("ZONE_SYNC is %q: on (each write on disk before it is called done) or off "+
			"(faster, but a power cut can lose saves and damage the repository)", v)
	}
}

// defaultDataName: the wiki's folder in the home folder, where ZONE_DATA
// isn't set.
const defaultDataName = "zonewiki"

// defaultData: the wiki where ZONE_DATA isn't set, ~/zonewiki, made when it
// isn't there (and said so), so that a binary started with nothing set up
// is a wiki at once. Only this one folder is made: the home folder must be
// there, and a ZONE_DATA that names a missing folder is still refused.
func defaultData(getenv func(string) string) (string, error) {
	home := getenv("HOME")
	if home == "" && runtime.GOOS == "windows" {
		home = getenv("USERPROFILE")
	}
	if home == "" {
		return "", fmt.Errorf("ZONE_DATA isn't set, and there is no home folder (HOME) for its default ~/%s. "+
			"Set ZONE_DATA to your wiki's folder.", defaultDataName)
	}
	data := filepath.Join(home, defaultDataName)
	if st, err := os.Stat(data); err == nil {
		if !st.IsDir() {
			if isExecutable(st) {
				// The downloaded binary, named zonewiki in the home folder
				// (where a server's download lands): it has the folder's name.
				return "", fmt.Errorf("ZONE_DATA isn't set, and its default %s is this program itself: "+
					"the wiki's default folder has its name. Move the program to another folder "+
					"(such as ~/bin), or set ZONE_DATA to your wiki's folder.", data)
			}
			return "", fmt.Errorf("ZONE_DATA isn't set, and its default %s is a file, not a folder. "+
				"Set ZONE_DATA to your wiki's folder.", data)
		}
		return data, nil
	}
	if err := os.Mkdir(data, 0o777); err != nil {
		return "", fmt.Errorf("ZONE_DATA isn't set, and its default %s can't be made: %v. "+
			"Set ZONE_DATA to your wiki's folder.", data, err)
	}
	oplog.Logf("ZONE_DATA isn't set: made a new wiki at %s", data)
	return data, nil
}

// isExecutable: the file is the running program (os.Executable), the one a
// start without ZONE_DATA most likely finds where its wiki would be.
func isExecutable(st os.FileInfo) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	est, err := os.Stat(exe)
	return err == nil && os.SameFile(st, est)
}

// isSourceCheckout: the folder is a checkout of Zonewiki's own repository,
// cloned where the wiki is looked for: ~/zonewiki, the default wiki and
// the name git clone gives it.
func isSourceCheckout(dir string) bool {
	_, err1 := os.Lstat(filepath.Join(dir, "zonefiles.go"))
	_, err2 := os.Lstat(filepath.Join(dir, "go", "go.mod"))
	return err1 == nil && err2 == nil
}

// ImportDirName: the folder in ZONE_DATA an import puts the wiki together
// in. It is there from the import's first step to its last, so a folder
// that holds it holds an import that didn't finish: Zonewiki doesn't start
// there (UnfinishedImport), and the next import starts over.
// Open to the doors as a constant, which says nothing of a wiki.
//
//zone:door
const ImportDirName = ".zone-import"

// ImportedName: the file in .zone/ an import leaves, which says the folder
// is a wiki though it may have no format file yet (an archive from before
// that file): NewWikiError.
// Open to the doors as a constant, which says nothing of a wiki.
//
//zone:door
const ImportedName = "imported"

// UnfinishedImport: why Zonewiki doesn't start in a folder an import didn't
// finish in: it holds part of a wiki. One where that can't be looked for
// is refused too, never read as none.
// Open to main, whose commands ask whether they may go on: no page.
//
//zone:door main
func (st *Store) UnfinishedImport() error {
	switch _, err := os.Lstat(filepath.Join(st.Cfg.Data, ImportDirName)); {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return fmt.Errorf("%s can't be looked for in %s (%v), to see whether an import didn't finish there: "+
			"Zonewiki doesn't start on a folder it can't check", ImportDirName, st.Cfg.Data, err)
	}
	return fmt.Errorf("an import didn't finish in %s (it holds %s/): the wiki there isn't whole. "+
		"Run zonewiki import again, which starts over", st.Cfg.Data, ImportDirName)
}

// StartFolderError: why a start doesn't use the wiki's folder, beside the
// store's own check (Upkeep's Check), asked before anything is written
// there: the other store's wiki in it (OtherStoreError), a .git at the
// root of a wiki kept in a repository per space (RootRepoError), an
// import cut off (UnfinishedImport), a new wiki's files (NewWikiError), a
// new wiki's folder git can't use (newFolderError).
func (st *Store) StartFolderError() error {
	for _, check := range []func() error{st.OtherStoreError, st.RootRepoError, st.UnfinishedImport, st.NewWikiError, st.newFolderError} {
		if err := check(); err != nil {
			return err
		}
	}
	return nil
}

// NewWikiError: why Zonewiki doesn't make the wiki's folder a wiki without
// being asked (--init, zonewiki init): it isn't one yet (no format file) and
// holds files, which a start would make the wiki's pages and, with git,
// commit, all of them. That is what a folder of notes wants once, and
// what a mistyped ZONE_DATA (the home folder, a Documents folder, a
// project's checkout) must never get. A .git doesn't make a folder a
// wiki: a checkout and a home folder kept in git have one, and a wiki
// keeps each space in a repository of its own, committing into no other:
// such a folder is refused naming zonewiki space adopt, not --init (rootRepoNoWiki, RootRepoError's words too). An empty folder needs nothing, nor
// one with only what Zonewiki's own commands write before a first start
// (.zone/, the settings file) or an older start made (_assets/). A wiki
// from before the format file is one too: only a start writes the session key
// (.zone/secret_key, SecretKey), so a folder with one has been served by
// Zonewiki, and its start gives it the file (NoteFormat). Asked at start before
// Zonewiki writes anything in the folder. Zonewiki's own checkout (git clone
// in the home folder makes ~/zonewiki, the default wiki) is told apart:
// --init is never what it wants. A folder that can't be listed is
// refused: what it holds can't be seen. A wiki whose format file is there
// and main/ not made yet is judged alike by StartFolder (topBeforeMain).
func (st *Store) NewWikiError() error {
	if st.Cfg.Init {
		return nil
	}
	if fi, err := os.Stat(st.FormatPath()); err == nil && fi.Mode().IsRegular() {
		return nil // a format file, read by the layout's check; an earlier build's stage folder there is none
	}
	old, names, err := filesWithoutFormat(st.Cfg.Data)
	if err != nil {
		return err // never "nothing there": what can't be looked for or listed may be a wiki
	}
	if old {
		return nil // an older Zonewiki started here, or zonewiki import made it
	}
	return filesWithoutFormatError(st.Cfg.Data, names)
}

// filesWithoutFormat: what the folder dir, without a format file, holds
// (NewWikiError, FormatRefusalIn): old where it is a wiki from before
// the file (wikiBeforeFormatFile); else its entries but those a new wiki
// may have (notNewWikisEntries), a folder's with a slash. An error where
// what tells an old wiki can't be looked for or the folder can't be listed.
func filesWithoutFormat(dir string) (old bool, names []string, err error) {
	if old, err := wikiBeforeFormatFile(dir); old || err != nil {
		return old, nil, err
	}
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil, nil // a new wiki's folder, not made yet
	}
	if err != nil { // never "nothing there": the start would make it a wiki over what it can't see
		return false, nil, fmt.Errorf("%s can't be listed, to see whether it holds a wiki (%v)", dir, err)
	}
	return false, notNewWikisEntries(entries), nil
}

// wikiBeforeFormatFile: the folder dir, without a format file, is a wiki
// from before the file (filesWithoutFormat, InitFolder's initSkipped):
// one a Zonewiki served (only a start writes .zone/secret_key, SecretKey)
// or zonewiki import made from an archive of before it (.zone/imported,
// ImportedName). An error where either can't be looked for.
func wikiBeforeFormatFile(dir string) (bool, error) {
	for _, path := range []string{secretKeyPath(dir), filepath.Join(StateDirIn(dir), ImportedName)} {
		switch _, err := os.Lstat(path); {
		case err == nil:
			return true, nil
		case !errors.Is(err, fs.ErrNotExist):
			return false, fmt.Errorf("%s can't be looked for, to see whether the wiki is from before %s (%v)", path, OldFormatFileName, err)
		}
	}
	return false, nil
}

// ImportNoted: whether an import made the wiki (.zone/imported). An error
// where that can't be looked for, never read as no.
func (st *Store) ImportNoted() (bool, error) {
	_, err := os.Lstat(st.StatePath(ImportedName))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// filesWithoutFormatError: why the folder dir, without a format file but
// holding names (filesWithoutFormat), isn't taken as a wiki: nil where
// it holds none. Zonewiki's own checkout is told apart; else it may be a
// folder of notes (--init moves it into main/) or a wiki of an older Zonewiki
// from before the file, cloned without its .zone, which runs on with
// Zonewiki 0.8 (runsOn08). A .git beside the files gets rootRepoNoWiki's words, and a
// lost wiki's space among them --init's refusal (initSpaceIn), as --init
// refuses such a folder. An older wiki's folders among them are told no
// move into main/, whose members would read them; one that may be a
// space's is told as --init's log does (initMayBeSpaces). The users'
// folder (~/) is refused before (splitWikiErrorIn).
func filesWithoutFormatError(dir string, names []string) error {
	if len(names) == 0 {
		return nil
	}
	if isSourceCheckout(dir) {
		return fmt.Errorf("%s is Zonewiki's source code (a checkout of its repository), not a wiki. "+
			"Set ZONE_DATA to your wiki's folder, an empty one for a new wiki; "+
			"~/zonewiki is the wiki's default, so clone Zonewiki under another name.", dir)
	}
	if git, err := history.HasGitDir(dir); err != nil {
		return err
	} else if git {
		return rootRepoNoWiki(dir, names)
	}
	for _, name := range names {
		if folder, ok := strings.CutSuffix(name, "/"); ok && folder != string(mainStore) {
			if err := initSpaceIn(dir, folder); err != nil {
				return err
			}
		}
	}
	for _, old := range olderWikisFolders() {
		if slices.Contains(names, old) || slices.Contains(names, old+"/") {
			return fmt.Errorf("%s holds files (%s) but isn't a wiki yet (no %s), and %s/ is where an older wiki keeps its users', "+
				"groups' or spaces' pages, which main/'s members would read there: don't move it into main/. If it is a wiki of an "+
				"older Zonewiki, from before %s: %s; if it is none, rename %s and "+
				"start again; else set ZONE_DATA to an empty folder or to your wiki",
				dir, namesShown(names), FormatFileName, old, OldFormatFileName, runsOn08, old)
		}
	}
	may, err := initMayBeSpaces(dir, slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == string(mainStore)+"/" }))
	if err != nil {
		return err
	}
	if may != "" {
		may = " " + may
	}
	return fmt.Errorf("%s holds files (%s) but isn't a wiki yet (no %s). Zonewiki would make it one: its files move into main/, "+
		"the main space's folder, and become its pages and the first commit of its history. If that is what you want, "+
		"start Zonewiki once with --init, which moves them ("+initInContainer+"); if it is a wiki of an older Zonewiki, from before %s: "+
		"%s; else set ZONE_DATA to an empty folder or to your wiki.%s",
		dir, namesShown(names), FormatFileName, OldFormatFileName, runsOn08, may)
}

// notNewWikisEntries: the names of the entries of the wiki's folder that
// are none of a new wiki's (notNewWikisFile), a folder's
// with a slash (filesWithoutFormat, topBeforeMain).
func notNewWikisEntries(entries []os.DirEntry) []string {
	var names []string
	for _, e := range entries {
		if notNewWikisFile(e.Name()) {
			continue
		}
		name := e.Name()
		if e.IsDir() {
			name += "/"
		}
		names = append(names, name)
	}
	return names
}

// namesShown: the first three of names, and how many more there are.
func namesShown(names []string) string {
	shown := strings.Join(names[:min(len(names), 3)], ", ")
	if len(names) > 3 {
		shown += fmt.Sprintf(" and %d more", len(names)-3)
	}
	return shown
}

// notNewWikisFile: name, in the wiki's folder, is none of a new wiki's
// files (NewWikiError): .zone, the guard beside it (writeFormatGuard),
// _assets, an empty repository's .git, the SQLite store's database
// (DBFiles, OtherStoreError's).
func notNewWikisFile(name string) bool {
	return name == people.StateDirName || name == OldFormatFileName || name == "_assets" || name == ".git" || slices.Contains(DBFiles(), name)
}

// BuildOf: the build shown next to the version: ZONE_BUILD when the
// environment names it (the container image), else what go build recorded.
// Open to main as a fact of the build, no page.
//
//zone:door main
func (st *Store) BuildOf(getenv func(string) string) string {
	if build := getenv("ZONE_BUILD"); build != "" {
		return build
	}
	return st.sourceBuild()
}

// sourceBuild is the build Zonewiki runs from, as "<short hash> <commit date>"
// (in UTC, named: "abc1234 2026-09-26 19:22 UTC")
// ("+dirty" when built with uncommitted changes), from what go build
// recorded. The container image is built without .git, so run.sh passes
// the same string in ZONE_BUILD instead. Shown next to the version.
func (st *Store) sourceBuild() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	var rev, at string
	dirty := false
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			rev = s.Value
		case "vcs.time":
			at = s.Value
		case "vcs.modified":
			dirty = s.Value == "true"
		}
	}
	if len(rev) < 7 {
		return "unknown"
	}
	build := rev[:7]
	if t, err := time.Parse(time.RFC3339, at); err == nil {
		build += " " + t.UTC().Format("2006-01-02 15:04") + " UTC"
	}
	if dirty {
		build += " +dirty"
	}
	return build
}
