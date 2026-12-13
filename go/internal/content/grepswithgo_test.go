package content

import "testing"

// GrepsWithGo says Go's regexp where the wiki keeps no history, and git
// grep where it is git's with one (the git store greps itself): what
// grep_wiki tells the assistant follows the grep grepStore picks. (On
// the SQLite store, whose grep is Go's, search's tests hold it.)
func TestGrepsWithGoFollowsTheStoresGrep(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n"})
	if !cn.GrepsWithGo() {
		t.Error("a wiki without history greps with git")
	}
	cn.Cfg.Caps.History = true
	if cn.GrepsWithGo() {
		t.Error("the git store with its history greps with Go")
	}
}
