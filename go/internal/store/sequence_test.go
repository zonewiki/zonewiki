package store

// A landing across stores cut into a sequence (LandSequence) on two
// repositories, main and dev (routedStore): gains before losses, a task
// landing's rounds keeping its barriers, a Body part first, the trailer
// per kind and the tasks per part; refused whole before anything is
// written; and with one store, LandWrites byte for byte.

import (
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/history"
	"zonewiki/internal/storage"
)

// sequenceSays: a Sequence of kind whose parts say "<key> loses" or
// "<key> gains" (SequencePart.Loses), " in round <n>" after it in a
// round after the first.
func sequenceSays(kind string) Sequence {
	return Sequence{Kind: kind, Say: func(p SequencePart) commitwords.Subject {
		say := commitwords.Subject(p.Key) + " gains"
		if p.Loses() {
			say = commitwords.Subject(p.Key) + " loses"
		}
		if p.Round > 0 {
			say += commitwords.Subject(fmt.Sprintf(" in round %d", p.Round+1))
		}
		return say
	}}
}

// sequenceBarrier: w with a barrier after it (Durable).
func sequenceBarrier(w storage.Write) storage.Write {
	w.Durable = true
	return w
}

// sequenceUpload: the write of an upload's bytes "png" at rel (Body).
func sequenceUpload(rel string) storage.Write {
	w := storage.Write{Rel: rel, Size: 3}
	w.Body = func(to io.Writer) error { _, err := to.Write([]byte("png")); return err }
	return w
}

// sequenceLastMessage: r's last commit message, without the newlines
// git ends it with.
func sequenceLastMessage(r *repo) string {
	return strings.TrimRight(r.RunGit("log", "-1", "--format=%B").Stdout, "\n")
}

// sequenceFile: the text of the wiki's rel in r's folder ("" where none).
func sequenceFile(r *repo, rel string) string {
	b, _ := os.ReadFile(filepath.Join(r.dir(), filepath.FromSlash(strings.TrimPrefix(rel, string(r.key)+"/"))))
	return string(b)
}

// With one store (every rel in main, whether or not there are others),
// LandSequence is LandWrites with the Landing as handed: the same commit
// message (no trailer, Say never called), tree and Landed as a twin
// store's LandWrites.
func TestSequenceOneStoreIsLandWritesByteForByte(t *testing.T) {
	t.Parallel()
	if openStore != nil {
		t.Skip("the wiki kept in another store")
	}
	noSay := Sequence{Kind: SequenceMove, Say: func(SequencePart) commitwords.Subject { t.Error("Say called for one store"); return "x" }}
	landing := func(prefix string) Landing {
		text := "# moved\n"
		return Landing{User: "alice", Message: "Rename index to moved", Writes: []storage.Write{
			{Rel: prefix + "moved.md", From: prefix + "index.md", Text: &text},
			routedText(prefix+"notes/new.md", "# new\n"),
		}, Expect: []storage.Expect{{Rel: prefix + "notes/new.md"}}}
	}
	oneStore := func() (*Store, *repo) {
		st := gitStoreRepo(t)
		gitStoreWrite(t, st, "main/index.md", "# index\n")
		if _, err := st.Land(Landing{Message: "Add index", Paths: []string{filepath.Join(st.Cfg.Data, "main", "index.md")}}); err != nil {
			t.Fatal(err)
		}
		st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
		return st, gitStoreMain(st)
	}
	split := func() (*Store, *repo) { st, main, _, _ := routedStore(t); return st, main }
	for name, open := range map[string]func() (*Store, *repo){"a started wiki": oneStore, "a store per space, main alone": split} {
		prefix := "main/"
		st, r := open()
		twin, tr := open()
		s, err := st.LandSequence(t.Context(), landing(prefix), noSay)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		d, err := twin.LandWrites(t.Context(), landing(prefix))
		if err != nil {
			t.Fatalf("%s: twin: %v", name, err)
		}
		if s.ID != "" || len(s.Parts) != 1 {
			t.Errorf("%s: %+v, want one part, no id", name, s)
		}
		got, want := s.Merged(), d
		if got.Version == "" || got.Version == got.Parent {
			t.Errorf("%s: no version made: %+v", name, got)
		}
		if gm, wm := sequenceLastMessage(r), sequenceLastMessage(tr); gm != wm || gm != "Rename index to moved" {
			t.Errorf("%s: message %q, twin's %q", name, gm, wm)
		}
		if gt, wt := r.RunGit("rev-parse", "HEAD^{tree}").Stdout, tr.RunGit("rev-parse", "HEAD^{tree}").Stdout; gt != wt {
			t.Errorf("%s: tree %s, twin's %s", name, gt, wt)
		}
		if !slices.Equal(got.Changed, want.Changed) || !slices.Equal(got.Written, want.Written) || got.Tells != want.Tells ||
			len(got.Failed) != len(want.Failed) || !slices.Equal(slices.Sorted(maps.Keys(got.At)), slices.Sorted(maps.Keys(want.At))) {
			t.Errorf("%s: Landed %+v, twin's %+v", name, got, want)
		}
	}
}

// A move from main to dev, handed loss first: dev's part (it gains)
// lands first, then main's (it only removes), each with its own words
// and the one id; Merged holds both, the first part's version.
func TestSequenceCutGainsBeforeLosses(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "unused", Writes: []storage.Write{
		{Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "dev/moved.md"}}}, sequenceSays(SequenceMove))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(s.ID) || len(s.Parts) != 2 {
		t.Fatalf("%+v, want two parts and a 16-hex id", s)
	}
	if !slices.Equal(s.Parts[0].Changed, []string{"dev/moved.md"}) || !slices.Equal(s.Parts[1].Changed, []string{"main/index.md"}) {
		t.Errorf("parts changed %q then %q, want dev's gain then main's loss", s.Parts[0].Changed, s.Parts[1].Changed)
	}
	commits := heard()
	if len(commits) != 2 || commits[0].Sha.Store != "dev" || commits[1].Sha.Store != "main" {
		t.Errorf("commits heard %+v, want dev's then main's", commits)
	}
	if got := sequenceLastMessage(dev); got != "dev gains\n\nZone-Move: "+s.ID {
		t.Errorf("dev's message %q", got)
	}
	if got := sequenceLastMessage(main); got != "main loses\n\nZone-Move: "+s.ID {
		t.Errorf("main's message %q", got)
	}
	if sequenceFile(dev, "dev/moved.md") != "# main\n" || sequenceFile(main, "main/index.md") != "" {
		t.Errorf("files after: dev %q, main %q", sequenceFile(dev, "dev/moved.md"), sequenceFile(main, "main/index.md"))
	}
	m := s.Merged()
	if m.Version != s.Parts[0].Version || !slices.Equal(m.Changed, []string{"dev/moved.md", "main/index.md"}) || !m.Tells {
		t.Errorf("Merged %+v", m)
	}
	if _, ok := m.At["dev/moved.md"]; !ok {
		t.Errorf("Merged's At %v lacks dev/moved.md", m.At)
	}
	if (SequenceLanded{}).Merged().Version != "" {
		t.Error("Merged of no part made a version")
	}
}

// Expect, Paths and Also go to the parts of their stores: an Expect to
// the part that writes its rel, else its store's first; Paths and Also
// to their store's first part; one of a store the sequence writes
// nothing in is refused.
func TestSequenceCutPutsExpectsAndAlsoInTheirParts(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	loose := filepath.Join(dev.dir(), "loose.md")
	rewrite := "o\n"
	l := Landing{Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "dev/old.md", Text: &rewrite, Durable: true}, routedText("main/b.md", "b\n"), routedText("dev/c.md", "c\n"),
	}, Expect: []storage.Expect{{Rel: "main/b.md"}, {Rel: "dev/index.md"}}, Also: []string{loose}, Paths: []string{filepath.Join(main.dir(), "index.md")}}
	parts, err := st.cutSequence(l)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range parts {
		var exp []string
		for _, e := range p.l.Expect {
			exp = append(exp, e.Rel)
		}
		got = append(got, string(p.Key)+" "+strings.Join(partRels(p.l.Writes), ",")+" expect "+strings.Join(exp, ",")+
			" also "+strings.Join(p.l.Also, ",")+" paths "+strings.Join(p.l.Paths, ","))
	}
	want := []string{
		"main main/a.md expect  also  paths " + filepath.Join(main.dir(), "index.md"),
		"dev dev/old.md expect dev/index.md also " + loose + " paths ",
		"main main/b.md expect main/b.md also  paths ",
		"dev dev/c.md expect  also  paths ",
	}
	if !slices.Equal(got, want) {
		t.Errorf("parts\n%q\nwant\n%q", got, want)
	}
	l.Writes = l.Writes[:1]
	l.Also, l.Paths = nil, nil
	if _, err := st.cutSequence(l); err == nil {
		t.Error("an Expect of dev, which the sequence writes nothing in, not refused")
	}
}

// The rounds: cut at every barrier, a run of segments of one store kept
// as one round; a segment of several stores a round of its own.
func TestSequenceRoundsJoinOneStoresRun(t *testing.T) {
	t.Parallel()
	w := func(durable bool) storage.Write { return storage.Write{Rel: "x", Durable: durable} }
	for name, c := range map[string]struct {
		ws   []storage.Write
		keys []storage.StoreKey
		want [][2]int
	}{
		"no barrier":         {[]storage.Write{w(false), w(false)}, []storage.StoreKey{"main", "dev"}, [][2]int{{0, 2}}},
		"gains then losses":  {[]storage.Write{w(false), w(true), w(false), w(true)}, []storage.StoreKey{"main", "dev", "main", "dev"}, [][2]int{{0, 2}, {2, 4}}},
		"one store's run":    {[]storage.Write{w(true), w(true), w(false), w(false)}, []storage.StoreKey{"main", "main", "dev", "main"}, [][2]int{{0, 2}, {2, 4}}},
		"then another store": {[]storage.Write{w(true), w(true)}, []storage.StoreKey{"main", "dev"}, [][2]int{{0, 1}, {1, 2}}},
	} {
		if got := sequenceRounds(c.ws, c.keys); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// Two task files swapping tasks across stores, as writePlanned hands
// them (each file with what it gains, a barrier, each with its plan
// alone, a barrier): landed in rounds, every store's gains then every
// store's losses, never refused as NamedTwice; at every step of every
// part each task is in some file on disk; Placing is called once per
// part, its placed before the next part's Placing.
func TestSequenceCutTaskRoundsKeepBarriers(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	const mainRel, devRel = "main/_tasks/tasks.json", "dev/_tasks/tasks.json"
	for _, w := range []storage.Write{routedText(mainRel, `["t1"]`), routedText(devRel, `["t2"]`)} {
		if _, err := st.LandWrites(t.Context(), Landing{Message: "Add tasks", Writes: []storage.Write{w}}); err != nil {
			t.Fatal(err)
		}
	}
	gains := []storage.Write{routedText(mainRel, `["t1","t2"]`), routedText(devRel, `["t2","t1"]`)}
	losses := []storage.Write{routedText(mainRel, `["t2"]`), routedText(devRel, `["t1"]`)}
	gains[1].Durable, losses[1].Durable = true, true
	var placings, held int
	st.Steps = func(step Step, l Landing) error {
		both := sequenceFile(main, mainRel) + sequenceFile(dev, devRel)
		for _, id := range []string{"t1", "t2"} {
			if !strings.Contains(both, id) {
				t.Errorf("at %s of %q: %s in no file (%s)", step, l.Message, id, both)
			}
		}
		return nil
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", AsksNoRoom: true, Writes: slices.Concat(gains, losses),
		Placing: func() func() {
			placings++
			if held++; held > 1 {
				t.Error("Placing called while another part's is held")
			}
			return func() { held-- }
		}}, sequenceSays(SequenceTasks))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Parts) != 4 || placings != 4 || held != 0 {
		t.Errorf("%d parts, %d placings, %d held, want 4, 4, 0", len(s.Parts), placings, held)
	}
	for i, want := range []string{mainRel, devRel, mainRel, devRel} {
		if i < len(s.Parts) && !slices.Equal(s.Parts[i].Changed, []string{want}) {
			t.Errorf("part %d changed %q, want %s", i+1, s.Parts[i].Changed, want)
		}
	}
	if sequenceFile(main, mainRel) != `["t2"]` || sequenceFile(dev, devRel) != `["t1"]` {
		t.Errorf("after: main %s, dev %s", sequenceFile(main, mainRel), sequenceFile(dev, devRel))
	}
	if got := main.RunGit("log", "--format=%s", "-2").Stdout; got != "main gains in round 2\nmain gains\n" {
		t.Errorf("main's commits %q, want its gain then its loss", got)
	}
}

// What LandWrites answers for itself is handed to it as it is: files
// on disk alone in two stores (ErrAcrossStores) and a path outside the
// wiki, one part, no id.
func TestSequenceHandsLandWritesItsOwnRefusals(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	for name, l := range map[string]Landing{
		"files on disk in both": {Message: "x", Paths: []string{filepath.Join(main.dir(), "index.md"), filepath.Join(dev.dir(), "index.md")}},
		"a path outside":        {Message: "x", Writes: []storage.Write{routedText("main/a.md", "a\n")}, Also: []string{t.TempDir()}},
	} {
		s, err := st.LandSequence(t.Context(), l, sequenceSays(SequenceMove))
		if err == nil || s.ID != "" || len(s.Parts) != 1 {
			t.Errorf("%s: %+v, %v, want LandWrites' refusal", name, s, err)
		}
	}
}

// A kept page moved From another store is refused, the wiki's refusal
// across stores, nothing written in either; the caller hands its text.
func TestSequenceRefusesFromAcrossStores(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("dev/a.md", "a\n"), {Rel: "dev/index.md", From: "main/index.md"},
	}}, sequenceSays(SequenceMove))
	if !errors.Is(err, storage.ErrAcrossStores) || err.Error() != msgAcrossStoresText {
		t.Errorf("%v, want the refusal across stores", err)
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
	if got := heard(); len(got) > 0 {
		t.Errorf("the hook heard %+v", got)
	}
}

// Refused whole, nothing written: a kind that is none of the four, no
// Say, a part Say says nothing for, a draft across stores, a rel in no
// store, an Expect in none, a path or an Also of a store it writes
// nothing in, an upload whose bytes can't be read.
func TestSequenceRefusedWholeNothingWritten(t *testing.T) {
	t.Parallel()
	st, main, dev, heard := routedStore(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	l := Landing{User: "alice", Writes: []storage.Write{routedText("main/a.md", "a\n"), routedText("dev/b.md", "b\n")}}
	draft := l
	draft.Draft = true
	silent := sequenceSays(SequenceTag)
	silent.Say = func(p SequencePart) commitwords.Subject {
		return map[storage.StoreKey]commitwords.Subject{"main": "main"}[p.Key]
	}
	for name, c := range map[string]struct {
		l   Landing
		seq Sequence
	}{
		"unknown kind":                           {l, sequenceSays("rename")},
		"no Say":                                 {l, Sequence{Kind: SequenceMove}},
		"a silent part":                          {l, silent},
		"a draft":                                {draft, sequenceSays(SequenceMove)},
		"a From in no store":                     {Landing{Writes: []storage.Write{routedText("main/a.md", "a\n"), {Rel: "dev/b.md", From: "nowhere/x.md"}}}, sequenceSays(SequenceMove)},
		"a write in no store":                    {Landing{Writes: []storage.Write{routedText("main/a.md", "a\n"), routedText("dev/b.md", "b\n"), routedText("nowhere/x.md", "x\n")}}, sequenceSays(SequenceMove)},
		"an Expect in no store":                  {Landing{Writes: l.Writes, Expect: []storage.Expect{{Rel: "nowhere/x.md"}}}, sequenceSays(SequenceMove)},
		"a path of a store it writes nothing in": {Landing{Writes: l.Writes[:1], Paths: []string{filepath.Join(dev.dir(), "index.md")}}, sequenceSays(SequenceMove)},
		"an Also of a store it writes nothing in":      {Landing{Writes: l.Writes[:1], Also: []string{filepath.Join(dev.dir(), "index.md")}}, sequenceSays(SequenceMove)},
		"a rel removed, then written again":            {Landing{Writes: []storage.Write{{Rel: "main/index.md"}, routedText("main/index.md", "x\n"), routedText("dev/b.md", "b\n")}}, sequenceSays(SequenceMove)},
		"an upload of a later part that can't be read": {Landing{Writes: []storage.Write{routedText("main/a.md", "a\n"), {Rel: "dev/p.png", Size: 3, Body: func(io.Writer) error { return errors.New("the disk refuses") }}}}, sequenceSays(SequenceMove)},
		"a rel removed, then moved from":               {Landing{Writes: []storage.Write{{Rel: "main/index.md"}, {Rel: "main/m.md", From: "main/index.md"}, routedText("dev/b.md", "b\n")}}, sequenceSays(SequenceMove)},
	} {
		if s, err := st.LandSequence(t.Context(), c.l, c.seq); err == nil || len(s.Parts) > 0 {
			t.Errorf("%s: %+v, %v, want refused", name, s, err)
		}
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
	if got := heard(); len(got) > 0 {
		t.Errorf("the hook heard %+v", got)
	}
}

// sequencePartsSaidAs: what an assistant's landing says, its summary
// and source naming the other store, which no part may carry.
const sequencePartsSaidAs = "Move it: dev's secret plan (MCP)\n\nAssistant: Claude\nSource: https://dev.example/secret"

// Each part of a sequence, of every kind, is said in its own words and
// the assistant's mark alone: no summary, no source, no other store's
// name; a landing in one store keeps its message whole.
func TestSequencePartsSayNoSummaryNorSource(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	for i, c := range []struct{ kind, key string }{
		{SequenceMove, "Zone-Move"}, {SequenceTasks, "Zone-Move"}, {SequenceTag, "Zone-Step"},
	} {
		n := string(rune('a' + i))
		s, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: sequencePartsSaidAs, Writes: []storage.Write{
			routedText("main/"+n+".md", n), routedText("dev/"+n+".md", n),
		}}, sequenceSays(c.kind))
		if err != nil {
			t.Fatalf("%s: %v", c.kind, err)
		}
		for _, r := range []*repo{main, dev} {
			got := sequenceLastMessage(r)
			if want := string(r.key) + " gains (MCP)\n\nAssistant: Claude\n" + c.key + ": " + s.ID; got != want {
				t.Errorf("%s: %s's message %q, want %q", c.kind, r.key, got, want)
			}
			other := map[*repo]string{main: "dev", dev: "main"}[r]
			for _, never := range []string{"secret", "Source", other} {
				if strings.Contains(got, never) {
					t.Errorf("%s: %s's message %q says %q", c.kind, r.key, got, never)
				}
			}
			if files := r.RunGit("show", "--format=", "--name-only", "HEAD").Stdout; strings.TrimSpace(files) != n+".md" {
				t.Errorf("%s: %s's commit holds %q, want its own %s.md alone", c.kind, r.key, files, n)
			}
		}
	}
	if _, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: sequencePartsSaidAs, Writes: []storage.Write{
		routedText("dev/one.md", "one"),
	}}, sequenceSays(SequenceMove)); err != nil {
		t.Fatal(err)
	}
	if got := sequenceLastMessage(dev); got != sequencePartsSaidAs {
		t.Errorf("a landing in one store said %q, want its message whole", got)
	}
}

// A part's words are one line: words with a paragraph of their own (a
// note, another mark, a mark after a cut line) are refused, nothing
// written; the mark reads back after an assistant's trailer.
func TestSequenceMarkReadBack(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Message: "Move (MCP)\n\nAssistant: claude", Writes: []storage.Write{
		routedText("main/a.md", "a"), routedText("dev/a.md", "a"),
	}}, sequenceSays(SequenceMove))
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range []*repo{main, dev} {
		if got, want := sequenceLastMessage(r), string(r.key)+" gains (MCP)\n\nAssistant: claude\nZone-Move: "+s.ID; got != want {
			t.Errorf("%s's message %q, want %q", r.key, got, want)
		}
		if m := history.CommitMarkOfMessage(sequenceLastMessage(r)); m.Move != s.ID || m.Assistant != "claude" {
			t.Errorf("%s's mark %+v, want move %s by claude", r.key, m, s.ID)
		}
	}
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	for name, say := range map[string]commitwords.Subject{
		"a note":           "x\n\nA note",
		"another mark":     "x\n\nZone-Move: 00000000000000aa",
		"after a cut line": "x\n\n# ------------------------ >8 ------------------------\nZone-Step: 00000000000000aa",
	} {
		marked := sequenceSays(SequenceMove)
		marked.Say = func(SequencePart) commitwords.Subject { return say }
		if s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
			routedText("main/b.md", "b"), routedText("dev/b.md", "b"),
		}}, marked); err == nil || len(s.Parts) > 0 {
			t.Errorf("%s: %+v, %v, want refused", name, s, err)
		}
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
}

// Each part names in its trailers only the tasks of its own files
// (Sequence.Tasks of its writes' rels), after the sequence's mark.
func TestSequenceTaskTrailersPerPart(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	seq := sequenceSays(SequenceTasks)
	seq.Tasks = func(rels []string) []string {
		var ids []string
		for _, rel := range rels {
			ids = append(ids, map[string]string{"main/_tasks/tasks.json": "m1", "dev/_tasks/tasks.json": "d1"}[rel])
		}
		return ids
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/_tasks/tasks.json", `["m1"]`), routedText("dev/_tasks/tasks.json", `["d1"]`),
	}}, seq)
	if err != nil {
		t.Fatal(err)
	}
	for r, id := range map[*repo]string{main: "m1", dev: "d1"} {
		if got, want := sequenceLastMessage(r), string(r.key)+" gains\n\nZone-Move: "+s.ID+"\nTask: "+id; got != want {
			t.Errorf("%s's message %q, want %q", r.key, got, want)
		}
	}
}

// The room of the whole sequence is asked before its first part: two
// parts that each fit but not together are refused whole.
func TestSequenceRoomAskedForAllPartsFirst(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	freshUsage(t, st)
	used, err := st.UsedBytes(true)
	if err != nil {
		t.Fatal(err)
	}
	s := *st.Settings()
	s.StorageMax = used + 150
	st.Current.Store(&s)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	hundred := strings.Repeat("x", 100)
	_, err = st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{routedText("main/a.md", hundred), routedText("dev/a.md", hundred)},
		Expect: []storage.Expect{{Rel: "main/a.md"}, {Rel: "dev/a.md"}}}, sequenceSays(SequenceTag))
	if err == nil {
		t.Error("200 bytes into 150 of room not refused")
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
}

// A removal ahead of a later round (a barrier after it) would land
// before that round's gains: refused, nothing written.
func TestSequenceRemovalBeforeALaterRoundRefused(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	befores := []string{routedRepoState(t, main), routedRepoState(t, dev)}
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/index.md", Durable: true}, routedText("dev/b.md", "b\n"),
	}}, sequenceSays(SequenceMove))
	if err == nil {
		t.Error("a removal before a later round's gain not refused")
	}
	for i, r := range []*repo{main, dev} {
		if after := routedRepoState(t, r); after != befores[i] {
			t.Errorf("%s changed:\n%s\nwas\n%s", r.key, after, befores[i])
		}
	}
}

// Merged names each rel once, though it landed in two rounds.
func TestSequenceMergedNamesEachRelOnce(t *testing.T) {
	t.Parallel()
	at := func(rels ...string) storage.Landed { return storage.Landed{Changed: rels, Written: rels} }
	m := SequenceLanded{Parts: []storage.Landed{at("main/t.json", "main/u.json"), at("dev/t.json"), at("main/t.json")}}.Merged()
	want := []string{"main/t.json", "main/u.json", "dev/t.json"}
	if !slices.Equal(m.Changed, want) || !slices.Equal(m.Written, want) {
		t.Errorf("Merged changed %q, written %q, want %q", m.Changed, m.Written, want)
	}
}

// The sequence's trailers come before the co-writers': bob's draft of
// dev/index.md taken into dev's part names him after Zone-Move.
func TestSequenceTrailerBeforeCoWriters(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "bob", Draft: true, Writes: []storage.Write{routedText("dev/index.md", "bob's\n")}}); err != nil {
		t.Fatal(err)
	}
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), routedText("dev/index.md", "alice's\n"),
	}}, sequenceSays(SequenceMove))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := sequenceLastMessage(dev), "dev gains\n\nZone-Move: "+s.ID+"\n"+storage.CoWriterTrailer("bob"); got != want {
		t.Errorf("dev's message %q, want %q", got, want)
	}
	if got := sequenceLastMessage(main); strings.Contains(got, "bob") {
		t.Errorf("main's message %q names dev's co-writer", got)
	}
}

// A part that only moves a file within its store is told Moves alone
// (it neither puts nor loses) and lands after the part that puts.
func TestSequenceMoveOnlyPart(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	var told []SequencePart
	seq := sequenceSays(SequenceMove)
	say := seq.Say
	seq.Say = func(p SequencePart) commitwords.Subject { told = append(told, p); return say(p) }
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		{Rel: "main/moved.md", From: "main/index.md"}, routedText("dev/a.md", "a\n"),
	}}, seq)
	if err != nil {
		t.Fatal(err)
	}
	want := []SequencePart{{Key: "dev", Puts: true}, {Key: "main", Moves: true}}
	if !slices.Equal(told, want) || told[1].Loses() {
		t.Errorf("Say told %+v, want %+v", told, want)
	}
	if len(s.Parts) != 2 || sequenceFile(main, "main/moved.md") != "# main\n" || sequenceFile(dev, "dev/a.md") != "a\n" {
		t.Errorf("%+v: files not as moved", s)
	}
}

// A store that puts and removes in one round does so in two parts, its
// removal after every store's gain: where dev's gain is refused
// (dev/moved.md put there after main's gain landed), main's a.md has
// landed but its index.md is still there, never in neither store.
func TestSequenceRemovalAfterEveryGain(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	st.Steps = func(step Step, _ Landing) error {
		if step == StepPart && sequenceFile(dev, "dev/moved.md") == "" {
			return os.WriteFile(filepath.Join(dev.dir(), "moved.md"), []byte("dev's\n"), 0o644)
		}
		return nil
	}
	var told []SequencePart
	seq := sequenceSays(SequenceMove)
	say := seq.Say
	seq.Say = func(p SequencePart) commitwords.Subject { told = append(told, p); return say(p) }
	s, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), {Rel: "main/index.md"}, routedText("dev/moved.md", "# main\n"),
	}, Expect: []storage.Expect{{Rel: "dev/moved.md"}}}, seq)
	want := []SequencePart{{Key: "main", Puts: true}, {Key: "dev", Puts: true}, {Key: "main", Removes: true}}
	if !slices.Equal(told, want) {
		t.Errorf("Say told %+v, want %+v", told, want)
	}
	if !errors.Is(err, storage.ErrChanged) || len(s.Parts) != 2 {
		t.Errorf("%+v, %v, want main's gain landed, dev's ErrChanged", s, err)
	}
	if sequenceFile(main, "main/index.md") != "# main\n" || sequenceFile(main, "main/a.md") != "a\n" || sequenceFile(dev, "dev/moved.md") != "dev's\n" {
		t.Errorf("main/index.md %q, main/a.md %q, dev/moved.md %q: index.md must stay in main", sequenceFile(main, "main/index.md"),
			sequenceFile(main, "main/a.md"), sequenceFile(dev, "dev/moved.md"))
	}
}

// A part whose co-writers can't be named (bob's draft of dev/notes.md
// unreadable) refuses the sequence before its first part, main's, lands.
func TestSequenceCoWritersAskedBeforeTheFirstPart(t *testing.T) {
	t.Parallel()
	st, main, dev, _ := routedStore(t)
	if _, err := st.LandWrites(t.Context(), Landing{User: "bob", Draft: true, Writes: []storage.Write{routedText("dev/notes.md", "bob's\n")}}); err != nil {
		t.Fatal(err)
	}
	notes := filepath.Join(dev.dir(), "notes.md")
	if err := os.Remove(notes); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(notes, 0o755); err != nil {
		t.Fatal(err)
	}
	before := routedRepoState(t, main)
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		routedText("main/a.md", "a\n"), routedText("dev/notes.md", "alice's\n"),
	}}, sequenceSays(SequenceMove))
	if err == nil || !strings.Contains(err.Error(), "co-writers") {
		t.Errorf("%v, want refused as bob's draft can't be read", err)
	}
	if after := routedRepoState(t, main); after != before {
		t.Errorf("main changed:\n%s\nwas\n%s", after, before)
	}
}

// A task landing's gains behind a registry written first (its own
// barrier) land in the second round and are told they gain: no part of
// it loses, as none removes a file.
func TestSequenceGainsBehindARegistryGain(t *testing.T) {
	t.Parallel()
	st, _, _, _ := routedStore(t)
	var told []SequencePart
	seq := sequenceSays(SequenceTasks)
	seq.Say = func(p SequencePart) commitwords.Subject { told = append(told, p); return "part" }
	_, err := st.LandSequence(t.Context(), Landing{User: "alice", Writes: []storage.Write{
		sequenceBarrier(routedText("main/_lists.json", "{}")), routedText("main/_tasks/tasks.json", `["t1","t2"]`),
		sequenceBarrier(routedText("dev/_tasks/tasks.json", `["t2","t1"]`)), routedText("main/_tasks/tasks.json", `["t2"]`),
	}}, seq)
	if err != nil {
		t.Fatal(err)
	}
	if len(told) != 4 || told[1].Round != 1 || slices.ContainsFunc(told, SequencePart.Loses) {
		t.Errorf("Say told %+v, want four parts, the gains in round 2, none losing", told)
	}
}
