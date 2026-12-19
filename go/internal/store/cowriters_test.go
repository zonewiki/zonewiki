package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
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
// them, Zonewiki's own landing names every writer, and the drafts of
// several files are named once each, in order.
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
	two := [][2]string{{"a.md", "bob"}, {"a.md", "alice"}}
	var cases []coWritersCase
	for _, kind := range kinds {
		switch kind {
		case "also":
			cases = append(cases,
				coWritersCase{"also", two, also("alice", "a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"one writer", [][2]string{{"a.md", "alice"}}, also("alice", "a.md"), nil},
				coWritersCase{"another's alone", [][2]string{{"a.md", "bob"}}, also("alice", "a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"the author first", [][2]string{{"a.md", "alice"}, {"a.md", "bob"}}, also("alice", "a.md"), []string{"bob <bob@zone>"}},
				coWritersCase{"a visitor", [][2]string{{"a.md", Visitor}, {"a.md", "alice"}}, also("alice", "a.md"), []string{"anonymous <anonymous@zone>"}},
				coWritersCase{"a visitor's own", [][2]string{{"a.md", "alice"}, {"a.md", Visitor}}, also(Visitor, "a.md"), []string{"alice <alice@zone>"}},
				coWritersCase{"Zonewiki's", two, also("", "a.md"), []string{"bob <bob@zone>", "alice <alice@zone>"}},
				coWritersCase{"two files", [][2]string{{"a.md", "bob"}, {"b.md", "carol"}, {"b.md", "bob"}, {"a.md", "alice"}},
					also("alice", "a.md", "b.md"), []string{"bob <bob@zone>", "carol <carol@zone>"}})
		case "writes":
			writes := func(*Store) Landing {
				return Landing{User: "alice", Message: "Save", Writes: []storage.Write{{Rel: "a.md", Text: &text}}}
			}
			cases = append(cases, coWritersCase{"writes", two, writes, []string{"bob <bob@zone>"}},
				coWritersCase{"no draft", nil, writes, nil})
		case "paths":
			cases = append(cases, coWritersCase{"paths", two, func(st *Store) Landing {
				return Landing{User: "alice", Message: "Save", Paths: []string{filepath.Join(st.Cfg.Data, "a.md")}}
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
			if err := storage.History(st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})).Log(ctx,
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
	coWritersLanded(t, func(t *testing.T) *Store {
		st := gitStoreRepo(t)
		st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
		return st
	}, coWritersCases("also", "writes", "paths"))
}
