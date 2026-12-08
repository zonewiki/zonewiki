package wiki

import (
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/settingsfile"
)

// entriesUser: a user's section of a settings file, with more lines.
func entriesUser(name, more string) string {
	return "[user " + name + "]\npassword = " + people.HashPassword(name+"-pw") + "\n" + more
}

// membersOf: the space name's members value as its file has it now.
func membersOf(t *testing.T, wk *Wiki, name string) string {
	t.Helper()
	b, err := os.ReadFile(wk.StatePath(people.SpaceFilesDir, name))
	if err != nil {
		t.Fatal(err)
	}
	f, err := settingsfile.Parse(name, string(b), people.SpaceKeys)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return f.Top["members"].Value
}

// everyone and admins are no new user's name: a member list reads them as
// words. private and main stay users' names.
func TestEveryoneAndAdminsAreNoNewUsersName(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"admins", "everyone", "me", "none"} {
		if !people.NewUserNameRefused(u) || !strings.Contains(people.ReservedNameMsg(u).String(), "can't be a user name") {
			t.Errorf("the doors take a new user %s", u)
		}
	}
	for _, u := range []string{"private", "main", "member"} {
		if people.NewUserNameRefused(u) {
			t.Errorf("%s is refused as a user's name", u)
		}
	}
}

// A user called admins or everyone (made before those names were kept) who
// owns a group is left out of the group's space: a member list would read
// them as every admin, or as every user (an entry everyone:owns is none, so
// the file couldn't be written at all, and the groups after it got none).
func TestAGroupsSpaceLeavesOutAnOwnerOfAKeptName(t *testing.T) {
	t.Parallel()
	wk, _ := configWiki(t, entriesUser("owner", "groups = dev, zeta\n")+entriesUser("admins", "")+entriesUser("everyone", "")+
		entriesUser("admin1", "role = admin\n")+"[group dev]\nowners = admins\n\n[group zeta]\nowners = everyone, owner\n")
	writePages(t, wk, "spaces/dev/roadmap")
	if wk.CanSee(AsUser("admin1"), "spaces/dev/roadmap") {
		t.Errorf("admin1, an admin in no group, sees dev: %v", wk.PlaceSeers(spacePlace("dev")))
	}
	if got := membersOf(t, wk, "dev"); got != "@dev:writes" {
		t.Errorf("dev: %q", got)
	}
	if got := membersOf(t, wk, "zeta"); got != "@zeta:writes, owner:owns" {
		t.Errorf("zeta: %q", got)
	}
}
