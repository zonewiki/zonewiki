package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// commitNestedGit: git args run in dir as a person.
func commitNestedGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=p", "-c", "user.email=p@example.org"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// Commit all, with a repository of its own in a space's folder, which the
// space's holds as one name (a submodule, or added by hand) and lists as changed
// once a commit is made in it: committed as git takes it, and it doesn't keep
// the files after it from being committed.
func TestCommitAllWithARepositoryNestedInASpace(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a repository within a space's folder")
	wk := wikitest.New(t, nil)
	storetest.GitOn(t, wk.Store)
	srv := httptest.NewServer(gateSignedIn(t, wk))
	defer srv.Close()
	nested := filepath.Join(wk.Store.Cfg.Data, "main", "nested")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	commitNestedGit(t, nested, "init", "-q")
	commit := func(text string) {
		if err := os.WriteFile(filepath.Join(nested, "a.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		commitNestedGit(t, nested, "add", "a.md")
		commitNestedGit(t, nested, "commit", "-q", "-m", "by hand")
	}
	commit("# None\n")
	main := filepath.Dir(nested)
	commitNestedGit(t, main, "add", "nested")
	commitNestedGit(t, main, "commit", "-q", "-m", "by hand")
	for _, text := range []string{"# One\n", "# Two\n"} {
		commit(text)
		if err := os.WriteFile(filepath.Join(main, "z.md"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequest("POST", srv.URL+"/api/commit-all", strings.NewReader("{}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Origin", srv.URL)
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if left := storetest.GitIn(t, wk.Store, "main", "status", "--porcelain").Stdout; resp.StatusCode != 200 || left != "" {
			t.Errorf("%q: %d %s, uncommitted %q", text, resp.StatusCode, body, left)
		}
	}
}
