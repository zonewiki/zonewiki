package store

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
)

// coWritersCase: drafts written in turn (rel -> its writers, in order),
// then the landing made of their paths (land), and the co-writers its
// version must name.
type coWritersCase struct {
	name   string
	drafts [][2]string // rel, writer: each a draft's write, in order
	land   func(st *Store) Landing
	want   []string // the Co-authored-by lines' values
}

// coWritersCases: the version of a draft that bob and then alice wrote
// names bob beside alice, the author, however it is landed (kinds:
// "also", "writes", "paths"); the author is never a co-writer, a draft
// of one writer names none, a visitor is named as the history names
// them, Zonewiki's own landing names every writer, the drafts of
// several files are named once each, in order, and a writer no user
// could be called (a newline that would forge a trailer) is not named.
func coWritersCases(kinds ...string) []coWritersCase {
	text := "# New\n"
	also := func(user string, rels ...string) func(st *Store) Landing {
		return func(st *Store) Landing {
			l := Landing{User: user, Message: "Save"}
			for _, rel := range rels {
				l.Also = append(l.Also, filepath.Join(st.Cfg.Data, rel))
			}
			return l
		}
	}
	two := [][2]string{{"main/a.md", "bob"}, {"main/a.md", "alice"}}
	var cases []coWritersCase
	for _, kind := range kinds {
		switch kind {
		case "also":
			cases = append(cases,
				coWritersCase{"also", two, also("alice", "main/a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"one writer", [][2]string{{"main/a.md", "alice"}}, also("alice", "main/a.md"), nil},
				coWritersCase{"another's alone", [][2]string{{"main/a.md", "bob"}}, also("alice", "main/a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"the author first", [][2]string{{"main/a.md", "alice"}, {"main/a.md", "bob"}}, also("alice", "main/a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"a visitor", [][2]string{{"main/a.md", Visitor}, {"main/a.md", "alice"}}, also("alice", "main/a.md"), []string{"anonymous <anonymous@zone>"}},
				coWritersCase{"a visitor's own", [][2]string{{"main/a.md", "alice"}, {"main/a.md", Visitor}}, also(Visitor, "main/a.md"), []string{"alice <alice@zone>"}},
				coWritersCase{"a forged name", [][2]string{{"main/a.md", "x <x@zone>\nCo-authored-by: eve"}, {"main/a.md", "bob"}, {"main/a.md", "alice"}},
					also("alice", "main/a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"Zonewiki's", two, also("", "main/a.md"), []string{"bob <bob@zone>", "alice <alice@zone>"}},
				coWritersCase{"two files", [][2]string{{"main/a.md", "bob"}, {"main/b.md", "carol"}, {"main/b.md", "bob"}, {"main/a.md", "alice"}},
					also("alice", "main/a.md", "main/b.md"), []string{"bob <bob@zone>", "carol <carol@zone>"}})
		case "writes":
			writes := func(*Store) Landing {
				return Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}
			}
			cases = append(cases, coWritersCase{"writes", two, writes, []string{"bob <bob@zone>"}},
				coWritersCase{"no draft", nil, writes, nil})
		case "paths":
			cases = append(cases, coWritersCase{"paths", two, func(st *Store) Landing {
				return Landing{User: "alice", Message: "Save", Paths: []string{filepath.Join(st.Cfg.Data, "main/a.md")}}
			}, []string{"bob <bob@zone>"}})
		}
	}
	return cases
}

// coWritersLanded: each case on a store of its own (fresh), its version's
// message held to the co-writers it is to name.
func coWritersLanded(t *testing.T, fresh func(t *testing.T) *Store, cases []coWritersCase) {
	t.Helper()
	ctx := context.Background()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			st := fresh(t)
			for i, d := range c.drafts {
				text := "# Draft\n" + strings.Repeat("x\n", i)
				if _, err := st.LandWrites(ctx, Landing{User: d[1], Message: "Edit", Draft: true, Writes: []storage.Write{{Rel: d[0], Text: &text}}}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := st.LandWrites(ctx, c.land(st)); err != nil {
				t.Fatal(err)
			}
			want := "Save"
			for i, w := range c.want {
				want += map[bool]string{true: "\n\n", false: "\n"}[i == 0] + "Co-authored-by: " + w
			}
			var got []string
			if err := coWritersHistory(t, st).Log(ctx,
				storage.LogAsk{In: storage.Whole(), Max: 1}, func(c storage.Change) bool {
					got = append(got, strings.TrimSpace(c.Message))
					return true
				}); err != nil || len(got) != 1 || got[0] != want {
				t.Errorf("the version's message: %q, %v; want %q", got, err, want)
			}
		})
	}
}

// On git a draft's co-writers are named on the version that takes it in,
// by Also, Writes or Paths.
func TestLandNamesTheDraftsCoWriters(t *testing.T) {
	t.Parallel()
	coWritersLanded(t, func(t *testing.T) *Store {
		st := gitStoreRepo(t)
		st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
		return st
	}, coWritersCases("also", "writes", "paths"))
}

// coWritersHistory: the history of the store main/a.md is kept in, main/'s,
// or the whole wiki's where it is kept in one.
func coWritersHistory(t *testing.T, st *Store) storage.History {
	t.Helper()
	_, h, err := st.OpenPages(storage.NameRules{Page: func(string) bool { return true }}).HistoryAt("main/a.md")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// coWritersVersions: how many versions st's history holds.
func coWritersVersions(t *testing.T, st *Store) int {
	t.Helper()
	n := 0
	if err := coWritersHistory(t, st).Log(context.Background(),
		storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true }); err != nil {
		t.Fatal(err)
	}
	return n
}

// On git a noted draft whose file can't be read refuses the landing
// that writes over it: who wrote it can't be told, so no version is
// made (never one without its co-writers).
func TestLandRefusesWhereADraftCantBeRead(t *testing.T) {
	t.Parallel()
	if os.Geteuid() == 0 {
		t.Skip("root reads a file of mode 0")
	}
	ctx := context.Background()
	st := gitStoreRepo(t)
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	text := "# Draft\n"
	for _, user := range []string{"bob", "alice"} {
		if _, err := st.LandWrites(ctx, Landing{User: user, Message: "Edit", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(st.Cfg.Data, "main/a.md")
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
	before := coWritersVersions(t, st)
	saved := "# Saved\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "main/a.md", Text: &saved}}}); err == nil {
		t.Error("landed over a draft that can't be read; want refused")
	}
	if after := coWritersVersions(t, st); after != before {
		t.Errorf("versions: %d after, %d before; want none made", after, before)
	}
}

// A version's message is never empty: git would read its first trailer
// (a co-writer's) as its subject. A landing without one is refused,
// nothing written; a draft, which makes no version, needs none.
func TestLandRefusesAnEmptyMessage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := gitStoreRepo(t)
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	text := "# Draft\n"
	if _, err := st.LandWrites(ctx, Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	before := coWritersVersions(t, st)
	for _, message := range []string{"", " \n"} {
		saved := "# Saved\n"
		if _, err := st.LandWrites(ctx, Landing{User: "alice", Message: commitwords.Subject(message), Writes: []storage.Write{{Rel: "main/a.md", Text: &saved}}}); err == nil {
			t.Errorf("landed with the message %q; want refused", message)
		}
	}
	if after := coWritersVersions(t, st); after != before {
		t.Errorf("versions: %d after, %d before; want none made", after, before)
	}
}

// A folder in the place of a noted draft's file (unreadable to root
// too): who wrote it can't be told, so Draft and ForgettingDraft say an
// error and a landing that commits it is refused, no version made; the
// listing of the uncommitted files still lists it, with no writer,
// beside the others.
func TestLandRefusesWhereADraftIsAFolder(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	st := gitStoreRepo(t)
	h := coWritersHistory(t, st)
	text, draft := "# A\n", "# Draft\n"
	if _, err := st.LandWrites(ctx, Landing{User: "alice", Message: "Add", Writes: []storage.Write{{Rel: "main/a.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.LandWrites(ctx, Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "main/a.md", Text: &draft}}}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Cfg.Data, "main/a.md")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(st.Cfg.Data, "main/b.md"), []byte("# B\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d, err := st.Draft("main/a.md"); err == nil {
		t.Errorf("Draft of a folder: %+v; want an error", d)
	}
	if d, err := st.ForgettingDraft("main/a.md"); err == nil {
		t.Errorf("ForgettingDraft of a folder: %+v; want an error", d)
	}
	before := coWritersVersions(t, st)
	_, err := st.LandWrites(ctx, Landing{User: "alice", Message: "Save", Also: []string{path}})
	if err == nil || !strings.Contains(err.Error(), "co-writers can't be named") {
		t.Errorf("landed over a folder at a noted draft: %v; want refused as its writers can't be read", err)
	}
	if after := coWritersVersions(t, st); after != before {
		t.Errorf("versions: %d after, %d before; want none made", after, before)
	}
	got, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
	var rels []string
	for _, u := range got {
		if len(u.Writers) > 0 {
			t.Errorf("%s listed with writers %q; want none told", u.Rel, u.Writers)
		}
		rels = append(rels, u.Rel)
	}
	if err != nil || !slices.Contains(rels, "main/a.md") || !slices.Contains(rels, "main/b.md") {
		t.Errorf("Unversioned: %q, %v; want a.md and b.md listed", rels, err)
	}
}
