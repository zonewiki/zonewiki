package store

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// The open sequences listed: none before any; none while one lands (its
// intent is not left open); after a failed upload's move, its intent
// with dev's gain landed and main's loss left, each part's files once;
// a folder without intent.json not listed; an intent that can't be read
// listed by its id alone; .zone/sequences a file: an error, never none.
func TestOpenSequencesListed(t *testing.T) {
	st, _, _, _ := routedStore(t)
	if open, err := st.OpenSequences(); err != nil || open != nil {
		t.Fatalf("%v, %v, want none before any sequence", open, err)
	}
	var during []OpenSequence
	_, err := sequenceIntentUploadMove(t, st, func(step Step, _ Landing) error {
		var err error
		during, err = st.OpenSequences()
		return err
	})
	if err == nil || during != nil {
		t.Fatalf("%v, %v: want the stop's error, none listed while it lands", during, err)
	}
	open, err := st.OpenSequences()
	if err != nil || len(open) != 1 {
		t.Fatalf("%+v, %v, want the one left", open, err)
	}
	o := open[0]
	want := []OpenPart{{Store: "dev", State: partLanded, Rels: []string{"dev/_uploads/p.png"}}, {Store: "main", State: partLeft, Rels: []string{"main/_uploads/p.png"}}}
	if o.Kind != SequenceMove || o.At == "" || o.Unreadable || !o.Left() || !slices.EqualFunc(o.Parts, want, func(a, b OpenPart) bool {
		return a.Store == b.Store && a.State == b.State && slices.Equal(a.Rels, b.Rels)
	}) {
		t.Errorf("%+v, want a move, dev landed, main left", o)
	}
	top := st.StatePath(sequencesFolder)
	if err := os.Mkdir(filepath.Join(top, "0000000000000000"), 0o700); err != nil {
		t.Fatal(err)
	}
	bad := filepath.Join(top, "ffffffffffffffff")
	if err := os.Mkdir(bad, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bad, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	open, err = st.OpenSequences()
	if err != nil || len(open) != 2 || open[0].ID != o.ID || open[1].ID != "ffffffffffffffff" || !open[1].Unreadable || open[1].Parts != nil {
		t.Errorf("%+v, %v, want the left one, then the unreadable one by its id", open, err)
	}
	if err := os.Rename(top, top+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if open, err := st.OpenSequences(); err == nil || open != nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("%v, %v, want the listing's error", open, err)
	}
}

// openSequencesStuckParts: the part files of an intent of two parts,
// dev's gain and main's gain, as part-1.json and part-2.json.
var openSequencesStuckParts = map[string]string{
	"part-1.json": `{"store": "dev", "user": "bob", "email": "", "message": "Tag", "quiet": false, "writes": [{"rel": "dev/a.md", "text": "a\n", "durable": false, "mayFail": false}], "expect": [], "also": null}`,
	"part-2.json": `{"store": "main", "user": "bob", "email": "", "message": "Tag", "quiet": false, "writes": [{"rel": "main/b.md", "text": "b\n", "durable": false, "mayFail": false}], "expect": [], "also": null}`,
}

// A part pending behind a gain left, or behind a part of a state not
// known, is Kept: the start stops its walk before it, so it waits for an
// admin; such an intent is Stuck, one with a part pending alone isn't.
func TestOpenSequencesKeptBehindAStop(t *testing.T) {
	st, _, _, _ := routedStore(t)
	top := st.StatePath(sequencesFolder)
	for id, states := range map[string][2]string{"aaaaaaaaaaaaaaaa": {partLeft, partPending}, "bbbbbbbbbbbbbbbb": {"weird", partPending}, "cccccccccccccccc": {partLanded, partPending}} {
		dir := filepath.Join(top, id)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		files := map[string]string{"intent.json": `{"format": 1, "id": "` + id + `", "kind": "tag", "user": "bob", "at": "2026-12-20T10:00:00Z", "pairs": null,
			"parts": [{"store": "dev", "before": "", "state": "` + states[0] + `", "version": ""}, {"store": "main", "before": "", "state": "` + states[1] + `", "version": ""}]}`}
		for name, text := range openSequencesStuckParts {
			files[name] = text
		}
		for name, text := range files {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	open, err := st.OpenSequences()
	if err != nil || len(open) != 3 {
		t.Fatalf("%+v, %v, want three", open, err)
	}
	for i, want := range []bool{true, true, false} {
		if o := open[i]; o.Parts[1].Kept != want || o.Stuck() != want || o.Parts[0].Kept {
			t.Errorf("%s: %+v, Stuck %v, want main Kept and Stuck %v", o.ID, o.Parts, o.Stuck(), want)
		}
	}
}
