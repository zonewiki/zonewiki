package pages

import (
	"context"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/refusal"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// undoVersionsAnswer: what an undo of the changes texts names answers
// user, as its door asks it (UndoVersions, then UndoAsked): its kind and
// its words, each of keys in them read as "KEY".
func undoVersionsAnswer(pg *Pages, user access.Asker, texts []string, keys ...string) (refusal.Refusal, string) {
	versions, err := pg.UndoVersions(texts)
	if err == nil {
		_, err = pg.UndoAsked(user, versions)
	}
	re, ok := refusal.RefusalOf(err)
	if !ok {
		return -1, ""
	}
	text := re.Text()
	for _, key := range keys {
		text = strings.ReplaceAll(text, "@"+key, "@KEY")
	}
	return re.Kind, text
}

// An undo refuses before it reads anything where the wiki keeps no
// history, where it names no change or more than UndoMost, and where a
// text is no version of form D (as no change); a change of a store that
// isn't the wiki's is no change either, as the change is judged.
func TestUndoVersionsRefusesBeforeAnyIsRead(t *testing.T) {
	t.Parallel()
	pg := testPages(t, map[string]string{"main/a": "# A\n"})
	if _, err := pg.UndoVersions([]string{"abc1234"}); err == nil || err.Error() != MsgPageNoHistory.With().String() {
		t.Errorf("no history: %v; want %q", err, MsgPageNoHistory.With())
	}
	pg.Cfg.Caps.History = true
	for _, texts := range [][]string{nil, make([]string, UndoMost+1)} {
		if _, err := pg.UndoVersions(texts); err == nil || err.Error() != MsgUndoHowMany.With(UndoMost).String() {
			t.Errorf("%d changes: %v; want %q", len(texts), err, MsgUndoHowMany.With(UndoMost))
		}
	}
	for _, text := range []string{"abc 1234", "abc1234@", "abc1234@o,ps", "abc@1234@ops"} {
		_, err := pg.UndoVersions([]string{text})
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedNotFound || err.Error() != msgUndoNoChange.With(text).String() {
			t.Errorf("%q: %v; want no change", text, err)
		}
	}
	for _, text := range []string{"abc1234@ops", " ABC1234@ops "} { // a store not the wiki's: no change, as the change is judged
		if kind, said := undoVersionsAnswer(pg, access.AsUser("alice"), []string{text}); kind != refusal.RefusedNotFound || said != msgUndoNoChange.With("abc1234@ops").String() {
			t.Errorf("%q: %v %q; want no change", text, kind, said)
		}
	}
}

// On two roots a bare id names no store: refused with "add the space",
// naming none, before any store is asked.
func TestUndoVersionsAsksABareIDForItsSpace(t *testing.T) {
	pg, mainHead, devHead := historyByRelPages(t)
	for _, text := range []string{mainHead, devHead[:7], "0000000"} {
		_, err := pg.UndoVersions([]string{text})
		re, ok := refusal.RefusalOf(err)
		if !ok || re.Kind != refusal.RefusedNotFound || err.Error() != msgUndoAddSpace.With(text).String() {
			t.Errorf("%q: %v; want %q", text, err, msgUndoAddSpace.With(text))
		} else if strings.Contains(err.Error(), "main") || strings.Contains(err.Error(), "dev") {
			t.Errorf("%q: %q names a space", text, err)
		}
	}
}

// A change a store of the wiki hasn't answers exactly as one of a store
// that isn't the wiki's, whichever change of the reader's own it is
// paired with: never as reaching a second space, which would tell that
// the store is there. Every change is judged first (UndoAsk.take), as one
// the reader can't see is, so this holds for an unseen one too (not built
// here: on two roots who sees a file is still read by the wiki kept whole,
// where dev's and main's files are the main space's alike).
func TestUndoVersionsAnswersAnAbsentChangeAsAnUnknownStore(t *testing.T) {
	pg, mainHead, _ := historyByRelPages(t)
	alice := access.AsUser("alice")
	text := "# A\nmore\n"
	if _, err := pg.LandWrites(context.Background(), store.Landing{User: "alice", Message: "Edit a", Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	edit := historyByRelHead(t, pg, "main") // alice's, refused only as too old: on two roots no list has it yet (R5)
	for _, own := range []string{mainHead + "@main", edit[:7] + "@main", edit + "@main"} {
		for _, pair := range [][2]string{{"0000000@%s", own}, {own, "0000000@%s"}} {
			var kinds []refusal.Refusal
			var texts []string
			for _, key := range []string{"dev", "nosuch"} {
				asked := []string{strings.ReplaceAll(pair[0], "%s", key), strings.ReplaceAll(pair[1], "%s", key)}
				kind, text := undoVersionsAnswer(pg, alice, asked, key)
				kinds, texts = append(kinds, kind), append(texts, text)
			}
			if kinds[0] != kinds[1] || texts[0] != texts[1] || kinds[0] == -1 {
				t.Errorf("%q: dev answers %v %q, a store not the wiki's %v %q; want alike, refused", pair, kinds[0], texts[0], kinds[1], texts[1])
			}
		}
	}
}

// Changes' undo_refused names each change asked by a token its door reads
// back: a whole id cut to its first 12 (with its store where it has
// one), a typed prefix kept whole and lower-cased, a text that is no
// version trimmed and cut to 12 runes; at most one past what an undo
// takes.
func TestUndoRefusedNamesCutEachAsked(t *testing.T) {
	whole := strings.Repeat("0123456789", 4)
	for text, want := range map[string]string{
		whole:                           whole[:12],
		" " + whole + "@dev ":           whole[:12] + "@dev",
		"ABCDEF0123456789ab":            "abcdef0123456789ab",
		"  wäre eine Änderung gewesen ": "wäre eine Än",
	} {
		if got := UndoRefusedNames([]string{text}); len(got) != 1 || got[0] != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	many := make([]string, UndoMost+2)
	for i := range many {
		many[i] = whole
	}
	if got := UndoRefusedNames(many); len(got) != UndoMost+1 {
		t.Errorf("%d asked: %d named, want %d", len(many), len(got), UndoMost+1)
	}
}
