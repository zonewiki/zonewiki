package spaces

import (
	"os"
	"testing"
)

// The links tell which names invites hold: where they can't be read, a
// sign-up is refused, before anything is said of its name; why is in the
// log, not said to whoever has the link.
func TestASignupIsRefusedWhileTheLinksCantBeRead(t *testing.T) {
	wk := testSpaces(t, nil)
	if err := wk.NoteRemoved("carol"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wk.linksPath(), []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	var err error
	log := spacesStderrOf(t, func() { _, _, err = wk.UseSignup(&WelcomeLink{Kind: "signup"}, "carol", "carol-pw-12") })
	linkRefusedPlainly(t, err, log, "couldn't be saved just now", "/links: ")
}
