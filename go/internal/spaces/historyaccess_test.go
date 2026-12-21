package spaces

// Who may take a name, as the store's History (storage.History) answers
// it (B6.4c1): a repository gone from under the running server is no
// proof of no past (H2).

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/place"
)

// A wiki whose .git went away under the running server (GitSetup found
// it) can't say who wrote what in it: a stranger's sign-up doesn't take a
// name its history may hold, nor a new space one, as it would a removed
// user's private pages or a space's past. Once .git is back, a name no
// commit holds is free again.
func TestANameIsTakenWhileTheRepositoryIsGoneUnderTheServer(t *testing.T) {
	spacesOnDiskOnly(t, "a .git taken away under the server")
	t.Parallel()
	wk := spacesImportOpWiki(t)
	if wk.userNameHasHistory("carol") || wk.FolderHasHistory(place.SpaceStores.SpaceFolder("garden")) {
		t.Fatal("carol and garden have a past in a history that names neither")
	}
	dotGit := filepath.Join(wk.Cfg.Data, "main", ".git")
	if err := os.Rename(dotGit, dotGit+"-away"); err != nil {
		t.Fatal(err)
	}
	if !wk.userNameHasHistory("carol") {
		t.Error(".git gone: carol's name is free to sign up with")
	}
	if !wk.FolderHasHistory(place.SpaceStores.SpaceFolder("garden")) {
		t.Error(".git gone: garden's folder has no past")
	}
	if err := os.Rename(dotGit+"-away", dotGit); err != nil {
		t.Fatal(err)
	}
	if wk.userNameHasHistory("carol") {
		t.Error(".git back: carol's name is still taken")
	}
}
