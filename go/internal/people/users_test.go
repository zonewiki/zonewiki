package people

import (
	"strings"
	"testing"
)

// everyone and admins are no new user's name: a member list reads them as
// words. private and main stay users' names.
func TestEveryoneAndAdminsAreNoNewUsersName(t *testing.T) {
	t.Parallel()
	for _, u := range []string{"admins", "everyone", "me", "none"} {
		if !NewUserNameRefused(u) || !strings.Contains(ReservedNameMsg(u).String(), "can't be a user name") {
			t.Errorf("the doors take a new user %s", u)
		}
	}
	for _, u := range []string{"private", "main", "member"} {
		if NewUserNameRefused(u) {
			t.Errorf("%s is refused as a user's name", u)
		}
	}
}
