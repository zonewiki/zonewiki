package shared

import (
	"os/exec"
	"testing"
	"zonewiki/internal/storage"
)

// A version handed in is asked of the store's form (VersionForm): a git
// commit's id and its short form are, a decimal id or a ref's name not;
// one in the form the store doesn't have names no commit (CommitOf),
// never the newest.
func TestAVersionHandedInIsAskedOfTheStoresForm(t *testing.T) {
	storeOnDiskOnly(t, "git commit ids and refs")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testShared(t, map[string]string{"a": "# A\n"})
	cn.Cfg.Caps.History = true
	cn.GitSetup()
	head := headSHA(t, cn)
	for _, text := range []string{head, head[:7]} {
		v, ok := cn.Version(text)
		if sha, _, found := cn.CommitOf(v); !ok || v.String() != text || !found || string(sha.ID) != head {
			t.Errorf("%q: form %+v %v, commit %q %v", text, v, ok, sha, found)
		}
		// Store "": the page doors read today's bare hash as it is.
		if id, ok := cn.PageVersion("a", text); !ok || id != text {
			t.Errorf("PageVersion(a, %q): %q, %v; want the bare hash", text, id, ok)
		}
	}
	for _, v := range []string{"1", "HEAD", head[:6], "-" + head[:7], "", head + "@"} {
		if _, ok := cn.Version(v); ok {
			t.Errorf("%q taken for a version", v)
		}
		if _, ok := cn.PageVersion("a", v); ok {
			t.Errorf("%q taken for a version of a page", v)
		}
	}
	if _, ok := cn.Version(head + "@main"); ok {
		t.Error("a token of a store the wiki hasn't taken for a version")
	}
	if at, ok := cn.PageVersion("a", head+"@main"); !ok || at != head+"@main" {
		t.Errorf("a token of a store the wiki hasn't, at a page: %q, %v; want the text, which no log has", at, ok)
	}
	if sha, _, ok := cn.CommitOf(storage.VersionAt{ID: "0000000"}); ok || !sha.IsZero() {
		t.Errorf("an id the store doesn't have: %q %v", sha, ok)
	}
}
