package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki/wikitest"
)

// A clone of a private space made before it is closed pulls nothing while
// it is: neither its next pull nor a pack asked for on an advertisement
// given before Close is there, to its user too, and after Reopen the pull
// brings what is new. Its versions made before Close stay in the clone, as
// what was read stays read.
func TestAPullOfAPrivateSpaceClosedMeanwhileGetsNothing(t *testing.T) {
	t.Parallel()
	d := gitDoorWiki(t)
	gitDoorSpaceFile(t, d.wk, "~alice/journal", "title = Quillwort\n")
	wikitest.OnStores(t, d.wk, "main", "dev", "garden", "~/alice/journal")
	storetest.GitOn(t, d.wk.Store)
	page := func(text string) {
		wikitest.LandTexts(t, d.wk, "alice", "Write", map[string]*string{"~/alice/journal/day.md": &text})
	}
	page("# One\n")
	srv := httptest.NewServer(d.h)
	defer srv.Close()
	dir := filepath.Join(t.TempDir(), "clone")
	git := func(args ...string) (string, error) {
		cmd := exec.Command("git", args...)
		cmd.Env = []string{"HOME=" + filepath.Dir(dir), "PATH=" + os.Getenv("PATH"), "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"}
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	if out, err := git("clone", strings.Replace(srv.URL, "http://", "http://git:alice-token@", 1)+"/git/~/alice/journal", dir); err != nil {
		t.Fatalf("the clone: %v %s", err, out)
	}
	page("# Two\n")
	const key = "~/alice/journal"
	refs := d.do("GET", gitDoorRefs(key), "alice-token", nil, "")
	if refs.Code != http.StatusOK {
		t.Fatalf("the advertisement: %d", refs.Code)
	}
	step := func(op func(yes string) error) {
		t.Helper()
		if err := op(wikitest.AskDigest(t, op(""))); err != nil {
			t.Fatal(err)
		}
	}
	alice := access.AsUser("alice")
	step(func(yes string) (err error) {
		d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = d.wk.Spaces.EndSpaceOp(ph, alice, "~alice/journal", yes) })
		return err
	})
	head, err := git("-C", d.wk.Store.Cfg.Data+"/"+key, "rev-parse", "HEAD")
	if err != nil {
		t.Fatalf("the space's head: %v %s", err, head)
	}
	want := "want " + strings.TrimSpace(head) + " side-band-64k ofs-delta\n"
	askPack := func() *httptest.ResponseRecorder {
		return d.do("POST", "/git/"+key+"/git-upload-pack", "alice-token", http.Header{"Content-Type": {"application/x-git-upload-pack-request"}},
			fmt.Sprintf("%04x%s00000009done\n", len(want)+4, want))
	}
	if pack := askPack(); pack.Code != http.StatusNotFound || strings.Contains(pack.Body.String(), "PACK") {
		t.Errorf("a pack asked for after Close: %d", pack.Code)
	}
	if out, err := git("-C", dir, "pull"); err == nil || !strings.Contains(out, "not found") {
		t.Errorf("a pull while it is closed: %v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "day.md")); string(b) != "# One\n" {
		t.Errorf("the clone holds %q", b)
	}
	step(func(yes string) (err error) {
		d.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { err = d.wk.Spaces.RestoreSpaceOp(ph, alice, "~alice/journal", yes) })
		return err
	})
	if pack := askPack(); pack.Code != http.StatusOK || !strings.Contains(pack.Body.String(), "PACK") {
		t.Errorf("the same pack asked for after Reopen: %d", pack.Code)
	}
	if out, err := git("-C", dir, "pull"); err != nil {
		t.Errorf("a pull after Reopen: %v %s", err, out)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "day.md")); string(b) != "# Two\n" {
		t.Errorf("after Reopen the clone holds %q", b)
	}
}
