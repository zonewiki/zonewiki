package spaces

import (
	"os"
	"testing"
	"zonewiki/internal/refusal"
)

// The links tell which names invites hold: where they can't be read, a
// sign-up is refused with that, before anything is said of its name.
func TestASignupIsRefusedWhileTheLinksCantBeRead(t *testing.T) {
	wk := testSpaces(t, nil)
	if err := wk.NoteRemoved("carol"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.linksPath(), []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, _, err := wk.UseSignup(&WelcomeLink{Kind: "signup"}, "carol", "carol-pw-12")
	if _, refused := refusal.RefusalOf(err); err == nil || refused {
		t.Errorf("a sign-up with the links unread: %v; want the links' error", err)
	}
}
