package main

import (
	"bytes"
	"io"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/spaces"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/web"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

func TestUserCommands(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	run := func(input string, args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String(), errs.String()
	}
	read := func() *settingsfile.File {
		t.Helper()
		f, err := people.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
		if err != nil || f == nil {
			t.Fatal(err)
		}
		return f
	}
	if code, out, _ := run("", "list"); code != 0 || !strings.Contains(out, "No users") {
		t.Errorf("list, none: %d %q", code, out)
	}
	startWikiFolder(t, wk)
	code, out, errs := run("s3cret-pw\ns3cret-pw\n", "add", "alice")
	if code != 0 || !strings.Contains(out, "Added alice") || strings.Contains(out, "token") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	f := read()
	if !strings.HasPrefix(f.Lines[0], "# ") || f.Lines[1] != "" || f.Lines[2] != "[user alice]" || !people.CheckPassword("s3cret-pw", f.User("alice").Values["password"].Value) {
		t.Fatalf("%q", f.Text())
	}
	if st, _ := os.Stat(filepath.Join(dir, ".zone", "config")); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", st.Mode().Perm())
	}
	code, out, _ = run("password\npassword\n", "add", "bob", "--mcp-token")
	token := f.User("bob")
	f = read()
	if token = f.User("bob"); code != 0 || token == nil ||
		token.Values["mcp-token"].Value != people.HashToken(lastWord(out)) || len(lastWord(out)) != 64 {
		t.Fatalf("add with a token: %d %q", code, out)
	}
	old := token.Values["mcp-token"].Value
	if code, out, _ = run("", "token", "bob"); code != 0 || read().User("bob").Values["mcp-token"].Value == old ||
		read().User("bob").Values["mcp-token"].Value != people.HashToken(lastWord(out)) {
		t.Errorf("token: %d %q", code, out)
	}
	// token NAME --read: their token that only reads, beside the other.
	full := read().User("bob").Values["mcp-token"].Value
	code, out, _ = run("", "token", "bob", "--read")
	if got := read().User("bob").Values; code != 0 || got["mcp-read-token"].Value != people.HashToken(lastWord(out)) ||
		got["mcp-token"].Value != full || !strings.Contains(out, "only reads") {
		t.Errorf("token --read: %d %q", code, out)
	}
	if code, out, _ = run("", "list"); code != 0 || !strings.Contains(out, "bob (MCP token, read-only MCP token)") {
		t.Errorf("list with a read-only token: %q", out)
	}
	if code, _, errs = run("", "disable", "bob", "--read"); code != 2 || !strings.Contains(errs, "Usage") {
		t.Errorf("--read on another command: %d %q", code, errs)
	}
	if code, _, _ = run("new-password\nnew-password\n", "passwd", "alice"); code != 0 ||
		!people.CheckPassword("new-password", read().User("alice").Values["password"].Value) {
		t.Error("passwd")
	}
	if code, out, _ = run("", "list"); code != 0 || out != "  alice (admin)\n  bob (MCP token, read-only MCP token)\n" {
		t.Errorf("list: %q", out)
	}
	_ = os.MkdirAll(filepath.Join(dir, "~", "bob", "home"), 0o777)
	if code, out, errs = run("", "remove", "bob"); code != 0 || read().User("bob") != nil ||
		!strings.Contains(out, "~/bob/") {
		t.Errorf("remove: %d %q %q", code, out, errs)
	}
	// Noted removed: no stranger signs up by the name (userNameHasHistory).
	if b, err := os.ReadFile(filepath.Join(dir, ".zone", "removed-users")); err != nil || string(b) != "[\n  \"bob\"\n]\n" {
		t.Errorf("removed-users: %q %v", b, err)
	}
	before := read().Text()
	for _, c := range []struct {
		input string
		args  []string
		want  string
	}{
		{"password\npassword\n", []string{"add", "alice"}, "alice is a user already"},
		{"", []string{"passwd", "carol"}, "there is no user carol"},
		{"", []string{"remove", "carol"}, "there is no user carol"},
		{"", []string{"add", "Bad/Name"}, "isn't a user name"},
		{"", []string{"add", people.VisitorAuthor}, people.ReservedNameMsg(people.VisitorAuthor).String()},
		{"password\nwordpass\n", []string{"add", "carol"}, "The passwords differ"},
		{"", []string{"add"}, "Usage"},
		{"", []string{"passwd", "alice", "--mcp-token"}, "Usage"},
		{"", []string{"frobnicate", "x"}, "Usage"},
	} {
		if code, _, errs := run(c.input, c.args...); code == 0 || !strings.Contains(errs, c.want) {
			t.Errorf("%v: %d %q", c.args, code, errs)
		}
	}
	// A change Zonewiki wouldn't start with is refused, the file left as it was.
	path := filepath.Join(dir, ".zone", "config")
	_ = settingsfile.Write(path, before+"[user dave]\n")
	if code, _, errs := run("password\npassword\n", "add", "carol"); code == 0 || !strings.Contains(errs, "not changed") {
		t.Errorf("with a broken section: %d %q", code, errs)
	}
	if got := readFile(t, path); got != before+"[user dave]\n" {
		t.Error("a refused command changed the file")
	}
	_ = settingsfile.Write(path, before)
	// The last user never goes: a wiki with users keeps one.
	if code, _, errs := run("", "remove", "alice"); code == 0 || !strings.Contains(errs, "last user") || read().User("alice") == nil {
		t.Errorf("remove alice: %d %q", code, errs)
	}
	// A password or token line outside a section refuses the first user too,
	// the file left as it was: the host takes the line out.
	// The home made by hand above goes first: a wiki not named yet isn't named beside it.
	if err := os.RemoveAll(filepath.Join(dir, "~")); err != nil {
		t.Fatal(err)
	}
	for _, key := range people.WikisOwnKeys {
		line := key + " = by-hand-1\n"
		_ = settingsfile.Write(path, line)
		if code, out, errs := run("password\npassword\n", "add", "carol"); code == 0 || out != "" || readFile(t, path) != line ||
			!strings.Contains(errs, "not changed: .zone/config line 1: "+key+" is no setting") || strings.Contains(errs, "by-hand-1") {
			t.Errorf("first user beside %s: %d %q %q", key, code, out, errs)
		}
	}
	_ = settingsfile.Write(path, "locale = de\n")
	if code, _, errs := run("password\npassword\n", "add", "carol"); code != 0 || read().User("carol") == nil {
		t.Errorf("first user: %d %q", code, errs)
	}
	for _, args := range [][]string{{"remove", "x", "--password"}, {"remove", "x", "-open"}, {"add", "x", "--open"}} {
		if code, _, _ := run("", args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}

// no-login is ignored: config set no-login is refused with or without
// users, whatever the value, the file unchanged; a line written by hand is
// dropped by the next write (a first user added), and where users' commits
// are in the history a start without them is refused, the line or not.
// A user whose removal can't be noted (.zone/removed-users can't be
// written) isn't removed: the command fails and they stay, as a name not
// noted would be open to a stranger's sign-up. The failure names the file
// in the wiki's folder (.zone/removed-users), not by its absolute path.
func TestUserRemoveStopsWhereItCantNoteTheName(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	run := func(input string, args ...string) (int, string) {
		var out, errs bytes.Buffer
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, errs.String()
	}
	for _, name := range []string{"alice", "bob"} {
		if code, errs := run("password\npassword\n", "add", name); code != 0 {
			t.Fatal(name, errs)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".zone", "removed-users"), 0o700); err != nil {
		t.Fatal(err)
	}
	if code, errs := run("", "remove", "bob"); code == 0 || !strings.Contains(errs, ".zone/removed-users") || strings.Contains(errs, dir) {
		t.Errorf("remove: %d %q", code, errs)
	}
	f, err := people.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
	if err != nil || f.User("bob") == nil {
		t.Errorf("bob was removed though not noted: %v", err)
	}
}

func TestNoLoginIsIgnored(t *testing.T) {
	wk := wikitest.New(t, nil)
	if _, err := exec.LookPath("git"); err == nil {
		storetest.GitOn(t, wk.Store) // as a start with git makes it: user add finds git by itself
	}
	dir := wk.Store.Cfg.Data
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	cmd := func(main func(*wiki.Wiki, []string, func(string) string, io.Reader, io.Writer, io.Writer) int, input string, args ...string) (int, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := main(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, errs.String()
	}
	noLogin := func() bool {
		t.Helper()
		f, err := people.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
		if err != nil || f == nil {
			t.Fatal(err)
		}
		_, set := f.Top["no-login"]
		return set
	}
	refused := func(when string) {
		t.Helper()
		for _, value := range []string{"yes", "no"} {
			if code, errs := cmd(configMain, "", "set", "no-login", value); code != 1 || noLogin() ||
				!strings.Contains(errs, "no-login is ignored") || !strings.Contains(errs, "zonewiki user add NAME") ||
				!strings.Contains(errs, "setup page") || !strings.Contains(errs, "ZONE_PUBLIC") || strings.Contains(errs, "without users") {
				t.Errorf("config set no-login %s, %s: %d %q", value, when, code, errs)
			}
		}
	}
	refused("no users")
	check := func() string {
		t.Helper()
		var out, errs bytes.Buffer
		if code := configMain(wk, []string{"check"}, getenv, strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("config check: %q", errs.String())
		}
		return out.String()
	}
	if out := check(); strings.Contains(out, "no-login") {
		t.Errorf("config check without the line: %q", out)
	}
	wikitest.Rewrite(t, wk.Store.ConfigPath(), "no-login = yes\n") // by hand, or from 0.8
	if out := check(); !strings.Contains(out, "no-login") || !strings.Contains(out, "(ignored)") {
		t.Errorf("config check with the line: %q", out)
	}
	if code, errs := cmd(userMain, "password\npassword\n", "add", "maria"); code != 0 || noLogin() {
		t.Errorf("user add on a file with no-login = yes: %d %q, no-login kept %v", code, errs, noLogin())
	}
	refused("a user")
	// End to end: maria's commit in her own space, her section then cut
	// out by hand: the start is refused, not open (her space's folder is
	// there, which a wiki keeps for its users alone).
	if _, err := exec.LookPath("git"); err == nil {
		storetest.StartStores(t, wk.Store, wk.Store.Settings()) // maria's home made, as a start makes it
		storetest.GitOn(t, wk.Store)
		vacation := "# Vacation\n"
		wikitest.LandTexts(t, wk, "maria", "By maria", map[string]*string{"~/maria/home/vacation.md": &vacation})
		f, _ := people.ReadConfigFile(wk.Store.ConfigPath())
		f.RemoveUser("maria")
		wikitest.Rewrite(t, wk.Store.ConfigPath(), f.Text()+"no-login = yes\n")
		f, _ = people.ReadConfigFile(wk.Store.ConfigPath())
		s, err := people.LoadSettings(f)
		if err != nil {
			t.Fatal(err)
		}
		wk.Store.StartSettings(s)
		if _, err := wk.Store.StartKind(); err == nil || !strings.Contains(err.Error(), "the users' file is lost") {
			t.Errorf("the users' sections cut out by hand: %v", err)
		}
	}
}

// zonewiki user email sets, changes and takes out a user's address,
// refusing what isn't one and one another user has, the file unchanged.
func TestUserEmail(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	run := func(input string, args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String(), errs.String()
	}
	path := filepath.Join(dir, ".zone", "config")
	email := func(name string) string {
		t.Helper()
		f, err := people.ReadConfigFile(path)
		if err != nil || f == nil || f.User(name) == nil {
			t.Fatal(err)
		}
		return f.User(name).Values["email"].Value
	}
	for _, name := range []string{"alice", "bob"} {
		if code, _, errs := run("password\npassword\n", "add", name); code != 0 {
			t.Fatalf("add %s: %q", name, errs)
		}
	}
	if code, out, _ := run("", "email", "bob"); code != 0 || !strings.Contains(out, "bob has no mail address") {
		t.Errorf("alone, none: %d %q", code, out)
	}
	if code, out, errs := run("", "email", "bob", "bob@example.org"); code != 0 || email("bob") != "bob@example.org" ||
		!strings.Contains(out, "bob's mail address is bob@example.org") {
		t.Fatalf("set: %d %q %q", code, out, errs)
	}
	if code, out, _ := run("", "email", "bob"); code != 0 || out != "bob@example.org\n" {
		t.Errorf("alone: %d %q", code, out)
	}
	if code, out, _ := run("", "list"); code != 0 || !strings.Contains(out, "bob@example.org") {
		t.Errorf("list: %d %q", code, out)
	}
	if code, _, errs := run("", "email", "bob", "Bob@Example.net"); code != 0 || email("bob") != "Bob@Example.net" {
		t.Errorf("change: %d %q", code, errs)
	}
	// His own address again is no clash.
	if code, _, errs := run("", "email", "bob", "bob@example.net"); code != 0 || email("bob") != "bob@example.net" {
		t.Errorf("own again: %d %q", code, errs)
	}
	before := readFile(t, path)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"email", "alice", "BOB@example.net"}, "bob has the address BOB@example.net already"},
		{[]string{"email", "alice", "not an address"}, "isn't a mail address"},
		{[]string{"email", "alice", "Alice <alice@example.org>"}, "isn't a mail address"},
		{[]string{"email", "alice", "alice@localhost"}, "isn't a mail address"},
		{[]string{"email", "alice", "jörg@example.org"}, "isn't a mail address"},
		{[]string{"email", "carol", "carol@example.org"}, "there is no user carol"},
		{[]string{"email", "carol", "--remove"}, "there is no user carol"},
		{[]string{"email"}, "Usage"},
		{[]string{"email", "alice", "a@example.org", "--remove"}, "Usage"},
		{[]string{"email", "alice", "a@example.org", "b@example.org"}, "Usage"},
		{[]string{"passwd", "alice", "--remove"}, "Usage"},
	} {
		if code, _, errs := run("", c.args...); code == 0 || !strings.Contains(errs, c.want) {
			t.Errorf("%v: %d %q", c.args, code, errs)
		}
	}
	if readFile(t, path) != before {
		t.Error("a refused command changed the file")
	}
	if code, out, _ := run("", "email", "bob", "--remove"); code != 0 || email("bob") != "" ||
		!strings.Contains(out, "Took out bob's mail address") || strings.Contains(readFile(t, path), "email") {
		t.Errorf("remove: %d %q", code, out)
	}
	if code, out, _ := run("", "email", "bob", "-remove"); code != 0 || !strings.Contains(out, "bob has no mail address") {
		t.Errorf("remove, none: %d %q", code, out)
	}
	// Free again, the address can go to another.
	if code, _, errs := run("", "email", "alice", "bob@example.net"); code != 0 || email("alice") != "bob@example.net" {
		t.Errorf("after remove: %d %q", code, errs)
	}
}

func TestUserRoles(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	run := func(input string, args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String(), errs.String()
	}
	path := filepath.Join(dir, ".zone", "config")
	users := func() map[string]*wiki.User {
		t.Helper()
		return spaces.SettingsOf(readFile(t, path)).Users
	}
	// The first user is an admin; the others editors unless told.
	if code, out, _ := run("password\npassword\n", "add", "alice"); code != 0 || !strings.Contains(out, "as an admin") ||
		users()["alice"].Role != people.RoleAdmin || !strings.Contains(readFile(t, path), "role = admin") {
		t.Fatalf("first: %d %q", code, out)
	}
	if code, _, _ := run("password\npassword\n", "add", "bob"); code != 0 || users()["bob"].Role != people.RoleEditor ||
		strings.Count(readFile(t, path), "role =") != 1 {
		t.Fatalf("second: %d", code)
	}
	if code, _, errs := run("password\npassword\n", "add", "carol", "--role", "viewer"); code != 0 || users()["carol"].Role != people.RoleViewer {
		t.Fatalf("--role: %d %q", code, errs)
	}
	if code, _, errs := run("password\npassword\n", "add", "dave", "--role", "boss"); code == 0 || !strings.Contains(errs, "isn't a role") {
		t.Errorf("a bad role: %d %q", code, errs)
	}
	// role: editor is the default, so its line goes.
	if code, out, _ := run("", "role", "carol", "editor"); code != 0 || users()["carol"].Role != people.RoleEditor ||
		!strings.Contains(out, "carol is an editor now") {
		t.Errorf("role editor: %d %q", code, out)
	}
	if code, _, _ := run("", "role", "carol", "viewer"); code != 0 || users()["carol"].Role != people.RoleViewer {
		t.Error("role viewer")
	}
	// disable and enable.
	if code, out, _ := run("", "disable", "bob"); code != 0 || !users()["bob"].Disabled || !strings.Contains(out, "enable bob") || !strings.Contains(out, "No open task in the main space is assigned to bob") {
		t.Errorf("disable: %d %q", code, out)
	}
	if code, out, _ := run("", "list"); code != 0 || out != "  alice (admin)\n  bob (disabled)\n  carol (viewer)\n" {
		t.Errorf("list: %q", out)
	}
	if code, _, _ := run("", "enable", "bob"); code != 0 || users()["bob"].Disabled || strings.Contains(readFile(t, path), "disabled") {
		t.Error("enable")
	}
	// shared: an account several people sign in to; no admin is one.
	if code, out, _ := run("", "shared", "bob"); code != 0 || !users()["bob"].Shared || !strings.Contains(out, "shared bob --remove") ||
		!strings.Contains(readFile(t, path), "shared = yes") {
		t.Errorf("shared: %d %q", code, out)
	}
	if code, out, _ := run("", "list"); code != 0 || out != "  alice (admin)\n  bob (shared)\n  carol (viewer)\n" {
		t.Errorf("list, shared: %q", out)
	}
	if code, _, errs := run("", "role", "bob", "admin"); code == 0 || !strings.Contains(errs, "bob is shared and an admin") ||
		users()["bob"].Role != people.RoleEditor {
		t.Errorf("a shared admin: %d %q", code, errs)
	}
	if code, _, errs := run("", "shared", "alice"); code == 0 || !strings.Contains(errs, "alice is shared and an admin") ||
		users()["alice"].Shared {
		t.Errorf("an admin shared: %d %q", code, errs)
	}
	if code, out, _ := run("", "shared", "bob", "--remove"); code != 0 || users()["bob"].Shared ||
		strings.Contains(readFile(t, path), "shared") || !strings.Contains(out, "one person's account again") {
		t.Errorf("shared --remove: %d %q", code, out)
	}
	// Groups: who belongs together, said on the users.
	if code, out, _ := run("", "group", "bob", "+Hiring", "+dev"); code != 0 || out != "bob is in: dev, hiring.\n" ||
		!slices.Equal(users()["bob"].Groups, []string{"dev", "hiring"}) || !strings.Contains(readFile(t, path), "groups = dev, hiring") {
		t.Errorf("group +: %d %q", code, out)
	}
	if code, out, _ := run("", "group", "bob"); code != 0 || out != "bob is in: dev, hiring.\n" {
		t.Errorf("group alone: %q", out)
	}
	if code, out, _ := run("", "list"); code != 0 || !strings.Contains(out, "  bob (in dev, hiring)\n") {
		t.Errorf("list with groups: %q", out)
	}
	if s := spaces.SettingsOf(readFile(t, path)); !s.MemberOf("bob", "dev") || s.MemberOf("carol", "dev") || s.MemberOf("bob", "ops") ||
		!slices.Equal(s.Groups(), []string{"dev", "hiring"}) {
		t.Error("MemberOf")
	}
	for _, bad := range [][]string{{"group", "bob", "dev"}, {"group", "bob", "+Dev Ops"}, {"group", "bob", "+"}, {"group", "nobody", "+dev"}, {"group"}} {
		if code, _, _ := run("", bad...); code == 0 {
			t.Errorf("%v went through", bad)
		}
	}
	// everyone is no group's name: a list for everyone is a shared one.
	before := readFile(t, path)
	if code, _, errs := run("", "group", "bob", "+Everyone"); code == 0 || !strings.Contains(errs, "can't be a group's name") || readFile(t, path) != before {
		t.Errorf("group +everyone: %d %q", code, errs)
	}
	if code, out, _ := run("", "group", "bob", "-dev", "-hiring"); code != 0 || out != "bob is in no group.\n" ||
		strings.Contains(readFile(t, path), "groups") {
		t.Errorf("group -: %d %q", code, out)
	}
	// A disabled user is in no group for what a group is for, and a name that is none is an error of the file.
	if s := spaces.SettingsOf("[user x]\npassword = " + people.HashPassword("p") + "\ngroups = @dev ops\ndisabled = yes\n"); s == nil ||
		!slices.Equal(s.Users["x"].Groups, []string{"dev", "ops"}) || s.MemberOf("x", "dev") {
		t.Error("groups of a disabled user")
	}
	badGroups, _ := people.ParseConfig("[user x]\npassword = " + people.HashPassword("p") + "\ngroups = dev, Not_A_Group\n")
	if _, err := people.LoadSettings(badGroups); err == nil || !strings.Contains(err.Error(), "Not_A_Group") {
		t.Errorf("a bad group's name: %v", err)
	}
	// Never back to no admin: the last one can't be demoted, disabled or removed.
	before = readFile(t, path)
	for _, args := range [][]string{{"role", "alice", "editor"}, {"disable", "alice"}, {"remove", "alice"}} {
		if code, _, errs := run("", args...); code == 0 || !strings.Contains(errs, "without an admin") {
			t.Errorf("%v: %d %q", args, code, errs)
		}
	}
	if readFile(t, path) != before {
		t.Error("a refused change changed the file")
	}
	// With another admin, it can.
	if code, _, _ := run("", "role", "bob", "admin"); code != 0 {
		t.Fatal("bob admin")
	}
	if code, _, errs := run("", "role", "alice", "viewer"); code != 0 {
		t.Errorf("demote with another admin: %q", errs)
	}
	// A wiki from before roles has no admin, and changes go through.
	_ = settingsfile.Write(path, "[user x]\npassword = "+people.HashPassword("p")+"\n\n[user y]\npassword = "+people.HashPassword("p")+"\n")
	if code, _, errs := run("", "remove", "y"); code != 0 {
		t.Errorf("no admin before: %q", errs)
	}
	// Usage.
	for _, args := range [][]string{{"role", "x"}, {"add", "z", "--role"}, {"passwd", "x", "--role", "admin"}, {"disable"}} {
		if code, _, _ := run("", args...); code != 2 {
			t.Errorf("%v: %d", args, code)
		}
	}
}

// zonewiki group includes NAME +dev -design, zonewiki group list.
func TestGroupCommand(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	path := filepath.Join(dir, ".zone", "config")
	run := func(args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := groupMain(wk, args, getenv, &out, &errs)
		return code, out.String(), errs.String()
	}
	user := func(input string, args ...string) {
		t.Helper()
		var out, errs bytes.Buffer
		if code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs); code != 0 {
			t.Fatalf("user %v: %s", args, errs.String())
		}
	}
	// section: the owners a group's section says, and that it is there with
	// an id (which every group made here has).
	section := func(name string) (owners string, there bool) {
		t.Helper()
		s := spaces.SettingsOf(readFile(t, path))
		return strings.Join(s.Owners[name], ", "), s.GroupIDs[name] != ""
	}
	if code, out, _ := run("list"); code != 0 || !strings.Contains(out, "No groups") {
		t.Errorf("list without groups: %d %q", code, out)
	}
	user("password\npassword\n", "add", "alice")
	user("password\npassword\n", "add", "bob")
	user("password\npassword\n", "add", "carol")
	user("", "group", "alice", "+dev")
	user("", "group", "bob", "+design")
	if code, out, errs := run("includes", "Product", "+dev", "+@design"); code != 0 || out != "product includes design, dev: alice, bob.\n" ||
		!strings.Contains(readFile(t, path), "\n[group product]\nincludes = design, dev\n") {
		t.Errorf("includes +: %d %q %q\n%s", code, out, errs, readFile(t, path))
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("the file's mode: %v %v", st, err)
	}
	if code, out, _ := run("includes", "product"); code != 0 || out != "product includes design, dev: alice, bob.\n" {
		t.Errorf("includes alone: %q", out)
	}
	// Owners: who says who is in it, in the browser.
	if code, out, errs := run("owners", "dev", "+alice", "+bob", "-bob"); code != 0 || !strings.HasPrefix(out, "dev's owners: alice.") {
		t.Errorf("owners +: %d %q %q", code, out, errs)
	}
	if code, out, _ := run("owners", "dev"); code != 0 || out != "dev's owners: alice. They say who is in it, in the browser (Groups).\n" {
		t.Errorf("owners alone: %d %q", code, out)
	}
	if owners, there := section("dev"); !there || owners != "alice" {
		t.Errorf("dev's section says the owners %q, there with an id: %v", owners, there)
	}
	if code, out, _ := run("list"); code != 0 || !strings.Contains(out, "  dev (owners: alice): alice\n") {
		t.Errorf("list with owners: %q", out)
	}
	if code, _, errs := run("owners", "dev", "+nobody"); code != 1 || !strings.Contains(errs, "no user") {
		t.Errorf("an owner who is no user: %d %q", code, errs)
	}
	if code, out, _ := run("owners", "dev", "-alice"); code != 0 || !strings.Contains(out, "no owner") {
		t.Errorf("owners -: %q", out)
	}
	if owners, there := section("dev"); !there || owners != "" { // alice is in it still
		t.Errorf("dev without an owner says the owners %q, there with an id: %v", owners, there)
	}
	if code, out, _ := run("includes", "dev"); code != 0 || out != "dev: alice.\n" {
		t.Errorf("a plain group: %q", out)
	}
	if code, out, _ := run("includes", "nothing"); code != 0 || out != "nothing: nobody is in it.\n" {
		t.Errorf("no group: %q", out)
	}
	if code, out, _ := run("list"); code != 0 || out != "  design: bob\n  dev: alice\n  product includes design, dev: alice, bob\n" {
		t.Errorf("list: %q", out)
	}
	var out, errs bytes.Buffer
	if userMain(wk, []string{"list"}, getenv, strings.NewReader(""), &out, &errs); !strings.Contains(out.String(), "  bob (in design, product)\n") {
		t.Errorf("user list: %q", out.String())
	}
	// A user removed owns no group after it.
	run("owners", "design", "+carol", "+bob")
	user("", "remove", "carol")
	if owners, _ := section("design"); owners != "bob" {
		t.Errorf("carol removed, design's owners are %q", owners)
	}
	// A group that would include itself is refused, and the file stays.
	before := readFile(t, path)
	if code, _, errs := run("includes", "dev", "+product"); code != 1 || !strings.Contains(errs, "not changed") ||
		!strings.Contains(errs, "includes itself") || readFile(t, path) != before {
		t.Errorf("a round: %d %q", code, errs)
	}
	// Owners that couldn't be saved aren't said.
	f, err := openConfig(wk, getenv)
	if err != nil {
		t.Fatal(err)
	}
	wikitest.Rewrite(t, path, before+"# changed meanwhile\n")
	var said bytes.Buffer
	if err := groupOwners(wk, f, "design", []string{"-bob"}, &said); err == nil || said.Len() > 0 {
		t.Errorf("owners not saved: %v, said %q", err, said.String())
	}
	wikitest.Rewrite(t, path, before)
	for _, bad := range [][]string{{"includes"}, {"includes", "+dev"}, {"includes", "product", "dev"}, {"includes", "product", "+Dev Ops"},
		{"list", "x"}, {"rename", "a", "b"}, {}} {
		if code, _, _ := run(bad...); code == 0 || readFile(t, path) != before {
			t.Errorf("%v went through", bad)
		}
	}
	// everyone is no group's name, to make, to include or to give owners;
	// a word after a good one that isn't one is refused, and nothing is changed.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"includes", "everyone", "+dev"}, "can't be a group's name"},
		{[]string{"includes", "product", "+@Everyone"}, "can't be a group's name"},
		{[]string{"owners", "everyone", "+alice"}, "can't be a group's name"},
		{[]string{"includes", "Pro duct", "+dev"}, `zonewiki group: "Pro duct" isn't a group's name: `},
		{[]string{"includes", "product", "-dev", "dev"}, `zonewiki group: "dev" isn't +GROUP or -GROUP (a group's name: `},
		{[]string{"includes", "product", "-dev", ""}, `zonewiki group: "" isn't +GROUP or -GROUP (a group's name: `},
		{[]string{"owners", "design", "+alice", "alice"}, `zonewiki group: "alice" isn't +USER or -USER.`},
		{[]string{"owners", "design", "+alice", "+"}, `zonewiki group: "+" isn't +USER or -USER.`},
	} {
		if code, out, errs := run(c.args...); code != 1 || out != "" || !strings.Contains(errs, c.want) || readFile(t, path) != before {
			t.Errorf("%v: %d %q %q", c.args, code, out, errs)
		}
	}
	if code, out, _ := run("--help"); code != 0 || !strings.Contains(out, "includes NAME") {
		t.Errorf("help: %d %q", code, out)
	}
	// Taking a group out says who is no longer in the larger one; the last
	// one out takes the section with it.
	if code, out, _ := run("includes", "product", "-design"); code != 0 ||
		out != "product includes dev: alice.\nNo longer in product: bob. What is for @product they no longer see.\n" {
		t.Errorf("includes -: %q", out)
	}
	if code, out, _ := run("includes", "product", "-dev"); code != 0 || !strings.HasPrefix(out, "product: nobody is in it.\nNo longer in product: alice.") ||
		strings.Contains(readFile(t, path), "[group product]") {
		t.Errorf("the last one out: %q", out)
	}
}

func TestUserLinks(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	env := map[string]string{"ZONE_DATA": dir}
	getenv := func(k string) string { return env[k] }
	run := func(input string, args ...string) (int, string, string) {
		t.Helper()
		var out, errs bytes.Buffer
		code := userMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String(), errs.String()
	}
	if code, _, errs := run("", "invite", "dave"); code == 0 || !strings.Contains(errs, "no users") {
		t.Errorf("invite without users: %d %q", code, errs)
	}
	run("password\npassword\n", "add", "alice")
	code, out, errs := run("", "invite", "dave", "--role", "viewer")
	if code != 0 || !strings.Contains(out, "as a viewer") || !strings.Contains(out, "/welcome/") ||
		!strings.Contains(out, "base-url") {
		t.Fatalf("invite: %d %q %q", code, out, errs)
	}
	token := strings.TrimPrefix(strings.Fields(strings.Split(out, "\n")[1])[0], "/welcome/")
	links, err := wk.Spaces.ReadLinks()
	if err != nil || len(links) != 1 || links[0].User != "dave" || links[0].Role != people.RoleViewer ||
		links[0].Hash != people.HashToken(token) || links[0].Kind != "invite" {
		t.Fatalf("links: %+v %v", links, err)
	}
	if st, _ := os.Stat(filepath.Join(dir, ".zone", "links")); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", st.Mode().Perm())
	}
	// The name is taken while the invite is open.
	if code, _, errs := run("password\npassword\n", "add", "dave"); code == 0 || !strings.Contains(errs, "revoke it on the Users tab of the Admin page") {
		t.Errorf("add over an invite: %d %q", code, errs)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"invite", "alice"}, "is a user already"},
		{[]string{"reset", "zed"}, "there is no user zed"},
		{[]string{"invite", "x", "--role", "boss"}, "isn't a role"},
	} {
		if code, _, errs := run("", c.args...); code == 0 || !strings.Contains(errs, c.want) {
			t.Errorf("%v: %d %q", c.args, code, errs)
		}
	}
	// A reset, with base-url: the whole address; it replaces nothing of dave's.
	f, _ := people.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
	f.Set("", "base-url", "https://wiki.example.org/")
	_ = settingsfile.Write(filepath.Join(dir, ".zone", "config"), f.Text())
	if code, out, _ := run("", "reset", "alice"); code != 0 || !strings.Contains(out, "https://wiki.example.org/welcome/") ||
		strings.Contains(out, "base-url") {
		t.Errorf("reset: %d %q", code, out)
	}
	if links, _ := wk.Spaces.ReadLinks(); len(links) != 2 {
		t.Errorf("two links: %+v", links)
	}
	// A removed user's open link goes with them: whoever is added by that
	// name later doesn't get in by it.
	if code, _, errs := run("password\npassword\n", "add", "bob"); code != 0 {
		t.Fatalf("add bob: %q", errs)
	}
	if code, _, errs := run("", "reset", "bob"); code != 0 {
		t.Fatalf("reset bob: %q", errs)
	}
	if code, _, errs := run("", "remove", "bob"); code != 0 {
		t.Fatalf("remove bob: %q", errs)
	}
	left, _ := wk.Spaces.ReadLinks()
	for _, l := range left {
		if l.User == "bob" {
			t.Errorf("bob's link is still there after he was removed: %+v", left)
		}
	}
	if len(left) != 2 {
		t.Errorf("the others' links stay: %+v", left)
	}
}

// userRemoveWiki: a wiki with the admin alice and the editor bob, each with
// an open reset link and an assistant's connection, and its user command.
func userRemoveWiki(t *testing.T) (wk *wiki.Wiki, run func(input string, args ...string) (int, string)) {
	t.Helper()
	wk = wiki.NewWiki()
	dir := t.TempDir()
	getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
	run = func(input string, args ...string) (int, string) {
		t.Helper()
		var errs bytes.Buffer
		code := userMain(wk, args, getenv, strings.NewReader(input), io.Discard, &errs)
		return code, errs.String()
	}
	for _, name := range []string{"alice", "bob"} {
		for _, cmd := range []string{"add", "reset"} {
			if code, errs := run("password\npassword\n", cmd, name); code != 0 {
				t.Fatalf("%s %s: %s", cmd, name, errs)
			}
		}
		if _, _, err := wk.Access.NewGrant(name, "C", people.HashToken("c"), "client.example", access.Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	return wk, run
}

// userRemoveOpen: whose reset links and whose connections are there still.
func userRemoveOpen(t *testing.T, wk *wiki.Wiki) (links, grants []string) {
	t.Helper()
	ls, err := wk.Spaces.ReadLinks()
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range ls {
		links = append(links, l.User)
	}
	gs, err := wk.Access.ReadGrants()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range gs {
		grants = append(grants, g.User)
	}
	slices.Sort(links)
	slices.Sort(grants)
	return links, grants
}

// The last admin's removal is refused before anything of theirs ends:
// their link and their assistants' connections are there still, and their
// name isn't noted as a removed user's. Another user's removal goes on.
func TestUserRemoveRefusedEndsNothing(t *testing.T) {
	wk, run := userRemoveWiki(t)
	if code, errs := run("", "remove", "alice"); code == 0 || !strings.HasPrefix(errs, "zonewiki user: not changed: that leaves the wiki without an admin.") {
		t.Fatalf("remove the last admin: %d %q", code, errs)
	}
	both := []string{"alice", "bob"}
	if links, grants := userRemoveOpen(t, wk); !slices.Equal(links, both) || !slices.Equal(grants, both) {
		t.Errorf("after a refused removal: links %v, connections %v", links, grants)
	}
	if _, err := os.Stat(wk.Store.StatePath("removed-users")); !os.IsNotExist(err) {
		t.Errorf("a refused removal noted a name: %v", err)
	}
	if code, errs := run("", "remove", "bob"); code != 0 {
		t.Fatalf("remove bob: %s", errs)
	}
	if links, grants := userRemoveOpen(t, wk); !slices.Equal(links, []string{"alice"}) || !slices.Equal(grants, []string{"alice"}) {
		t.Errorf("after bob's removal: links %v, connections %v", links, grants)
	}
}

// A command whose change ends share links that can't be
// written: the change is made and said, then what is left and what to do,
// and the exit tells.
func TestCommandsSayWhichShareLinksAreLeft(t *testing.T) {
	wk, _ := userRemoveWiki(t)
	startWikiFolder(t, wk)
	getenv := func(k string) string {
		return map[string]string{"ZONE_DATA": wk.Store.Cfg.Data, "ZONE_SHARE_LINKS": "on"}[k]
	}
	run := func(args ...string) (code int, out, errs string) {
		t.Helper()
		var o, e bytes.Buffer
		switch args[0] {
		case "group":
			code = groupMain(wk, args[1:], getenv, &o, &e)
		case "config":
			code = configMain(wk, args[1:], getenv, strings.NewReader(""), &o, &e)
		case "space":
			code = spaceMain(wiki.NewWiki(), args[1:], getenv, &o, &e)
		default:
			code = userMain(wk, args[1:], getenv, strings.NewReader(""), &o, &e)
		}
		return code, o.String(), e.String()
	}
	if code, _, errs := run("space", "add", "garden", "+alice:owns", "+bob"); code != 0 {
		t.Fatal(errs)
	}
	shares := wk.Store.StatePath("share-links")
	if err := os.WriteFile(shares, []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		args []string
		says string // on standard output
	}{
		{[]string{"user", "disable", "bob"}, "Disabled bob"},
		{[]string{"user", "token", "bob"}, "token"},
		{[]string{"user", "group", "bob", "+dev"}, "dev"},
		{[]string{"group", "owners", "dev", "+alice"}, "alice"},
		{[]string{"group", "includes", "dev", "+ops"}, "dev includes ops"},
		{[]string{"config", "set", "base-url", "https://wiki.example.org"}, ""},
		{[]string{"space", "members", "garden", "-bob"}, "garden: alice:owns"},
	} {
		code, out, errs := run(c.args...)
		if code != 1 || !strings.Contains(out, c.says) || !strings.Contains(errs, "the change is made, but") || !strings.Contains(errs, "mend .zone/share-links") {
			t.Errorf("%v: %d %q %q", c.args, code, out, errs)
		}
	}
	if text := readFile(t, wk.Store.ConfigPath()); !strings.Contains(text, "disabled = yes") || !strings.Contains(text, "owners = alice") {
		t.Errorf("the changes don't stand: %s", text)
	}
	if err := os.Remove(shares); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := run("user", "enable", "bob"); code != 0 || errs != "" {
		t.Errorf("without a link: %d %q", code, errs)
	}
}

// A removal that goes on ends the user's open link and connections before
// the settings are saved, so one that stops in between leaves none of them
// open. Seen here by a save refused as the file changed meanwhile.
func TestUserRemoveEndsLinkBeforeTheSave(t *testing.T) {
	wk, _ := userRemoveWiki(t)
	path := wk.Store.ConfigPath()
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := settingsfile.Write(path, readFile(t, path)+"# by hand\n"); err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	c := &userCommand{cmd: "remove", name: "bob", f: f, stdout: io.Discard, stderr: &errs}
	if code := c.remove(wk); code == 0 || !strings.Contains(errs.String(), "changed while this command ran") ||
		!strings.Contains(errs.String(), "(already ended: their open link and their assistants' connections)") {
		t.Fatalf("remove bob: %d %q", code, errs.String())
	}
	if links, grants := userRemoveOpen(t, wk); !slices.Equal(links, []string{"alice"}) || !slices.Equal(grants, []string{"alice"}) {
		t.Errorf("after a removal stopped at its save: links %v, connections %v", links, grants)
	}
}

func TestConfigCommands(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	hash := people.HashPassword("pw")
	env := map[string]string{"ZONE_DATA": dir, "ZONE_ALLOW_REMOTE": "1"}
	getenv := func(k string) string { return env[k] }
	run := func(input string, args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := configMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String(), errs.String()
	}
	_ = os.Mkdir(filepath.Join(dir, ".zone"), 0o777)
	_ = settingsfile.Write(filepath.Join(dir, ".zone", "config"), "locale = de-AT\nhosts = nas.local\n\n[user alice]\npassword = "+hash+
		"\nmcp-token = "+people.HashToken("s3cret-tok")+"\n\n[user mary-ann]\npassword = "+hash+"\n")
	code, out, _ := run("", "check")
	if code != 0 || !strings.Contains(out, "locale             de-AT  [line ") ||
		!strings.Contains(out, "users              alice (MCP token), mary-ann") ||
		!strings.Contains(out, "noshare            #noshare  [default]") || strings.Contains(out, "sha256") ||
		strings.Contains(out, "password") || strings.Contains(out, "mcp-token") || strings.Contains(out, "mcp-read-token") {
		t.Errorf("check (no password nor token line: not shown):\n%s", out)
	}
	// Without users: a password or token line refuses every command, unset too.
	var f *settingsfile.File
	wiki2 := t.TempDir()
	env = map[string]string{"ZONE_DATA": wiki2}
	_ = os.Mkdir(filepath.Join(wiki2, ".zone"), 0o777)
	for _, key := range people.WikisOwnKeys {
		line := key + " = " + hash + "\n"
		_ = settingsfile.Write(filepath.Join(wiki2, ".zone", "config"), line)
		for _, args := range [][]string{{"check"}, {"unset", key}, {"set", "locale", "fr"}} {
			if code, out, errs := run("", args...); code != 1 || out != "" || strings.Contains(errs, hash) ||
				!strings.Contains(errs, ".zone/config line 1: "+key+" is no setting of the wiki any more") ||
				readFile(t, filepath.Join(wiki2, ".zone", "config")) != line {
				t.Errorf("%v beside %s: %d %q %q", args, key, code, out, errs)
			}
		}
	}
	_ = settingsfile.Write(filepath.Join(wiki2, ".zone", "config"), "")
	if code, _, errs := run("", "set", "hosts", "nas.local,", "wiki.example.org"); code != 0 {
		t.Fatal(errs)
	}
	if code, _, errs := run("", "set", "locale", "de-AT"); code != 0 {
		t.Fatal(errs)
	}
	f, _ = people.ReadConfigFile(filepath.Join(wiki2, ".zone", "config"))
	if f.Top["hosts"].Value != "nas.local, wiki.example.org" || f.Top["locale"].Value != "de-AT" {
		t.Errorf("set: %s", f.Text())
	}
	if code, _, errs := run("", "unset", "locale"); code != 0 {
		t.Fatal(errs)
	}
	f, _ = people.ReadConfigFile(filepath.Join(wiki2, ".zone", "config"))
	if _, ok := f.Top["locale"]; ok || f.Top["hosts"].Value == "" {
		t.Errorf("unset: %s", f.Text())
	}
	unchanged := f.Text()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"set", "locale", "de_AT"}, "not changed: "},
		{[]string{"set", "pasword", "x"}, `"pasword" isn't a setting Zonewiki knows.`},
		{[]string{"set", "pasword", "x\ny"}, `"pasword" isn't a setting Zonewiki knows.`},
		{[]string{"unset", "pasword"}, `"pasword" isn't a setting Zonewiki knows.`},
		{[]string{"set", "password", "x"}, "the password is a user's: "},
		{[]string{"set", "mcp-token", "x"}, "an MCP token is a user's: "},
		{[]string{"set", "mcp-read-token", "x"}, "an MCP token is a user's: "},
		{[]string{"set", "base-url", "http://x\n[user eve]\npassword = x"}, "a value is one line."},
	} {
		code, out, errs := run("", c.args...)
		if code != 1 || out != "" || !strings.HasPrefix(errs, "zonewiki config: "+c.want) ||
			readFile(t, filepath.Join(wiki2, ".zone", "config")) != unchanged {
			t.Errorf("%v: %d %q %q", c.args, code, out, errs)
		}
	}
	// The refusals of set name the user's commands, or naming the wiki.
	for _, c := range []struct{ key, want string }{{"password", "name the wiki: zonewiki user add NAME"},
		{"mcp-token", "name the wiki: zonewiki user add NAME"}, {"mcp-read-token", "name the wiki: zonewiki user add NAME"}} {
		if code, _, errs := run("", "set", c.key, "x"); code != 1 || !strings.Contains(errs, c.want) {
			t.Errorf("set %s without users: %d %q", c.key, code, errs)
		}
	}
	env["ZONE_DATA"] = dir
	for _, c := range []struct{ key, want string }{{"password", "zonewiki user passwd NAME"},
		{"mcp-token", "zonewiki user token NAME"}, {"mcp-read-token", "zonewiki user token NAME --read"}} {
		if code, _, errs := run("", "set", c.key, "x"); code != 1 || !strings.Contains(errs, c.want) {
			t.Errorf("set %s with users: %d %q", c.key, code, errs)
		}
	}
	env["ZONE_DATA"] = wiki2
	for _, c := range [][]string{{"set", "locale"}, {"unset"}, {"check", "x"}, {"passwd"}, {"token"}, {"token", "--read"}} {
		if code, _, errs := run("", c...); code != 2 || !strings.Contains(errs, "Usage") {
			t.Errorf("usage %v", c)
		}
	}
	// A command writes only onto the file it read.
	env["ZONE_DATA"] = wiki2
	f, err := openConfig(wk, getenv)
	if err != nil {
		t.Fatal(err)
	}
	f.Set("", "locale", "fr")
	wikitest.Rewrite(t, filepath.Join(wiki2, ".zone", "config"), "locale = it\n")
	if err := wk.Spaces.SaveConfig(f); err == nil || !strings.Contains(err.Error(), "changed while this command ran") {
		t.Errorf("changed meanwhile: %v", err)
	}
	if f, _ = people.ReadConfigFile(filepath.Join(wiki2, ".zone", "config")); f.Top["locale"].Value != "it" {
		t.Errorf("overwritten: %s", f.Text())
	}
	_ = os.WriteFile(filepath.Join(wiki2, ".zone", "config"), []byte("x\n"), 0o600)
	if code, _, errs := run("", "check"); code != 1 || !strings.Contains(errs, "line 1") {
		t.Errorf("broken: %q", errs)
	}
}

// What isn't a command gets the usage on stderr and exit code 2, --help
// the same text on stdout and 0; neither makes anything in the folder.
func TestCommandsSayTheirUsage(t *testing.T) {
	type command func(args []string, getenv func(string) string, stdout, stderr io.Writer) int
	for _, c := range []struct {
		name, usage string
		main        command
	}{
		{"user", userUsage, func(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
			return userMain(wiki.NewWiki(), args, getenv, strings.NewReader(""), stdout, stderr)
		}},
		{"group", groupUsage, func(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
			return groupMain(wiki.NewWiki(), args, getenv, stdout, stderr)
		}},
		{"config", configUsage, func(args []string, getenv func(string) string, stdout, stderr io.Writer) int {
			return configMain(wiki.NewWiki(), args, getenv, strings.NewReader(""), stdout, stderr)
		}},
	} {
		for _, args := range [][]string{{}, {"bogus"}, {"--help"}} {
			dir := t.TempDir()
			getenv := func(k string) string { return map[string]string{"ZONE_DATA": dir}[k] }
			wantCode, wantOut, wantErr := 2, "", c.usage+"\n"
			if slices.Contains(args, "--help") {
				wantCode, wantOut, wantErr = 0, c.usage+"\n", ""
			}
			var out, errs bytes.Buffer
			if code := c.main(args, getenv, &out, &errs); code != wantCode || out.String() != wantOut || errs.String() != wantErr {
				t.Errorf("%s %v: %d %q %q", c.name, args, code, out.String(), errs.String())
			}
			if made, err := os.ReadDir(dir); err != nil || len(made) > 0 {
				t.Errorf("%s %v made %v (%v)", c.name, args, made, err)
			}
		}
	}
}

// zonewiki health fails while the settings file's last change wasn't taken.
func TestHealthSettingsError(t *testing.T) {
	wk, path := wikitest.ConfigWiki(t, "locale = de\n")
	wk.Store.Cfg.AllowRemote = true // the test server's Host
	srv := httptest.NewServer(web.New(wk).NewHandler())
	defer srv.Close()
	if code := health(healthClient(nil), srv.URL+"/api/health"); code != 0 {
		t.Fatal("healthy")
	}
	wikitest.Rewrite(t, path, "locale = de_AT\n")
	if code := health(healthClient(nil), srv.URL+"/api/health"); code != 1 || !strings.Contains(wk.Store.SettingsError(), "line 1") {
		t.Errorf("broken: %d", code)
	}
}

// lastWord: the last word a command printed (a token).
func lastWord(out string) string {
	f := strings.Fields(out)
	if len(f) == 0 {
		return ""
	}
	return f[len(f)-1]
}

func readFile(t *testing.T, p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// TestCommandsAskForEightCharacters: a password set from the command line
// (user add, user passwd) has at least
// PasswordMin characters, as on the pages that set one; characters, not bytes.
func TestCommandsAskForEightCharacters(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	getenv := func(k string) string {
		if k == "ZONE_DATA" {
			return dir
		}
		return ""
	}
	user := func(input string, args ...string) (int, string) {
		var out, errs bytes.Buffer
		return userMain(wk, args, getenv, strings.NewReader(input), &out, &errs), errs.String()
	}
	const short = "Choose a password of at least 8 characters."
	if code, errs := user("seven-c\nseven-c\n", "add", "alice"); code == 0 || !strings.Contains(errs, short) {
		t.Errorf("user add, 7 characters: %d %q", code, errs)
	}
	if f, _ := people.ReadConfigFile(filepath.Join(dir, ".zone", "config")); f != nil && f.User("alice") != nil {
		t.Errorf("a short password was set: %q", f.Text())
	}
	if code, errs := user("äöüäöüäö\näöüäöüäö\n", "add", "bob"); code != 0 { // 8 characters, 16 bytes
		t.Errorf("user add, 8 characters: %d %q", code, errs)
	}
	if code, errs := user("eight-ch\neight-ch\n", "add", "alice"); code != 0 {
		t.Fatalf("user add, 8 characters: %d %q", code, errs)
	}
	if code, errs := user("seven-c\nseven-c\n", "passwd", "alice"); code == 0 || !strings.Contains(errs, short) {
		t.Errorf("user passwd, 7 characters: %d %q", code, errs)
	}
	f, _ := people.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
	if f == nil || !people.CheckPassword("eight-ch", f.User("alice").Values["password"].Value) {
		t.Error("alice's password changed")
	}
}

// startWikiFolder: the folder a user command has taken (wk's) made a wiki
// as Zonewiki's first start makes a new one, by its settings file
// (StartFolder: main/ made, the format file written), so that a user's
// folder in it is that user's store.
func startWikiFolder(t *testing.T, wk *wiki.Wiki) {
	t.Helper()
	f, err := people.ReadConfigFile(wk.Store.ConfigPath())
	if err == nil && f == nil {
		f = settingsfile.Empty()
	}
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	if err := wk.Store.StartFolder(s); err != nil {
		t.Fatal(err)
	}
}
