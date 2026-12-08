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
	"fmt"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/tasksyntax"
	"zonewiki/internal/wiki"
)

const userUsage = `Usage: zonewiki user COMMAND
  add NAME [--mcp-token]  add a user (asks for the password; --mcp-token makes them a token);
    [--role ROLE]         admin, editor (the default) or viewer; the first user is an admin.
                          The first replaces the wiki's password and MCP token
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
  remove NAME             remove a user (their private pages and tasks stay); the last one only
    [--password|--open]   with the wiki's password instead (asks for it), or with no login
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
  unset KEY        back to its default (password: no login; mcp-token, mcp-read-token: that token ends)
  passwd           set the wiki's password, without users (asks for it)
  token [--read]   give the wiki a new MCP token, without users (the old one stops working);
                   --read: its token that only reads, beside it`

// openConfig: the wiki (cfg) and its settings file (empty if there is none).
func openConfig(wk *wiki.Wiki, getenv func(string) string) (*settingsfile.File, error) {
	c, err := wk.LoadWiki(getenv)
	if err != nil {
		return nil, err
	}
	wk.Cfg = c
	f, err := people.ReadConfigFile(wk.ConfigPath())
	if f == nil && err == nil {
		f = settingsfile.Empty()
	}
	return f, err
}

func userMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	c := &userCommand{stdin: stdin, stdout: stdout, stderr: stderr}
	if len(args) == 0 {
		fmt.Fprintln(stderr, userUsage)
		return 2
	}
	if wiki.IsHelp(args[0]) {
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
	exists := f.User(c.name) != nil
	if links, _ := wk.ReadLinks(); c.cmd == "add" && wiki.LinkFor(links, c.name) != nil && wiki.LinkFor(links, c.name).Kind == "invite" {
		return c.fail("%s has an open invite. Wait for it, or revoke it on the Users page.", c.name)
	}
	switch {
	case c.cmd == "add" && people.NewUserNameRefused(c.name):
		return c.fail("%s", people.ReservedNameMsg(c.name).String())
	case c.cmd == "add" && exists:
		return c.fail("%s is a user already. Change the password with: zonewiki user passwd %s", c.name, c.name)
	case c.cmd != "add" && !exists:
		return c.fail("there is no user %s in %s.", c.name, people.ConfigName())
	}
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

// userCommand: a zonewiki user command as given (parse), the settings file
// it changes, and where it reads and writes. Each command is a method that
// returns the exit code.
type userCommand struct {
	cmd, name    string
	role         string   // --role ROLE, or role's second argument
	email        string   // email's second argument
	groupArgs    []string // group NAME's +GROUP and -GROUP words
	roleFlag     bool
	tokenFlag    bool // --mcp-token (add)
	readFlag     bool // --read (token): the token that only reads
	passwordFlag bool // --password (remove)
	openFlag     bool // --open (remove)
	removeFlag   bool // --remove (email)
	f            *settingsfile.File
	stdin        io.Reader
	stdout       io.Writer
	stderr       io.Writer
}

func (c *userCommand) fail(format string, a ...any) int {
	fmt.Fprintf(c.stderr, "zonewiki user: "+format+"\n", a...)
	return 1
}

// parse reads the command and its arguments; false when they aren't one
// of the usage's forms.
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
	c.tokenFlag, c.passwordFlag, c.openFlag = flag("--mcp-token"), flag("--password"), flag("--open")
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
		len(args) != wantArgs || c.removeFlag && cmd != "email" && cmd != "shared" || c.tokenFlag && cmd != "add" || c.readFlag && cmd != "token" || c.roleFlag && cmd != "add" && cmd != "invite" ||
		(c.passwordFlag || c.openFlag) && cmd != "remove" || c.passwordFlag && c.openFlag ||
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

// save writes the settings file; false (said) when it can't.
func (c *userCommand) save(wk *wiki.Wiki) bool {
	if err := wk.SaveConfig(c.f); err != nil {
		c.fail("%v", err)
		return false
	}
	return true
}

func (c *userCommand) list() int {
	if len(c.f.Users) == 0 {
		fmt.Fprintln(c.stdout, "No users. Add one with: zonewiki user add NAME")
	}
	s := wiki.SettingsOf(c.f.Read)
	for _, u := range c.f.Users {
		if user := s.Users[u.Name]; user != nil {
			fmt.Fprintln(c.stdout, userLine(user))
		} else {
			fmt.Fprintln(c.stdout, "  "+u.Name)
		}
	}
	return 0
}

// link: invite NAME and reset NAME, a link shown once.
func (c *userCommand) link(wk *wiki.Wiki) int {
	role := c.role
	if role == "" {
		role = people.RoleEditor
	}
	token, err := wk.MakeLink(wiki.SettingsOf(c.f.Read), c.cmd, c.name, role, "")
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
	base := wiki.SettingsOf(c.f.Read).BaseURL
	fmt.Fprintln(c.stdout, wiki.LinkURL(base, token))
	if base == "" {
		fmt.Fprintln(c.stdout, "Put Zonewiki's address in front of it (or set base-url: zonewiki config set base-url https://…).")
	}
	return 0
}

// setPassword: add NAME and passwd NAME.
func (c *userCommand) setPassword(wk *wiki.Wiki) int {
	add := c.cmd == "add"
	password, ok := people.AskPassword(c.stdin, c.stderr)
	if !ok {
		return 1
	}
	c.f.Set(c.name, "password", people.HashPassword(password))
	firstAdmin := c.setAddedRole(add)
	replaced := c.ownKeysGiveWay(add)
	// The first user: the main space's first list, so that they are in it
	// (without users the file is asked nothing).
	firstUser := add && len(c.f.Users) == 0
	if firstUser {
		if err := wk.WriteMainSpace(""); err != nil {
			return c.fail("%v", err)
		}
	}
	var token string
	if c.tokenFlag {
		token = wiki.NewToken()
		c.f.Set(c.name, "mcp-token", people.HashToken(token))
	}
	if !c.save(wk) {
		return 1
	}
	c.sayPasswordSet(add, firstAdmin)
	if token != "" {
		fmt.Fprintf(c.stdout, "%s's MCP token (shown only now): %s\n", c.name, token)
	}
	// Folders in private/ or groups/ to move: a running Zonewiki refuses
	// the users until its next start, which moves them, and keeps the
	// wiki's own password and tokens until then.
	var wait error
	if firstUser {
		wait = wk.FirstUsersWait(wiki.SettingsOf(c.f.Read))
	}
	c.sayGivenWay(replaced, wait)
	return 0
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

// ownKeysGiveWay: the first user added (add): the wiki's own password and
// tokens give way (with users each has their own); those taken out.
func (c *userCommand) ownKeysGiveWay(add bool) []string {
	var replaced []string
	for _, key := range people.WikisOwnKeys {
		if _, ok := c.f.Top[key]; ok && add {
			c.f.Unset("", key)
			replaced = append(replaced, key)
		}
	}
	return replaced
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

// sayGivenWay: which of the wiki's own password and tokens no longer work
// (replaced), after the restart where the first users wait for it (wait).
func (c *userCommand) sayGivenWay(replaced []string, wait error) {
	the := "The"
	if wait != nil {
		the = "After the restart the"
	}
	if slices.Contains(replaced, "password") {
		fmt.Fprintf(c.stdout, "%s wiki's password no longer works: everyone signs in as a user.\n", the)
	}
	if slices.Contains(replaced, "mcp-token") {
		fmt.Fprintf(c.stdout, "%s wiki's MCP token no longer works: each user has their own "+
			"(zonewiki user token %s).\n", the, c.name)
	}
	if slices.Contains(replaced, "mcp-read-token") {
		fmt.Fprintf(c.stdout, "%s wiki's read-only MCP token no longer works: each user has their own "+
			"(zonewiki user token %s --read).\n", the, c.name)
	}
	if wait != nil {
		fmt.Fprintf(c.stdout, "%v.\n", wait)
	}
}

func (c *userCommand) newToken(wk *wiki.Wiki) int {
	token := wiki.NewToken()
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
	wiki.SetUserRole(c.f, c.name, c.role)
	if !c.save(wk) {
		return 1
	}
	fmt.Fprintf(c.stdout, "%s is %s now.\n", c.name, people.WithArticle(c.role))
	return 0
}

// noLoginNote: what the next start takes, said when a change of key leaves
// no login and no no-login = yes: a wiki whose history has users' changes
// is refused then (MissingUsers), which only git knows, so it is said, not
// refused here.
func noLoginNote(stdout io.Writer, f *settingsfile.File, key string) {
	if s := wiki.SettingsOf(f.Text()); (key == "password" || key == "no-login") && !s.AuthOn() && !s.NoLogin {
		fmt.Fprintln(stdout, "Where the wiki's history has users' changes, Zonewiki starts on it only with a login, "+
			"or with no login on purpose: zonewiki config set no-login yes.")
	}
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
	for _, arg := range c.groupArgs {
		add, out := strings.HasPrefix(arg, "+"), strings.HasPrefix(arg, "-")
		named, bad := people.ParseGroups(arg[min(1, len(arg)):])
		if !add && !out || bad != "" || len(named) != 1 {
			return c.fail("%s", groupWordWhy(bad, fmt.Sprintf("%q isn't +GROUP or -GROUP (a group's name: %s).", arg, people.MsgGroupNameRule.With().String())))
		}
		groups = slices.DeleteFunc(groups, func(g string) bool { return g == named[0] })
		if add {
			groups = append(groups, named[0])
		}
	}
	slices.Sort(groups)
	if len(c.groupArgs) > 0 {
		wiki.SetGroups(c.f, c.name, groups)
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

// groupMain: zonewiki group includes NAME +dev -design, zonewiki group list
// (Groups in docs/spec/users.md: a group made of groups).
func groupMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "zonewiki group: "+format+"\n", a...)
		return 1
	}
	if len(args) == 0 {
		fmt.Fprintln(stderr, groupUsage)
		return 2
	}
	if wiki.IsHelp(args[0]) {
		fmt.Fprintln(stdout, groupUsage)
		return 0
	}
	list := args[0] == "list" && len(args) == 1
	includes := args[0] == "includes" && len(args) >= 2 && !strings.HasPrefix(args[1], "-") && !strings.HasPrefix(args[1], "+")
	owners := args[0] == "owners" && len(args) >= 2 && !strings.HasPrefix(args[1], "-") && !strings.HasPrefix(args[1], "+")
	if !list && !includes && !owners {
		fmt.Fprintln(stderr, groupUsage)
		return 2
	}
	f, err := openConfig(wk, getenv)
	if err != nil {
		return fail("%v", err)
	}
	if list {
		s := wiki.SettingsOf(f.Read)
		if len(s.Groups()) == 0 {
			fmt.Fprintln(stdout, "No groups. Put a user in one with: zonewiki user group NAME +GROUP")
		}
		for _, g := range s.Groups() {
			fmt.Fprintln(stdout, "  "+wiki.GroupLine(s, g))
		}
		return 0
	}
	named, bad := people.ParseGroups(args[1])
	if bad != "" || len(named) != 1 {
		return fail("%s", groupWordWhy(bad, fmt.Sprintf("%q isn't a group's name: %s.", args[1], people.MsgGroupNameRule.With().String())))
	}
	name := named[0]
	before := wiki.SettingsOf(f.Read)
	if owners {
		now := slices.Clone(before.Owners[name])
		for _, arg := range args[2:] {
			add, out := strings.HasPrefix(arg, "+"), strings.HasPrefix(arg, "-")
			u, bad := people.ParseNames(arg[min(1, len(arg)):])
			if !add && !out || bad != "" || len(u) != 1 {
				return fail("%q isn't +USER or -USER.", arg)
			}
			if add && before.Users[u[0]] == nil {
				return fail("no user %q. See them with: zonewiki user list", u[0])
			}
			now = slices.DeleteFunc(now, func(o string) bool { return o == u[0] })
			if add {
				now = append(now, u[0])
			}
		}
		slices.Sort(now)
		if len(args) > 2 {
			wiki.SetOwners(f, name, now)
			if err := wk.SaveConfig(f); err != nil {
				return fail("%v", err)
			}
		}
		if len(now) == 0 {
			fmt.Fprintf(stdout, "%s has no owner: an admin says who is in it.\n", name)
		} else {
			fmt.Fprintf(stdout, "%s's owners: %s. They say who is in it, in the browser (Groups).\n", name, strings.Join(now, ", "))
		}
		return 0
	}
	now := slices.Clone(before.Includes[name])
	for _, arg := range args[2:] {
		add, out := strings.HasPrefix(arg, "+"), strings.HasPrefix(arg, "-")
		g, bad := people.ParseGroups(arg[min(1, len(arg)):])
		if !add && !out || bad != "" || len(g) != 1 {
			return fail("%s", groupWordWhy(bad, fmt.Sprintf("%q isn't +GROUP or -GROUP (a group's name: %s).", arg, people.MsgGroupNameRule.With().String())))
		}
		now = slices.DeleteFunc(now, func(in string) bool { return in == g[0] })
		if add {
			now = append(now, g[0])
		}
	}
	slices.Sort(now)
	s := before
	if len(args) > 2 {
		wiki.SetIncludes(f, name, now)
		if err := wk.SaveConfig(f); err != nil {
			return fail("%v", err)
		}
		s = wiki.SettingsOf(f.Text())
	}
	fmt.Fprintln(stdout, wiki.GroupLine(s, name)+".")
	if left := wiki.LeftGroup(before, s, name); len(left) > 0 {
		fmt.Fprintf(stdout, "No longer in %s: %s. What is for @%s they no longer see.\n", name, strings.Join(left, ", "), name)
	}
	return 0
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
	wiki.SetUserDisabled(c.f, c.name, disable)
	if !c.save(wk) {
		return 1
	}
	if disable {
		fmt.Fprintf(c.stdout, "Disabled %s: they can't sign in, and their MCP token no longer works. "+
			"Their files stay. Undo it with: zonewiki user enable %s\n", c.name, c.name)
		if note := wk.HandOnNote(c.name); note != "" {
			fmt.Fprintln(c.stdout, note+".")
		}
	} else {
		fmt.Fprintf(c.stdout, "Enabled %s: they can sign in again.\n", c.name)
	}
	return 0
}

func (c *userCommand) remove(wk *wiki.Wiki) int {
	last := len(c.f.Users) == 1
	switch {
	case last && !c.passwordFlag && !c.openFlag:
		return c.fail("%s is the last user. Without users the wiki has no login and %s/ is an "+
			"ordinary folder everyone sees. Remove them with --password to set the wiki's password "+
			"instead, or with --open for no login.", c.name, place.SpacesFolder())
	case !last && (c.passwordFlag || c.openFlag):
		return c.fail("--password and --open are for the last user; there are others.")
	}
	wiki.DropOwner(c.f, c.name)
	c.f.RemoveUser(c.name)
	if c.passwordFlag {
		password, ok := people.AskPassword(c.stdin, c.stderr)
		if !ok {
			return 1
		}
		c.f.Set("", "password", people.HashPassword(password))
	}
	if c.openFlag {
		c.f.Set("", "no-login", "yes") // on purpose: no first-run page (setup.go)
	}
	if !c.save(wk) {
		return 1
	}
	fmt.Fprintf(c.stdout, "Removed %s from %s.\n", c.name, people.ConfigName())
	if note := wk.HandOnNote(c.name); note != "" {
		fmt.Fprintln(c.stdout, note+".")
	}
	wk.RevokeGrantsOf(c.name) // their assistants' connections (grants.go)
	// An open link of theirs (an invite not taken, a reset) is no way in for
	// whoever is added by that name later: gone, as the admin page's Remove does.
	if _, err := wk.RevokeLink(c.name); err != nil {
		fmt.Fprintf(c.stderr, "%s's open link couldn't be removed: %v\n", c.name, err)
	}
	// Nor does a stranger who signs up by that name get what Zonewiki keeps
	// of theirs (userNameHasHistory).
	if err := wk.NoteRemoved(c.name); err != nil {
		fmt.Fprintf(c.stderr, "%s couldn't be noted as removed in %s/removed-users: %v\n", c.name, people.StateDirName, err)
	}
	switch {
	case c.openFlag:
		fmt.Fprintln(c.stdout, "No users and no password now: the wiki has no login, and "+place.SpacesFolder()+"/ is an "+
			"ordinary folder. A running Zonewiki takes this only at its next start (restart it).")
	case c.passwordFlag:
		fmt.Fprintln(c.stdout, "No users now: the wiki's password signs in, and "+place.SpacesFolder()+"/ is an ordinary folder.")
	}
	dir := place.UserFolder(c.name)
	if !pagefiles.IsDir(filepath.Join(wk.Cfg.Data, dir)) {
		return 0
	}
	if last {
		fmt.Fprintf(c.stdout, "Their files stay in the wiki: %s/.\n", dir)
	} else {
		fmt.Fprintf(c.stdout, "Their files stay in the wiki, seen by no one: %s/. Move or delete them there.\n", dir)
	}
	return 0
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

func configMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdin io.Reader, stdout, stderr io.Writer) int {
	if wiki.IsHelp(firstOf(args)) {
		fmt.Fprintln(stdout, configUsage)
		return 0
	}
	// token --read: the token that only reads (-read too, as Go's flags take it).
	read := false
	if firstOf(args) == "token" {
		isRead := func(a string) bool { return a == "--read" || a == "-read" }
		read = slices.ContainsFunc(args, isRead)
		args = slices.DeleteFunc(slices.Clone(args), isRead)
	}
	wantArgs := map[string]int{"check": 0, "passwd": 0, "token": 0, "set": 2, "unset": 1}
	if n, ok := wantArgs[firstOf(args)]; !ok || len(args)-1 < n || n < 2 && len(args)-1 != n {
		fmt.Fprintln(stderr, configUsage)
		return 2
	}
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "zonewiki config: "+format+"\n", a...)
		return 1
	}
	f, err := openConfig(wk, getenv)
	if err != nil {
		return fail("%v", err)
	}
	switch args[0] {
	case "check":
		s, err := people.LoadSettings(f)
		if err != nil {
			return fail("%v", err)
		}
		showSettings(stdout, f, s)
	case "set", "unset":
		key := args[1]
		switch {
		case key == "password" && args[0] == "set":
			return fail("the password is set with: zonewiki config passwd")
		case key == "mcp-token" && args[0] == "set":
			return fail("the MCP token is made with: zonewiki config token")
		case key == "mcp-read-token" && args[0] == "set":
			return fail("the MCP token that only reads is made with: zonewiki config token --read")
		case !people.KnownKey(key):
			return fail("%q isn't a setting Zonewiki knows.", key)
		}
		if args[0] == "set" {
			value := strings.Join(args[2:], " ")
			if strings.ContainsAny(value, "\r\n") {
				return fail("a value is one line.")
			}
			f.Set("", key, value)
		} else {
			f.Unset("", key)
		}
		if err := wk.SaveConfig(f); err != nil {
			return fail("%v", err)
		}
		if args[0] == "unset" && key == "password" && len(f.Users) == 0 {
			fmt.Fprintln(stdout, "The wiki has no login now. A running Zonewiki takes this only at its next "+
				"start (restart it).")
		}
		noLoginNote(stdout, f, key)
	case "passwd", "token":
		if len(f.Users) > 0 {
			return fail("with users, each has their own: zonewiki user %s NAME", args[0])
		}
		if args[0] == "passwd" {
			password, ok := people.AskPassword(stdin, stderr)
			if !ok {
				return 1
			}
			f.Set("", "password", people.HashPassword(password))
			if err := wk.SaveConfig(f); err != nil {
				return fail("%v", err)
			}
			fmt.Fprintln(stdout, "Changed the wiki's password.")
			return 0
		}
		token := wiki.NewToken()
		f.Set("", people.TokenKey(read), people.HashToken(token))
		if err := wk.SaveConfig(f); err != nil {
			return fail("%v", err)
		}
		if read {
			fmt.Fprintf(stdout, "The wiki's new MCP token that only reads (shown only now; an old one of that kind no longer works): %s\n", token)
			return 0
		}
		fmt.Fprintf(stdout, "The wiki's new MCP token (shown only now; an old one no longer works): %s\n", token)
	}
	return 0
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
		case k == "noshare" && !set:
			value = "#noshare"
		case value == "":
			value = "(none)"
		case slices.Contains(people.WikisOwnKeys, k):
			value = "(set)"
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
  add NAME +ENTRY…               make a space with its entries (+anna:owns +@family), one of them owning;
                                 --existing-folder: on its folder in spaces/, which has no space's file
  members NAME [+ENTRY] [-WHO]   change its member list: +bob:reads adds or changes an entry, -anna
                                 takes one out (main: the main space)
  title NAME TEXT                change its title (empty: its name)
An entry is a user, @group, everyone or admins, with :reads, :writes (the default) or :owns;
everyone never owns, and a space keeps an entry that owns.`

// spaceMain: zonewiki space list, add, members and title (A space's member
// list in docs/spec/users.md): the spaces' files, written by the host with the
// rules of the Spaces page.
func spaceMain(wk *wiki.Wiki, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fail := func(format string, a ...any) int {
		fmt.Fprintf(stderr, "zonewiki space: "+format+"\n", a...)
		return 1
	}
	if len(args) > 0 && wiki.IsHelp(args[0]) {
		fmt.Fprintln(stdout, spaceUsage)
		return 0
	}
	if !spaceArgsOK(args) {
		fmt.Fprintln(stderr, spaceUsage)
		return 2
	}
	c, s, err := wk.LoadConfig(getenv)
	if err != nil {
		return fail("%v", err)
	}
	wk.Cfg = c
	wk.StartSettings(s)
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
	sp, _ := wk.SpaceOnHost(name)
	fmt.Fprintf(stdout, "%s.\n", spaceLine(wk, sp))
	return 0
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
			err = wk.SpaceMembersOnHost(name, add, remove)
		}
		if err != nil {
			return name, fmt.Errorf("%s", spaceWhy(err, name))
		}
	case "title":
		if err := wk.SpaceTitleOnHost(name, strings.Join(args[2:], " ")); err != nil {
			return name, fmt.Errorf("%s", spaceWhy(err, name))
		}
	}
	return name, nil
}

// spaceAdd: zonewiki space add name with its arguments args: the name of
// the space made, or why it wasn't.
func spaceAdd(wk *wiki.Wiki, name string, args []string) (made string, why error) {
	rest := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return a == "--existing-folder" })
	existing := len(rest) < len(args)
	add, remove, err := spaceChanges(rest)
	if err == nil && len(remove) > 0 {
		err = fmt.Errorf("%q: a new space's entries are each +ENTRY", "-"+remove[0])
	}
	if err == nil {
		made, err = wk.MakeSpaceOnHost(name, add, existing)
	}
	if ref, ok := refusal.RefusalOf(err); ok && ref.Kind == refusal.RefusedExists && !existing {
		if n, nerr := wiki.SpaceNameOf(name); nerr == nil && wk.FolderFreeToTake(n) {
			return "", fmt.Errorf("%s/ has no space's file: to make the space on it, its pages and history then its members', "+
				"give it one with zonewiki space add %s --existing-folder +ENTRY…", place.SpaceFolder(n), n)
		}
	}
	if err != nil {
		return "", err
	}
	return made, nil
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
	names := append([]string{"main"}, wk.SpaceNames()...)
	shown := 0
	for _, name := range names {
		sp, ok := wk.SpaceOnHost(name)
		if !ok || member != "" && !slices.Contains(wk.SpacePeople(name), member) {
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
		return line + ": ended"
	case sp.Broken != "":
		return line + ": its file can't be read: " + sp.Broken
	}
	line += ": " + wiki.SpaceEntriesText(sp.Entries)
	if len(sp.Entries) == 0 {
		line += "no entry"
	}
	if people := wk.SpacePeople(sp.Name); len(people) > 0 {
		line += " (" + strings.Join(people, ", ") + ")"
	}
	if len(sp.Unread) > 0 {
		line += "; can't be read: " + strings.Join(sp.Unread, ", ")
	}
	return line
}
