package access

import (
	"errors"
	"os"
	"testing"
)

// The connections' file a link that leads nowhere (its disk away) is one
// that can't be read, not a wiki without connections: a user's end fails
// rather than say that they had none. Without a file there are none.
func TestAGrantsLinkThatLeadsNowhereIsUnread(t *testing.T) {
	t.Parallel()
	ac := testAccess(t, nil)
	if n, err := ac.RevokeGrantsOf("bob"); n != 0 || err != nil {
		t.Errorf("without a file: %d, %v", n, err)
	}
	tokens, _ := grantsCoverMake(t, ac, "bob", "C", Less{})
	away := ac.GrantsPath() + ".away"
	if err := errors.Join(os.Rename(ac.GrantsPath(), away+"2"), os.Symlink(away, ac.GrantsPath())); err != nil {
		t.Fatal(err)
	}
	if grants, err := ac.ReadGrants(); err == nil {
		t.Errorf("read as %d connections", len(grants))
	}
	if _, err := ac.RevokeGrantsOf("bob"); err == nil {
		t.Error("bob's connections are said to be ended")
	}
	if err := os.Rename(away+"2", away); err != nil {
		t.Fatal(err)
	}
	if n, err := ac.RevokeGrantsOf("bob"); n != 1 || err != nil || ac.GrantOf(tokens.Access) != nil {
		t.Errorf("with the file back: %d ended, %v", n, err)
	}
}
