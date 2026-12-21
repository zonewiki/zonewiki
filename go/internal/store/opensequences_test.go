package store

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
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

// openSequenceWrite: an intent id in .zone/sequences of two parts,
// dev's gain and main's gain (openSequencesStuckParts), in the states
// given; its folder.
func openSequenceWrite(t *testing.T, st *Store, id string, states [2]string) string {
	t.Helper()
	dir := filepath.Join(st.StatePath(sequencesFolder), id)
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
	return dir
}

// A part pending behind a gain left, or behind a part of a state not
// known, is Kept: the start stops its walk before it, so it waits for an
// admin; such an intent is Stuck, one with a part pending alone isn't.
func TestOpenSequencesKeptBehindAStop(t *testing.T) {
	st, _, _, _ := routedStore(t)
	for id, states := range map[string][2]string{"aaaaaaaaaaaaaaaa": {partLeft, partPending}, "bbbbbbbbbbbbbbbb": {"weird", partPending}, "cccccccccccccccc": {partLanded, partPending}} {
		openSequenceWrite(t, st, id, states)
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

// A part is Placed landed or written, not pending or left; Pending
// where the start may still land it: pending and not Kept.
func TestOpenSequencesPartPlacedAndPending(t *testing.T) {
	for _, c := range []struct {
		p               OpenPart
		placed, pending bool
	}{
		{OpenPart{State: partLanded}, true, false},
		{OpenPart{State: partWritten}, true, false},
		{OpenPart{State: partPending}, false, true},
		{OpenPart{State: partPending, Kept: true}, false, false},
		{OpenPart{State: partLeft}, false, false},
		{OpenPart{State: "weird"}, false, false},
	} {
		if c.p.Placed() != c.placed || c.p.Pending() != c.pending {
			t.Errorf("%+v: Placed %v, Pending %v, want %v, %v", c.p, c.p.Placed(), c.p.Pending(), c.placed, c.pending)
		}
	}
}

// openSequenceBack: the Back of the open sequence id as listed.
func openSequenceBack(t *testing.T, st *Store, id string) []string {
	t.Helper()
	open, err := st.OpenSequences()
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range open {
		if o.ID == id {
			return o.Back
		}
	}
	t.Fatalf("%s not listed in %+v", id, open)
	return nil
}

// GiveBack notes ids as given back (each once) or no longer, leaving
// the others noted; an id that isn't an open sequence's (none, a path,
// one landing now, one not there) is refused with nothing noted, and so
// is an intent that can't be written.
func TestOpenSequencesGiveBack(t *testing.T) {
	st, _, _, _ := routedStore(t)
	id := "aaaaaaaaaaaaaaaa"
	dir := openSequenceWrite(t, st, id, [2]string{partLanded, partLeft})
	if err := st.GiveBack(id, []string{"t1", "t2"}, true); err != nil {
		t.Fatal(err)
	}
	if err := st.GiveBack(id, []string{"t2"}, true); err != nil {
		t.Fatal(err)
	}
	if back := openSequenceBack(t, st, id); !slices.Equal(back, []string{"t1", "t2"}) {
		t.Fatalf("%v, want t1 and t2, each once", back)
	}
	if err := st.GiveBack(id, []string{"t1"}, false); err != nil {
		t.Fatal(err)
	}
	if back := openSequenceBack(t, st, id); !slices.Equal(back, []string{"t2"}) {
		t.Fatalf("%v, want t2 alone", back)
	}
	for _, bad := range []string{"", "../" + id, "bbbbbbbbbbbbbbbb"} {
		if err := st.GiveBack(bad, []string{"t3"}, true); err == nil {
			t.Errorf("%q: no error", bad)
		}
	}
	st.sequenceLanding(id, true)
	if err := st.GiveBack(id, []string{"t3"}, true); err == nil || !strings.Contains(err.Error(), "isn't an open one") {
		t.Errorf("one landing now: %v", err)
	}
	st.sequenceLanding(id, false)
	if os.Geteuid() != 0 {
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		err := st.GiveBack(id, []string{"t3"}, true)
		os.Chmod(dir, 0o700)
		if err == nil || !strings.Contains(err.Error(), "can't be written") {
			t.Errorf("an intent that can't be written: %v", err)
		}
	}
	if back := openSequenceBack(t, st, id); !slices.Equal(back, []string{"t2"}) {
		t.Errorf("%v, want t2 alone after the refusals", back)
	}
}

// CloseGivenBack removes an intent whose parts are each in place or
// left; it keeps, with an error, one with a part pending, one that
// can't be read, and one landing now, and refuses an id that isn't one.
func TestOpenSequencesCloseGivenBack(t *testing.T) {
	st, _, _, _ := routedStore(t)
	closed := openSequenceWrite(t, st, "aaaaaaaaaaaaaaaa", [2]string{partLanded, partLeft})
	written := openSequenceWrite(t, st, "bbbbbbbbbbbbbbbb", [2]string{partWritten, partLanded})
	pending := openSequenceWrite(t, st, "cccccccccccccccc", [2]string{partLanded, partPending})
	live := openSequenceWrite(t, st, "dddddddddddddddd", [2]string{partLanded, partLeft})
	bad := openSequenceWrite(t, st, "eeeeeeeeeeeeeeee", [2]string{partLanded, partLeft})
	if err := os.WriteFile(filepath.Join(bad, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{closed, written} {
		if err := st.CloseGivenBack(filepath.Base(dir)); err != nil {
			t.Errorf("%s: %v", dir, err)
		}
		if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: %v, want it removed", dir, err)
		}
	}
	if err := st.CloseGivenBack(filepath.Base(pending)); err == nil || !strings.Contains(err.Error(), "still to land") {
		t.Errorf("a part pending: %v", err)
	}
	if err := st.CloseGivenBack(filepath.Base(bad)); err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Errorf("an intent that can't be read: %v", err)
	}
	st.sequenceLanding(filepath.Base(live), true)
	if err := st.CloseGivenBack(filepath.Base(live)); err == nil {
		t.Error("one landing now: no error")
	}
	st.sequenceLanding(filepath.Base(live), false)
	for _, dir := range []string{pending, bad, live} {
		if _, err := os.Stat(filepath.Join(dir, "intent.json")); err != nil {
			t.Errorf("%s: %v, want it kept", dir, err)
		}
	}
	for _, id := range []string{"", "x/" + filepath.Base(live), "ffffffffffffffff"} {
		if err := st.CloseGivenBack(id); err == nil {
			t.Errorf("%q: no error", id)
		}
	}
}

// SequencePending: whether an open sequence has a part pending in the
// store asked (not one landed or left, not another store's); none
// without the folder, a folder without intent.json none; an intent that
// can't be read, or a folder that can't be listed, an error, never
// none.
func TestOpenSequencesSequencePending(t *testing.T) {
	st, _, _, _ := routedStore(t)
	pendingIn := func(key string) (bool, error) { return st.SequencePending(storage.StoreKey(key)) }
	if p, err := pendingIn("main"); p || err != nil {
		t.Fatalf("%v, %v, want none without the folder", p, err)
	}
	openSequenceWrite(t, st, "aaaaaaaaaaaaaaaa", [2]string{partLeft, partLanded})
	openSequenceWrite(t, st, "bbbbbbbbbbbbbbbb", [2]string{partLanded, partPending})
	if err := os.Mkdir(filepath.Join(st.StatePath(sequencesFolder), "cccccccccccccccc"), 0o700); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]bool{"main": true, "dev": false, "other": false} {
		if p, err := pendingIn(key); p != want || err != nil {
			t.Errorf("%s: %v, %v, want %v", key, p, err, want)
		}
	}
	bad := openSequenceWrite(t, st, "0000000000000000", [2]string{partLanded, partLanded})
	if err := os.WriteFile(filepath.Join(bad, "intent.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := pendingIn("dev"); p || err == nil || !strings.Contains(err.Error(), "can't be read") {
		t.Errorf("%v, %v, want the unreadable intent's error", p, err)
	}
	top := st.StatePath(sequencesFolder)
	if err := os.Rename(top, top+".aside"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(top, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if p, err := pendingIn("main"); p || err == nil || !strings.Contains(err.Error(), "can't be listed") {
		t.Errorf("%v, %v, want the listing's error", p, err)
	}
}
