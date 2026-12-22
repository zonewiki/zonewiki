//go:build sqlitestore

package sqlitestore

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/storage"
	"zonewiki/internal/storage/storagetest"
)

// eraseDump: every row of the store but its blobs' bytes, in a line each.
func eraseDump(t *testing.T, s *Store) (lines []string) {
	t.Helper()
	for _, q := range []string{
		"SELECT 'e ' || rel || ' ' || blob || ' ' || stamp || ' ' || coalesce(landed, '-') || ' ' || coalesce(writer, '-') FROM entries ORDER BY rel",
		"SELECT 'v ' || id || ' ' || at || ' ' || author || '|' || email || '|' || message || '|' || coalesce(author_at, '-') FROM versions ORDER BY id",
		"SELECT 'c ' || version || ' ' || rel || ' ' || how || ' ' || coalesce(blob, '-') || ' ' || coalesce(before, '-') || ' ' || coalesce(from_rel, '-') FROM changes ORDER BY version, rel",
		"SELECT 'm ' || version || ' ' || old || ' ' || new FROM space_moves ORDER BY version",
		"SELECT 'b ' || id || ' ' || size FROM blobs ORDER BY id",
		"SELECT 'k ' || blob || ' ' || n FROM chunks ORDER BY blob, n",
		"SELECT 's ' || value FROM meta WHERE key = 'stamp'",
	} {
		rows, err := s.write.Query(q)
		if err != nil {
			t.Fatal(q, err)
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			lines = append(lines, line)
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return lines
}

// eraseChanges: the changes of the store, "version rel how<from", in order.
func eraseChanges(t *testing.T, s *Store) string {
	t.Helper()
	return sqliteAsk[string](t, s.write, "SELECT coalesce(group_concat(c, ', '), '') FROM (SELECT version || ' ' || rel || ' ' || how || coalesce('<' || from_rel, '') AS c FROM changes ORDER BY version, rel)")
}

// eraseLand: l landed, as alice.
func eraseLand(t *testing.T, s *Store, l storage.Landing) storage.Version {
	t.Helper()
	if l.User = "alice"; l.Message == "" {
		l.Message = "Edit"
	}
	d, err := s.Land(context.Background(), l)
	if err != nil {
		t.Fatal(err)
	}
	return d.Version
}

// eraseText: text put at rel.
func eraseText(rel, text string) storage.Write { return storage.Write{Rel: rel, Text: &text} }

// eraseUnmoved: the deletion of the space at key that never moved.
func eraseUnmoved(t *testing.T, s *Store, key storage.StoreKey) storage.SpaceErasure {
	t.Helper()
	head, err := s.Head(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return storage.SpaceErasure{Key: key, Head: head, Said: "Said", Stretches: []storage.SpaceStretch{{Key: key}}}
}

// eraseReads: what rel reads as in v, "-" where it isn't there.
func eraseReads(t *testing.T, s *Store, v storage.Version, rel string) string {
	t.Helper()
	text, err := s.TextAt(context.Background(), v, rel)
	if errors.Is(err, storage.ErrNotExist) {
		return "-"
	} else if err != nil {
		t.Fatal(err)
	}
	return text
}

// A page moved in is removed at its old name, one moved out is new where
// it went, a space whose name only begins alike is left; versions that
// held nothing else are blank and not in the log, those that keep another
// space's changes say Said alone, by whom and when they did, and the
// database opens again. Erased twice, the second changes nothing.
func TestEraseSpaceKeepsTheOtherSpacesRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, path := sqliteOpenFresh(t, Options{})
	big := strings.Repeat("x", 2*chunkSize+1)
	eraseLand(t, s, storage.Landing{Message: "Both\n\nSource: a letter", Writes: []storage.Write{eraseText("dev/a.md", "A"), eraseText("main/in.md", "In"), eraseText("dev2/z.md", "Z")}})
	eraseLand(t, s, storage.Landing{Message: "Secret", Writes: []storage.Write{eraseText("dev/a.md", "A2"), eraseText("dev/big.md", big)}})
	eraseLand(t, s, storage.Landing{Message: "In", Writes: []storage.Write{{Rel: "dev/in.md", From: "main/in.md"}}})
	eraseLand(t, s, storage.Landing{Message: "Out", Writes: []storage.Write{{Rel: "main/a.md", From: "dev/a.md"}}})
	eraseLand(t, s, storage.Landing{Message: "Secret", Writes: []storage.Write{{Rel: "dev/in.md"}}})
	old, new := "draft one", "draft two"
	for _, text := range []*string{&old, &new} {
		if _, err := s.Land(ctx, storage.Landing{User: "bob", Draft: true, Writes: []storage.Write{{Rel: "dev/d.md", Text: text}}}); err != nil {
			t.Fatal(err)
		}
	}
	was, err := s.Stamp(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.EraseSpace(ctx, eraseUnmoved(t, s, "dev")); err != nil {
		t.Fatal(err)
	}
	if now, err := s.Stamp(ctx); err != nil || now == was {
		t.Errorf("the history's stamp %v, %v: as before", now, err)
	}
	if got, want := eraseChanges(t, s), "1 dev2/z.md 1, 1 main/in.md 1, 3 main/in.md 3, 4 main/a.md 1"; got != want {
		t.Errorf("the changes %s\nwant        %s", got, want)
	}
	if got := sqliteAsk[string](t, s.write, "SELECT group_concat(rel) FROM (SELECT rel FROM entries ORDER BY rel)"); got != "dev2/z.md,main/a.md" {
		t.Errorf("the entries %s", got)
	}
	if n := sqliteAsk[int](t, s.write, "SELECT (SELECT count(*) FROM blobs) * 100 + (SELECT count(*) FROM chunks)"); n != 300 {
		t.Errorf("blobs and chunks %d, want the texts Z, In and A2 alone (300)", n)
	}
	for _, c := range [][3]string{{"2", "main/in.md", "In"}, {"3", "main/in.md", "-"}, {"4", "main/a.md", "A2"}, {"2", "dev/a.md", "-"}, {"5", "dev2/z.md", "Z"}} {
		if got := eraseReads(t, s, storage.Version(c[0]), c[1]); got != c[2] {
			t.Errorf("%s in %s reads %q, want %q", c[1], c[0], got, c[2])
		}
	}
	var gone []string
	if err := s.Deleted(ctx, storage.DeletedAsk{In: storage.Whole(), Texts: true}, func(r storage.Removal) bool {
		gone = append(gone, string(r.Version)+" "+r.Rel+">"+r.To+" "+r.Text)
		return true
	}); err != nil || !slices.Equal(gone, []string{"3 main/in.md> In"}) {
		t.Errorf("the deleted %q, %v", gone, err)
	}
	var said []string
	if err := s.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(c storage.Change) bool {
		said = append(said, string(c.ID)+" "+c.Message)
		return true
	}); err != nil || !slices.Equal(said, []string{"4 Said", "3 Said", "1 Said"}) {
		t.Errorf("the log %q, %v", said, err)
	}
	if c, err := s.Change(ctx, "1"); err != nil || c.Author != "alice" || c.Message != "Said" || c.At.IsZero() {
		t.Errorf("the version 1: %+v, %v", c, err)
	}
	for _, v := range []storage.Version{"2", "5"} {
		if c, err := s.Change(ctx, v); err != nil || c.Author+c.Email+c.Message != "" || len(c.Files) != 0 {
			t.Errorf("the version %s: %+v, %v; want it blank", v, c, err)
		}
	}
	dump := eraseDump(t, s)
	if err := s.EraseSpace(ctx, eraseUnmoved(t, s, "dev")); err != nil {
		t.Fatal(err)
	}
	if again := eraseDump(t, s); !slices.Equal(again, dump) {
		t.Errorf("erased again:\n%s\nwas\n%s", strings.Join(again, "\n"), strings.Join(dump, "\n"))
	}
	s.Close()
	if s, err := Open(ctx, path, storagetest.Rules(), Options{}); err != nil {
		t.Errorf("doesn't open again: %v", err)
	} else {
		s.Close()
	}
}

// A page moved in is said removed once: not where the version has a file
// of its old name again, nor where another move from it stays.
func TestEraseSpaceSaysAMoveInOnce(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		rows, want string
	}{
		"moved in alone":     {"(2, 'dev/a.md', 4, 1, 1, 'main/a.md')", "1 main/a.md 1, 2 main/a.md 3"},
		"a new one there":    {"(2, 'dev/a.md', 4, 1, 1, 'main/a.md'), (2, 'main/a.md', 2, 1, 1, NULL)", "1 main/a.md 1, 2 main/a.md 2"},
		"moved in main too":  {"(2, 'dev/a.md', 4, 1, 1, 'main/a.md'), (2, 'main/b.md', 4, 1, 1, 'main/a.md')", "1 main/a.md 1, 2 main/b.md 4<main/a.md"},
		"moved in twice":     {"(2, 'dev/a.md', 4, 1, 1, 'main/a.md'), (2, 'dev/b.md', 4, 1, 1, 'main/a.md')", "1 main/a.md 1, 2 main/a.md 3"},
		"moved within alone": {"(2, 'dev/a.md', 4, 1, 1, 'dev/b.md')", "1 main/a.md 1"},
	} {
		s, _ := sqliteOpenFresh(t, Options{})
		eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("main/a.md", "A")}})
		for _, q := range []string{"INSERT INTO versions (at, author, email, message) VALUES (1, 'alice', '', 'Move')",
			"INSERT INTO changes (version, rel, how, blob, before, from_rel) VALUES " + c.rows} {
			if _, err := s.write.Exec(q); err != nil {
				t.Fatal(name, err)
			}
		}
		if err := s.EraseSpace(context.Background(), eraseUnmoved(t, s, "dev")); err != nil {
			t.Fatal(name, err)
		}
		if got := eraseChanges(t, s); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// erasePast: a space made private and shared again, dev, holding a.md;
// another at alice's dev since; and dev's deletion.
func erasePast(t *testing.T) (*Store, storage.SpaceErasure) {
	t.Helper()
	s, _ := sqliteOpenFresh(t, Options{})
	move := func(old, new storage.StoreKey) storage.SpaceBoundary {
		m := storage.SpaceMove{Old: old, New: new}
		return storage.SpaceBoundary{SpaceMove: m, Version: eraseLand(t, s, storage.Landing{Message: "Move", SpaceMove: &m,
			Writes: []storage.Write{{Rel: string(new) + "/a.md", From: string(old) + "/a.md"}}})}
	}
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("dev/a.md", "A")}})
	first := move("dev", "~/alice/dev")
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("~/alice/dev/a.md", "A2")}})
	second := move("~/alice/dev", "dev")
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("~/alice/dev/a.md", "Other")}})
	return s, storage.SpaceErasure{Key: "dev", Head: "5", Said: "Said", Passed: []storage.SpaceBoundary{second, first}, Stretches: []storage.SpaceStretch{
		{Key: "dev", After: "4"}, {Key: "~/alice/dev", After: "2", Before: "4"}, {Key: "dev", Before: "2"}}}
}

// A space's past goes at both keys with its boundaries, and the space
// made since at the key it left stays.
func TestEraseSpaceTakesItsPastAtBothKeys(t *testing.T) {
	t.Parallel()
	s, e := erasePast(t)
	if err := s.EraseSpace(context.Background(), e); err != nil {
		t.Fatal(err)
	}
	if got := eraseChanges(t, s); got != "5 ~/alice/dev/a.md 1" {
		t.Errorf("the changes %s", got)
	}
	spaceMovesWant(t, s)
	if n := sqliteAsk[int](t, s.write, "SELECT count(*) FROM versions v WHERE "+blankVersion); n != 4 {
		t.Errorf("%d blank versions, want 4", n)
	}
}

// The same erasure again takes nothing more, whatever was at its keys
// before the space or came elsewhere since it was read; the boundaries it
// deleted the first time don't stop it. Where something came at its key,
// past the refusal of whoever holds the erasure open, it is refused.
func TestEraseSpaceAgainTakesNothingMore(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := sqliteOpenFresh(t, Options{})
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("~/alice/dev/old.md", "Old"), eraseText("dev/a.md", "A")}})
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{{Rel: "~/alice/dev/old.md"}}})
	m := storage.SpaceMove{Old: "dev", New: "~/alice/dev"}
	v := eraseLand(t, s, storage.Landing{Message: "Move", SpaceMove: &m, Writes: []storage.Write{{Rel: "~/alice/dev/a.md", From: "dev/a.md"}}})
	e := storage.SpaceErasure{Key: "~/alice/dev", Head: v, Said: "Said", Passed: []storage.SpaceBoundary{{Version: v, SpaceMove: m}},
		Stretches: []storage.SpaceStretch{{Key: "~/alice/dev", After: v}, {Key: "dev", Before: v}}}
	if err := s.EraseSpace(ctx, e); err != nil {
		t.Fatal(err)
	}
	const old = "1 ~/alice/dev/old.md 1, 2 ~/alice/dev/old.md 3"
	if got := eraseChanges(t, s); got != old {
		t.Errorf("the changes %s, want %s", got, old)
	}
	was := eraseDump(t, s)
	if err := s.EraseSpace(ctx, e); err != nil {
		t.Fatal(err)
	}
	if now := eraseDump(t, s); !slices.Equal(now, was) {
		t.Errorf("again:\n%s\nwas\n%s", strings.Join(now, "\n"), strings.Join(was, "\n"))
	}
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("~/alice/dev2/new.md", "New")}})
	if err := s.EraseSpace(ctx, e); err != nil {
		t.Fatal(err)
	}
	if got := eraseChanges(t, s); got != old+", 4 ~/alice/dev2/new.md 1" {
		t.Errorf("a version since: the changes %s", got)
	}
	eraseLand(t, s, storage.Landing{Writes: []storage.Write{eraseText("~/alice/dev/new.md", "New")}})
	was = eraseDump(t, s)
	if err := s.EraseSpace(ctx, e); err == nil {
		t.Error("a page there since: not refused")
	}
	if now := eraseDump(t, s); !slices.Equal(now, was) {
		t.Errorf("a page there since: written\n%s", strings.Join(now, "\n"))
	}
}

// What isn't one space's past, or is no more, is refused with nothing
// written; so is a deletion that fails half way.
func TestEraseSpaceRefusesWithNothingWritten(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		bend  func(e *storage.SpaceErasure)
		first string // run on the database first
	}{
		"no message to say":           {bend: func(e *storage.SpaceErasure) { e.Said = "" }},
		"no version when it was read": {bend: func(e *storage.SpaceErasure) { e.Head = "" }},
		"a version not made yet":      {bend: func(e *storage.SpaceErasure) { e.Head = "6" }},
		"no version, and none passed": {bend: func(e *storage.SpaceErasure) {
			e.Head, e.Passed, e.Stretches = "", nil, []storage.SpaceStretch{{Key: "dev"}}
		}},
		"none passed, nothing there": {bend: func(e *storage.SpaceErasure) {
			e.Key, e.Head, e.Passed, e.Stretches = "ops", "", nil, []storage.SpaceStretch{{Key: "ops"}}
		}},
		"no stretch":                       {bend: func(e *storage.SpaceErasure) { e.Stretches, e.Passed = nil, nil }},
		"a stretch of no key":              {bend: func(e *storage.SpaceErasure) { e.Stretches[2].Key, e.Passed[1].Old = "", "" }},
		"no key":                           {bend: func(e *storage.SpaceErasure) { e.Stretches, e.Passed = []storage.SpaceStretch{{}}, nil }},
		"a stretch at another's key":       {bend: func(e *storage.SpaceErasure) { e.Stretches[1].Key = "ops" }},
		"a boundary short":                 {bend: func(e *storage.SpaceErasure) { e.Passed = e.Passed[:1] }},
		"a boundary that leaves":           {bend: func(e *storage.SpaceErasure) { e.Passed[0].Old, e.Passed[0].New = e.Passed[0].New, e.Passed[0].Old }},
		"a boundary not recorded":          {first: "DELETE FROM space_moves WHERE version = 2"},
		"a boundary recorded as another's": {first: "UPDATE space_moves SET old = 'ops' WHERE version = 4"},
		"another's change in a boundary":   {first: "INSERT INTO changes (version, rel, how) VALUES (4, 'main/m.md', 3)"},
		"another's page moved in one":      {first: "INSERT INTO changes (version, rel, how, from_rel) VALUES (4, 'dev/m.md', 4, 'main/m.md')"},
		"a stretch ending elsewhere":       {bend: func(e *storage.SpaceErasure) { e.Stretches[1].Before = "3" }},
		"a stretch beginning elsewhere":    {bend: func(e *storage.SpaceErasure) { e.Stretches[2].Before, e.Stretches[1].After = "1", "1" }},
		"no version's name": {bend: func(e *storage.SpaceErasure) {
			e.Stretches[0].After, e.Passed[0].Version, e.Stretches[1].Before = "x", "x", "x"
		}},
		"a page written there since":    {first: "INSERT INTO versions (at, author, email, message) VALUES (1, 'alice', '', 'Edit'); INSERT INTO changes (version, rel, how) VALUES (6, 'dev/a.md', 2)"},
		"a page moved from there since": {first: "INSERT INTO versions (at, author, email, message) VALUES (1, 'alice', '', 'Move'); INSERT INTO changes (version, rel, how, from_rel) VALUES (6, 'main/a.md', 4, 'dev/a.md')"},
		"the last step failing":         {first: "CREATE TRIGGER f BEFORE DELETE ON blobs BEGIN SELECT RAISE(ABORT, 'planted'); END"},
	} {
		t.Run(name, func(t *testing.T) {
			s, e := erasePast(t)
			if c.bend != nil {
				c.bend(&e)
			}
			if c.first != "" {
				if _, err := s.write.Exec(c.first); err != nil {
					t.Fatal(err)
				}
			}
			was := eraseDump(t, s)
			if err := s.EraseSpace(context.Background(), e); err == nil {
				t.Error("not refused")
			}
			if now := eraseDump(t, s); !slices.Equal(now, was) {
				t.Errorf("written:\n%s", strings.Join(now, "\n"))
			}
		})
	}
}

// A boundary without a change, an empty space's, is in the log until its
// space is erased, then blank.
func TestEraseSpaceBlanksAnEmptySpacesBoundary(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	s, _ := sqliteOpenFresh(t, Options{})
	m := storage.SpaceMove{Old: "~/alice/dev", New: "dev"}
	d, err := s.Land(ctx, storage.Landing{SpaceMove: &m}) // said by no one and in no word, still no blank version
	if err != nil {
		t.Fatal(err)
	}
	v := d.Version
	logged := func() (n int) {
		if err := s.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true }); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if n := logged(); n != 1 {
		t.Errorf("%d versions logged before, want the boundary", n)
	}
	if err := s.EraseSpace(ctx, storage.SpaceErasure{Key: "dev", Head: v, Said: "Said", Passed: []storage.SpaceBoundary{{Version: v, SpaceMove: m}},
		Stretches: []storage.SpaceStretch{{Key: "dev", After: v}, {Key: "~/alice/dev", Before: v}}}); err != nil {
		t.Fatal(err)
	}
	spaceMovesWant(t, s)
	if n := logged(); n != 0 {
		t.Errorf("%d versions logged after, want none", n)
	}
}

// Whether a blob is still named is asked by an index for each column that
// can name one, never by a scan of a table.
func TestEraseSpaceAsksForBlobsByIndex(t *testing.T) {
	t.Parallel()
	s, _ := sqliteOpenFresh(t, Options{})
	for _, c := range [][2]string{{"entries", "blob"}, {"entries", "landed"}, {"changes", "blob"}, {"changes", "before"}} {
		var id, parent, unused int
		var plan string
		if err := s.write.QueryRow("EXPLAIN QUERY PLAN SELECT 1 FROM "+c[0]+" WHERE "+c[1]+" = 1").Scan(&id, &parent, &unused, &plan); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(plan, "SEARCH") || !strings.Contains(plan, c[0]+"_"+c[1]) {
			t.Errorf("%s.%s: %s", c[0], c[1], plan)
		}
	}
}
