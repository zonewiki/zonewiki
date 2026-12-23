package mcp

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/wiki/wikitest"
)

// While a user's home is being deleted for good, the refusal of a path in
// it alone says so; one of another user's private pages names what is still
// theirs, as ever, and nobody else hears of it.
func TestARefusedPathInAHomeGoingSaysSo(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice", "bob", "carol", "dave")
	tl := toolsFor(wk)
	privateToldMake(t, wk, "alice", "journal")
	for i, user := range []string{"alice", "carol"} {
		id := fmt.Sprintf("00000000000000a%d", i)
		dir := filepath.Join(wk.Store.Cfg.Data, people.StateDirName, "sequences", id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		intent := `{"format": 2, "id": "` + id + `", "kind": "space", "user": "dana", "at": "", "key": "~/` + user + `/home", "direction": "erase", "erase": {"owner": "` + user + `"}, "stage": ""}`
		if err := os.WriteFile(filepath.Join(dir, "intent.json"), []byte(intent), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	privateToldMake(t, wk, "dave", "attic") // a space made: the intents are taken up
	alice, bob, ungiven := access.AsUser("alice"), access.AsUser("bob"), access.Less{NoPrivate: true}.Asker("alice")
	const home = `"~/alice/home/x": ~/alice/home/ is your personal space, which is being deleted for good; your other private spaces aren't part of it`
	const bobs = `"~/alice/home/x": of ~/, only your own folder ~/bob/home/ is yours to read or write`
	for _, c := range []struct {
		who        string
		slug, want string
		got        string
	}{
		{"alice", "her home", home, tl.NotYours("~/alice/home/x", alice)},
		{"alice", "bob's", `"~/bob/home/x": of ~/, only your own folder ~/alice/journal/ is yours to read or write`, tl.NotYours("~/bob/home/x", alice)},
		{"alice", "a space not there", `"~/alice/nosuch/x": of ~/, only your own folder ~/alice/journal/ is yours to read or write`, tl.NotYours("~/alice/nosuch/x", alice)},
		{"carol, with no other space", "bob's", `"~/bob/home/x": ~/ holds the users' private folders, which only their users see`, tl.NotYours("~/bob/home/x", access.AsUser("carol"))},
		{"without Private", "her home", `"~/alice/home/x": ~/ holds the users' private folders, and this connection wasn't given yours`, tl.NotYours("~/alice/home/x", ungiven)},
		{"bob", "alice's", bobs, tl.NotYours("~/alice/home/x", bob)},
	} {
		if c.got != c.want {
			t.Errorf("%s, %s: %q, want %q", c.who, c.slug, c.got, c.want)
		}
	}
}
