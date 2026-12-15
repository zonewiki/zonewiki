package shared

import (
	"os/exec"
	"testing"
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
	for _, v := range []string{head, head[:7]} {
		if sha, _, ok := cn.CommitOf(v); !cn.VersionForm(v) || !ok || sha != head {
			t.Errorf("%q: form %v, commit %q %v", v, cn.VersionForm(v), sha, ok)
		}
	}
	for _, v := range []string{"1", "HEAD", head[:6], "-" + head[:7], ""} {
		if cn.VersionForm(v) {
			t.Errorf("%q taken for a version", v)
		}
	}
	if sha, _, ok := cn.CommitOf("0000000"); ok || sha != "" {
		t.Errorf("an id the store doesn't have: %q %v", sha, ok)
	}
}
