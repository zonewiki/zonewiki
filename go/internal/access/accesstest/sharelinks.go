package accesstest

import (
	"testing"
	"zonewiki/internal/access"
)

// ShareLink: a share link of alice's to a page, or a folder, as no
// door makes one: its address's token, and its id.
func ShareLink(t *testing.T, ac *access.Access, target string, folder bool) (token, id string) {
	t.Helper()
	token, l, err := ac.MakeShare(access.AsUser("alice"), target, folder, 7)
	if err != nil {
		t.Fatalf("a share link to %s: %v", target, err)
	}
	return token, l.ID
}

// EndShare: the share link id revoked.
func EndShare(t *testing.T, ac *access.Access, id string) {
	t.Helper()
	if _, err := ac.RevokeShare(id, func(access.ShareLink) bool { return true }); err != nil {
		t.Fatal(err)
	}
}

// LiftShare: the one share link to the page target left moving, as a landing
// under way has it.
func LiftShare(t *testing.T, ac *access.Access, target string) {
	t.Helper()
	if lifted, err := ac.LiftShares([]string{target}, "", nil); err != nil || len(lifted) != 1 {
		t.Fatalf("the share link to %s: %v, %v", target, lifted, err)
	}
}
