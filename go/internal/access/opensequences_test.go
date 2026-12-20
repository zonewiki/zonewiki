package access

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// openSequencesWrite: an intent left in ac's .zone/sequences: dev's
// secret moved to main, main's gain landed, dev's loss left.
func openSequencesWrite(t *testing.T, ac *Access) {
	t.Helper()
	dir := ac.StatePath("sequences", "0123456789abcdef")
	files := map[string]string{
		"intent.json": `{"format": 1, "id": "0123456789abcdef", "kind": "move", "user": "alice", "at": "2026-12-20T10:00:00Z", "pairs": [["dev/secret.md", "main/plan.md"]],
			"parts": [{"store": "main", "before": "", "state": "landed", "version": ""}, {"store": "dev", "before": "", "state": "left", "version": ""}]}`,
		"part-1.json": `{"store": "main", "user": "alice", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "main/plan.md", "text": "x\n", "durable": false, "mayFail": false}], "expect": [{"rel": "main/plan.md", "sha256": ""}], "also": null}`,
		"part-2.json": `{"store": "dev", "user": "alice", "email": "", "message": "Move", "quiet": false, "writes": [{"rel": "dev/secret.md", "text": null, "durable": false, "mayFail": false}], "expect": [], "also": null}`,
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
	openSequencesWrite(t, ac)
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
