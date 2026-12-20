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
