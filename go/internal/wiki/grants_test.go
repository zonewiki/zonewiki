package wiki

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/tasksyntax"

	"zonewiki/internal/settingsfile"
)

// writeGrants: .zone/grants holding a connection of alice's for each
// limit, as its JSON's last keys (`"spaces": ["dev"]`, or none), by the
// client's name; each one's access token is "token-" and its name.
func writeGrants(t *testing.T, wk *Wiki, limits map[string]string) {
	t.Helper()
	later := wk.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	var all []string
	for _, client := range tasksyntax.SortedKeys(limits) {
		limit := limits[client]
		if limit != "" {
			limit = ", " + limit
		}
		all = append(all, fmt.Sprintf(`{"id": %q, "user": "alice", "client": %q, "read_only": false, "no_private": false,
  "access": %q, "access_expires": %q, "refresh": %q, "refresh_expires": %q%s}`,
			client, client, people.HashToken("token-"+client), later, people.HashToken("refresh-"+client), later, limit))
	}
	if err := os.MkdirAll(wk.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.GrantsPath(), []byte("["+strings.Join(all, ",\n")+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// limitOf: what the connection client's grant is limited to, as text: "all"
// for every space, else the names A–Z ("" for none).
func limitOf(t *testing.T, wk *Wiki, client string) string {
	t.Helper()
	grants, err := wk.ReadGrants()
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range grants {
		if g.Client == client {
			if g.Spaces == nil {
				return "all"
			}
			names := slices.Clone(*g.Spaces)
			slices.Sort(names)
			return strings.Join(names, " ")
		}
	}
	t.Fatalf("no connection %s", client)
	return ""
}

// A limit kept before spaces names "groups", made spaces' names, and the
// connection reached the main space whatever it named: read as those
// spaces and the main space, it neither loses nor gains, and is written
// back as spaces at the file's next change. A limit kept since names
// "spaces", the main space only where it was given. Told apart by the key:
// "groups" without "spaces" is the old form. null, or neither key, is every
// space in both; a limit that can't be read is never every space, it fails
// the file, and no connection is let in.
func TestALimitKeptBeforeSpacesReachesWhatItDid(t *testing.T) {
	t.Parallel()
	wk := membersWiki(t)
	writeGrants(t, wk, map[string]string{
		"old-dev":   `"groups": ["dev"]`,
		"old-none":  `"groups": []`,
		"old-all":   `"groups": null`,
		"nothing":   ``,
		"new-dev":   `"spaces": ["dev"]`,
		"new-main":  `"spaces": ["main", "ops"]`,
		"new-none":  `"spaces": []`,
		"new-all":   `"spaces": null`,
		"both-keys": `"spaces": ["ops"], "groups": ["dev"]`,
	})
	want := map[string]string{"old-dev": "dev main", "old-none": "main", "old-all": "all", "nothing": "all",
		"new-dev": "dev", "new-main": "main ops", "new-none": "", "new-all": "all", "both-keys": "ops"}
	reaches := map[string]string{"old-dev": "main dev", "old-none": "main", "old-all": "main dev ops", "nothing": "main dev ops",
		"new-dev": "dev", "new-main": "main ops", "new-none": "", "new-all": "main dev ops", "both-keys": "ops"}
	check := func(when string) {
		t.Helper()
		for client, w := range want { // all read before a token's use writes the file
			if got := limitOf(t, wk, client); got != w {
				t.Errorf("%s, %s: %q, want %q", when, client, got, w)
			}
		}
		for client := range want {
			g := wk.GrantOf("token-" + client)
			if g == nil {
				t.Fatalf("%s, %s: no connection for its token", when, client)
			}
			var got []string
			for _, p := range []struct {
				name string
				p    Place
			}{{"main", place.Everyone()}, {"dev", SpacePlace("dev")}, {"ops", SpacePlace("ops")}} {
				if wk.Sees(p.p, g.Less.Asker("alice")) {
					got = append(got, p.name)
				}
			}
			if strings.Join(got, " ") != reaches[client] {
				t.Errorf("%s, %s reaches %q, want %q", when, client, strings.Join(got, " "), reaches[client])
			}
		}
	}
	check("as kept")
	// Any change of the file writes every connection back, as spaces.
	if err := wk.RegroupGrants([]string{"nosuch"}, ""); err != nil {
		t.Fatal(err)
	}
	check("written back")
	b, _ := os.ReadFile(wk.GrantsPath())
	var kept []map[string]any
	if err := json.Unmarshal(b, &kept); err != nil {
		t.Fatal(err)
	}
	for _, g := range kept {
		if _, old := g["groups"]; old {
			t.Errorf("%s written back with groups: %v", g["client"], g)
		}
		if _, ok := g["spaces"]; !ok {
			t.Errorf("%s written back without spaces: %v", g["client"], g)
		}
	}
	// What can't be read as a limit is no connection at all, never one
	// given everything.
	// A name no space can have is no limit either: "dev main", read as
	// two names, would give the main space it never named.
	for _, bad := range []string{`"spaces": "dev"`, `"groups": "dev"`, `"spaces": [1]`, `"groups": {"dev": true}`,
		`"spaces": ["dev main"]`, `"groups": ["dev main"]`, `"spaces": [""]`, `"spaces": ["Dev"]`, `"spaces": ["private"]`, `"groups": ["../dev"]`, `"groups": ["Dev"]`, `"groups": [""]`} {
		writeGrants(t, wk, map[string]string{"bad": bad})
		if _, err := wk.ReadGrants(); err == nil {
			t.Errorf("%s: read", bad)
		}
		if g := wk.GrantOf("token-bad"); g != nil {
			t.Errorf("%s: a connection, given %+v", bad, g.Less)
		}
	}
}

// An old limit may name a group's name no space can have (private, admins,
// everyone): it gave no space, so it is dropped as read, and the limit is
// written back as one the next read takes, the same. Were it kept, the
// file's next write (a token's first use of the day writes the day) would
// put it under "spaces", which no read takes, and no connection of
// anyone's would be let in.
func TestAnOldLimitDropsAGroupNameNoSpaceHas(t *testing.T) {
	t.Parallel()
	for _, group := range []string{"private", "admins", "everyone"} {
		t.Run(group, func(t *testing.T) {
			wk := membersWiki(t)
			writeGrants(t, wk, map[string]string{
				"old":   `"groups": ["dev", "` + group + `"]`,
				"other": `"spaces": ["dev"]`,
			})
			if got := limitOf(t, wk, "old"); got != "dev main" {
				t.Errorf("as kept: %q, want %q", got, "dev main")
			}
			if wk.GrantOf("token-other") == nil { // writes the day
				t.Fatal("other: not let in on its first call")
			}
			if _, err := wk.ReadGrants(); err != nil {
				t.Fatalf("written back, the file no longer reads: %v", err)
			}
			if got := limitOf(t, wk, "old"); got != "dev main" {
				t.Errorf("written back: %q, want %q", got, "dev main")
			}
			for _, client := range []string{"old", "other"} {
				if wk.GrantOf("token-"+client) == nil {
					t.Errorf("%s: not let in after the write", client)
				}
			}
			if _, _, err := wk.NewGrant("alice", "New", people.HashToken("c"), "example.org", Less{}, func(string) bool { return true }); err != nil {
				t.Errorf("no new connection can be allowed: %v", err)
			}
			if _, err := wk.ReadGrants(); err != nil {
				t.Errorf("after a new connection, the file no longer reads: %v", err)
			}
		})
	}
}

// A space's end takes its name out of every limit (the connections kept,
// the authorization codes open): "only this space" becomes no space, never
// every one; a limit of more keeps the others; every space stays every
// space. A rename carries the name. The main space is a name like any
// other there, and no space's end takes it.
func TestASpacesEndTakesItOutOfEveryLimit(t *testing.T) {
	t.Parallel()
	wk := membersWiki(t)
	writeGrants(t, wk, map[string]string{
		"only-dev": `"spaces": ["dev"]`,
		"dev-ops":  `"spaces": ["dev", "ops"]`,
		"main-dev": `"spaces": ["dev", "main"]`,
		"all":      `"spaces": null`,
		"old-dev":  `"groups": ["dev"]`,
	})
	wk.AuthCodes.ByHash["code"] = AuthCode{User: "alice", Less: Less{Spaces: &[]string{"dev"}}}
	if err := wk.RegroupGrants([]string{"ops"}, "crew"); err != nil {
		t.Fatal(err)
	}
	if got := limitOf(t, wk, "dev-ops"); got != "crew dev" {
		t.Errorf("renamed: %q", got)
	}
	if err := wk.RegroupGrants([]string{"dev"}, ""); err != nil {
		t.Fatal(err)
	}
	for client, want := range map[string]string{"only-dev": "", "dev-ops": "crew", "main-dev": "main", "all": "all", "old-dev": "main"} {
		if got := limitOf(t, wk, client); got != want {
			t.Errorf("%s after dev's end: %q, want %q", client, got, want)
		}
	}
	if c := wk.AuthCodes.ByHash["code"].Less; c.Spaces == nil || len(*c.Spaces) != 0 {
		t.Errorf("the open code after dev's end: %v", c.Spaces)
	}
	// Given only dev, it now reaches no space, a space made later as dev
	// neither.
	g := wk.GrantOf("token-only-dev")
	writeSpace(t, wk, "dev", "members = alice:owns\n")
	for _, p := range []Place{place.Everyone(), SpacePlace("dev"), SpacePlace("ops")} {
		if wk.Sees(p, g.Less.Asker("alice")) {
			t.Errorf("only dev, ended: reaches %+v", p)
		}
	}
	// A wiki that never had a connection gets no file by an end.
	other := membersWiki(t)
	if err := other.RegroupGrants([]string{"dev"}, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(other.GrantsPath()); !os.IsNotExist(err) {
		t.Errorf("a file of connections made: %v", err)
	}
}

// What a connection reaches, in words for the Assistants page and the
// answer to Allow: the spaces by their titles, the main space first.
func TestWhatAConnectionReachesInWords(t *testing.T) {
	t.Parallel()
	wk := membersWiki(t)
	writeSpace(t, wk, "dev", "title = Developers\nmembers = @dev\n")
	for _, c := range []struct {
		l    Less
		want string
	}{
		{Less{}, ""},
		{Less{ReadOnly: true}, ""},
		{Less{NoPrivate: true}, "your spaces"},
		{Less{Spaces: &[]string{"dev"}}, "the space Developers; your private pages, notes and tasks"},
		{Less{Spaces: &[]string{"ops", "main", "dev"}}, "the spaces Wiki, ops, Developers; your private pages, notes and tasks"},
		{Less{Spaces: &[]string{"ops", "design"}}, "the space ops and 1 space you're not in; your private pages, notes and tasks"},
		{Less{NoPrivate: true, Spaces: &[]string{"design"}}, "1 space you're not in"},
		{Less{NoPrivate: true, Spaces: &[]string{"main"}}, "the space Wiki"},
		{Less{Spaces: &[]string{}}, "your private pages, notes and tasks"},
		{Less{NoPrivate: true, Spaces: &[]string{}}, "no space, only the wiki's guide"},
	} {
		if got := wk.ReachSaid(AsUser("alice"), c.l); got != c.want {
			t.Errorf("%+v: %q, want %q", c.l, got, c.want)
		}
	}
}

// The Assistants page names a connection's spaces by the titles its user
// sees: a space named in its limit that they aren't in (one they left, or
// one an old group's name reaches that was never theirs) is counted, not
// named, as its title is told only to its members.
func TestWhatAConnectionReachesNamesOnlyTheUsersSpaces(t *testing.T) {
	t.Parallel()
	wk := membersWiki(t)
	writeSpace(t, wk, "ops", "title = Ops\nmembers = alice:owns, vera\n")
	if err := wk.SetSpaceTitle("", "design", "Secret merger"); err != nil {
		t.Fatal(err)
	}
	if wk.Sees(SpacePlace("design"), AsUser("alice")) {
		t.Fatal("alice is in design")
	}
	l := Less{Spaces: &[]string{place.MainSpaceName, "ops", "design"}}
	if got, want := wk.ReachSaid(AsUser("alice"), l), "the spaces Wiki, Ops and 1 space you're not in; your private pages, notes and tasks"; got != want {
		t.Errorf("while in ops: %q, want %q", got, want)
	}
	writeSpace(t, wk, "ops", "title = Moved on\nmembers = vera:owns\n") // she is out, the title changed
	if wk.Sees(SpacePlace("ops"), AsUser("alice")) {
		t.Fatal("alice is still in ops")
	}
	if got, want := wk.ReachSaid(AsUser("alice"), l), "the space Wiki and 2 spaces you're not in; your private pages, notes and tasks"; got != want {
		t.Errorf("after leaving ops: %q, want %q", got, want)
	}
}

// A user taken out of the settings file while Zonewiki was down loses
// their connections at the start, as with a reload: the start has no set
// before to miss them from, and else they came alive again for a user
// later made under that name.
func TestAUserRemovedWhileDownLosesTheirConnectionsAtStart(t *testing.T) {
	bob := "[user bob]\npassword = " + people.HashPassword("bob-pw") + "\nrole = admin\n"
	wk, path := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n"+bob)
	for _, user := range []string{"alice", "bob"} {
		if _, _, err := wk.NewGrant(user, "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
			t.Fatal(err)
		}
	}
	if err := settingsfile.Write(path, bob); err != nil {
		t.Fatal(err)
	}
	f, err := people.ReadConfigFile(path)
	if err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(s)
	grants, _ := wk.ReadGrants()
	if len(grants) != 1 || grants[0].User != "bob" {
		t.Errorf("connections left: %+v", grants)
	}
}

// A start without the settings file of a wiki that had users is refused
// (MissingUsers: restore it from a backup); it ends no connection before,
// else every assistant had to connect again once the file was back; nor
// an admin's welcome link. So with a history git can't read (a commit's
// object lost): that is no history without users, the start is refused
// with git's error.
func TestAStartWithoutTheSettingsFileOfAWikiWithUsersEndsNoConnection(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	for _, broken := range []bool{false, true} {
		t.Run(fmt.Sprint("history broken ", broken), func(t *testing.T) { startWithoutTheSettingsFile(t, broken) })
	}
}

func startWithoutTheSettingsFile(t *testing.T, broken bool) {
	wk, path := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n")
	if _, err := wk.MakeLink(wk.Settings(), "invite", "carol", people.RoleEditor, "alice"); err != nil {
		t.Fatal(err)
	}
	wk.Cfg.GitEnabled = true
	if err := wk.GitSetup(); err != nil {
		t.Fatal(err)
	}
	page := filepath.Join(wk.Cfg.Data, "p.md")
	if err := os.WriteFile(page, []byte("p\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	wk.GitCommit("alice", "By alice", page)
	if _, _, err := wk.NewGrant("alice", "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if broken {
		head := strings.TrimSpace(wk.RunGit("rev-parse", "HEAD").Stdout)
		if err := os.Remove(filepath.Join(wk.Cfg.Data, ".git", "objects", head[:2], head[2:])); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	s, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(s)
	if err := wk.MissingUsers(); err == nil || broken != strings.Contains(err.Error(), "bad object") {
		t.Fatalf("the start isn't refused (with git's error if it failed): %v", err)
	}
	if grants, _ := wk.ReadGrants(); len(grants) != 1 {
		t.Errorf("connections left: %+v", grants)
	}
	if links, _ := wk.ReadLinks(); len(links) != 1 {
		t.Errorf("links left: %+v", links)
	}
}

// A grants file that can't be read (half-written by hand) is left as it is
// by the start's end of the connections of who is no user: nothing
// removed, nothing written over.
func TestAStartLeavesAnUnreadableGrantsFileAsItIs(t *testing.T) {
	wk, _ := configWiki(t, "[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	half := `[{"id": "C", "user": "alice", "client": "C"`
	if err := os.WriteFile(wk.GrantsPath(), []byte(half), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.StartFromSettings(wk.Settings())
	if b, _ := os.ReadFile(wk.GrantsPath()); string(b) != half {
		t.Errorf("grants file now %q", b)
	}
}

// A connection whose user was allowed just before a reload took their
// removal, and that is written while the reload's end of the gone users'
// connections runs, is ended by it too: else it lived on until the next
// change of the settings.
func TestAConnectionWrittenWhileTheGoneUsersAreEndedIsEndedToo(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	may := func(string) bool {
		// Allowed under the set before; the end of the gone users'
		// connections starts before this connection is written.
		go func() { wk.EndGoneUsersGrants(nil, without); close(done) }()
		select {
		case <-done:
		case <-time.After(300 * time.Millisecond):
		}
		return true
	}
	if _, _, err := wk.NewGrant("alice", "C", people.HashToken("c"), "client.example", Less{}, may); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the end of the gone users' connections never ran")
	}
	if grants, _ := wk.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections left: %+v", grants)
	}
}

// A link made by an admin whose request was judged under the set before,
// and written after their demotion took effect (a request that ran past
// DrainWait), isn't made: else it outlived the end of the former admins'
// links (endFormerAdminsLinks), and came back if they were made admin
// again.
func TestALinkWrittenAfterItsMakersDemotionTookEffectIsNotMade(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n"+
		"[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	before := wk.Settings()
	after := *before
	after.Users = map[string]*User{"bob": before.Users["bob"]}
	wk.BetweenRequests(&after)
	if _, err := wk.MakeLink(before, "invite", "carol", people.RoleEditor, "alice"); err == nil {
		t.Error("a link of who is no admin any more was made")
	}
	if links, _ := wk.ReadLinks(); len(links) != 0 {
		t.Errorf("links: %+v", links)
	}
}

// A connections file that can't be read is said in the log by the end of
// the gone users' connections: else a removed user's connections lived on
// and no one could tell. The next change of the settings, or start, tries
// again.
func TestTheEndOfTheGoneUsersConnectionsLogsAnUnreadableFile(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if err := os.MkdirAll(wk.GrantsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := stderrOf(t, func() { wk.EndGoneUsersGrants(nil, without) }); !strings.Contains(got, "ending the connections of who is no user any more: reading the connections:") {
		t.Errorf("log: %q", got)
	}
}

// The same for the links file and the end of the former admins' links.
func TestTheEndOfTheFormerAdminsLinksLogsAnUnreadableFile(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if err := os.MkdirAll(wk.linksPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := stderrOf(t, func() { wk.endFormerAdminsLinks(nil, without) }); !strings.Contains(got, "ending the links of who is no admin any more: reading the links:") {
		t.Errorf("log: %q", got)
	}
}

// endingsRemovedWhileUnreadable: the file at path unreadable (a directory
// in its place) while sweep runs, then readable again as it was.
func endingsRemovedWhileUnreadable(t *testing.T, path string, sweep func()) {
	t.Helper()
	if err := os.Rename(path, path+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	stderrOf(t, sweep)
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
}

// A user removed while the connections file couldn't be read, and made
// anew under that name before any other change: that change's sweep ends
// the old connection (a user new in it can have none yet), else it let the
// new user in as the old one's client.
func TestAConnectionOfAUserRemovedWhileUnreadableEndsWhenTheNameComesBack(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	tokens, _, err := wk.NewGrant("bob", "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	with := wk.Settings()
	without := *with
	without.Users = map[string]*User{"alice": with.Users["alice"]}
	endingsRemovedWhileUnreadable(t, wk.GrantsPath(), func() { wk.EndGoneUsersGrants(with, &without) })
	wk.EndGoneUsersGrants(&without, with)
	if g := wk.GrantOf(tokens.Access); g != nil {
		t.Errorf("the old connection lives on for the new bob: %+v", g)
	}
}

// The same for the links of an admin demoted while the links file couldn't
// be read and made admin again before any other change.
func TestALinkOfAnAdminDemotedWhileUnreadableEndsWhenMadeAdminAgain(t *testing.T) {
	wk, _ := configWiki(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\nrole = admin\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\nrole = admin\n")
	admin := wk.Settings()
	token, err := wk.MakeLink(admin, "invite", "carol", "editor", "bob")
	if err != nil {
		t.Fatal(err)
	}
	demoted := *admin
	bob := *admin.Users["bob"]
	bob.Role = people.RoleEditor
	demoted.Users = map[string]*User{"alice": admin.Users["alice"], "bob": &bob}
	endingsRemovedWhileUnreadable(t, wk.linksPath(), func() { wk.endFormerAdminsLinks(admin, &demoted) })
	wk.endFormerAdminsLinks(&demoted, admin)
	if l := wk.FindLink(token); l != nil {
		t.Errorf("bob's old link opens again: %+v", l)
	}
}
