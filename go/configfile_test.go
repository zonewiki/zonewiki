package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// configWiki: a test wiki with this settings file, Zonewiki started on it.
func configWiki(t *testing.T, text string) (*wiki.Wiki, string) {
	t.Helper()
	wk := wikitest.New(t, nil)
	path := wk.ConfigPath()
	if text != "" {
		if err := settingsfile.Write(path, text); err != nil {
			t.Fatal(err)
		}
	}
	f, err := wiki.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := wiki.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	oldEvery := wiki.ReloadEvery
	wiki.ReloadEvery = 0
	t.Cleanup(func() { wiki.ReloadEvery = oldEvery })
	wk.StartSettings(s)
	return wk, path
}

// rewrite gives the file new text, and a new mtime and size (the reload
// looks at both).
func rewrite(t *testing.T, path, text string) {
	t.Helper()
	if err := settingsfile.Write(path, text); err != nil {
		t.Fatal(err)
	}
}

// A change takes effect between requests, so each sees one set of users
// from its session check to its answer: while one runs, the reload returns
// at once (nothing waits for it) and the change comes when the request
// ends, before the next one begins; a newer change replaces the one waiting; a request that doesn't
// end holds it up at most DrainWait. The checks count every request.
func TestReloadBetweenRequests(t *testing.T) {
	wk, path := configWiki(t, "locale = de\n")
	locale := func(want string) bool {
		t.Helper()
		for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
			if wk.Settings().Locale == want {
				return true
			}
		}
		return false
	}
	wk.BeginRequest()
	rewrite(t, path, "locale = fr-CH\n")
	done := make(chan bool)
	go func() { wk.ReloadSettings(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("the reload waited for the request")
	}
	time.Sleep(50 * time.Millisecond)
	if wk.Settings().Locale != "de" {
		t.Error("changed while a request ran")
	}
	rewrite(t, path, "locale = pt-BR\n")
	wk.ReloadSettings()
	wk.EndRequest()
	// At once, before the next request begins: else that one would hold
	// it up again (an admin's next page still saw them admin).
	wk.BeginRequest()
	if wk.Settings().Locale != "pt-BR" {
		t.Errorf("not taken when it ended: %s", wk.Settings().Locale)
	}
	wk.EndRequest()

	oldWait := wiki.DrainWait
	wiki.DrainWait = 50 * time.Millisecond
	t.Cleanup(func() { wiki.DrainWait = oldWait })
	wk.BeginRequest()
	rewrite(t, path, "locale = it\n")
	wk.ReloadSettings()
	if !locale("it") {
		t.Error("a request that doesn't end held the reload up for good")
	}
	wk.EndRequest()

	running := -1
	h := web(wk).checks(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wk.FlightMu.Lock()
		running = wk.InFlight
		wk.FlightMu.Unlock()
	}))
	req := httptest.NewRequest("GET", "/x", nil)
	req.Host = "localhost:5000"
	h.ServeHTTP(httptest.NewRecorder(), req)
	wk.FlightMu.Lock()
	after := wk.InFlight
	wk.FlightMu.Unlock()
	if running != 1 || after != 0 {
		t.Errorf("counted %d while it ran, %d after", running, after)
	}
}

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
		f, err := wiki.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
		if err != nil || f == nil {
			t.Fatal(err)
		}
		return f
	}
	if code, out, _ := run("", "list"); code != 0 || !strings.Contains(out, "No users") {
		t.Errorf("list, none: %d %q", code, out)
	}
	code, out, errs := run("s3cret-pw\ns3cret-pw\n", "add", "alice")
	if code != 0 || !strings.Contains(out, "Added alice") || strings.Contains(out, "token") {
		t.Fatalf("add: %d %q %q", code, out, errs)
	}
	f := read()
	if !strings.HasPrefix(f.Lines[0], "# ") || f.Lines[1] != "" || f.Lines[2] != "[user alice]" || !wiki.CheckPassword("s3cret-pw", f.User("alice").Values["password"].Value) {
		t.Fatalf("%q", f.Text())
	}
	if st, _ := os.Stat(filepath.Join(dir, ".zone", "config")); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", st.Mode().Perm())
	}
	code, out, _ = run("password\npassword\n", "add", "bob", "--mcp-token")
	token := f.User("bob")
	f = read()
	if token = f.User("bob"); code != 0 || token == nil ||
		token.Values["mcp-token"].Value != wiki.HashToken(lastWord(out)) || len(lastWord(out)) != 64 {
		t.Fatalf("add with a token: %d %q", code, out)
	}
	old := token.Values["mcp-token"].Value
	if code, out, _ = run("", "token", "bob"); code != 0 || read().User("bob").Values["mcp-token"].Value == old ||
		read().User("bob").Values["mcp-token"].Value != wiki.HashToken(lastWord(out)) {
		t.Errorf("token: %d %q", code, out)
	}
	// token NAME --read: their token that only reads, beside the other.
	full := read().User("bob").Values["mcp-token"].Value
	code, out, _ = run("", "token", "bob", "--read")
	if got := read().User("bob").Values; code != 0 || got["mcp-read-token"].Value != wiki.HashToken(lastWord(out)) ||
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
		!wiki.CheckPassword("new-password", read().User("alice").Values["password"].Value) {
		t.Error("passwd")
	}
	if code, out, _ = run("", "list"); code != 0 || out != "  alice (admin)\n  bob (MCP token, read-only MCP token)\n" {
		t.Errorf("list: %q", out)
	}
	_ = os.MkdirAll(filepath.Join(dir, "private", "bob"), 0o777)
	if code, out, _ = run("", "remove", "bob"); code != 0 || read().User("bob") != nil ||
		!strings.Contains(out, "private/bob/") {
		t.Errorf("remove: %d %q", code, out)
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
	// The last user goes only with the wiki's password instead, or with no login.
	if code, _, errs := run("", "remove", "alice"); code == 0 || !strings.Contains(errs, "last user") ||
		read().User("alice") == nil {
		t.Errorf("remove the last: %d %q", code, errs)
	}
	if code, out, _ := run("wiki-password\nwiki-password\n", "remove", "alice", "--password"); code != 0 ||
		len(read().Users) != 0 || !wiki.CheckPassword("wiki-password", read().Top["password"].Value) ||
		!strings.Contains(out, "password signs in") {
		t.Errorf("remove the last, with a password: %d %q", code, out)
	}
	// The first user replaces the wiki's password and token.
	f = read()
	f.Set("", "mcp-token", wiki.HashToken("t"))
	_ = settingsfile.Write(path, f.Text())
	if code, out, _ := run("password\npassword\n", "add", "carol"); code != 0 || read().Top["password"].Line != 0 ||
		read().Top["mcp-token"].Line != 0 || read().User("carol") == nil ||
		!strings.Contains(out, "password no longer works") || !strings.Contains(out, "MCP token no longer works") {
		t.Errorf("first user over the wiki's password: %d %q", code, out)
	}
	// One dash works too, as with the server's flags.
	if code, out, _ := run("", "remove", "carol", "-open"); code != 0 || len(read().Users) != 0 ||
		read().Top["password"].Line != 0 || !strings.Contains(out, "next start") {
		t.Errorf("remove the last, open: %d %q", code, out)
	}
	for _, args := range [][]string{{"remove", "x", "--password", "--open"}, {"add", "x", "--open"}} {
		if code, _, _ := run("", args...); code != 2 {
			t.Errorf("%v: %d", args, code)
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
		f, err := wiki.ReadConfigFile(path)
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
		return wiki.SettingsOf(readFile(t, path)).Users
	}
	// The first user is an admin; the others editors unless told.
	if code, out, _ := run("password\npassword\n", "add", "alice"); code != 0 || !strings.Contains(out, "as an admin") ||
		users()["alice"].Role != wiki.RoleAdmin || !strings.Contains(readFile(t, path), "role = admin") {
		t.Fatalf("first: %d %q", code, out)
	}
	if code, _, _ := run("password\npassword\n", "add", "bob"); code != 0 || users()["bob"].Role != wiki.RoleEditor ||
		strings.Count(readFile(t, path), "role =") != 1 {
		t.Fatalf("second: %d", code)
	}
	if code, _, errs := run("password\npassword\n", "add", "carol", "--role", "viewer"); code != 0 || users()["carol"].Role != wiki.RoleViewer {
		t.Fatalf("--role: %d %q", code, errs)
	}
	if code, _, errs := run("password\npassword\n", "add", "dave", "--role", "boss"); code == 0 || !strings.Contains(errs, "isn't a role") {
		t.Errorf("a bad role: %d %q", code, errs)
	}
	// role: editor is the default, so its line goes.
	if code, out, _ := run("", "role", "carol", "editor"); code != 0 || users()["carol"].Role != wiki.RoleEditor ||
		!strings.Contains(out, "carol is an editor now") {
		t.Errorf("role editor: %d %q", code, out)
	}
	if code, _, _ := run("", "role", "carol", "viewer"); code != 0 || users()["carol"].Role != wiki.RoleViewer {
		t.Error("role viewer")
	}
	// disable and enable.
	if code, out, _ := run("", "disable", "bob"); code != 0 || !users()["bob"].Disabled || !strings.Contains(out, "enable bob") {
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
		users()["bob"].Role != wiki.RoleEditor {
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
	if s := wiki.SettingsOf(readFile(t, path)); !s.MemberOf("bob", "dev") || s.MemberOf("carol", "dev") || s.MemberOf("bob", "ops") ||
		!slices.Equal(s.Groups(), []string{"dev", "hiring"}) {
		t.Error("MemberOf")
	}
	for _, bad := range [][]string{{"group", "bob", "dev"}, {"group", "bob", "+Dev Ops"}, {"group", "bob", "+"}, {"group", "nobody", "+dev"}, {"group"}} {
		if code, _, _ := run("", bad...); code == 0 {
			t.Errorf("%v went through", bad)
		}
	}
	if code, out, _ := run("", "group", "bob", "-dev", "-hiring"); code != 0 || out != "bob is in no group.\n" ||
		strings.Contains(readFile(t, path), "groups") {
		t.Errorf("group -: %d %q", code, out)
	}
	// A disabled user is in no group for what a group is for, and a name that is none is an error of the file.
	if s := wiki.SettingsOf("[user x]\npassword = " + wiki.HashPassword("p") + "\ngroups = @dev ops\ndisabled = yes\n"); s == nil ||
		!slices.Equal(s.Users["x"].Groups, []string{"dev", "ops"}) || s.MemberOf("x", "dev") {
		t.Error("groups of a disabled user")
	}
	badGroups, _ := wiki.ParseConfig("[user x]\npassword = " + wiki.HashPassword("p") + "\ngroups = dev, Not_A_Group\n")
	if _, err := wiki.LoadSettings(badGroups); err == nil || !strings.Contains(err.Error(), "Not_A_Group") {
		t.Errorf("a bad group's name: %v", err)
	}
	// Never back to no admin: the last one can't be demoted, disabled or removed.
	before := readFile(t, path)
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
	_ = settingsfile.Write(path, "[user x]\npassword = "+wiki.HashPassword("p")+"\n\n[user y]\npassword = "+wiki.HashPassword("p")+"\n")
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

func mustParse(t *testing.T, text string) *settingsfile.File {
	t.Helper()
	f, err := wiki.ParseConfig(text)
	if err != nil {
		t.Fatal(err)
	}
	return f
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
	if code, out, errs := run("owners", "dev", "+alice", "+bob", "-bob"); code != 0 || !strings.HasPrefix(out, "dev's owners: alice.") ||
		!strings.Contains(readFile(t, path), "\n[group dev]\nowners = alice\n") {
		t.Errorf("owners +: %d %q %q\n%s", code, out, errs, readFile(t, path))
	}
	if code, out, _ := run("list"); code != 0 || !strings.Contains(out, "  dev (owners: alice): alice\n") {
		t.Errorf("list with owners: %q", out)
	}
	if code, _, errs := run("owners", "dev", "+nobody"); code != 1 || !strings.Contains(errs, "no user") {
		t.Errorf("an owner who is no user: %d %q", code, errs)
	}
	if code, out, _ := run("owners", "dev", "-alice"); code != 0 || !strings.Contains(out, "no owner") || strings.Contains(readFile(t, path), "[group dev]") {
		t.Errorf("owners -: %q\n%s", out, readFile(t, path))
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
	// A group that would include itself is refused, and the file stays.
	before := readFile(t, path)
	if code, _, errs := run("includes", "dev", "+product"); code != 1 || !strings.Contains(errs, "not changed") ||
		!strings.Contains(errs, "includes itself") || readFile(t, path) != before {
		t.Errorf("a round: %d %q", code, errs)
	}
	for _, bad := range [][]string{{"includes"}, {"includes", "+dev"}, {"includes", "product", "dev"}, {"includes", "product", "+Dev Ops"},
		{"includes", "Pro duct", "+dev"}, {"list", "x"}, {"rename", "a", "b"}, {}} {
		if code, _, _ := run(bad...); code == 0 || readFile(t, path) != before {
			t.Errorf("%v went through", bad)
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
		strings.Contains(readFile(t, path), "group") && strings.Contains(readFile(t, path), "[group") {
		t.Errorf("the last one out: %q\n%s", out, readFile(t, path))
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
	links, err := wk.ReadLinks()
	if err != nil || len(links) != 1 || links[0].User != "dave" || links[0].Role != wiki.RoleViewer ||
		links[0].Hash != wiki.HashToken(token) || links[0].Kind != "invite" {
		t.Fatalf("links: %+v %v", links, err)
	}
	if st, _ := os.Stat(filepath.Join(dir, ".zone", "links")); st.Mode().Perm() != 0o600 {
		t.Errorf("mode %o", st.Mode().Perm())
	}
	// The name is taken while the invite is open.
	if code, _, errs := run("password\npassword\n", "add", "dave"); code == 0 || !strings.Contains(errs, "open invite") {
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
	f, _ := wiki.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
	f.Set("", "base-url", "https://wiki.example.org/")
	_ = settingsfile.Write(filepath.Join(dir, ".zone", "config"), f.Text())
	if code, out, _ := run("", "reset", "alice"); code != 0 || !strings.Contains(out, "https://wiki.example.org/welcome/") ||
		strings.Contains(out, "base-url") {
		t.Errorf("reset: %d %q", code, out)
	}
	if links, _ := wk.ReadLinks(); len(links) != 2 {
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
	left, _ := wk.ReadLinks()
	for _, l := range left {
		if l.User == "bob" {
			t.Errorf("bob's link is still there after he was removed: %+v", left)
		}
	}
	if len(left) != 2 {
		t.Errorf("the others' links stay: %+v", left)
	}
}

func TestConfigCommands(t *testing.T) {
	wk := wiki.NewWiki()
	dir := t.TempDir()
	hash := wiki.HashPassword("pw")
	env := map[string]string{"ZONE_DATA": dir, "ZONE_ALLOW_REMOTE": "1"}
	getenv := func(k string) string { return env[k] }
	run := func(input string, args ...string) (int, string, string) {
		var out, errs bytes.Buffer
		code := configMain(wk, args, getenv, strings.NewReader(input), &out, &errs)
		return code, out.String(), errs.String()
	}
	_ = os.Mkdir(filepath.Join(dir, ".zone"), 0o777)
	_ = settingsfile.Write(filepath.Join(dir, ".zone", "config"), "locale = de-AT\nhosts = nas.local\n\n[user alice]\npassword = "+hash+
		"\nmcp-token = "+wiki.HashToken("s3cret-tok")+"\n\n[user mary-ann]\npassword = "+hash+"\n")
	code, out, _ := run("", "check")
	if code != 0 || !strings.Contains(out, "locale             de-AT  [line ") ||
		!strings.Contains(out, "users              alice (MCP token), mary-ann") ||
		!strings.Contains(out, "noshare            #noshare  [default]") || strings.Contains(out, "sha256") {
		t.Errorf("check:\n%s", out)
	}
	if code, _, errs := run("password\npassword\n", "passwd"); code == 0 || !strings.Contains(errs, "zonewiki user passwd NAME") {
		t.Errorf("passwd with users: %q", errs)
	}
	// Without users: the wiki's password and token.
	wiki2 := t.TempDir()
	env = map[string]string{"ZONE_DATA": wiki2}
	if code, out, errs := run("new-password\nnew-password\n", "passwd"); code != 0 || !strings.Contains(out, "Changed the wiki's password") {
		t.Fatal(errs)
	}
	code, out, _ = run("", "token")
	f, _ := wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config"))
	if code != 0 || !wiki.CheckPassword("new-password", f.Top["password"].Value) || f.Top["mcp-token"].Value != wiki.HashToken(lastWord(out)) {
		t.Errorf("passwd, token: %q %s", out, f.Text())
	}
	// token --read: the wiki's token that only reads, beside the other.
	code, out, _ = run("", "token", "--read")
	f, _ = wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config"))
	if code != 0 || f.Top["mcp-read-token"].Value != wiki.HashToken(lastWord(out)) || f.Top["mcp-token"].Value == "" ||
		f.Top["mcp-read-token"].Value == f.Top["mcp-token"].Value || !strings.Contains(out, "only reads") {
		t.Errorf("token --read: %q %s", out, f.Text())
	}
	if code, out, _ := run("", "check"); code != 0 || !strings.Contains(out, "mcp-read-token     (set)") || strings.Contains(out, "sha256") {
		t.Errorf("check with a read-only token:\n%s", out)
	}
	if code, _, errs := run("", "unset", "mcp-read-token"); code != 0 {
		t.Fatal(errs)
	}
	if f, _ = wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config")); f.Top["mcp-read-token"].Line != 0 || f.Top["mcp-token"].Line == 0 {
		t.Errorf("unset mcp-read-token: %s", f.Text())
	}
	if code, _, errs := run("", "set", "hosts", "nas.local,", "wiki.example.org"); code != 0 {
		t.Fatal(errs)
	}
	if code, _, errs := run("", "set", "locale", "de-AT"); code != 0 {
		t.Fatal(errs)
	}
	f, _ = wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config"))
	if f.Top["hosts"].Value != "nas.local, wiki.example.org" || f.Top["locale"].Value != "de-AT" {
		t.Errorf("set: %s", f.Text())
	}
	if code, _, errs := run("", "unset", "locale"); code != 0 {
		t.Fatal(errs)
	}
	f, _ = wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config"))
	if _, ok := f.Top["locale"]; ok || f.Top["hosts"].Value == "" {
		t.Errorf("unset: %s", f.Text())
	}
	for _, c := range [][]string{{"set", "locale", "de_AT"}, {"set", "pasword", "x"}, {"set", "password", "x"},
		{"set", "mcp-token", "x"}, {"set", "mcp-read-token", "x"}, {"set", "base-url", "http://x\n[user eve]\npassword = x"}} {
		if code, _, errs := run("", c...); code != 1 || errs == "" {
			t.Errorf("%v: %d", c, code)
		}
	}
	// The password and token are unset like the others (no login, /mcp off).
	f.Set("", "password", wiki.HashPassword("pw"))
	f.Set("", "mcp-token", wiki.HashToken("t"))
	_ = settingsfile.Write(filepath.Join(wiki2, ".zone", "config"), f.Text())
	code, out, errs := run("", "unset", "password")
	if code2, _, _ := run("", "unset", "mcp-token"); code != 0 || code2 != 0 || !strings.Contains(out, "no login") {
		t.Errorf("unset password, token: %d %d %q", code, code2, errs)
	}
	if f, _ = wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config")); f.Top["password"].Line != 0 ||
		f.Top["mcp-token"].Line != 0 {
		t.Errorf("unset password, token: %s", f.Text())
	}
	for _, c := range [][]string{{"bogus"}, {}, {"set", "locale"}, {"unset"}, {"check", "x"}} {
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
	rewrite(t, filepath.Join(wiki2, ".zone", "config"), "locale = it\n")
	if err := wk.SaveConfig(f); err == nil || !strings.Contains(err.Error(), "changed while this command ran") {
		t.Errorf("changed meanwhile: %v", err)
	}
	if f, _ = wiki.ReadConfigFile(filepath.Join(wiki2, ".zone", "config")); f.Top["locale"].Value != "it" {
		t.Errorf("overwritten: %s", f.Text())
	}
	_ = os.WriteFile(filepath.Join(wiki2, ".zone", "config"), []byte("x\n"), 0o600)
	if code, _, errs := run("", "check"); code != 1 || !strings.Contains(errs, "line 1") {
		t.Errorf("broken: %q", errs)
	}
}

// zonewiki health fails while the settings file's last change wasn't taken.
func TestHealthSettingsError(t *testing.T) {
	wk, path := configWiki(t, "locale = de\n")
	wk.Cfg.AllowRemote = true // the test server's Host
	srv := httptest.NewServer(web(wk).newHandler())
	defer srv.Close()
	if code := health(healthClient(nil), srv.URL+"/api/health"); code != 0 {
		t.Fatal("healthy")
	}
	rewrite(t, path, "locale = de_AT\n")
	if code := health(healthClient(nil), srv.URL+"/api/health"); code != 1 || !strings.Contains(wk.SettingsError(), "line 1") {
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

// TestCommandsAskForEightCharacters: a password set from the command line
// (user add, user passwd, user remove --password, config passwd) has at least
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
	config := func(input string, args ...string) (int, string) {
		var out, errs bytes.Buffer
		return configMain(wk, args, getenv, strings.NewReader(input), &out, &errs), errs.String()
	}
	const short = "Choose a password of at least 8 characters."
	if code, errs := config("seven-c\nseven-c\n", "passwd"); code == 0 || !strings.Contains(errs, short) {
		t.Errorf("config passwd, 7 characters: %d %q", code, errs)
	}
	if f, _ := wiki.ReadConfigFile(filepath.Join(dir, ".zone", "config")); f != nil && f.Top["password"].Value != "" {
		t.Errorf("a short password was set: %q", f.Text())
	}
	if code, errs := config("äöüäöüäö\näöüäöüäö\n", "passwd"); code != 0 { // 8 characters, 16 bytes
		t.Errorf("config passwd, 8 characters: %d %q", code, errs)
	}
	if code, errs := user("seven-c\nseven-c\n", "add", "alice"); code == 0 || !strings.Contains(errs, short) {
		t.Errorf("user add, 7 characters: %d %q", code, errs)
	}
	if code, errs := user("eight-ch\neight-ch\n", "add", "alice"); code != 0 {
		t.Fatalf("user add, 8 characters: %d %q", code, errs)
	}
	if code, errs := user("seven-c\nseven-c\n", "passwd", "alice"); code == 0 || !strings.Contains(errs, short) {
		t.Errorf("user passwd, 7 characters: %d %q", code, errs)
	}
	f, _ := wiki.ReadConfigFile(filepath.Join(dir, ".zone", "config"))
	if f == nil || !wiki.CheckPassword("eight-ch", f.User("alice").Values["password"].Value) {
		t.Error("alice's password changed")
	}
	if code, errs := user("seven-c\nseven-c\n", "remove", "alice", "--password"); code == 0 || !strings.Contains(errs, short) {
		t.Errorf("user remove --password, 7 characters: %d %q", code, errs)
	}
	if f, _ := wiki.ReadConfigFile(filepath.Join(dir, ".zone", "config")); f == nil || f.User("alice") == nil {
		t.Error("alice was removed")
	}
}
