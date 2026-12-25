package shared

import (
	"os/exec"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// A version handed in is asked of the store's form (VersionForm): a git
// commit's id and its short form are, a decimal id or a ref's name not;
// one in the form the store doesn't have names no commit (CommitOf),
// never the newest.
func TestAVersionHandedInIsAskedOfTheStoresForm(t *testing.T) {
	storetest.OnDiskOnly(t, "git commit ids and refs")
	t.Parallel()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git")
	}
	cn := testShared(t, map[string]string{"main/a": "# A\n"})
	storetest.GitOn(t, cn.Store)
	head := accesstest.HeadSHA(t, cn.Access)
	for _, text := range []string{head, head[:7]} {
		token := text + "@main"
		v, ok := cn.Version(token)
		if sha, _, found := cn.CommitOf(v); !ok || v.String() != token || !found || string(sha.ID) != head {
			t.Errorf("%q: form %+v %v, commit %q %v", token, v, ok, sha, found)
		}
		// The wiki is kept in a repository per space: a bare hash names no store.
		if _, ok := cn.Version(text); ok {
			t.Errorf("%q, bare, taken for a version", text)
		}
		if id, ok := cn.PageVersion("main/a", token); !ok || id != text {
			t.Errorf("PageVersion(main/a, %q): %q, %v; want the bare hash", token, id, ok)
		}
	}
	for _, v := range []string{"1", "HEAD", head[:6], "-" + head[:7], "", head + "@"} {
		if _, ok := cn.Version(v); ok {
			t.Errorf("%q taken for a version", v)
		}
		if _, ok := cn.PageVersion("main/a", v); ok {
			t.Errorf("%q taken for a version of a page", v)
		}
	}
	if _, ok := cn.Version(head + "@ops"); ok {
		t.Error("a token of a store the wiki hasn't taken for a version")
	}
	if at, ok := cn.PageVersion("main/a", head+"@ops"); !ok || at != head+"@ops" {
		t.Errorf("a token of a store the wiki hasn't, at a page: %q, %v; want the text, which no log has", at, ok)
	}
	if sha, _, ok := cn.CommitOf(storage.VersionAt{ID: "0000000"}); ok || !sha.IsZero() {
		t.Errorf("an id the store doesn't have: %q %v", sha, ok)
	}
}
