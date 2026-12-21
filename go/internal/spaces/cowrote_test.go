package spaces

import (
	"context"
	"os/exec"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// signupCoWroteTaken: a name that only co-wrote a version (bob, in the
// draft alice then committed) is taken at sign-up, as one that wrote one:
// a newcomer named bob would inherit his credit; a name nobody wrote
// under stays free.
func signupCoWroteTaken(t *testing.T, wk *spacesTestWiki) {
	t.Helper()
	wk.PageStore()
	ctx := context.Background()
	for i, user := range []string{"bob", "alice"} {
		text := "# Plan\n" + string(rune('a'+i)) + "\n"
		if _, err := wk.LandWrites(ctx, store.Landing{User: user, Message: "Edit plan", Draft: true,
			Writes: []storage.Write{{Rel: "main/plan.md", Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	if wk.authoredBy("bob") {
		t.Fatal("bob's name taken before a version names him")
	}
	text := "# Plan\ndone\n"
	if _, err := wk.LandWrites(ctx, store.Landing{User: "alice", Message: "Update plan",
		Writes: []storage.Write{{Rel: "main/plan.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if !wk.authoredBy("bob") || !wk.authoredBy("alice") {
		t.Errorf("taken: bob %v, alice %v; want both", wk.authoredBy("bob"), wk.authoredBy("alice"))
	}
	if wk.authoredBy("carol") || wk.authoredBy("bo") {
		t.Error("a name no version names is taken")
	}
}

// On git a name that only co-wrote is taken at sign-up.
func TestASignupNameIsTakenWhereItOnlyCoWrote(t *testing.T) {
	spacesOnDiskOnly(t, "git's history")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	wk := testSpaces(t, nil)
	storetest.GitOn(t, wk.Store)
	signupCoWroteTaken(t, wk)
}

// On SQLite a name that only co-wrote is taken at sign-up.
func TestASQLiteSignupNameIsTakenWhereItOnlyCoWrote(t *testing.T) {
	signupCoWroteTaken(t, spacesOnSQLite(t))
}
