package access

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/tasksyntax"
)

// writeGrants: .zone/grants holding a connection of alice's for each
// limit, as its JSON's last keys (`"spaces": ["dev"]`, or none), by the
// client's name; each one's access token is "token-" and its name.
func writeGrants(t *testing.T, ac *Access, limits map[string]string) {
	t.Helper()
	later := ac.Now().Add(time.Hour).UTC().Format(time.RFC3339)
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
	if err := os.MkdirAll(ac.StatePath(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ac.GrantsPath(), []byte("["+strings.Join(all, ",\n")+"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// limitOf: what the connection client's grant is limited to, as text: "all"
// for every space, else the names A–Z ("" for none).
func limitOf(t *testing.T, ac *Access, client string) string {
	t.Helper()
	grants, err := ac.ReadGrants()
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
	ac := membersWiki(t)
	writeGrants(t, ac, map[string]string{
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
			if got := limitOf(t, ac, client); got != w {
				t.Errorf("%s, %s: %q, want %q", when, client, got, w)
			}
		}
		for client := range want {
			g := ac.GrantOf("token-" + client)
			if g == nil {
				t.Fatalf("%s, %s: no connection for its token", when, client)
			}
			var got []string
			for _, p := range []struct {
				name string
				p    place.Place
			}{{"main", place.Everyone()}, {"dev", SpacePlace("dev")}, {"ops", SpacePlace("ops")}} {
				if ac.Sees(p.p, g.Less.Asker("alice")) {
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
	if err := ac.RegroupGrants([]string{"nosuch"}, ""); err != nil {
		t.Fatal(err)
	}
	check("written back")
	b, _ := os.ReadFile(ac.GrantsPath())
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
		writeGrants(t, ac, map[string]string{"bad": bad})
		if _, err := ac.ReadGrants(); err == nil {
			t.Errorf("%s: read", bad)
		}
		if g := ac.GrantOf("token-bad"); g != nil {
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
			ac := membersWiki(t)
			writeGrants(t, ac, map[string]string{
				"old":   `"groups": ["dev", "` + group + `"]`,
				"other": `"spaces": ["dev"]`,
			})
			if got := limitOf(t, ac, "old"); got != "dev main" {
				t.Errorf("as kept: %q, want %q", got, "dev main")
			}
			if ac.GrantOf("token-other") == nil { // writes the day
				t.Fatal("other: not let in on its first call")
			}
			if _, err := ac.ReadGrants(); err != nil {
				t.Fatalf("written back, the file no longer reads: %v", err)
			}
			if got := limitOf(t, ac, "old"); got != "dev main" {
				t.Errorf("written back: %q, want %q", got, "dev main")
			}
			for _, client := range []string{"old", "other"} {
				if ac.GrantOf("token-"+client) == nil {
					t.Errorf("%s: not let in after the write", client)
				}
			}
			if _, _, err := ac.NewGrant("alice", "New", people.HashToken("c"), "example.org", Less{}, func(string) bool { return true }); err != nil {
				t.Errorf("no new connection can be allowed: %v", err)
			}
			if _, err := ac.ReadGrants(); err != nil {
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
	ac := membersWiki(t)
	writeGrants(t, ac, map[string]string{
		"only-dev": `"spaces": ["dev"]`,
		"dev-ops":  `"spaces": ["dev", "ops"]`,
		"main-dev": `"spaces": ["dev", "main"]`,
		"all":      `"spaces": null`,
		"old-dev":  `"groups": ["dev"]`,
	})
	ac.AuthCodes.ByHash["code"] = AuthCode{User: "alice", Less: Less{Spaces: &[]string{"dev"}}}
	if err := ac.RegroupGrants([]string{"ops"}, "crew"); err != nil {
		t.Fatal(err)
	}
	if got := limitOf(t, ac, "dev-ops"); got != "crew dev" {
		t.Errorf("renamed: %q", got)
	}
	if err := ac.RegroupGrants([]string{"dev"}, ""); err != nil {
		t.Fatal(err)
	}
	for client, want := range map[string]string{"only-dev": "", "dev-ops": "crew", "main-dev": "main", "all": "all", "old-dev": "main"} {
		if got := limitOf(t, ac, client); got != want {
			t.Errorf("%s after dev's end: %q, want %q", client, got, want)
		}
	}
	if c := ac.AuthCodes.ByHash["code"].Less; c.Spaces == nil || len(*c.Spaces) != 0 {
		t.Errorf("the open code after dev's end: %v", c.Spaces)
	}
	// Given only dev, it now reaches no space, a space made later as dev
	// neither.
	g := ac.GrantOf("token-only-dev")
	writeSpace(t, ac, "dev", "members = alice:owns\n")
	for _, p := range []place.Place{place.Everyone(), SpacePlace("dev"), SpacePlace("ops")} {
		if ac.Sees(p, g.Less.Asker("alice")) {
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
	ac := membersWiki(t)
	writeSpace(t, ac, "dev", "title = Developers\nmembers = @dev\n")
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
		if got := ac.ReachSaid(AsUser("alice"), c.l); got != c.want {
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
	ac := membersWiki(t)
	writeSpace(t, ac, "ops", "title = Ops\nmembers = alice:owns, vera\n")
	if err := ac.SetSpaceTitle("", "design", "Secret merger", nil); err != nil {
		t.Fatal(err)
	}
	if ac.Sees(SpacePlace("design"), AsUser("alice")) {
		t.Fatal("alice is in design")
	}
	l := Less{Spaces: &[]string{place.MainSpaceName, "ops", "design"}}
	if got, want := ac.ReachSaid(AsUser("alice"), l), "the spaces Wiki, Ops and 1 space you're not in; your private pages, notes and tasks"; got != want {
		t.Errorf("while in ops: %q, want %q", got, want)
	}
	writeSpace(t, ac, "ops", "title = Moved on\nmembers = vera:owns\n") // she is out, the title changed
	if ac.Sees(SpacePlace("ops"), AsUser("alice")) {
		t.Fatal("alice is still in ops")
	}
	if got, want := ac.ReachSaid(AsUser("alice"), l), "the space Wiki and 2 spaces you're not in; your private pages, notes and tasks"; got != want {
		t.Errorf("after leaving ops: %q, want %q", got, want)
	}
}

// A connection whose user was allowed just before a reload took their
// removal, and that is written while the reload's end of the gone users'
// connections runs, is ended by it too: else it lived on until the next
// change of the settings.
func TestAConnectionWrittenWhileTheGoneUsersAreEndedIsEndedToo(t *testing.T) {
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	may := func(string) bool {
		// Allowed under the set before; the end of the gone users'
		// connections starts before this connection is written.
		go func() { ac.EndGoneUsersGrants(nil, without); close(done) }()
		select {
		case <-done:
		case <-time.After(300 * time.Millisecond):
		}
		return true
	}
	if _, _, err := ac.NewGrant("alice", "C", people.HashToken("c"), "client.example", Less{}, may); err != nil {
		t.Fatal(err)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the end of the gone users' connections never ran")
	}
	if grants, _ := ac.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections left: %+v", grants)
	}
}

// A change of the settings that removes a user ends their connections:
// the store's SettingsTaken hook, which testAccess hands access's part of
// the wiki's (EndGoneUsersGrants), runs when the change is put in effect.
func TestASettingsChangeEndsTheGoneUsersConnections(t *testing.T) {
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if _, _, err := ac.NewGrant("alice", "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if grants, _ := ac.ReadGrants(); len(grants) != 1 {
		t.Fatalf("connections before: %+v", grants)
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	ac.PutInEffect(without)()
	if grants, _ := ac.ReadGrants(); len(grants) != 0 {
		t.Errorf("connections left after alice's removal: %+v", grants)
	}
}

// A connections file that can't be read is said in the log by the end of
// the gone users' connections: else a removed user's connections lived on
// and no one could tell. The next change of the settings, or start, tries
// again.
func TestTheEndOfTheGoneUsersConnectionsLogsAnUnreadableFile(t *testing.T) {
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n")
	if err := os.MkdirAll(ac.GrantsPath(), 0o700); err != nil {
		t.Fatal(err)
	}
	without, err := people.LoadSettings(nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := plaintest.StderrOf(t, func() { ac.EndGoneUsersGrants(nil, without) }); !strings.Contains(got, "ending the connections of who is no user any more: reading the connections:") {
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
	plaintest.StderrOf(t, sweep)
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
	ac, _ := configAccess(t, "[user alice]\npassword = "+people.HashPassword("alice-pw")+"\n[user bob]\npassword = "+people.HashPassword("bob-pw")+"\n")
	tokens, _, err := ac.NewGrant("bob", "C", people.HashToken("c"), "client.example", Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	with := ac.Settings()
	without := *with
	without.Users = map[string]*people.User{"alice": with.Users["alice"]}
	endingsRemovedWhileUnreadable(t, ac.GrantsPath(), func() { ac.EndGoneUsersGrants(with, &without) })
	ac.EndGoneUsersGrants(&without, with)
	if g := ac.GrantOf(tokens.Access); g != nil {
		t.Errorf("the old connection lives on for the new bob: %+v", g)
	}
}
