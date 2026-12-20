package access

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// openSequencesWrite: an intent left in ac's .zone/sequences: from's
// file moved to to's, to's gain landed, from's loss left (each rel in
// the store named before its "/", "" for a rel with none).
func openSequencesWrite(t *testing.T, ac *Access, from, to string) {
	t.Helper()
	key := func(rel string) string {
		k, _, ok := strings.Cut(rel, "/")
		return map[bool]string{true: k}[ok && !strings.HasPrefix(rel, "spaces/")]
	}
	dir := ac.StatePath("sequences", "0123456789abcdef")
	files := map[string]string{
		"intent.json": `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "alice", "at": "2026-12-20T10:00:00Z", "pairs": [["` + from + `", "` + to + `"]],
			"parts": [{"store": "` + key(to) + `", "before": "", "state": "landed", "version": ""}, {"store": "` + key(from) + `", "before": "", "state": "left", "version": ""}]}`,
		"part-1.json": `{"store": "` + key(to) + `", "user": "alice", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "` + to + `", "text": "x\n", "durable": false, "mayFail": false}], "expect": [{"rel": "` + to + `", "sha256": ""}], "also": null}`,
		"part-2.json": `{"store": "` + key(from) + `", "user": "alice", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "` + from + `", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`,
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// The admin dana, in main but not dev, is shown main's file of an open
// move and dev's key with its file counted, never named; alice, in dev
// but no admin, is refused, nothing listed.
func TestOpenSequencesSeenNarrowsToReadStores(t *testing.T) {
	ac := placeSpacedAccess(t)
	openSequencesWrite(t, ac, "dev/secret.md", "main/plan.md")
	open, err := ac.OpenSequencesSeen(AsUser("dana"))
	if err != nil || len(open) != 1 || len(open[0].Parts) != 2 {
		t.Fatalf("%+v, %v, want the one move", open, err)
	}
	main, dev := open[0].Parts[0], open[0].Parts[1]
	if main.Store != "main" || !slices.Equal(main.Rels, []string{"main/plan.md"}) || main.Unseen != 0 {
		t.Errorf("main's part %+v, want main/plan.md named", main)
	}
	if dev.Store != "dev" || dev.Rels != nil || dev.Unseen != 1 || dev.State != "left" {
		t.Errorf("dev's part %+v, want its key, its file counted, not named", dev)
	}
	if open, err := ac.OpenSequencesSeen(AsUser("alice")); err == nil || open != nil {
		t.Errorf("%+v, %v: a user who isn't an admin shown the open sequences", open, err)
	}
}

// In the one store "", which the admin dana reads (its home), alice's
// private page is counted, never named: each file is asked too, not
// only its store.
func TestOpenSequencesSeenAsksEachFile(t *testing.T) {
	ac := membersWiki(t)
	openSequencesWrite(t, ac, "spaces/~/alice/diary.md", "plan.md")
	open, err := ac.OpenSequencesSeen(AsUser("dana"))
	if err != nil || len(open) != 1 || len(open[0].Parts) != 2 {
		t.Fatalf("%+v, %v, want the one move", open, err)
	}
	gain, loss := open[0].Parts[0], open[0].Parts[1]
	if gain.Store != "" || !slices.Equal(gain.Rels, []string{"plan.md"}) || loss.Store != "" || loss.Rels != nil || loss.Unseen != 1 {
		t.Errorf("%+v, %+v, want plan.md named, alice's diary counted", gain, loss)
	}
}
