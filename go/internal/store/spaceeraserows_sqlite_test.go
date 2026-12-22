//go:build sqlitestore

package store

// A space deleted for good in the SQLite store: which rows go with it, by
// its moves; refusals where that can't be told; and random histories of
// two users' spaces, each version's owner known beside them.

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/sqlitestore"
	"zonewiki/internal/storage"
)

// eraseRowsWiki: an empty wiki on SQLite, its store, and its database
// read past it.
func eraseRowsWiki(t *testing.T) (*Store, storage.Store, *sql.DB) {
	t.Helper()
	set(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, _ bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: true})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	st := testStore(t, nil)
	st.Cfg.Caps = openStore.Caps
	all := func(string) bool { return true }
	st.OpenPages(storage.NameRules{Page: all, File: all})
	must(0, os.MkdirAll(st.StatePath("spaces"), 0o700))
	s, ok := st.pagesOpened()
	if !ok {
		t.Fatal("the store isn't open")
	}
	db, err := sql.Open("sqlite", "file:"+filepath.Join(st.Cfg.Data, DBName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return st, s, db
}

// eraseRowsRaw: every row of the database db but the blobs' bytes.
func eraseRowsRaw(t *testing.T, db *sql.DB) string {
	t.Helper()
	var b strings.Builder
	for _, q := range []string{
		"SELECT rel || ' ' || blob || ' ' || stamp || ' ' || coalesce(landed, '-') || ' ' || coalesce(writer, '-') FROM entries ORDER BY rel",
		"SELECT id || ' ' || at || ' ' || author || '|' || email || '|' || message FROM versions ORDER BY id",
		"SELECT version || ' ' || rel || ' ' || how || ' ' || coalesce(blob, '-') || ' ' || coalesce(before, '-') || ' ' || coalesce(from_rel, '-') FROM changes ORDER BY version, rel",
		"SELECT version || ' ' || old || ' ' || new FROM space_moves ORDER BY version", "SELECT id || '' FROM blobs ORDER BY id", "SELECT value || '' FROM meta ORDER BY key",
	} {
		rows, err := db.Query(q)
		if err != nil {
			t.Fatal(q, err)
		}
		for rows.Next() {
			var line string
			if err := rows.Scan(&line); err != nil {
				t.Fatal(err)
			}
			b.WriteString(line + "\n")
		}
		if err := rows.Close(); err != nil {
			t.Fatal(err)
		}
	}
	return b.String()
}

// eraseRowsMove: all that old holds moved to new, as a space's move.
func eraseRowsMove(t *testing.T, st *Store, s storage.Store, old, new storage.StoreKey) storage.Version {
	t.Helper()
	l := storage.Landing{User: "alice", Message: "Move " + string(old) + "/ to " + string(new) + "/", SpaceMove: &storage.SpaceMove{Old: old, New: new}}
	for _, rel := range spaceRenameSQLiteRels(t, st, old) {
		l.Writes = append(l.Writes, storage.Write{Rel: string(new) + strings.TrimPrefix(rel, string(old)), From: rel})
	}
	return must(s.Land(t.Context(), l)).Version
}

// eraseRowsOf: the deletion of key, whose half is half, not written.
func eraseRowsOf(key, half storage.StoreKey) SpaceIntent {
	e := &SpaceErased{Half: half}
	if rest, private := strings.CutPrefix(string(key), "~/"); private {
		e.Owner, _, _ = strings.Cut(rest, "/")
	}
	return SpaceIntent{User: "dana", Old: key, Direction: SpaceErase, Erase: e}
}

// eraseRowsSteps: steps run in their order: "a>b" moves the space a to b,
// "-rel" removes a page, "@rel" writes the file rel in .zone/spaces, else
// a page of the name is written.
func eraseRowsSteps(t *testing.T, st *Store, s storage.Store, steps string) {
	t.Helper()
	for i, step := range strings.Fields(steps) {
		text := fmt.Sprintf("# %d\n", i)
		w := storage.Write{Rel: step, Text: &text}
		if old, new, move := strings.Cut(step, ">"); move {
			eraseRowsMove(t, st, s, storage.StoreKey(old), storage.StoreKey(new))
			continue
		} else if file, at := strings.CutPrefix(step, "@"); at {
			path := st.StatePath("spaces", file)
			must(0, errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, nil, 0o600)))
			continue
		} else if rel, gone := strings.CutPrefix(step, "-"); gone {
			w = storage.Write{Rel: rel}
		}
		must(s.Land(t.Context(), storage.Landing{User: "alice", Message: "Edit " + step, Writes: []storage.Write{w}}))
	}
}

// What a space's deletion takes, by where it lay when: a half alone after
// one round and after two, a private name used twice, either way round,
// an empty space shared, a page deleted before Share….
func TestSpaceEraseSQLiteTakesTheSpacesOwnPast(t *testing.T) {
	const p = "~/alice/dev"
	for name, c := range map[string]struct {
		steps     string
		key, half storage.StoreKey
		left      string // the changes left, "version rel"
		moves     int    // the boundaries left
	}{
		"a half alone, one round": {steps: "main/m.md dev/a.md dev>~/alice/dev ~/alice/dev/b.md -~/alice/dev/a.md -~/alice/dev/b.md", key: "dev", left: "1 main/m.md"},
		"a half alone, two rounds": {steps: "main/m.md dev/a.md dev>~/alice/dev ~/alice/dev/b.md ~/alice/dev>dev dev/c.md dev>~/alice/dev -~/alice/dev/a.md -~/alice/dev/b.md -~/alice/dev/c.md",
			key: "dev", left: "1 main/m.md"},
		"a private space and its half": {steps: "dev/a.md main/m.md dev>~/alice/dev ~/alice/dev/a.md", key: p, half: "dev", left: "2 main/m.md"},
		"a name used twice, the first": {steps: "~/alice/dev/a.md ~/alice/dev/gone.md -~/alice/dev/gone.md ~/alice/dev>dev ~/alice/dev/a.md ~/alice/dev/b.md", key: "dev",
			left: "5 ~/alice/dev/a.md,6 ~/alice/dev/b.md"},
		"a name used twice, the second": {steps: "~/alice/dev/a.md ~/alice/dev>dev ~/alice/dev/a.md dev/b.md", key: p, left: "1 ~/alice/dev/a.md,2 dev/a.md,4 dev/b.md", moves: 1},
		"a private name with an older past": {steps: "~/alice/dev/old.md -~/alice/dev/old.md dev/a.md dev>~/alice/dev ~/alice/dev/b.md", key: p, half: "dev",
			left: "1 ~/alice/dev/old.md,2 ~/alice/dev/old.md"},
		"a shared name with an older past": {steps: "dev/old.md -dev/old.md ~/alice/dev/a.md ~/alice/dev>dev", key: "dev", left: "1 dev/old.md,2 dev/old.md"},
		"a name another space lay at between": {steps: "~/alice/dev/old.md -~/alice/dev/old.md dev/a.md dev>~/alice/dev ~/alice/dev>dev ~/alice/dev/b.md", key: p,
			left: "1 ~/alice/dev/old.md,2 ~/alice/dev/old.md,3 dev/a.md,4 ~/alice/dev/a.md,5 dev/a.md", moves: 2},
		"names that begin alike": {steps: "dev2/a.md Dev/a.md devx.md dev/a.md ~/alice/dev2/x.md main/dev/a.md", key: "dev",
			left: "1 dev2/a.md,2 Dev/a.md,3 devx.md,5 ~/alice/dev2/x.md,6 main/dev/a.md"},
		"an empty space shared":    {steps: "main/m.md ~/alice/dev>dev", key: "dev", left: "1 main/m.md"},
		"a space never written in": {steps: "main/m.md", key: p, half: "dev", left: "1 main/m.md"},
	} {
		t.Run(name, func(t *testing.T) {
			st, s, db := eraseRowsWiki(t)
			eraseRowsSteps(t, st, s, c.steps)
			si, err := st.WriteSpaceIntent(eraseRowsOf(c.key, c.half))
			if err != nil {
				t.Fatal(err)
			}
			if err := st.EraseSpaceStore(si.ID); err != nil {
				t.Fatal(err)
			}
			var left string
			var moves int
			if err := db.QueryRow("SELECT (SELECT coalesce(group_concat(c), '') FROM (SELECT version || ' ' || rel AS c FROM changes ORDER BY version, rel)), (SELECT count(*) FROM space_moves)").Scan(&left, &moves); err != nil {
				t.Fatal(err)
			}
			if left != c.left || moves != c.moves {
				t.Errorf("left are %q and %d moves, want %q and %d", left, moves, c.left, c.moves)
			}
			if es := spaceRenameSQLiteRels(t, st, c.key); len(es) != 0 {
				t.Errorf("%s still holds %q", c.key, es)
			}
			was := eraseRowsRaw(t, db)
			if err := errors.Join(st.EraseSpaceStore(si.ID), st.DropSpaceRepo(si.ID), st.StageSpaceIntent(si.ID, SpaceStageGone), st.EraseSpaceStore(si.ID)); err != nil {
				t.Errorf("done again: %v", err)
			}
			if now := eraseRowsRaw(t, db); now != was {
				t.Errorf("done again, it wrote:\n%s\nwas\n%s", now, was)
			}
			if err := errors.Join(st.StageSpaceIntent(si.ID, SpaceStageClean), st.EraseSpaceBytes(si.ID), st.EraseSpaceBytes(si.ID), st.RemoveSpaceIntent(si.ID)); err != nil {
				t.Errorf("the bytes: %v", err)
			}
			if now := eraseRowsRaw(t, db); now != was {
				t.Errorf("the bytes cleared, the rows are:\n%s\nwas\n%s", now, was)
			}
		})
	}
}

// A deletion whose rows' transaction a power cut lost after a later stage
// was noted takes them at its bytes: they are in no file of the database
// then; and where that can't be done it is an error, the intent kept.
func TestSpaceEraseSQLiteBytesFinishALostTransaction(t *testing.T) {
	for _, lost := range []bool{true, false} {
		st, s, db := eraseRowsWiki(t)
		text := "MARKMARK"
		must(s.Land(t.Context(), storage.Landing{User: "alice", Message: "Edit MARKMARK", Writes: []storage.Write{{Rel: "dev/MARKMARK.md", Text: &text}}}))
		eraseRowsSteps(t, st, s, "main/m.md")
		si := must(st.WriteSpaceIntent(eraseRowsOf("dev", "")))
		if err := st.EraseSpaceBytes(si.ID); err == nil {
			t.Error("cleared before its stage")
		}
		if !lost {
			must(0, st.EraseSpaceStore(si.ID))
		}
		must(0, errors.Join(st.DropSpaceRepo(si.ID), st.StageSpaceIntent(si.ID, SpaceStageGone), st.StageSpaceIntent(si.ID, SpaceStageClean)))
		if err := st.EraseSpaceBytes(si.ID); err != nil {
			t.Fatal(err)
		}
		for _, of := range []string{"", "-wal", "-shm"} {
			if b := must(os.ReadFile(filepath.Join(st.Cfg.Data, DBName+of))); strings.Contains(string(b), "MARKMARK") {
				t.Errorf("lost %v: %s holds the space's still", lost, DBName+of)
			}
		}
		if rows := eraseRowsRaw(t, db); !strings.Contains(rows, "main/m.md") || strings.Contains(rows, "dev/") {
			t.Errorf("lost %v: the rows\n%s", lost, rows)
		}
		must(s.Land(t.Context(), storage.Landing{User: "alice", Message: "Edit", Writes: []storage.Write{{Rel: "main/m.md", Text: &text}}}))
		must(0, st.EraseSpaceBytes(si.ID))                            // another space goes on meanwhile
		must(0, os.Remove(filepath.Join(st.Cfg.Data, DBName+"-wal"))) // then its cut can't be synced
		if err := st.EraseSpaceBytes(si.ID); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("lost %v: the log gone: %v", lost, err)
		}
		must(s.Land(t.Context(), storage.Landing{User: "alice", Message: "Edit", Writes: []storage.Write{{Rel: "dev/new.md", Text: &text}}})) // past the store's refusal
		if err := st.EraseSpaceBytes(si.ID); err == nil || !strings.Contains(err.Error(), "something was changed there") {
			t.Errorf("lost %v: a page there since: %v", lost, err)
		}
		must(0, s.(*sqlitestore.Store).Close())
		if err := st.EraseSpaceBytes(si.ID); err == nil {
			t.Errorf("lost %v: done with the database closed", lost)
		}
		if es, err := st.OpenSpaceIntents(); err != nil || len(es) != 1 {
			t.Errorf("lost %v: the intents %v, %v", lost, es, err)
		}
	}
}

// A deletion whose space's past can't be told from another's is refused
// before its intent, nothing written, and so is the step of an intent
// that keeps no past.
func TestSpaceEraseSQLiteRefusesAPastItCantTell(t *testing.T) {
	const p = "~/alice/dev"
	for name, c := range map[string]struct {
		steps     string
		key, half storage.StoreKey
		says      string
	}{
		"no way back between two moves":          {"~/alice/dev/a.md ~/alice/dev>dev -dev/a.md ~/alice/dev/b.md ~/alice/dev>dev", "dev", "", "can't be told from another's"},
		"the name given again":                   {"~/alice/dev/a.md ~/alice/dev>dev dev>~/bob/dev ~/alice/dev/b.md ~/alice/dev>dev", "dev", "", "can't be told from another's"},
		"a half whose private space is held":     {"dev/a.md dev>~/alice/dev", "dev", "", "is a space still"},
		"a half whose private space is empty":    {"dev/a.md dev>~/alice/dev -~/alice/dev/a.md @~alice/dev", "dev", "", "is a space still"},
		"a half whose space went on":             {"dev/a.md dev>~/alice/dev ~/alice/dev>ops", "dev", "", "moved on since"},
		"a half whose private name another took": {"dev/a.md dev>~/alice/dev -~/alice/dev/a.md ops>~/alice/dev", "dev", "", "moved on since"},
		"made private from another":              {"dev/a.md ops/a.md ops>~/alice/dev", p, "dev", "wasn't made private"},
		"a half written in since":                {"dev/a.md dev>~/alice/dev -~/alice/dev/a.md dev/n.md -dev/n.md", "dev", "", "written there since"},
		"no move from the half":                  {"dev/a.md -dev/a.md ~/alice/dev/a.md", p, "dev", "no recorded move"},
		"a half that is a space again":           {"dev/a.md dev>~/alice/dev dev/n.md", p, "dev", "no recorded move"},
		"another came from the half":             {"dev/a.md dev>~/bob/dev ~/alice/dev/a.md", p, "dev", "no recorded move"},
		"the space shared, not its half":         {"~/alice/dev/a.md ~/alice/dev>dev ~/alice/dev/b.md", p, "dev", "wasn't made private"},
	} {
		t.Run(name, func(t *testing.T) {
			st, s, db := eraseRowsWiki(t)
			eraseRowsSteps(t, st, s, c.steps)
			was := eraseRowsRaw(t, db)
			if si, err := st.WriteSpaceIntent(eraseRowsOf(c.key, c.half)); err == nil || !strings.Contains(err.Error(), c.says) {
				t.Errorf("written %+v, %v; want %q", si, err, c.says)
			}
			if es, err := st.OpenSpaceIntents(); err != nil || len(es) != 0 {
				t.Errorf("the intents %v, %v", es, err)
			}
			const id = "00000000000000bb"
			f := spaceIntentFile{Format: spaceIntentFormat, ID: id, Kind: SequenceSpace, User: "dana", Rename: [2]storage.StoreKey{c.key}, Direction: SpaceErase, Erase: eraseRowsOf(c.key, c.half).Erase}
			spaceIntentFileAt(t, st, id, string(must(json.Marshal(f))))
			if err := st.EraseSpaceStore(id); err == nil || !strings.Contains(err.Error(), "doesn't say which versions") {
				t.Errorf("erased: %v; want it refused", err)
			}
			if now := eraseRowsRaw(t, db); now != was {
				t.Errorf("written:\n%s\nwas\n%s", now, was)
			}
		})
	}
}

// An intent whose past isn't its space's, or can't be read, is refused as
// one that can't be read, nothing written; and while a half's is open,
// nothing is made or written at the private key its past lies at.
func TestSpaceEraseSQLiteKeepsItsPastInTheIntent(t *testing.T) {
	st, s, db := eraseRowsWiki(t)
	eraseRowsSteps(t, st, s, "main/m.md dev/a.md dev>~/alice/dev -~/alice/dev/a.md")
	si, err := st.WriteSpaceIntent(eraseRowsOf("dev", ""))
	if err != nil {
		t.Fatal(err)
	}
	if past := si.Erase.Past; past == nil || past.Head != "4" || len(past.Stretches) != 2 || len(past.Passed) != 1 || past.Passed[0].New != "~/alice/dev" {
		t.Errorf("the past kept: %+v", past)
	}
	if err := st.SequencesNaming("~/alice/dev"); !errors.Is(err, storage.ErrSpaceErasing) {
		t.Errorf("a space made where the half's past lies: %v", err)
	}
	path := st.StatePath(sequencesFolder, si.ID, "intent.json")
	whole := string(must(os.ReadFile(path)))
	was := eraseRowsRaw(t, db)
	for name, bend := range map[string][2]string{
		"another's":         {`"key":"dev"`, `"key":"main"`},
		"at another's key":  {`"key":"~/alice/dev"`, `"key":"main"`},
		"an unknown field":  {`"stretches"`, `"ranges"`},
		"no stretch":        {`"past":{`, `"past":{"stretches":[],"key":"dev"},"x":{`},
		"no version's name": {`"head":"4"`, `"head":"x"`},
		"no head":           {`"head":"4",`, ``},
		"a head to come":    {`"head":"4"`, `"head":"5"`},
	} {
		compact := strings.NewReplacer("\n", "", "\t", "", ": ", ":").Replace(whole)
		bent := strings.Replace(compact, bend[0], bend[1], 1)
		if bent == compact {
			t.Fatalf("%s: nothing bent in %s", name, compact)
		}
		must(0, os.WriteFile(path, []byte(bent), 0o600))
		if err := st.EraseSpaceStore(si.ID); err == nil {
			t.Errorf("%s: not refused", name)
		}
	}
	if now := eraseRowsRaw(t, db); now != was {
		t.Errorf("written:\n%s", now)
	}
	must(0, os.WriteFile(path, []byte(whole), 0o600))
	if err := st.EraseSpaceStore(si.ID); err != nil {
		t.Error(err)
	}
}

// eraseRowsSpace: a space of the model: where it lies ("": nowhere, its
// file gone), where it lay at last then, and its half ("": none).
type eraseRowsSpace struct {
	id              int
	key, last, half storage.StoreKey
}

// eraseRowsMoved: a recorded move, of the space id.
type eraseRowsMoved struct {
	id int
	storage.SpaceMove
}

// eraseRowsModel: a random history, and beside it whose what is.
type eraseRowsModel struct {
	t      *testing.T
	r      *rand.Rand
	st     *Store
	s      storage.Store
	db     *sql.DB
	spaces []*eraseRowsSpace                  // main first
	taken  map[storage.StoreKey]bool          // the shared names ever given
	owners map[storage.Version]map[string]int // each version's: whose each key was
	moved  map[storage.Version]eraseRowsMoved // the boundaries': whose
	rels   map[string]bool                    // every name ever written
	next   int                                // the last space's id
	did    []string                           // the steps
	reused map[storage.StoreKey]bool          // the shared names given again
	erased map[string]int                     // the deletions, by what they were of
}

// eraseRowsKey: the store key of rel.
func eraseRowsKey(rel string) string {
	parts := strings.SplitN(rel, "/", 4)
	if parts[0] == "~" {
		return strings.Join(parts[:3], "/")
	}
	return parts[0]
}

// land: l landed, the version's owners noted; as the move of sp to new
// where sp isn't nil.
func (m *eraseRowsModel) land(l storage.Landing, sp *eraseRowsSpace) {
	m.t.Helper()
	l.User = []string{"alice", "bob"}[m.r.Intn(2)]
	l.Email = l.User + "@example.com"
	owners := map[string]int{}
	for _, o := range m.spaces {
		owners[string(o.key)] = o.id
	}
	if sp != nil {
		owners[string(l.SpaceMove.New)] = sp.id
	}
	for _, w := range l.Writes {
		m.rels[w.Rel] = true
	}
	d, err := m.s.Land(context.Background(), l)
	if err != nil {
		m.t.Fatalf("%v: %v\n%s", l, err, strings.Join(m.did, "\n"))
	}
	m.did = append(m.did, fmt.Sprintf("%s: %s %+v", d.Version, l.Message, l.SpaceMove))
	if d.Version == "" {
		return
	}
	m.owners[d.Version] = owners
	if sp != nil {
		m.moved[d.Version] = eraseRowsMoved{sp.id, *l.SpaceMove}
	}
}

// at: the space lying at key, nil for none.
func (m *eraseRowsModel) at(key storage.StoreKey) *eraseRowsSpace {
	for _, sp := range m.spaces {
		if sp.key == key {
			return sp
		}
	}
	return nil
}

// absorb: the spaces removed with nothing left to name them that the
// store can't tell from the one at their key next, as no recorded move
// lies between the two (none came, or it went with its space): their
// versions are that one's.
func (m *eraseRowsModel) absorb() {
	for i := 0; i < len(m.spaces); i++ {
		o := m.spaces[i]
		if o.key != "" || o.half != "" {
			continue
		}
		next := m.nextAt(o)
		if next < 0 {
			continue
		}
		for _, owners := range m.owners {
			for at, id := range owners {
				if id == o.id {
					owners[at] = next
				}
			}
		}
		for v, b := range m.moved {
			if b.id == o.id {
				m.moved[v] = eraseRowsMoved{next, b.SpaceMove}
			}
		}
		m.did = append(m.did, fmt.Sprintf("space %d counts as %d", o.id, next))
		m.spaces = slices.Delete(m.spaces, i, i+1)
		i = -1 // another may count as o's
	}
}

// nextAt: the space at o's last key after it, up to the next recorded move
// to that key, the one a move takes away among them; -1 for none.
func (m *eraseRowsModel) nextAt(o *eraseRowsSpace) int {
	was := false
	for i := range len(m.owners) {
		v := storage.Version(fmt.Sprint(i + 1))
		id, there := m.owners[v][string(o.last)]
		if there && id == o.id {
			was = true
			continue
		}
		if b, ok := m.moved[v]; was && ok && b.Old == o.last {
			return b.id
		} else if was && ok && b.New == o.last {
			return -1
		}
		if was && there && slices.ContainsFunc(m.spaces, func(sp *eraseRowsSpace) bool { return sp.id == id }) { // not one erased
			return id
		}
	}
	if sp := m.at(o.last); was && sp != nil {
		return sp.id
	}
	return -1
}

// text: a text now and then the same in many spaces.
func (m *eraseRowsModel) text() *string {
	text := fmt.Sprintf("# %d\n", m.r.Int63())
	if m.r.Intn(4) == 0 {
		text = "# Same\n"
	}
	return &text
}

// rel: a page's or an upload's name in sp.
func (m *eraseRowsModel) rel(sp *eraseRowsSpace) string {
	return string(sp.key) + "/" + []string{"a.md", "b.md", "sub/c.md", "_assets/x.png"}[m.r.Intn(4)]
}

// live: a space that lies somewhere, main among them.
func (m *eraseRowsModel) live() *eraseRowsSpace {
	for {
		if sp := m.spaces[m.r.Intn(len(m.spaces))]; sp.key != "" {
			return sp
		}
	}
}

// edit: a write in one space or in two, a draft, a removal or a page
// moved, in its space or to another.
func (m *eraseRowsModel) edit() {
	a, b := m.live(), m.live()
	held := spaceRenameSQLiteRels(m.t, m.st, a.key)
	switch k := m.r.Intn(10); {
	case k < 3 || len(held) == 0:
		ws := []storage.Write{{Rel: m.rel(a), Text: m.text()}}
		if b != a {
			ws = append(ws, storage.Write{Rel: m.rel(b), Text: m.text()})
		}
		m.land(storage.Landing{Message: fmt.Sprintf("Edit %s and %s", a.key, b.key), Writes: ws}, nil)
	case k == 3:
		m.land(storage.Landing{Draft: true, Writes: []storage.Write{{Rel: m.rel(a), Text: m.text()}}}, nil)
	case k == 5: // several moves at once
		l := storage.Landing{Message: "Move many"}
		var to []string
		for _, from := range held {
			rel := m.rel(m.live())
			if slices.Contains(to, rel) || slices.Contains(spaceRenameSQLiteRels(m.t, m.st, storage.StoreKey(eraseRowsKey(rel))), rel) {
				continue
			}
			to = append(to, rel)
			l.Writes = append(l.Writes, storage.Write{Rel: rel, From: from})
		}
		if len(l.Writes) > 0 {
			m.land(l, nil)
		}
	case k == 4:
		m.land(storage.Landing{Message: "Remove in " + string(a.key), Writes: []storage.Write{{Rel: held[m.r.Intn(len(held))]}}}, nil)
	default:
		from, to := held[m.r.Intn(len(held))], m.rel(b)
		if slices.Contains(spaceRenameSQLiteRels(m.t, m.st, b.key), to) {
			return
		}
		w := storage.Write{Rel: to, From: from}
		if m.r.Intn(3) == 0 {
			w.Text = m.text()
		}
		m.land(storage.Landing{Message: "Move " + from + " to " + to, Writes: []storage.Write{w}}, nil)
	}
}

// empty: all that sp holds removed in one version.
func (m *eraseRowsModel) empty(sp *eraseRowsSpace) {
	l := storage.Landing{Message: "Empty " + string(sp.key)}
	for _, rel := range spaceRenameSQLiteRels(m.t, m.st, sp.key) {
		l.Writes = append(l.Writes, storage.Write{Rel: rel})
	}
	if len(l.Writes) > 0 {
		m.land(l, nil)
	}
}

// moveSpace: sp shared or made private, where its new name is free.
func (m *eraseRowsModel) moveSpace(sp *eraseRowsSpace) {
	name := storage.StoreKey(filepath.Base(string(sp.key)))
	to := name
	if !privateKey(sp.key) {
		if to = storage.StoreKey("~/"+[]string{"alice", "bob"}[m.r.Intn(2)]) + "/" + name; m.at(to) != nil {
			return
		}
	} else if m.taken[name] && sp.half != name {
		return
	}
	old := sp.key
	l := storage.Landing{Quiet: true, Message: fmt.Sprintf("Move %s/ to %s/", old, to), SpaceMove: &storage.SpaceMove{Old: old, New: to}}
	for _, rel := range spaceRenameSQLiteRels(m.t, m.st, old) {
		l.Writes = append(l.Writes, storage.Write{Rel: string(to) + strings.TrimPrefix(rel, string(old)), From: rel})
	}
	m.land(l, sp)
	if sp.key, sp.half = to, ""; privateKey(to) {
		sp.half = old
	}
	m.taken[name] = true
}

// step: one thing done.
func (m *eraseRowsModel) step() {
	sp := m.spaces[m.r.Intn(len(m.spaces))]
	switch k := m.r.Intn(20); {
	case k < 11:
		m.edit()
	case k < 13: // made, private or shared
		name := storage.StoreKey([]string{"dev", "ops"}[m.r.Intn(2)])
		key := storage.StoreKey("~/"+[]string{"alice", "bob"}[m.r.Intn(2)]) + "/" + name
		if m.r.Intn(3) == 0 {
			key = name
		}
		if privateKey(key) && m.at(key) != nil || !privateKey(key) && m.taken[key] {
			return
		}
		m.taken[key] = !privateKey(key)
		for _, o := range m.spaces {
			if o.key == "" && o.last == key && o.half != "" { // its half says the two are one
				o.key = key
				m.did = append(m.did, fmt.Sprintf("space %d back at %s", o.id, key))
				return
			}
		}
		m.next++
		m.spaces = append(m.spaces, &eraseRowsSpace{id: m.next, key: key})
		m.did = append(m.did, fmt.Sprintf("space %d made at %s", m.next, key))
	case sp.id == 0 || sp.key == "" && k < 19:
	case k < 17:
		m.moveSpace(sp)
	case k == 17:
		m.empty(sp)
	case k == 18:
		m.empty(sp) // its file gone: a half alone is left, or a name free again
		if !privateKey(sp.key) {
			m.taken[sp.key], m.reused[sp.key] = false, true
		}
		sp.key, sp.last = "", sp.key
		m.did = append(m.did, fmt.Sprintf("space %d nowhere, last at %s", sp.id, sp.last))
	default:
		m.erase(sp)
	}
}

// eraseRowsView: what the history tells: the log, the deleted, and each
// name ever written as each version has it.
type eraseRowsView struct {
	log     []storage.Change
	deleted []storage.Removal
	texts   map[string]string
	entries map[string]string
}

// view: the history now.
func (m *eraseRowsModel) view() eraseRowsView {
	m.t.Helper()
	ctx := context.Background()
	v := eraseRowsView{texts: map[string]string{}, entries: map[string]string{}}
	err := errors.Join(
		m.s.Log(ctx, storage.LogAsk{In: storage.Whole(), Files: true, Moves: true}, func(c storage.Change) bool { v.log = append(v.log, c); return true }),
		m.s.Deleted(ctx, storage.DeletedAsk{In: storage.Whole(), Texts: true}, func(r storage.Removal) bool { v.deleted = append(v.deleted, r); return true }),
		m.s.Files().Entries(ctx, storage.Whole(), func(e storage.Entry) bool { v.entries[e.Rel] = fmt.Sprintf("%+v", e); return true }))
	us, uerr := m.s.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
	if err := errors.Join(err, uerr); err != nil {
		m.t.Fatal(err)
	}
	for _, u := range us {
		v.entries[u.Rel] += fmt.Sprintf(" %+v", u)
	}
	for id := range m.owners {
		for rel := range m.rels {
			text, err := m.s.TextAt(ctx, id, rel)
			if errors.Is(err, storage.ErrNotExist) {
				continue
			} else if err != nil {
				m.t.Fatal(err)
			}
			v.texts[string(id)+" "+rel] = text
		}
	}
	return v
}

// without: v as it must be once the space x is erased: nothing of x's,
// a page it took in from another removed there, one it gave new there,
// a version that told of it told anew, all else as it was. gone: the versions that are blank then.
func (m *eraseRowsModel) without(v eraseRowsView, x int) (want eraseRowsView, gone []storage.Version) {
	of := func(id storage.Version, rel string) bool {
		o, there := m.owners[id][eraseRowsKey(rel)]
		return rel != "" && there && o == x
	}
	want.texts, want.entries = map[string]string{}, map[string]string{}
	for _, c := range v.log {
		var files []storage.FileChange
		touched := false
		for _, f := range c.Files {
			touched = touched || of(c.ID, f.Rel) || of(c.ID, f.From)
			switch mine, from := of(c.ID, f.Rel), of(c.ID, f.From); {
			case mine && f.From != "" && !from:
				files = append(files, storage.FileChange{Rel: f.From, How: storage.Removed})
			case mine:
			case from:
				files = append(files, storage.FileChange{Rel: f.Rel, How: storage.Added})
			default:
				files = append(files, f)
			}
		}
		slices.SortFunc(files, func(a, b storage.FileChange) int { return strings.Compare(a.Rel, b.Rel) })
		o, move := m.moved[c.ID]
		if len(files) == 0 && !(move && o.id != x) {
			gone = append(gone, c.ID)
			continue
		}
		if c.Files = files; touched {
			c.Message = "Change files"
		}
		want.log = append(want.log, c)
	}
	for _, r := range v.deleted {
		if of(r.Version, r.Rel) {
			continue
		}
		if of(r.Version, r.To) {
			r.To = ""
		}
		want.deleted = append(want.deleted, r)
	}
	for at, text := range v.texts {
		if id, rel, _ := strings.Cut(at, " "); !of(storage.Version(id), rel) {
			want.texts[at] = text
		}
	}
	key := string(m.keyOf(x)) + "/"
	for rel, e := range v.entries {
		if !strings.HasPrefix(rel, key) {
			want.entries[rel] = e
		}
	}
	return want, gone
}

// keyOf: where the space id lies, "nowhere" for one that doesn't.
func (m *eraseRowsModel) keyOf(id int) storage.StoreKey {
	for _, sp := range m.spaces {
		if sp.id == id && sp.key != "" {
			return sp.key
		}
	}
	return "nowhere"
}

// eraseRowsLines: v in lines, the deleted in an order of their own.
func eraseRowsLines(v eraseRowsView) []string {
	var out []string
	for _, c := range v.log {
		out = append(out, fmt.Sprintf("log %s %s %s %s %q %+v", c.ID, c.At, c.Author, c.Email, c.Message, c.Files))
	}
	var gone []string
	for _, r := range v.deleted {
		gone = append(gone, fmt.Sprintf("deleted %+v", r))
	}
	slices.Sort(gone)
	out = append(out, gone...)
	for _, at := range slices.Sorted(maps.Keys(v.texts)) {
		out = append(out, "text "+at+" "+v.texts[at])
	}
	for _, rel := range slices.Sorted(maps.Keys(v.entries)) {
		out = append(out, "entry "+rel+" "+v.entries[rel])
	}
	return out
}

// erase: the space sp deleted for good and all else compared with what
// it was; its private name is free then, its shared one taken for good.
func (m *eraseRowsModel) erase(sp *eraseRowsSpace) {
	t := m.t
	key, half, kind := sp.key, sp.half, "shared"
	if key == "" && half == "" {
		return // nothing names it
	} else if key == "" {
		key, half, kind = half, "", "a half alone"
	} else if privateKey(key) {
		kind = "private"
	}
	m.did = append(m.did, fmt.Sprintf("space %d erased at %s, its half %q", sp.id, key, half))
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("%s\n%s", fmt.Sprintf(format, args...), strings.Join(m.did, "\n"))
	}
	m.absorb()
	want, gone := m.without(m.view(), sp.id)
	past, err := m.st.spaceErasure(key, half)
	if err != nil && m.reused[storage.StoreKey(filepath.Base(string(key)))] && strings.Contains(err.Error(), "can't be told from another's") {
		m.erased["refused"]++ // a shared name given again
		return
	} else if err != nil {
		fail("its past: %v", err)
	}
	si, err := m.st.WriteSpaceIntent(eraseRowsOf(key, half))
	if err != nil {
		fail("not written: %v", err)
	}
	if err := m.st.EraseSpaceStore(si.ID); err != nil {
		fail("not erased: %v", err)
	}
	got, wanted := eraseRowsLines(m.view()), eraseRowsLines(want)
	for _, line := range got {
		if !slices.Contains(wanted, line) {
			t.Errorf("not wanted: %s", line)
		}
	}
	for _, line := range wanted {
		if !slices.Contains(got, line) {
			t.Errorf("missing: %s", line)
		}
	}
	for _, id := range gone {
		if c, err := m.s.Change(context.Background(), id); err != nil || c.Author+c.Email+c.Message != "" || len(c.Files) != 0 {
			t.Errorf("the version %s isn't blank: %+v, %v", id, c, err)
		}
	}
	var unnamed int
	if err := m.db.QueryRow("SELECT count(*) FROM blobs WHERE id NOT IN (SELECT blob FROM entries UNION SELECT landed FROM entries WHERE landed NOT NULL " +
		"UNION SELECT blob FROM changes WHERE blob NOT NULL UNION SELECT before FROM changes WHERE before NOT NULL)").Scan(&unnamed); err != nil || unnamed != 0 {
		t.Errorf("%d blobs nothing names, %v", unnamed, err)
	}
	was := eraseRowsRaw(t, m.db)
	if err := m.st.EraseSpaceStore(si.ID); err != nil || eraseRowsRaw(t, m.db) != was {
		t.Errorf("erased again: %v, or something written", err)
	}
	if err := errors.Join(m.st.StageSpaceIntent(si.ID, SpaceStageGone), m.st.StageSpaceIntent(si.ID, SpaceStageClean), m.st.EraseSpaceBytes(si.ID)); err != nil || eraseRowsRaw(t, m.db) != was {
		t.Errorf("its bytes: %v, or a row written", err)
	}
	if again := eraseRowsLines(m.view()); !slices.Equal(again, got) {
		t.Error("its bytes cleared, something else reads otherwise")
	}
	var whole string
	if err := m.db.QueryRow("PRAGMA integrity_check").Scan(&whole); err != nil || whole != "ok" {
		t.Errorf("the database: %s, %v", whole, err)
	}
	if t.Failed() {
		fail("space %d", sp.id)
	}
	must(0, os.RemoveAll(m.st.StatePath(sequencesFolder)))
	m.spaces = slices.DeleteFunc(m.spaces, func(o *eraseRowsSpace) bool { return o == sp })
	maps.DeleteFunc(m.moved, func(_ storage.Version, b eraseRowsMoved) bool { return b.id == sp.id })
	m.erased["all"]++
	m.erased[kind]++
	m.erased[fmt.Sprintf("%d moves", min(len(past.Passed), 3))]++
}

// Random histories of two users' spaces, made, written in, pages moved in
// and out, shared, made private, emptied, their private names used again,
// and deleted for good: every other space's pages, histories, Deleted
// Pages and versions stay as they were, and the database opens again.
func TestSpaceEraseSQLiteRandomHistories(t *testing.T) {
	const histories, steps = 40, 90
	erased := map[string]int{}
	for seed := range int64(histories) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			st, s, db := eraseRowsWiki(t)
			m := &eraseRowsModel{t: t, r: rand.New(rand.NewSource(seed)), st: st, s: s, db: db, spaces: []*eraseRowsSpace{{key: "main"}}, reused: map[storage.StoreKey]bool{},
				taken: map[storage.StoreKey]bool{}, owners: map[storage.Version]map[string]int{}, moved: map[storage.Version]eraseRowsMoved{}, rels: map[string]bool{}, erased: erased}
			for range steps {
				m.step()
			}
			var last []*eraseRowsSpace
			for _, i := range m.r.Perm(len(m.spaces) - 1) {
				last = append(last, m.spaces[1+i])
			}
			for _, sp := range last {
				m.erase(sp)
			}
			again, err := sqlitestore.Open(context.Background(), filepath.Join(st.Cfg.Data, DBName), storage.NameRules{Page: func(string) bool { return true }}, sqlitestore.Options{})
			if err != nil {
				t.Fatalf("doesn't open again: %v", err)
			}
			again.Close()
		})
	}
	t.Logf("%d histories, erased: %v", histories, erased)
	for _, kind := range []string{"shared", "private", "a half alone", "0 moves", "1 moves", "2 moves", "3 moves", "refused"} {
		if erased[kind] == 0 {
			t.Errorf("no space erased of the kind %q: %v", kind, erased)
		}
	}
}
