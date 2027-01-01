// The settings file's commands (docs/spec/users.md): zonewiki user adds,
// changes and removes users and makes their invite and reset links,
// zonewiki group says what a group includes and who owns it, zonewiki
// config checks the settings, sets and unsets a key and the wiki's
// password and token.
// They edit .zone/config in the wiki ZONE_DATA names, keeping its comments,
// and refuse a change that would leave settings Zonewiki doesn't start with; a
// running Zonewiki takes the change within a second and logs it (the file is
// kept out of git). New MCP tokens are shown once and kept as hashes.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

const userUsage = `Usage: zonewiki user COMMAND
  add NAME [--mcp-token]  add a user (asks for the password; --mcp-token makes them a token);
    [--role ROLE]         admin, editor (the default) or viewer; the first user is an admin
    [--just-me]           for a new wiki's first user: the wiki is for them alone, nobody is in
                          its main space until an admin adds it (Spaces)
  passwd NAME             set a user's password (asks for it)
  token NAME [--read]     give a user a new MCP token (the old one stops working); --read: their
                          token that only reads, beside it
  role NAME ROLE          change a user's role: admin, editor or viewer
  email NAME ADDRESS      set a user's mail address, for task mails; --remove takes it out;
                          alone: their address
  group NAME [+G] [-G]    put a user in a group (+dev) or take them out (-dev); alone: their groups
  disable NAME            stop a user signing in (their files stay); enable NAME undoes it
  shared NAME             an account several people sign in to (a demo's): its password and token
                          can't be changed in the browser; --remove undoes it
  invite NAME             a link for a new user to choose their password, for 7 days (shown once)
    [--role ROLE]         their role: admin, editor (the default) or viewer
  reset NAME              a link for a user to set a new password, for 24 hours (shown once)
  remove NAME             remove a user (their private pages and tasks stay); never the last one:
                          a wiki with users keeps one
  list                    the users, their roles, and which MCP tokens each has`

const groupUsage = `Usage: zonewiki group COMMAND
  includes NAME [+G] [-G]  make the group NAME of other groups: who is in G is in NAME too (+dev),
                           or no longer by way of it (-dev); alone: what NAME includes, and who is in it
  owners NAME [+USER] [-USER]  the users who say who is in the group NAME, and rename it, in the
                           browser (Groups); alone: its owners
  list                     the groups: what each includes, its owners, and who is in it
A user is put in a group with: zonewiki user group NAME +GROUP
A group is renamed in the browser (Groups): its pages and lists follow.`

const configUsage = `Usage: zonewiki config COMMAND
  check            check the settings and show those in effect
  set KEY VALUE    set one of the wiki's settings (hosts, locale, noshare …)
  unset KEY        back to its default
A password and an MCP token are a user's: zonewiki user add NAME, user passwd NAME, user token NAME`

// refuseFormatNotServed: the commands but import and those that read no
// wiki (version, help, health, licenses) refuse on a wiki whose format
// this Zonewiki doesn't serve (store.FormatRefusalIn: format 3 and older,
// a change to format 4 not finished) with the start's words:
// when they take the folder (TakeFolder) and, the settings commands,
// again under the settings lock before they write.
func refuseFormatNotServed(wk *wiki.Wiki) {
	wk.Store.FormatRefusal = store.FormatRefusalIn
}

// takeFolder: the wiki's folder c names taken for a command of the
// settings or the spaces (TakeFolder), and refused where it has a .git at
// its root, as the start refuses it. Not for an export or eval, which
// only read: an export is the backup made before that .git is moved.
func takeFolder(wk *wiki.Wiki, c *store.Config) error {
	if err := wk.Store.TakeFolder(c); err != nil {
		return err
	}
	return wk.Store.RootRepoError()
}

// openConfig: the wiki (cfg) and its settings file (empty if there is none),
// the folder taken first, as the start takes it (TakeFolder: the other
// store's wiki there refused, a change of format cut off), before anything reads or
// writes it; then the settings put in effect and the wiki's stores read
// by them (StartStores; none in a new folder), as a start, so its spaces'
// folders are its own; settings a start would refuse are refused here, not changed.
func openConfig(wk *wiki.Wiki, getenv func(string) string) (*settingsfile.File, error) {
	c, err := wk.Store.LoadWiki(getenv)
	if err != nil {
		return nil, err
	}
	if err := takeFolder(wk, c); err != nil {
		return nil, err
	}
	f, err := people.ReadConfigFile(wk.Store.ConfigPath())
	if f == nil && err == nil {
		f = settingsfile.Empty()
	}
	if err != nil {
		return f, err
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		return f, fmt.Errorf("not changed: %w", err)
	}
	_, err = wk.Store.StartStores(s)
	return f, err
}

// userMain: zonewiki user, a userCommand read, checked and done: its exit
// code.
func userMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := &userCommand{stdin: stdin, stdout: stdout, stderr: stderr}
	if len(args) == 0 {
		fmt.Fprintln(stderr, userUsage)
		return 2
	}
	if store.IsHelp(args[0]) {
		fmt.Fprintln(stdout, userUsage)
		return 0
	}
	if !c.parse(args[0], args[1:]) {
		fmt.Fprintln(stderr, userUsage)
		return 2
	}
	if c.roleFlag && !slices.Contains(people.Roles, c.role) {
		return c.fail("%q isn't a role. Use admin, editor or viewer.", c.role)
	}
	refuseFormatNotServed(wk)
	f, err := openConfig(wk, getenv)
	if err != nil {
		return c.fail("%v", err)
	}
	c.f = f
	if c.cmd == "list" {
		return c.list()
	}
	if !place.UserNameRE.MatchString(c.name) {
		return c.fail("%q isn't a user name. Use lowercase letters, digits and hyphens (e.g. alice, mary-ann).", c.name)
	}
	if c.cmd == "invite" || c.cmd == "reset" {
		return c.link(wk)
	}
	if err := c.nameRefused(wk); err != nil {
		return c.fail("%v", err)
	}
	code := c.change(wk)
	if c.sharesLeft != nil {
		return c.fail("%v", c.sharesLeft)
	}
	return code
}

// nameRefused: why the command can't be done for its name: add's is taken
// or no user's to have, any other's is no user; nil where it can.
func (c *userCommand) nameRefused(wk *wiki.Wiki) error {
	exists := c.f.User(c.name) != nil
	if c.cmd != "add" {
		if !exists {
			return fmt.Errorf("there is no user %s in %s.", c.name, people.ConfigName())
		}
		return nil
	}
	if len(c.f.Users) > 0 { // the first user of a wiki that lost its users ends every link (ReadyForFirstUser)
		if err := inviteOpen(wk, c.name); err != nil {
			return err
		}
	}
	if people.NewUserNameRefused(c.name) {
		return fmt.Errorf("%s", people.ReservedNameMsg(c.name).String())
	}
	if exists {
		return fmt.Errorf("%s is a user already. Change the password with: zonewiki user passwd %s", c.name, c.name)
	}
	return nil
}

// change does the command, one that changes a user (or says their groups
// or address), its name checked (nameRefused).
func (c *userCommand) change(wk *wiki.Wiki) int {
	switch c.cmd {
	case "add", "passwd":
		return c.setPassword(wk)
	case "token":
		return c.newToken(wk)
	case "role":
		return c.setRole(wk)
	case "group":
		return c.setGroups(wk)
	case "email":
		return c.setEmail(wk)
	case "disable", "enable":
		return c.setDisabled(wk)
	case "shared":
		return c.setShared(wk)
	}
	return c.remove(wk)
}

// inviteOpen: why name can't be added beside the links: they have an
// invite that still works, or the links can't be read to see whether they
// have; nil where they have none.
func inviteOpen(wk *wiki.Wiki, name string) error {
	links, err := wk.Spaces.ReadLinks()
	if err != nil {
		return fmt.Errorf("%s/links can't be read (%v), to see whether %s has an open invite: mend that file and try again. No user was added",
			people.StateDirName, err, name)
	}
	if link := spaces.LinkFor(links, name); link != nil && link.Kind == "invite" {
		return fmt.Errorf("%s has an open invite. Wait for it, or revoke it on the Users tab of the Admin page.", name)
	}
	return nil
}

// userCommand: a zonewiki user command as given (parse), the settings file
// it changes, and where it reads and writes. Each command is a method that
// returns the exit code.
type userCommand struct {
	cmd, name  string
	role       string   // --role ROLE, or role's second argument
	email      string   // email's second argument
	groupArgs  []string // group NAME's +GROUP and -GROUP words
	roleFlag   bool
	tokenFlag  bool // --mcp-token (add)
	justMe     bool // --just-me (add): nobody in the main space (spaces.JustMe)
	readFlag   bool // --read (token): the token that only reads
	removeFlag bool // --remove (email)
	f          *settingsfile.File
	sharesLeft error // the save's, the change made (written)
	stdin      io.Reader
	stdout     io.Writer
	stderr     io.Writer
}

func (c *userCommand) fail(format string, a ...any) int {
	fmt.Fprintf(c.stderr, "zonewiki user: "+format+"\n", a...)
	return 1
}

// parse reads the command and its arguments; false when they aren't one
// of the usage's forms.
//
//zone:complex 28
func (c *userCommand) parse(cmd string, args []string) bool {
	c.cmd = cmd
	// group NAME +dev -hiring: what follows the name are groups, no flags.
	if cmd == "group" {
		if len(args) == 0 || strings.HasPrefix(args[0], "-") || strings.HasPrefix(args[0], "+") {
			return false
		}
		c.name, c.groupArgs = strings.ToLower(strings.TrimSpace(args[0])), args[1:]
		return true
	}
	flag := func(name string) bool { // --name, or -name as Go's flags take it
		is := func(a string) bool { return a == name || a == name[1:] }
		found := slices.ContainsFunc(args, is)
		args = slices.DeleteFunc(args, is)
		return found
	}
	c.tokenFlag, c.justMe = flag("--mcp-token"), flag("--just-me")
	c.removeFlag, c.readFlag = flag("--remove"), flag("--read")
	if i := slices.IndexFunc(args, func(a string) bool { return a == "--role" || a == "-role" }); i >= 0 && i+1 < len(args) {
		c.role, c.roleFlag = strings.ToLower(args[i+1]), true
		args = slices.Delete(args, i, i+2)
	}
	wantArgs := 1
	switch cmd {
	case "list":
		wantArgs = 0
	case "role":
		wantArgs = 2
	case "email": // email NAME ADDRESS sets it; email NAME alone, or with --remove
		if len(args) == 2 && !c.removeFlag {
			wantArgs = 2
		}
	}
	if !slices.Contains([]string{"add", "passwd", "token", "role", "email", "group", "disable", "enable", "shared", "invite",
		"reset", "remove", "list"}, cmd) ||
		len(args) != wantArgs || !c.flagsFit() ||
		slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") }) {
		return false
	}
	if cmd == "role" {
		c.role, c.roleFlag = strings.ToLower(args[1]), true
	}
	if cmd == "email" && len(args) == 2 {
		c.email = strings.TrimSpace(args[1])
	}
	if cmd != "list" {
		c.name = strings.ToLower(strings.TrimSpace(args[0]))
	}
	return true
}

// flagsFit: the command takes every flag given.
func (c *userCommand) flagsFit() bool {
	takes := func(given bool, cmds ...string) bool { return !given || slices.Contains(cmds, c.cmd) }
	return takes(c.removeFlag, "email", "shared") && takes(c.tokenFlag, "add") && takes(c.justMe, "add") &&
		takes(c.readFlag, "token") && takes(c.roleFlag, "add", "invite")
}

// save writes the settings file; false (said) when it can't.
func (c *userCommand) save(wk *wiki.Wiki) bool {
	if err := c.written(wk); err != nil {
		c.fail("%v", err)
		return false
	}
	return true
}

// written: SaveConfigFor's error (--just-me the answer), but where the change is made and share links
// are left (SharesLeft): the command goes on, and change says so at its end.
func (c *userCommand) written(wk *wiki.Wiki) error {
	answer := spaces.NotSaid
	if c.justMe {
		answer = spaces.JustMe
	}
	err := wk.Spaces.SaveConfigFor(c.f, answer)
	if spaces.SharesLeft(err) {
		c.sharesLeft, err = err, nil
	}
	return err
}

func (c *userCommand) list() int {
	if len(c.f.Users) == 0 {
		fmt.Fprintln(c.stdout, "No users. Add one with: zonewiki user add NAME")
	}
	s := spaces.SettingsOf(c.f.Read)
	for _, u := range c.f.Users {
		if user := s.Users[u.Name]; user != nil {
			fmt.Fprintln(c.stdout, userLine(user))
		} else {
			fmt.Fprintln(c.stdout, "  "+u.Name)
		}
	}
	return 0
}

// shareSettings: the settings lock, shared, for a write of a file of
// .zone other than the settings file (the links, the removed users'
// names, the grants), so that a change of the settings, which holds it
// alone, keeps those files still too; refused, and said, where the
// wiki's format isn't served by then, as SaveConfig's lock does;
// never held around SaveConfig, which takes the lock itself.
func (c *userCommand) shareSettings(wk *wiki.Wiki) (unlock func(), ok bool) {
	unlock, err := wk.Store.ShareSettings()
	if err != nil {
		c.fail("%v", err)
		return nil, false
	}
	return unlock, true
}

// link: invite NAME and reset NAME, a link shown once.
func (c *userCommand) link(wk *wiki.Wiki) int {
	role := c.role
	if role == "" {
		role = people.RoleEditor
	}
	unlock, ok := c.shareSettings(wk)
	if !ok {
		return 1
	}
	token, err := wk.Spaces.MakeLink(spaces.SettingsOf(c.f.Read), c.cmd, c.name, role, "")
	unlock()
	if err != nil {
		return c.fail("%v", err)
	}
	if c.cmd == "invite" {
		fmt.Fprintf(c.stdout, "An invite for %s, as %s, for 7 days. Send them this link (shown only now; "+
			"it works once):\n", c.name, people.WithArticle(role))
	} else {
		fmt.Fprintf(c.stdout, "A link for %s to set a new password, for 24 hours. Send them this link "+
			"(shown only now; it works once):\n", c.name)
	}
	base := spaces.SettingsOf(c.f.Read).BaseURL
	fmt.Fprintln(c.stdout, spaces.LinkURL(base, token))
	if base == "" {
		fmt.Fprintln(c.stdout, "Put Zonewiki's address in front of it (or set base-url: zonewiki config set base-url https://…).")
	}
	return 0
}

// setPassword: add NAME and passwd NAME.
func (c *userCommand) setPassword(wk *wiki.Wiki) int {
	add := c.cmd == "add"
	firstUser := add && len(c.f.Users) == 0
	if err := c.addRefused(wk, firstUser); err != nil {
		return c.fail("%v", err)
	}
	password, ok := people.AskPassword(c.stdin, c.stderr)
	if !ok {
		return 1
	}
	c.f.Set(c.name, "password", people.HashPassword(password))
	firstAdmin := c.setAddedRole(add)
	lost, links := false, 0
	if firstUser && !c.justMe { // with --just-me the save writes the main space's list, under its lock
		var err error
		if lost, links, err = wk.Spaces.ReadyForFirstUser(c.f.Read); err != nil {
			return c.fail("%v", err)
		}
	}
	var token string
	if c.tokenFlag {
		token = store.NewToken()
		c.f.Set(c.name, "mcp-token", people.HashToken(token))
	}
	if !c.save(wk) {
		return 1
	}
	c.sayPasswordSet(add, firstAdmin)
	if firstUser {
		c.sayFirstUser(wk, lost, links)
	}
	if token != "" {
		fmt.Fprintf(c.stdout, "%s's MCP token (shown only now): %s\n", c.name, token)
	}
	return 0
}

// addRefused: why add can't be done, asked before the password is: what
// every naming asks of a wiki's first user (firstUser), and of --just-me
// that it is for them, an admin, on a wiki still new. nil where it can, and
// for passwd. The save asks it again under its lock.
func (c *userCommand) addRefused(wk *wiki.Wiki, firstUser bool) error {
	if firstUser {
		if err := wk.Spaces.NamingRefused(); err != nil {
			return err
		}
	}
	switch {
	case !c.justMe:
		return nil
	case !firstUser:
		return errors.New("--just-me is for a new wiki's first user, and this wiki has users. No user was added.")
	case c.roleFlag && c.role != people.RoleAdmin:
		return errors.New("with --just-me the first user is an admin, who can add the main space later: leave --role out. No user was added.")
	}
	return wk.Spaces.JustMeRefused()
}

// sayFirstUser: what user add says after a wiki's first user: on one that
// lost its users' file (lost) that the links from before ended, where there
// were any (links); and where the main space lets no user in, how it is
// opened, never done here. Nobody in it by its list (NobodyInMainNow), as
// --just-me writes it, is no fault, and an admin adds it in the browser; else
// sayMainNoOnes.
func (c *userCommand) sayFirstUser(wk *wiki.Wiki, lost bool, links int) {
	if links > 0 {
		fmt.Fprintf(c.stdout, "The wiki had lost its users: this ended every invite and reset link from before (%d). Make new ones for who still needs one.\n", links)
	}
	switch {
	case !wk.Spaces.NobodyInMainNow(c.f.Text()):
		c.sayMainNoOnes(wk, lost)
	case c.roleFlag && c.role != people.RoleAdmin:
		fmt.Fprintln(c.stdout, "No one is in the main space. To share pages later, an admin adds it: Spaces, Add the main space…")
	default:
		fmt.Fprintln(c.stdout, "No one is in the main space. To share pages later: Spaces, Add the main space…")
	}
}

// sayMainNoOnes: where the main space lets no user in, as its list was
// lost, named only who is gone or can't be read (MainSpaceNoOnes, asked
// after the save): that it is no one's until the host writes who is in it.
// lost: as sayFirstUser's.
func (c *userCommand) sayMainNoOnes(wk *wiki.Wiki, lost bool) {
	noOnes, there, err := wk.Spaces.MainSpaceNoOnes(c.f.Text(), lost)
	if !noOnes {
		return
	}
	var words []string
	for _, e := range people.MainFirstList() {
		words = append(words, e.String())
	}
	why, do := "isn't there", "Write"
	switch {
	case err != nil:
		why = fmt.Sprintf("can't be read (%v)", err)
		do = "Mend that (its folder, its owner, the disk) and look into it; only where it isn't there or lets no user in, write"
	case there:
		why = "lets no user in"
	}
	fmt.Fprintf(c.stdout, "%s %s: the main space is no one's, and no one sees it. %s who is in it into that file, "+
		"as a new wiki has it (members = %s) or narrower.\n", people.SpaceFileName(place.MainSpaceFile), why, do, strings.Join(words, ", "))
}

// setAddedRole: the role of a user added (add), the first one an admin
// unless told otherwise (firstAdmin).
func (c *userCommand) setAddedRole(add bool) (firstAdmin bool) {
	role := c.role
	firstAdmin = add && len(c.f.Users) == 0 && !c.roleFlag
	if firstAdmin {
		role = people.RoleAdmin
	}
	if add && role != "" && role != people.RoleEditor {
		c.f.Set(c.name, "role", role)
	}
	return firstAdmin
}

// sayPasswordSet: what add or passwd says it did.
func (c *userCommand) sayPasswordSet(add, firstAdmin bool) {
	if firstAdmin {
		fmt.Fprintf(c.stdout, "Added %s to %s, as an admin: the first user manages the others.\n", c.name, people.ConfigName())
	} else if add {
		fmt.Fprintf(c.stdout, "Added %s to %s.\n", c.name, people.ConfigName())
	} else {
		fmt.Fprintf(c.stdout, "Changed %s's password.\n", c.name)
	}
}

func (c *userCommand) newToken(wk *wiki.Wiki) int {
	token := store.NewToken()
	c.f.Set(c.name, people.TokenKey(c.readFlag), people.HashToken(token))
	if !c.save(wk) {
		return 1
	}
	if c.readFlag {
		fmt.Fprintf(c.stdout, "%s's new MCP token that only reads (shown only now; an old one of that kind no longer works): %s\n", c.name, token)
		return 0
	}
	fmt.Fprintf(c.stdout, "%s's new MCP token (shown only now; the old one no longer works): %s\n", c.name, token)
	return 0
}

func (c *userCommand) setRole(wk *wiki.Wiki) int {
	spaces.SetUserRole(c.f, c.name, c.role)
	if !c.save(wk) {
		return 1
	}
	fmt.Fprintf(c.stdout, "%s is %s now.\n", c.name, people.WithArticle(c.role))
	return 0
}

// setEmail: email NAME ADDRESS sets a user's address (refused when it
// isn't one, or another user has it: an address is one person's, as
// sign-up holds it); --remove takes it out; alone it says the address.
func (c *userCommand) setEmail(wk *wiki.Wiki) int {
	current, waiting := c.f.User(c.name).Values["email"].Value, c.f.User(c.name).Values["email-pending"].Value
	switch {
	case c.removeFlag:
		if current == "" && waiting == "" {
			fmt.Fprintf(c.stdout, "%s has no mail address.\n", c.name)
			return 0
		}
		c.f.Unset(c.name, "email")
		c.f.Unset(c.name, "email-pending")
		if !c.save(wk) {
			return 1
		}
		fmt.Fprintf(c.stdout, "Took out %s's mail address: no task mails for them.\n", c.name)
		return 0
	case c.email == "":
		if current == "" && waiting != "" {
			fmt.Fprintf(c.stdout, "%s (not confirmed by %s yet: no mail goes to it. To confirm it here: zonewiki user email %s %s)\n",
				waiting, c.name, c.name, waiting)
		} else if current == "" {
			fmt.Fprintf(c.stdout, "%s has no mail address. Set one with: zonewiki user email %s ADDRESS\n", c.name, c.name)
		} else {
			fmt.Fprintln(c.stdout, current)
		}
		return 0
	case !people.ValidEmail(c.email):
		return c.fail("%q isn't a mail address (name@example.org).", c.email)
	}
	if other := people.FileEmailOwner(c.f, c.email, c.name); other != "" {
		return c.fail("%s has the address %s already: an address is one user's.", other, c.email)
	}
	// Set on the host it is confirmed: whoever runs this owns the server.
	c.f.Set(c.name, "email", c.email)
	c.f.Unset(c.name, "email-pending")
	if !c.save(wk) {
		return 1
	}
	fmt.Fprintf(c.stdout, "%s's mail address is %s now.\n", c.name, c.email)
	return 0
}

// setGroups: group NAME +dev -hiring puts the user in groups and takes
// them out; without a group it says which they are in.
func (c *userCommand) setGroups(wk *wiki.Wiki) int {
	groups, _ := people.ParseGroups(c.f.User(c.name).Values["groups"].Value)
	groups, err := groupsChanged(groups, c.groupArgs)
	if err != nil {
		return c.fail("%v", err)
	}
	if len(c.groupArgs) > 0 {
		spaces.SetGroups(c.f, c.name, groups)
		if !c.save(wk) {
			return 1
		}
	}
	if len(groups) == 0 {
		fmt.Fprintf(c.stdout, "%s is in no group.\n", c.name)
	} else {
		fmt.Fprintf(c.stdout, "%s is in: %s.\n", c.name, strings.Join(groups, ", "))
	}
	return 0
}

// groupWordWhy: what a command says of a word that names no group (bad,
// ParseGroups'): the name no group may have as such (GroupNameWhy), and
// anything else as usual says it.
func groupWordWhy(bad, usual string) string {
	if people.NoGroupsName(bad) {
		return people.GroupNameWhy(bad).String()
	}
	return usual
}

// changeWord: a +NAME (add) or -NAME argument without its sign; not ok
// where it has none.
func changeWord(arg string) (word string, add, ok bool) {
	add = strings.HasPrefix(arg, "+")
	return arg[min(1, len(arg)):], add, add || strings.HasPrefix(arg, "-")
}

// withName: names with name put last (add) or taken out.
func withName(names []string, name string, add bool) []string {
	names = slices.DeleteFunc(names, func(n string) bool { return n == name })
	if add {
		names = append(names, name)
	}
	return names
}

// groupsChanged: groups with the +GROUP and -GROUP words of args put in
// and taken out, A-Z, or which word is neither.
func groupsChanged(groups, args []string) ([]string, error) {
	now := slices.Clone(groups)
	for _, arg := range args {
		word, add, ok := changeWord(arg)
		named, bad := people.ParseGroups(word)
		if !ok || bad != "" || len(named) != 1 {
			return nil, fmt.Errorf("%s", groupWordWhy(bad, fmt.Sprintf("%q isn't +GROUP or -GROUP (a group's name: %s).", arg, people.MsgGroupNameRule.With().String())))
		}
		now = withName(now, named[0], add)
	}
	slices.Sort(now)
	return now, nil
}

// ownersChanged: a group's owners with the +USER and -USER words of args
// put in and taken out, A-Z, or which word is neither, or puts in who is
// none of users.
func ownersChanged(owners, args []string, users map[string]*wiki.User) ([]string, error) {
	now := slices.Clone(owners)
	for _, arg := range args {
		word, add, ok := changeWord(arg)
		named, bad := people.ParseNames(word)
		if !ok || bad != "" || len(named) != 1 {
			return nil, fmt.Errorf("%q isn't +USER or -USER.", arg)
		}
		if add && users[named[0]] == nil {
			return nil, fmt.Errorf("no user %q. See them with: zonewiki user list", named[0])
		}
		now = withName(now, named[0], add)
	}
	slices.Sort(now)
	return now, nil
}

// groupMain: zonewiki group includes NAME +dev -design, owners NAME +alice,
// and list (Groups in docs/spec/users.md: a group made of groups).
func groupMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "zonewiki group: "+format+"\n", a...)
		return 1
	}
	if len(args) > 0 && store.IsHelp(args[0]) {
		fmt.Fprintln(stdout, groupUsage)
		return 0
	}
	if !groupArgsOK(args) {
		fmt.Fprintln(stderr, groupUsage)
		return 2
	}
	refuseFormatNotServed(wk)
	f, err := openConfig(wk, getenv)
	if err != nil {
		return fail("%v", err)
	}
	if args[0] == "list" {
		return groupList(f, stdout)
	}
	named, bad := people.ParseGroups(args[1])
	if bad != "" || len(named) != 1 {
		return fail("%s", groupWordWhy(bad, fmt.Sprintf("%q isn't a group's name: %s.", args[1], people.MsgGroupNameRule.With().String())))
	}
	if args[0] == "owners" {
		err = groupOwners(wk, f, named[0], args[2:], stdout)
	} else {
		err = groupIncludes(wk, f, named[0], args[2:], stdout)
	}
	if err != nil {
		return fail("%v", err)
	}
	return 0
}

// groupArgsOK: args are a command of zonewiki group with what it needs.
func groupArgsOK(args []string) bool {
	switch firstOf(args) {
	case "list":
		return len(args) == 1
	case "includes", "owners":
		return len(args) >= 2 && !strings.HasPrefix(args[1], "-") && !strings.HasPrefix(args[1], "+")
	}
	return false
}

// groupList: zonewiki group list, each group in a line.
func groupList(f *settingsfile.File, stdout io.Writer) int {
	s := spaces.SettingsOf(f.Read)
	if len(s.Groups()) == 0 {
		fmt.Fprintln(stdout, "No groups. Put a user in one with: zonewiki user group NAME +GROUP")
	}
	for _, g := range s.Groups() {
		fmt.Fprintln(stdout, "  "+spaces.GroupLine(s, g))
	}
	return 0
}

// groupOwners: zonewiki group owners name with its words args: the owners
// changed, where there are any words, and said; or why they weren't, or the
// share links left though they were (SharesLeft).
func groupOwners(wk *wiki.Wiki, f *settingsfile.File, name string, args []string, stdout io.Writer) (left error) {
	before := spaces.SettingsOf(f.Read)
	now, err := ownersChanged(before.Owners[name], args, before.Users)
	if err != nil {
		return err
	}
	if len(args) > 0 {
		spaces.SetOwners(f, name, now)
		if left = wk.Spaces.SaveConfig(f); left != nil && !spaces.SharesLeft(left) {
			return left
		}
	}
	if len(now) == 0 {
		fmt.Fprintf(stdout, "%s has no owner: an admin says who is in it.\n", name)
	} else {
		fmt.Fprintf(stdout, "%s's owners: %s. They say who is in it, in the browser (Groups).\n", name, strings.Join(now, ", "))
	}
	return left
}

// groupIncludes: zonewiki group includes name with its words args: what it
// includes changed, where there are any words, and said, with who is no
// longer in it; or why it wasn't, or the share links left though it was.
func groupIncludes(wk *wiki.Wiki, f *settingsfile.File, name string, args []string, stdout io.Writer) (left error) {
	before := spaces.SettingsOf(f.Read)
	now, err := groupsChanged(before.Includes[name], args)
	if err != nil {
		return err
	}
	s := before
	if len(args) > 0 {
		spaces.SetIncludes(f, name, now)
		if left = wk.Spaces.SaveConfig(f); left != nil && !spaces.SharesLeft(left) {
			return left
		}
		s = spaces.SettingsOf(f.Text())
	}
	fmt.Fprintln(stdout, spaces.GroupLine(s, name)+".")
	if gone := spaces.LeftGroup(before, s, name); len(gone) > 0 {
		fmt.Fprintf(stdout, "No longer in %s: %s. What is for @%s they no longer see.\n", name, strings.Join(gone, ", "), name)
	}
	return left
}

// setShared: shared NAME makes a user an account several people sign in
// to (SharedAccount); --remove makes it one person's again.
func (c *userCommand) setShared(wk *wiki.Wiki) int {
	if c.removeFlag {
		c.f.Unset(c.name, "shared")
	} else {
		c.f.Set(c.name, "shared", "yes")
	}
	if !c.save(wk) {
		return 1
	}
	if c.removeFlag {
		fmt.Fprintf(c.stdout, "%s is one person's account again: they change its password and token in the browser.\n", c.name)
		return 0
	}
	fmt.Fprintf(c.stdout, "%s is shared now: its password and MCP token can't be changed in the browser. "+
		"Set them with: zonewiki user passwd %s, zonewiki user token %s. Undo it with: zonewiki user shared %s --remove\n",
		c.name, c.name, c.name, c.name)
	return 0
}

// setDisabled: disable NAME and enable NAME.
func (c *userCommand) setDisabled(wk *wiki.Wiki) int {
	disable := c.cmd == "disable"
	spaces.SetUserDisabled(c.f, c.name, disable)
	if !c.save(wk) {
		return 1
	}
	if disable {
		fmt.Fprintf(c.stdout, "Disabled %s: they can't sign in, and their MCP token no longer works. "+
			"Their files stay. Undo it with: zonewiki user enable %s\n", c.name, c.name)
		c.sayHandOn(wk)
	} else {
		fmt.Fprintf(c.stdout, "Enabled %s: they can sign in again.\n", c.name)
	}
	return 0
}

// sayHandOn says what c.name leaves to hand on (HandOnNote): on stderr where
// it couldn't be counted.
func (c *userCommand) sayHandOn(wk *wiki.Wiki) {
	if note, err := wk.Tasks.HandOnNote(c.name); err != nil {
		fmt.Fprintf(c.stderr, "%v.\n", err)
	} else {
		fmt.Fprintln(c.stdout, note+".")
	}
}

func (c *userCommand) remove(wk *wiki.Wiki) int {
	if len(c.f.Users) == 1 { // a wiki with users keeps one (format 2), as its reload and start insist
		return c.fail("%s is the last user, and a wiki with users keeps one (its %s/ is theirs): "+
			"add another first (zonewiki user add NAME), then remove %s.", c.name, place.SpacesFolder(), c.name)
	}
	// Asked by the save too, but what a refused removal has ended is gone.
	if err := wk.Spaces.RemoveUserInFile(c.f, c.name); err != nil {
		return c.fail("%v", err)
	}
	_, unread, unheld := wk.Pages.UserFoldersHeld(context.Background()) // asked while they are a user
	// Nor does a stranger who signs up by that name get what Zonewiki keeps
	// of theirs (userNameHasHistory): noted first, and a name that can't be
	// noted isn't removed (noted and still a user is the same as before),
	// nor one whose assistants' connections or open link can't be ended
	// (BeginRemoval).
	// Their assistants' connections and an open link of theirs (an invite
	// not taken, a reset), no way in for whoever is added by that name
	// later, end under the same lock, before the save: one that stops in
	// between leaves none of them open.
	unlock, ok := c.shareSettings(wk)
	if !ok {
		return 1
	}
	ended, err := wk.BeginRemovalByCommand(c.name)
	unlock()
	if err == nil {
		err = c.written(wk)
	}
	if err != nil {
		return c.fail("%v%s", err, ended)
	}
	fmt.Fprintf(c.stdout, "Removed %s from %s.\n", c.name, people.ConfigName())
	c.sayHandOn(wk)
	var dirs []string
	if home := place.UserFolder(c.name); pagedisk.IsDir(filepath.Join(wk.Store.Cfg.Data, home)) {
		dirs = append(dirs, home)
	}
	beside, err := userSpacesBeside(func(under string) ([]string, error) {
		return wk.Access.PageStore().Folders(context.Background(), under)
	}, c.name)
	if err == nil && unread[c.name] { // one made by hand: Folders leaves it out
		err = fmt.Errorf("one of them can't be read; the log says which")
	}
	if err == nil {
		err = unheld
	}
	if err != nil {
		fmt.Fprintf(c.stderr, "%s's private spaces' folders couldn't be listed: %v\n", c.name, err)
	}
	if dirs = append(dirs, beside...); len(dirs) == 0 {
		return 0
	}
	fmt.Fprintf(c.stdout, "Their files stay in the wiki, seen by no one: %s/. An admin deletes them with Delete for good… under Closed on Spaces; added again, %s has them back.\n", strings.Join(dirs, "/, "), c.name)
	return 0
}

// userSpacesBeside: the folders of the user name's private spaces
// that lie beside their personal space's folder (UserFolder), not in it,
// and hold a page or a file, as folders (the store's Folders) lists the
// folder they are in: ~/alice/journal beside ~/alice/home, each as
// PrivateSpaceFolder names it, A-Z.
func userSpacesBeside(folders func(under string) ([]string, error), name string) ([]string, error) {
	top, ok := place.PrivateStoresFolder(name)
	if !ok {
		return nil, nil
	}
	held, err := folders(top)
	var out []string
	for _, f := range held {
		if pf, ok := place.PrivateSpaceFolder(name, path.Base(f)); ok && pf == f {
			out = append(out, f)
		}
	}
	slices.Sort(out)
	return out, err
}

// userLine: a user as zonewiki user list shows them ("  alice (admin, MCP
// token)"); an editor's role goes unsaid, as it is the default.
func userLine(u *wiki.User) string {
	var facts []string
	if u.Role != people.RoleEditor && u.Role != "" {
		facts = append(facts, u.Role)
	}
	if u.MCPToken != "" {
		facts = append(facts, "MCP token")
	}
	if u.MCPReadToken != "" {
		facts = append(facts, "read-only MCP token")
	}
	if len(u.In) > 0 {
		facts = append(facts, "in "+strings.Join(u.In, ", "))
	}
	switch {
	case u.Pending:
		facts = append(facts, "waiting for approval: zonewiki user enable "+u.Name)
	case u.Disabled:
		facts = append(facts, "disabled")
	}
	if u.Shared {
		facts = append(facts, "shared")
	}
	if u.Email != "" {
		facts = append(facts, u.Email)
	} else if u.EmailPending != "" {
		facts = append(facts, u.EmailPending+" not confirmed")
	}
	if len(facts) == 0 {
		return "  " + u.Name
	}
	return "  " + u.Name + " (" + strings.Join(facts, ", ") + ")"
}

// configMain: zonewiki config check, set and unset (docs/spec/users.md).
func configMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	if store.IsHelp(firstOf(args)) {
		fmt.Fprintln(stdout, configUsage)
		return 0
	}
	wantArgs := map[string]int{"check": 0, "set": 2, "unset": 1}
	if n, ok := wantArgs[firstOf(args)]; !ok || len(args)-1 < n || n < 2 && len(args)-1 != n {
		fmt.Fprintln(stderr, configUsage)
		return 2
	}
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "zonewiki config: "+format+"\n", a...)
		return 1
	}
	refuseFormatNotServed(wk)
	f, err := openConfig(wk, getenv)
	if err != nil {
		return fail("%v", err)
	}
	if args[0] == "check" {
		s, err := people.LoadSettings(f)
		if err != nil {
			return fail("%v", err)
		}
		showSettings(stdout, f, s)
		return 0
	}
	if args[0] == "set" {
		err = configSet(f, args[1], strings.Join(args[2:], " "))
	} else {
		err = configUnset(f, args[1])
	}
	if err == nil {
		err = wk.Spaces.SaveConfig(f)
	}
	if err != nil {
		return fail("%v", err)
	}
	return 0
}

// configSet: zonewiki config set key value, in f; or why it can't be set.
func configSet(f *settingsfile.File, key, value string) error {
	if err := setRefused(f, key); err != nil {
		return err
	}
	if strings.ContainsAny(value, "\r\n") {
		return fmt.Errorf("a value is one line.")
	}
	f.Set("", key, value)
	return nil
}

// configUnset: zonewiki config unset key, in f; or why it can't be unset.
func configUnset(f *settingsfile.File, key string) error {
	if !people.KnownKey(key) {
		return unknownKey(key)
	}
	f.Unset("", key)
	return nil
}

// setRefused: why config set doesn't set key, whatever the value: it is a
// user's (and the way to set it there), read no more, or no setting.
func setRefused(f *settingsfile.File, key string) error {
	// A password and the MCP tokens are a user's; before the naming, the
	// way to one is naming the wiki.
	way := map[string]string{"password": "zonewiki user passwd NAME", "mcp-token": "zonewiki user token NAME",
		"mcp-read-token": "zonewiki user token NAME --read"}[key]
	if len(f.Users) == 0 {
		way = "name the wiki: zonewiki user add NAME"
	}
	switch {
	case key == "password":
		return fmt.Errorf("the password is a user's: %s", way)
	case key == "mcp-token" || key == "mcp-read-token":
		return fmt.Errorf("an MCP token is a user's: %s", way)
	case key == "no-login":
		// Of 0.8, read no more: set, it would change nothing (SaveConfig drops it).
		return fmt.Errorf("no-login is ignored: a named wiki asks for a sign-in, but where ZONE_PUBLIC=view (or edit) lets " +
			"visitors read (or edit) its main space without one; one not named yet shows only its setup page: name it there " +
			"in the browser, or by zonewiki user add NAME (its first user, an admin).")
	case !people.KnownKey(key):
		return unknownKey(key)
	}
	return nil
}

func unknownKey(key string) error {
	return fmt.Errorf("%q isn't a setting Zonewiki knows.", key)
}

func firstOf(args []string) string {
	if len(args) == 0 {
		return ""
	}
	return args[0]
}

// showSettings prints the settings in effect and where each comes from,
// hashes masked.
func showSettings(w io.Writer, f *settingsfile.File, s *wiki.Settings) {
	fmt.Fprintf(w, "Settings in effect (%s, else Zonewiki's default):\n", people.ConfigName())
	for _, k := range people.ConfigKeys {
		v, set := f.Top[k]
		value, from := v.Value, fmt.Sprintf("line %d", v.Line)
		if !set {
			value, from = "", "default"
		}
		switch {
		case slices.Contains(people.WikisOwnKeys, k):
			continue // in no file that loads
		case k == "no-login" && !set:
			continue // of 0.8: shown only where the file still has it
		case k == "no-login":
			value = "(ignored)" // read by nothing
		case k == "noshare" && !set:
			value = "#noshare"
		case value == "":
			value = "(none)"
		}
		fmt.Fprintf(w, "  %-18s %s  [%s]\n", k, value, from)
	}
	if s.Users == nil {
		fmt.Fprintf(w, "  %-18s (none)\n", "users")
		return
	}
	var names []string
	for _, name := range tasksyntax.SortedKeys(s.Users) {
		names = append(names, strings.TrimSpace(userLine(s.Users[name])))
	}
	fmt.Fprintf(w, "  %-18s %s\n", "users", strings.Join(names, ", "))
}

const spaceUsage = `Usage: zonewiki space COMMAND
  list [--member USER]           every space with its member list; --member: the spaces a user is in
  add NAME +ENTRY…               make a space with its entries (+anna:owns +@family), one of them owning
  members NAME [+ENTRY] [-WHO]   change its member list: +bob:reads adds or changes an entry, -anna
                                 takes one out (main: the main space)
  title NAME TEXT                change its title (empty: its name)
  adopt SOURCE NAME [+ENTRY…]    make the history of a git repository outside the wiki's folder a
                                 space: zonewiki space adopt --help
An entry is a user, @group, everyone or admins, with :reads, :writes (the default) or :owns;
everyone never owns, and a space keeps an entry that owns.`

// spaceMain: zonewiki space list, add, members and title (A space's member
// list in docs/spec/users.md): the spaces' files, written by the host with the
// rules of the Spaces page; adopt is adoptMain's (adopt.go).
func spaceMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "zonewiki space: "+format+"\n", a...)
		return 1
	}
	if len(args) > 0 && store.IsHelp(args[0]) {
		fmt.Fprintln(stdout, spaceUsage)
		return 0
	}
	if firstOf(args) == "adopt" { // its own flags and words
		return adoptMain(wk, args[1:], getenv, stdout, stderr)
	}
	if !spaceArgsOK(args) {
		fmt.Fprintln(stderr, spaceUsage)
		return 2
	}
	refuseFormatNotServed(wk)
	c, s, err := wk.Store.LoadConfig(getenv)
	if err != nil {
		return fail("%v", err)
	}
	if err := takeFolder(wk, c); err != nil { // as the start: the other store's wiki is no one's to change here
		return fail("%v", err)
	}
	if args[0] != "list" {
		// Read again once no one changes the settings, and none until the
		// change is made: it takes the lists up with these settings, and
		// older ones would find people out of their spaces, or not users yet,
		// and end their share links. The locks of the change nest in this one.
		var unlock func()
		if s, unlock, err = settingsHeld(wk, s); err != nil {
			return fail("%v", err)
		}
		defer unlock()
	}
	if _, err := wk.Store.StartStores(s); err != nil {
		return fail("%v", err)
	}
	if args[0] == "list" {
		member := ""
		if len(args) == 3 {
			member = args[2]
		}
		return spaceList(wk, member, stdout)
	}
	name, err := spaceChange(wk, args)
	if err != nil {
		return fail("%v", err)
	}
	sp, _ := wk.Spaces.SpaceOnHost(name)
	fmt.Fprintf(stdout, "%s.\n", spaceLine(wk, sp))
	if err := wk.Spaces.SharesSwept(); err != nil {
		return fail("%v", err)
	}
	return 0
}

// settingsHeld: the wiki's settings read again under their lock, shared,
// held until unlock; s, those read before, and no lock where they have no
// user, by which no share link ends (access's SweepShares): a command refused
// writes nothing in a new folder.
func settingsHeld(wk *wiki.Wiki, s *wiki.Settings) (now *wiki.Settings, unlock func(), err error) {
	if len(s.Users) == 0 {
		return s, func() {}, nil
	}
	if unlock, err = wk.Store.ShareSettings(); err != nil {
		return nil, nil, err
	}
	if now, err = store.SettingsIn(wk.Store.Cfg.Data); err != nil {
		unlock()
		return nil, nil, err
	}
	return now, unlock, nil
}

// spaceArgsOK: args are a command of zonewiki space with what it needs.
func spaceArgsOK(args []string) bool {
	return len(args) > 0 && (args[0] == "list" && (len(args) == 1 || len(args) == 3 && strings.TrimLeft(args[1], "-") == "member") ||
		args[0] == "add" && len(args) >= 3 || args[0] == "members" && len(args) >= 3 || args[0] == "title" && len(args) >= 2)
}

// spaceChange: zonewiki space add, members or title, done: the space's
// name, or why it failed.
func spaceChange(wk *wiki.Wiki, args []string) (name string, why error) {
	name = args[1]
	switch args[0] {
	case "add":
		return spaceAdd(wk, name, args[2:])
	case "members":
		add, remove, err := spaceChanges(args[2:])
		if err == nil {
			err = wk.Spaces.SpaceMembersOnHost(name, add, remove)
		}
		if err != nil {
			return name, fmt.Errorf("%s", spaceWhy(err, name))
		}
	case "title":
		if err := wk.Spaces.SpaceTitleOnHost(name, strings.Join(args[2:], " ")); err != nil {
			return name, fmt.Errorf("%s", spaceWhy(err, name))
		}
	}
	return name, nil
}

// spaceAdd: zonewiki space add name with its arguments args: the name of
// the space made, or why it wasn't.
func spaceAdd(wk *wiki.Wiki, name string, args []string) (made string, why error) {
	add, remove, err := spaceChanges(args)
	if err == nil && len(remove) > 0 {
		err = fmt.Errorf("%q: a new space's entries are each +ENTRY", "-"+remove[0])
	}
	if err == nil {
		made, err = wk.Spaces.MakeSpaceOnHost(name, add)
	}
	return made, err
}

// spaceChanges: the +ENTRY and -WHO arguments of space add and members:
// the entries to add or change, the names to take out.
func spaceChanges(args []string) (add []wiki.SpaceEntry, remove []string, err error) {
	for _, arg := range args {
		switch {
		case strings.HasPrefix(arg, "+"):
			e, ok := people.ParseSpaceEntry(arg[1:])
			if !ok {
				return nil, nil, fmt.Errorf("%q isn't +ENTRY: a user, @group, everyone or admins, with :reads, :writes or :owns", arg)
			}
			add = append(add, e)
		case strings.HasPrefix(arg, "-") && len(arg) > 1:
			remove = append(remove, strings.ToLower(arg[1:]))
		default:
			return nil, nil, fmt.Errorf("%q isn't +ENTRY or -WHO", arg)
		}
	}
	return add, remove, nil
}

// spaceWhy: what a refused change of the space name says: one that isn't
// there is said so.
func spaceWhy(err error, name string) string {
	if ref, ok := refusal.RefusalOf(err); ok && ref.Kind == refusal.RefusedNotFound {
		return fmt.Sprintf("there is no space %s. See them with: zonewiki space list", name)
	}
	return err.Error()
}

// spaceList: every space with its member list, the main one first; with
// member, those whose list takes that user in.
func spaceList(wk *wiki.Wiki, member string, stdout io.Writer) int {
	names := append([]string{"main"}, wk.Access.SpaceNames()...)
	shown := 0
	for _, name := range names {
		sp, ok := wk.Spaces.SpaceOnHost(name)
		if !ok || member != "" && !slices.Contains(wk.Spaces.SpacePeople(name), member) {
			continue
		}
		fmt.Fprintln(stdout, "  "+spaceLine(wk, sp))
		shown++
	}
	if shown == 0 {
		fmt.Fprintln(stdout, "No space. Make one with: zonewiki space add NAME +USER:owns")
	}
	return 0
}

// spaceLine: a space in a line: its name and title, its member list as
// written, and who it comes to, or why it is no one's.
func spaceLine(wk *wiki.Wiki, sp wiki.Space) string {
	line := sp.Name
	if sp.Title != sp.Name {
		line += " (" + oplog.Printable(sp.Title) + ")"
	}
	switch {
	case sp.Ended:
		return line + ": closed"
	case sp.Broken != "":
		return line + ": its file can't be read: " + sp.Broken
	}
	line += ": " + spaces.SpaceEntriesText(sp.Entries)
	if len(sp.Entries) == 0 {
		line += "no entry"
	}
	if people := wk.Spaces.SpacePeople(sp.Name); len(people) > 0 {
		line += " (" + strings.Join(people, ", ") + ")"
	}
	if len(sp.Unread) > 0 {
		line += "; can't be read: " + strings.Join(sp.Unread, ", ")
	}
	return line
}
