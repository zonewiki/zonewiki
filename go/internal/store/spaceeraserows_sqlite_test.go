//go:build sqlitestore

package store

// A space deleted for good in the SQLite store: which rows go with it; the
// version its intent keeps; and random histories of two users' spaces,
// each version's owner known beside them.

import (
	"context"
	"database/sql"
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
	setAlone(t, &openStore, &Opener{Caps: storage.Caps{History: true},
		Open: func(db string, rules storage.NameRules, _ bool) (storage.Store, error) {
			s, err := sqlitestore.Open(context.Background(), db, rules, sqlitestore.Options{NoSync: true})
			if err == nil {
				t.Cleanup(func() { s.Close() })
			}
			return s, err
		}})
	st := startedStore(t, nil)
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
		"SELECT id || '' FROM blobs ORDER BY id", "SELECT value || '' FROM meta ORDER BY key",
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

// eraseRowsOf: the deletion of key, not written.
func eraseRowsOf(key storage.StoreKey) SpaceIntent {
	e := &SpaceErased{}
	if rest, private := strings.CutPrefix(string(key), "~/"); private {
		e.Owner, _, _ = strings.Cut(rest, "/")
	}
	return SpaceIntent{User: "dana", Key: key, Direction: SpaceErase, Erase: e}
}

// eraseRowsFinish: the deletion si made whole from its start, its intent
// gone.
func eraseRowsFinish(t *testing.T, st *Store, si SpaceIntent) {
	t.Helper()
	if err := errors.Join(st.EraseSpaceStore(si.ID), st.DropSpaceRepo(si.ID), st.StageSpaceIntent(si.ID, SpaceStageGone),
		st.StageSpaceIntent(si.ID, SpaceStageClean), st.EraseSpaceBytes(si.ID), st.RemoveSpaceIntent(si.ID)); err != nil {
		t.Fatal(err)
	}
}

// eraseRowsSteps: steps run in their order: "a>b" moves the page a to b,
// "-rel" removes a page, "!key" deletes a space for good, else a page of
// the name is written.
func eraseRowsSteps(t *testing.T, st *Store, s storage.Store, steps string) {
	t.Helper()
	for i, step := range strings.Fields(steps) {
		text := fmt.Sprintf("# %d\n", i)
		w := storage.Write{Rel: step, Text: &text}
		if from, to, move := strings.Cut(step, ">"); move {
			w = storage.Write{Rel: to, From: from}
		} else if key, erase := strings.CutPrefix(step, "!"); erase {
			eraseRowsFinish(t, st, must(st.WriteSpaceIntent(eraseRowsOf(storage.StoreKey(key)))))
			continue
		} else if rel, gone := strings.CutPrefix(step, "-"); gone {
			w = storage.Write{Rel: rel}
		}
		must(s.Land(t.Context(), storage.Landing{User: "alice", Message: "Edit " + step, Writes: []storage.Write{w}}))
	}
}

// What a space's deletion takes: every version's changes at its key, a
// page moved in or out left where it is another space's; a name used again
// after a deletion; and the database opens again.
func TestSpaceEraseSQLiteTakesTheSpacesOwnPast(t *testing.T) {
	const p = "~/alice/dev"
	for name, c := range map[string]struct {
		steps string
		key   storage.StoreKey
		left  string // the changes left, "version rel how"
	}{
		"pages written and removed": {steps: "main/m.md dev/a.md -dev/a.md dev/b.md", key: "dev", left: "1 main/m.md 1"},
		"a private space":           {steps: "~/alice/dev/a.md main/m.md ~/bob/dev/a.md", key: p, left: "2 main/m.md 1,3 ~/bob/dev/a.md 1"},
		"a page moved in and out": {steps: "main/m.md dev/a.md main/m.md>dev/m.md dev/m.md>main/n.md dev/a.md>ops/a.md", key: "dev",
			left: "1 main/m.md 1,3 main/m.md 3,4 main/n.md 1,5 ops/a.md 1"},
		"a page moved out and back": {steps: "dev/a.md dev/a.md>main/a.md main/a.md>dev/a.md", key: "dev", left: "2 main/a.md 1,3 main/a.md 3"},
		"a name used twice, a deletion between": {steps: "dev/a.md main/m.md dev/a.md>main/a.md !dev dev/a.md main/m.md>dev/m.md", key: "dev",
			left: "2 main/m.md 1,3 main/a.md 1,5 main/m.md 3"},
		"names that begin alike": {steps: "dev2/a.md Dev/a.md devx.md dev/a.md ~/alice/dev2/x.md main/dev/a.md", key: "dev",
			left: "1 dev2/a.md 1,2 Dev/a.md 1,3 devx.md 1,5 ~/alice/dev2/x.md 1,6 main/dev/a.md 1"},
		"a space never written in": {steps: "main/m.md", key: p, left: "1 main/m.md 1"},
		"an empty wiki":            {key: p},
	} {
		t.Run(name, func(t *testing.T) {
			st, s, db := eraseRowsWiki(t)
			eraseRowsSteps(t, st, s, c.steps)
			si, err := st.WriteSpaceIntent(eraseRowsOf(c.key))
			if err != nil {
				t.Fatal(err)
			}
			if err := st.EraseSpaceStore(si.ID); err != nil {
				t.Fatal(err)
			}
			var left string
			if err := db.QueryRow("SELECT coalesce(group_concat(c), '') FROM (SELECT version || ' ' || rel || ' ' || how AS c FROM changes ORDER BY version, rel)").Scan(&left); err != nil {
				t.Fatal(err)
			}
			if left != c.left {
				t.Errorf("left are %q, want %q", left, c.left)
			}
			if es := spaceEraseSQLiteRels(t, st, c.key); len(es) != 0 {
				t.Errorf("%s still holds %q", c.key, es)
			}
			was := eraseRowsRaw(t, db)
			eraseRowsFinish(t, st, si) // its first step again
			if now := eraseRowsRaw(t, db); now != was {
				t.Errorf("finished, the rows are:\n%s\nwas\n%s", now, was)
			}
			must(0, s.(*sqlitestore.Store).Close())
			again, err := sqlitestore.Open(t.Context(), filepath.Join(st.Cfg.Data, DBName), storage.NameRules{Page: func(string) bool { return true }}, sqlitestore.Options{})
			if err != nil {
				t.Fatalf("doesn't open again: %v", err)
			}
			again.Close()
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
		si := must(st.WriteSpaceIntent(eraseRowsOf("dev")))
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

// The version a deletion began at is kept in its intent; one that keeps
// none, names none of the store's or has a field not known deletes nothing.
func TestSpaceEraseSQLiteKeepsItsHeadInTheIntent(t *testing.T) {
	st, s, db := eraseRowsWiki(t)
	eraseRowsSteps(t, st, s, "main/m.md dev/a.md")
	si, err := st.WriteSpaceIntent(eraseRowsOf("dev"))
	if err != nil {
		t.Fatal(err)
	}
	if head := si.Erase.Head; head == nil || *head != "2" {
		t.Errorf("the version kept: %v", head)
	}
	path := st.StatePath(sequencesFolder, si.ID, "intent.json")
	whole := string(must(os.ReadFile(path)))
	was, entry := eraseRowsRaw(t, db), st.repoOf("dev")
	for name, bend := range map[string][2]string{
		"another's key":     {`"key":"dev"`, `"key":"main"`},
		"an unknown field":  {`"head"`, `"past"`},
		"no version's name": {`"head":"2"`, `"head":"x"`},
		"a head to come":    {`"head":"2"`, `"head":"3"`},
		"an empty head":     {`"head":"2"`, `"head":""`},
		"no head":           {`,"head":"2"`, ``},
	} {
		compact := strings.NewReplacer("\n", "", "  ", "", ": ", ":").Replace(whole)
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
	if st.repoOf("dev") != entry {
		t.Error("its entry in the table is dropped, though its rows are there")
	}
	must(0, os.WriteFile(path, []byte(whole), 0o600))
	if err := st.EraseSpaceStore(si.ID); err != nil {
		t.Error(err)
	}
}

// eraseRowsSpace: a space of the model, and where it lies.
type eraseRowsSpace struct {
	id  int
	key storage.StoreKey
}

// eraseRowsModel: a random history, and beside it whose what is.
type eraseRowsModel struct {
	t      *testing.T
	r      *rand.Rand
	st     *Store
	s      storage.Store
	db     *sql.DB
	spaces []*eraseRowsSpace                  // main first
	owners map[storage.Version]map[string]int // each version's: whose each key was
	rels   map[string]bool                    // every name ever written
	used   map[storage.StoreKey]bool          // the keys a space was deleted at
	next   int                                // the last space's id
	did    []string                           // the steps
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

// land: l landed, the version's owners noted.
func (m *eraseRowsModel) land(l storage.Landing) {
	m.t.Helper()
	l.User = []string{"alice", "bob"}[m.r.Intn(2)]
	l.Email = l.User + "@example.com"
	owners := map[string]int{}
	for _, o := range m.spaces {
		owners[string(o.key)] = o.id
	}
	for _, w := range l.Writes {
		m.rels[w.Rel] = true
	}
	d, err := m.s.Land(context.Background(), l)
	if err != nil {
		m.t.Fatalf("%v: %v\n%s", l, err, strings.Join(m.did, "\n"))
	}
	m.did = append(m.did, fmt.Sprintf("%s: %s", d.Version, l.Message))
	if d.Version == "" {
		return
	}
	m.owners[d.Version] = owners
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

// live: a space, main among them.
func (m *eraseRowsModel) live() *eraseRowsSpace {
	return m.spaces[m.r.Intn(len(m.spaces))]
}

// edit: a write in one space or in two, a draft, a removal or a page
// moved, in its space or to another.
func (m *eraseRowsModel) edit() {
	a, b := m.live(), m.live()
	held := spaceEraseSQLiteRels(m.t, m.st, a.key)
	switch k := m.r.Intn(10); {
	case k < 3 || len(held) == 0:
		ws := []storage.Write{{Rel: m.rel(a), Text: m.text()}}
		if b != a {
			ws = append(ws, storage.Write{Rel: m.rel(b), Text: m.text()})
		}
		m.land(storage.Landing{Message: fmt.Sprintf("Edit %s and %s", a.key, b.key), Writes: ws})
	case k == 3:
		m.land(storage.Landing{Draft: true, Writes: []storage.Write{{Rel: m.rel(a), Text: m.text()}}})
	case k == 5: // several moves at once
		l := storage.Landing{Message: "Move many"}
		var to []string
		for _, from := range held {
			rel := m.rel(m.live())
			if slices.Contains(to, rel) || slices.Contains(spaceEraseSQLiteRels(m.t, m.st, storage.StoreKey(eraseRowsKey(rel))), rel) {
				continue
			}
			to = append(to, rel)
			l.Writes = append(l.Writes, storage.Write{Rel: rel, From: from})
		}
		if len(l.Writes) > 0 {
			m.land(l)
		}
	case k == 4:
		m.land(storage.Landing{Message: "Remove in " + string(a.key), Writes: []storage.Write{{Rel: held[m.r.Intn(len(held))]}}})
	default:
		from, to := held[m.r.Intn(len(held))], m.rel(b)
		if slices.Contains(spaceEraseSQLiteRels(m.t, m.st, b.key), to) {
			return
		}
		w := storage.Write{Rel: to, From: from}
		if m.r.Intn(3) == 0 {
			w.Text = m.text()
		}
		m.land(storage.Landing{Message: "Move " + from + " to " + to, Writes: []storage.Write{w}})
	}
}

// empty: all that sp holds removed in one version.
func (m *eraseRowsModel) empty(sp *eraseRowsSpace) {
	l := storage.Landing{Message: "Empty " + string(sp.key)}
	for _, rel := range spaceEraseSQLiteRels(m.t, m.st, sp.key) {
		l.Writes = append(l.Writes, storage.Write{Rel: rel})
	}
	if len(l.Writes) > 0 {
		m.land(l)
	}
}

// step: one thing done.
func (m *eraseRowsModel) step() {
	sp := m.live()
	switch k := m.r.Intn(20); {
	case k < 13:
		m.edit()
	case k < 17: // made, private or shared, a deleted one's name among them
		key := storage.StoreKey([]string{"dev", "ops", "~/alice/dev", "~/bob/dev", "~/bob/ops"}[m.r.Intn(5)])
		if m.at(key) != nil {
			return
		}
		m.next++
		m.spaces = append(m.spaces, &eraseRowsSpace{id: m.next, key: key})
		m.did = append(m.did, fmt.Sprintf("space %d made at %s", m.next, key))
	case sp.id == 0:
	case k == 17:
		m.empty(sp)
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
		if len(files) == 0 {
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
	for rel, e := range v.entries {
		if o := m.at(storage.StoreKey(eraseRowsKey(rel))); o == nil || o.id != x {
			want.entries[rel] = e
		}
	}
	return want, gone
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
// it was; its name is free then.
func (m *eraseRowsModel) erase(sp *eraseRowsSpace) {
	t := m.t
	kind := "shared"
	if spaceErasePrivate(sp.key) {
		kind = "private"
	}
	m.did = append(m.did, fmt.Sprintf("space %d erased at %s", sp.id, sp.key))
	fail := func(format string, args ...any) {
		t.Helper()
		t.Fatalf("%s\n%s", fmt.Sprintf(format, args...), strings.Join(m.did, "\n"))
	}
	want, gone := m.without(m.view(), sp.id)
	si, err := m.st.WriteSpaceIntent(eraseRowsOf(sp.key))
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
	m.erased["all"]++
	m.erased[kind]++
	if m.used[sp.key] {
		m.erased["a name used again"]++
	}
	m.used[sp.key] = true
}

// Random histories of two users' spaces, made, written in, pages moved in
// and out, emptied, deleted for good and their names used again: every other space's pages, histories, Deleted
// Pages and versions stay as they were, and the database opens again.
func TestSpaceEraseSQLiteRandomHistories(t *testing.T) {
	const histories, steps = 40, 90
	erased := map[string]int{}
	for seed := range int64(histories) {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			st, s, db := eraseRowsWiki(t)
			m := &eraseRowsModel{t: t, r: rand.New(rand.NewSource(seed)), st: st, s: s, db: db, spaces: []*eraseRowsSpace{{key: "main"}},
				owners: map[storage.Version]map[string]int{}, rels: map[string]bool{}, used: map[storage.StoreKey]bool{}, erased: erased}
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
	for _, kind := range []string{"shared", "private", "a name used again"} {
		if erased[kind] == 0 {
			t.Errorf("no space erased of the kind %q: %v", kind, erased)
		}
	}
}
