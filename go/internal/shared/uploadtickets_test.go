package shared

import (
	"testing"
	"zonewiki/internal/access"
)

// A ticket is kept without the settings the call that asked for it was let
// in under: none are held in memory for it.
func TestATicketHoldsNoSettings(t *testing.T) {
	t.Parallel()
	sh := testShared(t, nil)
	alice := access.AsUser("alice")
	alice.Since = sh.Settings()
	sh.NewUploadTicket(UploadTicket{User: alice, Name: "a.png"})
	if len(sh.UploadTickets.ByHash) != 1 {
		t.Fatalf("%d tickets kept, want 1", len(sh.UploadTickets.ByHash))
	}
	for _, kept := range sh.UploadTickets.ByHash {
		if kept.User.Since != nil || kept.User.Name != "alice" {
			t.Errorf("the ticket of %q holds settings: %v", kept.User.Name, kept.User.Since != nil)
		}
	}
}
