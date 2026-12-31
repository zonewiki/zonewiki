// The history's contract (RunHistory): the versions newest first, a scope
// picking versions while Files lists all of a version's files, the zero
// Scope reading nothing, "not in this version" (ErrNotExist) and "no such
// version" (ErrNoVersion) kept apart from "failed", a walk that fails
// part way an error, a text the store lost never "none", a merge's files
// alike in Log, Change and Changes, many versions read at once as one at
// a time. Each store makes its versions in its own way (HistoryKit);
// every store keeps a History (storage.Store), each operation of it.

package storagetest

import (
	"context"
	"errors"
	"io"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/storage"
)

// HistoryStep: one version a contract's store is made with, oldest first.
type HistoryStep struct {
	User    string // its author, as the wiki names the user
	Message string
	At      time.Time // to the second
	// AuthorAt: when its author wrote it, to the second, in the author's
	// zone; zero: At (a version a remote brought, or rebased, has another).
	AuthorAt time.Time
	Put      map[string]string // rel to its new text
	Remove   []string
	Move     map[string]string // to rel from rel, the text kept (where Put gives the to rel none)
}

// HistoryKit: how a store's tests make a store with versions, and break
// it, for the contract.
type HistoryKit struct {
	// Make: a store of rules holding steps' versions (their versions in
	// the steps' order), then unversioned's files written beside them.
	Make func(t *testing.T, rules storage.NameRules, steps []HistoryStep, unversioned map[string]string) (storage.History, []storage.Version)
	// Break: every history read of h fails from now on, in the store's
	// own way (git: a repository git can't read).
	Break func(t *testing.T, h storage.History)
	// LoseVersion: the record of v gone, so a walk past it fails; nil
	// where the store can't lose one.
	LoseVersion func(t *testing.T, h storage.History, v storage.Version)
	// LoseText: rel's text in v gone while v still lists rel (git: its
	// blob); nil where the store can't lose one.
	LoseText func(t *testing.T, h storage.History, v storage.Version, rel string)
	// Merged: a store whose newest version merges two lines, and its
	// versions (the base, each line's, the merge); nil where the store
	// has no merges.
	Merged func(t *testing.T, rules storage.NameRules) (storage.History, []storage.Version)
}

// historyAt: the contract wiki's version times.
var historyAt = time.Date(2026, 3, 1, 9, 0, 0, 0, time.UTC)

// historySteps: the contract wiki's versions: v0 alice's first, v1 bob's
// change in two folders (written years before, at +09:00), v2 a move, v3 a removal, v4 a change in a folder
// named in another case and a move out of other/.
func historySteps() []HistoryStep {
	at := func(h int) time.Time { return historyAt.Add(time.Duration(h) * time.Hour) }
	return []HistoryStep{
		{User: "alice", Message: "first", At: at(0), Put: map[string]string{
			"main/index.md": "# Home\r\nline\r\n", "main/notes/a.md": "# A\nold\n", "main/notes/b.md": "# B\nmoved text\n", "main/_tasks/t.json": "{}\n"}},
		{User: "bob", Message: "two folders", At: at(1), AuthorAt: time.Date(2020, 1, 2, 23, 30, 0, 0, time.FixedZone("", 9*3600)), Put: map[string]string{"main/notes/a.md": "# A\nnew\n", "main/other/x.md": "# X\n"}},
		{User: "alice", Message: "a move", At: at(2), Move: map[string]string{"main/notes/c.md": "main/notes/b.md"}},
		{User: "bob", Message: "a removal", At: at(3), Remove: []string{"main/notes/a.md"}},
		{User: "alice", Message: "in another case", At: at(4), Put: map[string]string{"main/Other/y.md": "# Y\n"},
			Move: map[string]string{"main/archive/x.md": "main/other/x.md"}},
	}
}

// historyUnversioned: what lies beside the versions: index.md changed,
// new.md never versioned.
var historyUnversioned = map[string]string{"main/index.md": "# Home\nedited\n", "main/new.md": "# New\n"}

// RunHistory: the history's contract, of the stores kit makes: each
// case a subtest.
func RunHistory(t *testing.T, kit HistoryKit) {
	t.Helper()
	make := func(t *testing.T) (storage.History, []storage.Version) {
		return kit.Make(t, Rules(), historySteps(), historyUnversioned)
	}
	for name, f := range map[string]func(t *testing.T, h storage.History, v []storage.Version){
		"Log":            historyLog,
		"LogPicks":       historyLogPicks,
		"LogLines":       historyLogLines,
		"Change":         historyChange,
		"VersionForm":    historyVersionForm,
		"Changes":        historyBatch,
		"TextAt":         historyTextAt,
		"TextsAt":        historyTextsAt,
		"CopySizeSameAt": historyCopySizeSameAt,
		"Diff":           historyDiff,
		"Deleted":        historyDeleted,
		"Unversioned":    historyUnversionedFiles,
		"Untracked": func(t *testing.T, h storage.History, _ []storage.Version) {
			historyUntracked(t, h, kit.Break)
		},
		"ZeroScope":    func(t *testing.T, h storage.History, _ []storage.Version) { historyZeroScope(t, h, kit.Break) },
		"BadScope":     historyBadScope,
		"EndedContext": historyEndedContext,
		"FailedIsNoAnswer": func(t *testing.T, h storage.History, v []storage.Version) {
			historyFailed(t, h, v, kit.Break)
		},
	} {
		t.Run(name, func(t *testing.T) { t.Parallel(); h, v := make(t); f(t, h, v) })
	}
	t.Run("LogOfAMove", func(t *testing.T) {
		t.Parallel()
		h, v := kit.Make(t, Rules(), historyMoveSteps(), nil)
		historyLogOfAMove(t, h, v, false)
	})
	t.Run("LogLinesOfAMove", func(t *testing.T) {
		t.Parallel()
		h, v := kit.Make(t, Rules(), historyMoveSteps(), nil)
		historyLogOfAMove(t, h, v, true)
	})
	t.Run("NameTakenAgain", func(t *testing.T) {
		t.Parallel()
		h, v := kit.Make(t, Rules(), historyTakenAgainSteps(), nil)
		historyTakenAgain(t, h, v)
	})
	t.Run("DeletedTwice", func(t *testing.T) {
		t.Parallel()
		h, v := kit.Make(t, Rules(), historyDeletedTwiceSteps(), nil)
		historyDeletedTwice(t, h, v)
	})
	t.Run("LogAuthorCoWrote", func(t *testing.T) {
		t.Parallel()
		h, v := kit.Make(t, Rules(), historyCoWroteSteps(), nil)
		historyLogAuthorCoWrote(t, h, v)
	})
	t.Run("LogNoFileAndFoldersFile", func(t *testing.T) {
		t.Parallel()
		h, v := kit.Make(t, Rules(), historyNoFileSteps(), nil)
		historyLogNoFileAndFoldersFile(t, h, v)
	})
	t.Run("WalkFailingPartWay", func(t *testing.T) {
		if kit.LoseVersion == nil {
			t.Skip("the store can't lose a version")
		}
		t.Parallel()
		h, v := make(t)
		historyWalkFails(t, h, v, kit.LoseVersion)
	})
	t.Run("LostText", func(t *testing.T) {
		if kit.LoseText == nil {
			t.Skip("the store can't lose a text")
		}
		t.Parallel()
		h, v := make(t)
		historyLostText(t, h, v, kit.LoseText)
	})
	t.Run("Merge", func(t *testing.T) {
		if kit.Merged == nil {
			t.Skip("the store has no merges")
		}
		t.Parallel()
		h, v := kit.Merged(t, Rules())
		historyMerge(t, h, v)
	})
}

// historyMoveSteps: v0 a.md of five lines, v1 its move to b.md, the text
// kept, v2 b.md's move to c.md with its last line changed.
func historyMoveSteps() []HistoryStep {
	at := func(h int) time.Time { return historyAt.Add(time.Duration(h) * time.Hour) }
	return []HistoryStep{
		{User: "alice", Message: "five lines", At: at(0), Put: map[string]string{"main/a.md": "1\n2\n3\n4\n5\n"}},
		{User: "alice", Message: "moved", At: at(1), Move: map[string]string{"main/b.md": "main/a.md"}},
		{User: "alice", Message: "moved, changed", At: at(2), Move: map[string]string{"main/c.md": "main/b.md"}, Put: map[string]string{"main/c.md": "1\n2\n3\n4\nfive\n"}},
	}
}

// LogOfAMove: a Log of a file moved twice hands out both moves (Moved,
// with the name it came from). LogLinesOfAMove (owed point L-3 of B6.4b),
// the same with lines: Lines count a move to or from the asked file as a
// rename does, the lines it changed, never the whole text added; the
// files' own text, whatever a store's config says. Where a move rewrote
// most of the text, the stores differ, as the storage design says: git
// finds no rename (a removal and an addition, its similarity under 50%),
// SQLite keeps the move Land made (Moved).
func historyLogOfAMove(t *testing.T, h storage.History, v []storage.Version, lines bool) {
	got := historyChanges(t, h, storage.LogAsk{Rel: "main/b.md", Files: true, Moves: true, Lines: lines})
	if len(got) != 2 || got[0].ID != v[2] || got[1].ID != v[1] {
		t.Fatalf("Log of b.md (Lines %v): %+v, want v2 and v1", lines, got)
	}
	added, deleted := 0, 0
	if lines {
		added, deleted = 1, 1
	}
	for i, want := range []storage.FileChange{
		{Rel: "main/c.md", How: storage.Moved, From: "main/b.md", Added: added, Deleted: deleted},
		{Rel: "main/b.md", How: storage.Moved, From: "main/a.md"},
	} {
		if f := got[i].Files; len(f) != 1 || f[0] != want {
			t.Errorf("version %d's files: %+v, want %+v", 2-i, f, want)
		}
	}
}

// historyTakenAgainSteps: v0 a.md of three lines, v1 its move to n.md
// with a new a.md written in the same version, v2 n.md's move to c.md
// and c.md's removal in one version.
func historyTakenAgainSteps() []HistoryStep {
	at := func(h int) time.Time { return historyAt.Add(time.Duration(h) * time.Hour) }
	return []HistoryStep{
		{User: "alice", Message: "three lines", At: at(0), Put: map[string]string{"main/a.md": "1\n2\n3\n"}},
		{User: "alice", Message: "moved, taken again", At: at(1), Move: map[string]string{"main/n.md": "main/a.md"}, Put: map[string]string{"main/a.md": "new\n"}},
		{User: "alice", Message: "moved, removed", At: at(2), Move: map[string]string{"main/c.md": "main/n.md"}, Remove: []string{"main/c.md"}},
	}
}

// historyTakenAgain: a move from a name a new file takes again in the
// same version is shown as git shows it: the new name added, the old one
// changed (no move while its source stays), so the old name's newest
// change is one of it, its own counts, with Moves or without. A move
// whose file is removed in the same version is the removal of where it
// came from.
func historyTakenAgain(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	for i, want := range map[int][]string{1: {"A main/n.md", "M main/a.md"}, 2: {"D main/n.md"}} {
		if c, err := h.Change(ctx, v[i]); err != nil || !slices.Equal(historyRels(c.Files), want) {
			t.Errorf("version %d's change: %q %v, want %q", i, historyRels(c.Files), err, want)
		}
	}
	for _, moves := range []bool{false, true} {
		var got []storage.FileChange
		for _, c := range historyChanges(t, h, storage.LogAsk{Rel: "main/a.md", Moves: moves, Lines: true, Max: 1}) {
			for _, f := range c.Files {
				if f.Rel == "main/a.md" || f.From == "main/a.md" {
					got = append(got, f)
				}
			}
		}
		if want := (storage.FileChange{Rel: "main/a.md", How: storage.Changed, Added: 1, Deleted: 3}); len(got) != 1 || got[0] != want {
			t.Errorf("a.md's newest change (Moves %v): %+v, want %+v alone", moves, got, want)
		}
	}
}

// historyDeletedTwiceSteps: v0 p.md, v1 its removal, v2 p.md again with
// another text, v3 its move to q.md.
func historyDeletedTwiceSteps() []HistoryStep {
	at := func(h int) time.Time { return historyAt.Add(time.Duration(h) * time.Hour) }
	return []HistoryStep{
		{User: "alice", Message: "a page", At: at(0), Put: map[string]string{"main/p.md": "# P\nfirst text\n"}},
		{User: "alice", Message: "removed", At: at(1), Remove: []string{"main/p.md"}},
		{User: "alice", Message: "again", At: at(2), Put: map[string]string{"main/p.md": "# P\nlater text\n"}},
		{User: "alice", Message: "moved", At: at(3), Move: map[string]string{"main/q.md": "main/p.md"}},
	}
}

// DeletedTwice: a file taken away twice is in Deleted twice, asked for by
// itself or with the whole: newest first, each with where it went, its
// parent and the text it had then; a file never there has none.
func historyDeletedTwice(t *testing.T, h storage.History, v []storage.Version) {
	want := []storage.Removal{
		{Version: v[3], Parent: v[2], At: historyAt.Add(3 * time.Hour), Rel: "main/p.md", To: "main/q.md", Text: "# P\nlater text\n"},
		{Version: v[1], Parent: v[0], At: historyAt.Add(time.Hour), Rel: "main/p.md", Text: "# P\nfirst text\n"},
	}
	for _, ask := range []storage.DeletedAsk{{Rel: "main/p.md", Texts: true}, {In: storage.Whole(), Texts: true}} {
		got := historyRemovals(t, h, ask)
		for i := range got {
			if got[i].At.Equal(historyAt.Add(time.Duration(3-2*i) * time.Hour)) {
				got[i].At = historyAt.Add(time.Duration(3-2*i) * time.Hour) // in UTC, to compare
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("Deleted(%+v): %+v, want %+v", ask, got, want)
		}
	}
	if got := historyRemovals(t, h, storage.DeletedAsk{Rel: "main/never.md"}); len(got) != 0 {
		t.Errorf("Deleted of a file never there: %+v", got)
	}
}

// historyIDs: the versions Log hands out for ask, failing on an error.
func historyIDs(t *testing.T, h storage.History, ask storage.LogAsk) []storage.Version {
	t.Helper()
	var got []storage.Version
	if err := h.Log(context.Background(), ask, func(c storage.Change) bool { got = append(got, c.ID); return true }); err != nil {
		t.Fatalf("Log(%+v): %v", ask, err)
	}
	return got
}

// historyChanges: the changes Log hands out for ask, failing on an error.
func historyChanges(t *testing.T, h storage.History, ask storage.LogAsk) []storage.Change {
	t.Helper()
	var got []storage.Change
	if err := h.Log(context.Background(), ask, func(c storage.Change) bool { got = append(got, c); return true }); err != nil {
		t.Fatalf("Log(%+v): %v", ask, err)
	}
	return got
}

// historyPick: the versions of v at the indexes, in their order.
func historyPick(v []storage.Version, at ...int) []storage.Version {
	var out []storage.Version
	for _, i := range at {
		out = append(out, v[i])
	}
	return out
}

// historyRels: the files' rels and hows, sorted ("R main/notes/c.md<main/notes/b.md").
func historyRels(files []storage.FileChange) []string {
	var out []string
	for _, f := range files {
		s := string(f.How) + " " + f.Rel
		if f.From != "" {
			s += "<" + f.From
		}
		out = append(out, s)
	}
	slices.Sort(out)
	return out
}

// historyAuthorAt: s's AuthorAt, At where it has none.
func historyAuthorAt(s HistoryStep) time.Time {
	if s.AuthorAt.IsZero() {
		return s.At
	}
	return s.AuthorAt
}

// historySameTime: a and b are the same time in the same offset.
func historySameTime(a, b time.Time) bool {
	_, ao := a.Zone()
	_, bo := b.Zone()
	return a.Equal(b) && ao == bo
}

// Log: the whole wiki newest first, each version as it was made (its
// author's time apart from its own, in the author's offset); Head
// the newest; see answering false stops the walk without an error.
func historyLog(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	if head, err := h.Head(ctx); err != nil || head != v[4] {
		t.Errorf("Head: %q %v, want %q", head, err, v[4])
	}
	if ids := historyIDs(t, h, storage.LogAsk{In: storage.Whole()}); !slices.Equal(ids, historyPick(v, 4, 3, 2, 1, 0)) {
		t.Fatalf("Log of the whole: %q, want the five newest first %q", ids, historyPick(v, 4, 3, 2, 1, 0))
	}
	got := historyChanges(t, h, storage.LogAsk{In: storage.Whole()})
	steps := historySteps()
	for i, c := range got {
		s := steps[4-i]
		if c.Author != s.User || strings.TrimSpace(c.Message) != s.Message || !c.At.Equal(s.At) || c.Files != nil {
			t.Errorf("version %d: %q %q %v, %d files; want %q %q %v and no files (Files not asked)", 4-i, c.Author, c.Message, c.At, len(c.Files), s.User, s.Message, s.At)
		}
		if !historySameTime(c.AuthorAt, historyAuthorAt(s)) {
			t.Errorf("version %d's author's time: %v, want %v", 4-i, c.AuthorAt, historyAuthorAt(s))
		}
		if i < 4 && !slices.Equal(c.Parents, historyPick(v, 3-i)) || i == 4 && len(c.Parents) != 0 {
			t.Errorf("version %d's parents: %q", 4-i, c.Parents)
		}
	}
	historyLogStops(t, h, v)
}

// historyLogStops: see answering false, and Max, stop the walk, with no
// error.
func historyLogStops(t *testing.T, h storage.History, v []storage.Version) {
	n := 0
	if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return n < 2 }); err != nil || n != 2 {
		t.Errorf("Log stopped by see after 2: saw %d, %v", n, err)
	}
	if got := historyIDs(t, h, storage.LogAsk{In: storage.Whole(), Max: 2}); !slices.Equal(got, historyPick(v, 4, 3)) {
		t.Errorf("Log Max 2: %q", got)
	}
}

// LogPicks: a file, a part (in any case too), an author, a time and a
// range pick versions; a part's version lists all of its files (trap d);
// an unknown version is ErrNoVersion.
func historyLogPicks(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	for _, c := range []struct {
		ask  storage.LogAsk
		want []int
	}{
		{storage.LogAsk{Rel: "main/notes/a.md"}, []int{3, 1, 0}},
		{storage.LogAsk{In: storage.Under("main/notes")}, []int{3, 2, 1, 0}},
		{storage.LogAsk{In: storage.Under("main/other")}, []int{4, 1}},
		{storage.LogAsk{In: storage.Under("main/other"), Fold: true}, []int{4, 1}},
		{storage.LogAsk{In: storage.Under("main/_tasks")}, []int{0}},
		{storage.LogAsk{In: storage.In("main")}, []int{0}},
		{storage.LogAsk{In: storage.Under("main/notes").But("main/notes/a.md")}, []int{2, 0}},
		{storage.LogAsk{In: storage.Whole(), Author: "bob"}, []int{3, 1}},
		{storage.LogAsk{In: storage.Whole(), Since: historyAt.Add(2 * time.Hour)}, []int{4, 3, 2}},
		{storage.LogAsk{In: storage.Whole(), After: v[1]}, []int{4, 3, 2}},
		{storage.LogAsk{In: storage.Whole(), Upto: v[2]}, []int{2, 1, 0}},
		{storage.LogAsk{In: storage.Whole(), Before: v[2]}, []int{1, 0}},
		{storage.LogAsk{In: storage.Whole(), Before: v[0]}, nil},
		{storage.LogAsk{In: storage.Whole(), After: v[1], Upto: v[3]}, []int{3, 2}},
		{storage.LogAsk{In: storage.Whole(), After: v[4]}, nil},
		{storage.LogAsk{In: storage.Whole(), After: v[2], Upto: v[2]}, nil},
		{storage.LogAsk{In: storage.Under("main/other"), After: v[1]}, []int{4}},
		{storage.LogAsk{In: storage.Under("main/_tasks"), After: v[1]}, nil},
		{storage.LogAsk{In: storage.Under("main/other"), Max: 2}, []int{4, 1}},
		{storage.LogAsk{In: storage.Under("main/notes").But("main/notes/a.md"), Max: 1}, []int{2}},
		{storage.LogAsk{In: storage.Under("main/other", "main/_tasks")}, []int{4, 1, 0}},
		{storage.LogAsk{Rel: "main/notes/a.md", Upto: v[2], Max: 1}, []int{1}},
		{storage.LogAsk{Rel: "main/notes/a.md", After: v[1]}, []int{3}},
	} {
		if got := historyIDs(t, h, c.ask); !slices.Equal(got, historyPick(v, c.want...)) {
			t.Errorf("Log(%+v): %q, want versions %v", c.ask, got, c.want)
		}
	}
	got := historyChanges(t, h, storage.LogAsk{In: storage.Under("main/other"), Upto: v[3], Files: true})
	if len(got) != 1 || !slices.Equal(historyRels(got[0].Files), []string{"A main/other/x.md", "M main/notes/a.md"}) {
		t.Errorf("Log of other/ with Files: %+v, want v1 with both of its files (In picks versions, Files lists all)", got)
	}
	moved := historyChanges(t, h, storage.LogAsk{Rel: "main/notes/c.md", Files: true, Moves: true})
	if len(moved) != 1 || !slices.Equal(historyRels(moved[0].Files), []string{"R main/notes/c.md<main/notes/b.md"}) {
		t.Errorf("Log of notes/c.md with Moves: %+v, want v2's move", moved)
	}
	split := historyChanges(t, h, storage.LogAsk{In: storage.Whole(), After: v[1], Upto: v[2], Files: true})
	if len(split) != 1 || !slices.Equal(historyRels(split[0].Files), []string{"A main/notes/c.md", "D main/notes/b.md"}) {
		t.Errorf("Log of v2 without Moves: %+v, want the move as a removal and an add", split)
	}
	for _, ask := range []storage.LogAsk{
		{In: storage.Whole(), After: "0000000000000000000000000000000000000001"},
		{In: storage.Whole(), Upto: "0000000000000000000000000000000000000001"},
		{In: storage.Whole(), Upto: "not a version"},
		{In: storage.Whole(), After: "999999999"},
		{In: storage.Whole(), After: v[3], Upto: v[1]},
	} {
		if err := h.Log(ctx, ask, func(storage.Change) bool { return true }); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Log(%+v): %v, want ErrNoVersion", ask, err)
		}
	}
}

// historyCoWroteSteps: v0 alice's page carol co-wrote, v1 bob's whose
// trailers name carol at another address and another name at carol's,
// v2 carol's own, whose message names erin and frank, whose trailers git
// reads though Zonewiki writes none so.
func historyCoWroteSteps() []HistoryStep {
	at := func(h int) time.Time { return historyAt.Add(time.Duration(h) * time.Hour) }
	return []HistoryStep{
		{User: "alice", Message: "a page\n\nCo-authored-by: carol <carol@zone>", At: at(0), Put: map[string]string{"main/notes/a.md": "# A\n"}},
		{User: "bob", Message: "other\n\nCo-authored-by: carol <carol@leaf>\nCo-authored-by: dave <carol@zone>", At: at(1),
			Put: map[string]string{"main/notes/b.md": "# B\n"}},
		{User: "carol", Message: "own\n\nco-authored-by:   Erin <Erin@zone>\nCo-authored-by :\n frank <frank@zone>", At: at(2), Put: map[string]string{"main/x.md": "# X\n"}},
	}
}

// LogAuthorCoWrote: Author picks the versions a user wrote or co-wrote
// (their name and the address Zonewiki writes for it in the message, as a
// Co-authored-by trailer has them, however it is spaced, in any case), with every other pick too (Max counts only theirs,
// Since and Lines hold as without Author); another address, or another
// name at theirs, is no co-writer's.
func historyLogAuthorCoWrote(t *testing.T, h storage.History, v []storage.Version) {
	for _, c := range []struct {
		ask  storage.LogAsk
		want []int
	}{
		{storage.LogAsk{In: storage.Whole(), Author: "carol"}, []int{2, 0}},
		{storage.LogAsk{In: storage.Whole(), Author: "carol", Max: 1}, []int{2}},
		{storage.LogAsk{In: storage.Under("main/notes"), Author: "carol"}, []int{0}},
		{storage.LogAsk{Rel: "main/notes/a.md", Author: "carol"}, []int{0}},
		{storage.LogAsk{Rel: "main/notes/a.md", Author: "carol", Lines: true}, []int{0}},
		{storage.LogAsk{In: storage.Whole(), Author: "carol", Upto: v[1]}, []int{0}},
		{storage.LogAsk{In: storage.Whole(), Author: "alice"}, []int{0}},
		{storage.LogAsk{In: storage.Whole(), Author: "bob"}, []int{1}},
		{storage.LogAsk{In: storage.Whole(), Author: "dave"}, nil},
		{storage.LogAsk{In: storage.Whole(), Author: "car"}, nil},
		{storage.LogAsk{In: storage.Whole(), Author: "erin"}, []int{2}},
		{storage.LogAsk{In: storage.Whole(), Author: "frank"}, []int{2}},
		{storage.LogAsk{In: storage.Whole(), Author: "alice", Max: 1}, []int{0}},
		{storage.LogAsk{In: storage.Whole(), Author: "carol", Since: historyAt.Add(time.Hour)}, []int{2}},
		{storage.LogAsk{In: storage.Whole(), Author: "alice", Since: historyAt.Add(time.Hour)}, nil},
	} {
		if got := historyIDs(t, h, c.ask); !slices.Equal(got, historyPick(v, c.want...)) {
			t.Errorf("Log(%+v): %q, want versions %v", c.ask, got, c.want)
		}
	}
	got := historyChanges(t, h, storage.LogAsk{Rel: "main/notes/a.md", Author: "carol", Lines: true})
	if want := []storage.FileChange{{Rel: "main/notes/a.md", How: storage.Added, Added: 1}}; len(got) != 1 || !slices.Equal(got[0].Files, want) {
		t.Errorf("Log of notes/a.md by carol with Lines: %+v, want v0 with %+v", got, want)
	}
}

// historyNoFileSteps: v0 alice's page, v1 mallory's file at a folder's
// name in another case (Users/mallory, no folder), v2 mallory's version
// that changed no file, v3 a page below notes/ (notes/sub/b.md, a
// folder's [ and * read as themselves).
func historyNoFileSteps() []HistoryStep {
	at := func(h int) time.Time { return historyAt.Add(time.Duration(h) * time.Hour) }
	return []HistoryStep{
		{User: "alice", Message: "a page", At: at(0), Put: map[string]string{"main/notes/a.md": "# A\n"}},
		{User: "mallory", Message: "a file", At: at(1), Put: map[string]string{"main/Users/mallory": "x\n"}},
		{User: "mallory", Message: "no file", At: at(2)},
		{User: "alice", Message: "below", At: at(3), Put: map[string]string{"main/notes/sub/b.md": "# B\n", "main/n[*]/a.md": "# A\n"}},
	}
}

// LogNoFileAndFoldersFile: Whole() picks a version that changed no file
// too (as a log of everything lists it), no other scope does; Fold takes
// a file at a folder's own name as the folder's, in any case, Under
// without Fold doesn't; In(folder) picks no version of only a page below
// it, and a folder's name is no pattern.
func historyLogNoFileAndFoldersFile(t *testing.T, h storage.History, v []storage.Version) {
	for _, c := range []struct {
		ask  storage.LogAsk
		want []int
	}{
		{storage.LogAsk{In: storage.Whole()}, []int{3, 2, 1, 0}},
		{storage.LogAsk{In: storage.Whole(), Author: "mallory", Max: 1}, []int{2}},
		{storage.LogAsk{In: storage.Under("main/notes")}, []int{3, 0}},
		{storage.LogAsk{In: storage.In("main/notes")}, []int{0}},
		{storage.LogAsk{In: storage.In("main/notes/sub")}, []int{3}},
		{storage.LogAsk{In: storage.In("main/n[*]")}, []int{3}},
		{storage.LogAsk{In: storage.In("main/n*")}, nil},
		{storage.LogAsk{In: storage.Whole().But("main/notes")}, []int{3, 1}},
		{storage.LogAsk{In: storage.In("main")}, nil},
		{storage.LogAsk{In: storage.Under("main/users/mallory"), Fold: true}, []int{1}},
		{storage.LogAsk{In: storage.Under("main/users"), Fold: true}, []int{1}},
		{storage.LogAsk{In: storage.Under("main/users/mall"), Fold: true}, nil},
		{storage.LogAsk{In: storage.Under("main/Users/mallory")}, nil},
	} {
		if got := historyIDs(t, h, c.ask); !slices.Equal(got, historyPick(v, c.want...)) {
			t.Errorf("Log(%+v): %q, want versions %v", c.ask, got, c.want)
		}
	}
}

// LogLines: a file's log counts the lines of its own change.
func historyLogLines(t *testing.T, h storage.History, v []storage.Version) {
	got := historyChanges(t, h, storage.LogAsk{Rel: "main/notes/a.md", Lines: true, Upto: v[1]})
	if len(got) != 2 {
		t.Fatalf("Log of notes/a.md with Lines: %d versions", len(got))
	}
	for i, want := range [][2]int{{1, 1}, {2, 0}} {
		f := got[i].Files
		at := slices.IndexFunc(f, func(f storage.FileChange) bool { return f.Rel == "main/notes/a.md" })
		if at < 0 || f[at].Added != want[0] || f[at].Deleted != want[1] {
			t.Errorf("version %d's lines: %+v, want notes/a.md's +%d -%d", 1-i, f, want[0], want[1])
		}
	}
	if err := h.Log(context.Background(), storage.LogAsk{In: storage.Whole(), Lines: true}, func(storage.Change) bool { return true }); !errors.Is(err, errors.ErrUnsupported) {
		t.Errorf("Lines for a part: %v, want ErrUnsupported", err)
	}
}

// Change: a version whole, by its short form too, its move found;
// ErrNoVersion for one the store doesn't know.
func historyChange(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	for _, id := range []storage.Version{v[2], storage.Version(storage.ShortVersion(v[2]))} {
		c, err := h.Change(ctx, id)
		if err != nil || c.ID != v[2] || !slices.Equal(c.Parents, historyPick(v, 1)) || !slices.Equal(historyRels(c.Files), []string{"R main/notes/c.md<main/notes/b.md"}) {
			t.Errorf("Change(%q): %+v %v", id, c, err)
		}
	}
	if c, err := h.Change(ctx, v[0]); err != nil || len(c.Parents) != 0 || len(c.Files) != 4 {
		t.Errorf("Change of the first version: %+v %v, want no parents and its four files", c, err)
	}
	for _, id := range []storage.Version{"0000000000000000000000000000000000000001", "--all", "HEAD", ""} {
		if _, err := h.Change(ctx, id); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Change(%q): %v, want ErrNoVersion", id, err)
		}
	}
}

// historyVersionForm: every version the store hands out, and the short
// form it shows, is in its form (VersionForm); what is no version of any
// store's (an option, a ref, a range, a second line) is not; and an id
// in the store's form that it doesn't have is ErrNoVersion, never
// another version or the newest.
func historyVersionForm(t *testing.T, h storage.History, v []storage.Version) {
	for _, id := range v {
		if !storage.VersionForm(h, string(id)) || !storage.VersionForm(h, storage.ShortVersion(id)) {
			t.Errorf("%q or its short form %q is not in the store's form", id, storage.ShortVersion(id))
		}
	}
	for _, id := range []string{"", "--all", "-1", "HEAD", "HEAD~1", "a..b", string(v[1]) + ".." + string(v[2]), string(v[2]) + "\n", "0" + string(v[2])[1:] + " "} {
		if storage.VersionForm(h, id) {
			t.Errorf("VersionForm(%q): taken", id)
		}
	}
	formed := 0
	for _, id := range []string{"0000000000000000000000000000000000000001", "999999999"} {
		if !storage.VersionForm(h, id) {
			continue
		}
		formed++
		if c, err := h.Change(context.Background(), storage.Version(id)); !errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("Change(%q), in the store's form, not had: %+v %v, want ErrNoVersion", id, c, err)
		}
	}
	if formed == 0 {
		t.Error("no unknown id in the store's form was asked: give one of its form")
	}
}

// historyBatchRead: what Changes hands out for ids and ask, failing on an
// error.
func historyBatchRead(t *testing.T, h storage.History, ids []storage.Version, ask storage.ChangesAsk) []storage.Change {
	t.Helper()
	var got []storage.Change
	if err := h.Changes(context.Background(), ids, ask, func(c storage.Change) bool { got = append(got, c); return true }); err != nil {
		t.Fatalf("Changes(%q): %v", ids, err)
	}
	return got
}

// Changes: many versions at once, each as Change reads it (the first, a
// move), in the order asked, each once (by its short form too); one the
// store doesn't know skipped; without Moves a move a removal and an
// addition; see answering false stops it, with no error.
func historyBatch(t *testing.T, h storage.History, v []storage.Version) {
	unknown := []storage.Version{"0000000000000000000000000000000000000001", "--all", "HEAD", ""}
	ids := append([]storage.Version{v[2], v[0], storage.Version(storage.ShortVersion(v[2])), v[4], v[1], v[3]}, unknown...)
	got := historyBatchRead(t, h, ids, storage.ChangesAsk{Moves: true})
	want := historyPick(v, 2, 0, 4, 1, 3)
	if len(got) != len(want) {
		t.Fatalf("Changes(%q): %d versions, want %d", ids, len(got), len(want))
	}
	for i, c := range got {
		one, err := h.Change(context.Background(), want[i])
		if err != nil || !reflect.DeepEqual(c, one) {
			t.Errorf("Changes' %d: %+v, Change says %+v %v", i, c, one, err)
		}
	}
	if got := historyBatchRead(t, h, unknown, storage.ChangesAsk{}); len(got) != 0 {
		t.Errorf("Changes of versions the store doesn't know: %+v", got)
	}
	got = historyBatchRead(t, h, v[2:3], storage.ChangesAsk{})
	if len(got) != 1 || !slices.Equal(historyRels(got[0].Files), []string{"A main/notes/c.md", "D main/notes/b.md"}) {
		t.Errorf("Changes of the move without Moves: %+v", got)
	}
	n := 0
	if err := h.Changes(context.Background(), v, storage.ChangesAsk{}, func(storage.Change) bool { n++; return false }); err != nil || n != 1 {
		t.Errorf("Changes stopped by see: %d handed, %v", n, err)
	}
}

// TextAt: a file as a version has it ("\n" line ends; OpenAt byte for
// byte), any stored file; ErrNotExist where the version hasn't it,
// ErrNoVersion for an unknown version.
func historyTextAt(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	for _, c := range []struct {
		v         storage.Version
		rel, want string
	}{
		{v[0], "main/notes/a.md", "# A\nold\n"}, {v[1], "main/notes/a.md", "# A\nnew\n"}, {v[0], "main/index.md", "# Home\nline\n"},
		{v[0], "main/_tasks/t.json", "{}\n"}, {v[2], "main/notes/c.md", "# B\nmoved text\n"},
	} {
		if got, err := h.TextAt(ctx, c.v, c.rel); err != nil || got != c.want {
			t.Errorf("TextAt(%s): %q %v, want %q", c.rel, got, err, c.want)
		}
	}
	if r, err := h.OpenAt(ctx, v[0], "main/index.md"); err != nil {
		t.Errorf("OpenAt: %v", err)
	} else if b, err := io.ReadAll(r); err != nil || string(b) != "# Home\r\nline\r\n" || r.Close() != nil {
		t.Errorf("OpenAt's bytes: %q %v, want them as written", b, err)
	}
	for _, c := range []struct {
		v   storage.Version
		rel string
	}{{v[3], "main/notes/a.md"}, {v[2], "main/notes/b.md"}, {v[0], "main/none.md"}, {v[0], "main/notes"}, {v[0], "../x.md"}, {v[0], ".git/HEAD"}} {
		if _, err := h.TextAt(ctx, c.v, c.rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("TextAt(%s): %v, want ErrNotExist", c.rel, err)
		}
		if _, err := h.OpenAt(ctx, c.v, c.rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("OpenAt(%s): %v, want ErrNotExist", c.rel, err)
		}
	}
	if _, err := h.TextAt(ctx, "0000000000000000000000000000000000000001", "main/index.md"); !errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("TextAt of an unknown version: %v, want ErrNoVersion", err)
	}
}

// historyTextsRead: what TextsAt hands out for ask, and its error; the
// test fails where it isn't in the order asked, or an error comes with a
// text.
func historyTextsRead(t *testing.T, h storage.History, ask []storage.At) (texts []string, errs []error, err error) {
	t.Helper()
	err = h.TextsAt(context.Background(), ask, func(i int, text string, err error) bool {
		if i != len(texts) || err != nil && text != "" {
			t.Errorf("TextsAt handed %d (%q, %v) after %d others", i, text, err, len(texts))
		}
		texts, errs = append(texts, text), append(errs, err)
		return true
	})
	return texts, errs, err
}

// TextsAt: each file of a list as TextAt gives it, in the order asked:
// files there and not (one missing, a folder, a name no version can have,
// a version not known), one twice, names with a line break or a NUL, where
// what comes before it is another file's name.
func historyTextsAt(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	const unknown = "0000000000000000000000000000000000000001"
	ask := []storage.At{
		{Version: v[0], Rel: "main/notes/a.md"}, {Version: v[0], Rel: "main/none.md"}, {Version: v[1], Rel: "main/notes/a.md"},
		{Version: v[0], Rel: "main/notes"}, {Version: v[0], Rel: "main/index.md"}, {Version: unknown, Rel: "main/index.md"},
		{Version: v[0], Rel: "main/no\nne.md"}, {Version: v[2], Rel: "main/notes/c.md"}, {Version: v[0], Rel: "../x.md"},
		{Version: v[0], Rel: "main/index.md\x00"}, {Version: v[0], Rel: "main/index.md\r"}, {Version: "HEAD", Rel: "main/index.md"}, {Version: v[0], Rel: "main/a b missing"}, {Version: v[0], Rel: "main/x blob 3"},
		{Version: v[0], Rel: "main/notes/a.md"}, {Version: v[3], Rel: "main/notes/a.md"}, {Version: v[0], Rel: "main/_tasks/t.json"},
	}
	texts, errs, err := historyTextsRead(t, h, ask)
	if err != nil || len(texts) != len(ask) {
		t.Fatalf("TextsAt: %d texts, %v; want %d", len(texts), err, len(ask))
	}
	for i, a := range ask {
		text, err := h.TextAt(ctx, a.Version, a.Rel)
		if texts[i] != text || (errs[i] == nil) != (err == nil) || errors.Is(errs[i], storage.ErrNotExist) != errors.Is(err, storage.ErrNotExist) ||
			errors.Is(errs[i], storage.ErrNoVersion) != errors.Is(err, storage.ErrNoVersion) {
			t.Errorf("TextsAt's %q in %s: %q %v; TextAt says %q %v", a.Rel, a.Version, texts[i], errs[i], text, err)
		}
	}
	n := 0
	if err := h.TextsAt(ctx, ask, func(int, string, error) bool { n++; return n < 3 }); err != nil || n != 3 {
		t.Errorf("TextsAt stopped by see at the third: %d handed, %v", n, err)
	}
	if texts, _, err := historyTextsRead(t, h, nil); err != nil || texts != nil {
		t.Errorf("TextsAt of nothing: %q %v", texts, err)
	}
}

// CopyAt, SizeAt, SameAt: a file as a version has it, streamed byte for
// byte, its size, and whether the file on hand now holds it; ErrNotExist
// where the version hasn't it (a folder neither); SameAt an error, never
// an answer, where the file isn't on hand.
func historyCopySizeSameAt(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	var b strings.Builder
	if err := h.CopyAt(ctx, v[0], "main/index.md", &b); err != nil || b.String() != "# Home\r\nline\r\n" {
		t.Errorf("CopyAt: %q %v, want the bytes as written", b.String(), err)
	}
	if n, err := h.SizeAt(ctx, v[0], "main/index.md"); err != nil || n != int64(len("# Home\r\nline\r\n")) {
		t.Errorf("SizeAt: %d %v", n, err)
	}
	for _, c := range []struct {
		v    storage.Version
		rel  string
		same bool
	}{{v[4], "main/Other/y.md", true}, {v[0], "main/index.md", false}, {v[1], "main/notes/c.md", false}} {
		if same, err := h.SameAt(ctx, c.v, c.rel); err != nil && c.rel != "main/notes/c.md" || err == nil && same != c.same {
			t.Errorf("SameAt(%s): %v %v, want %v", c.rel, same, err, c.same)
		}
	}
	if same, err := h.SameAt(ctx, v[0], "main/notes/a.md"); err == nil {
		t.Errorf("SameAt of a file not on hand: %v and no error", same)
	}
	for _, rel := range []string{"main/notes/a.md", "main/notes", "main/none.md", "../x.md"} {
		if err := h.CopyAt(ctx, v[3], rel, io.Discard); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("CopyAt(%s): %v, want ErrNotExist", rel, err)
		}
		if _, err := h.SizeAt(ctx, v[3], rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("SizeAt(%s): %v, want ErrNotExist", rel, err)
		}
		if _, err := h.SameAt(ctx, v[3], rel); !errors.Is(err, storage.ErrNotExist) {
			t.Errorf("SameAt(%s): %v, want ErrNotExist", rel, err)
		}
	}
}

// Diff: between two versions, a version and its parent, a version and
// now, and what is unversioned; "" where nothing differs. Compared by its
// hunks, as git writes them (the function context after a hunk's header
// left out: the SQLite store writes none), not its file headers: the
// lines of the files' bytes gone and come, written with "\n" line ends
// (a "\r\n" changed to "\n" a line gone and come that reads the same).
func historyDiff(t *testing.T, h storage.History, v []storage.Version) {
	ctx := context.Background()
	for _, c := range []struct {
		ask  storage.DiffAsk
		want string
	}{
		{storage.DiffAsk{From: v[0], To: v[1], FromRel: "main/notes/a.md"}, "@@ -1,2 +1,2 @@\n # A\n-old\n+new\n"},
		{storage.DiffAsk{To: v[1], FromRel: "main/notes/a.md"}, "@@ -1,2 +1,2 @@\n # A\n-old\n+new\n"},
		{storage.DiffAsk{To: v[0], FromRel: "main/notes/a.md"}, "@@ -0,0 +1,2 @@\n+# A\n+old\n"},
		{storage.DiffAsk{From: v[1], FromRel: "main/index.md"}, "@@ -1,2 +1,2 @@\n-# Home\n-line\n+# Home\n+edited\n"},
		{storage.DiffAsk{FromRel: "main/new.md"}, "@@ -0,0 +1 @@\n+# New\n"},
		{storage.DiffAsk{From: v[1], To: v[4], FromRel: "main/notes/a.md"}, "@@ -1,2 +0,0 @@\n-# A\n-new\n"},
		{storage.DiffAsk{From: v[1], To: v[2], FromRel: "main/notes/b.md", ToRel: "main/notes/c.md"}, ""},
	} {
		if d, err := h.Diff(ctx, c.ask); err != nil || historyHunks(d) != c.want || d == "" {
			t.Errorf("Diff(%+v): %q %v, want its hunks %q", c.ask, d, err, c.want)
		}
	}
	for _, ask := range []storage.DiffAsk{{From: v[1], To: v[2], FromRel: "main/index.md"}, {From: v[3], To: v[4], FromRel: "main/notes/a.md"}} {
		if d, err := h.Diff(ctx, ask); err != nil || d != "" {
			t.Errorf("Diff of an unchanged file (%+v): %q %v, want \"\"", ask, d, err)
		}
	}
	if _, err := h.Diff(ctx, storage.DiffAsk{From: "0000000000000000000000000000000000000001", To: v[1], FromRel: "main/index.md"}); !errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("Diff from an unknown version: %v, want ErrNoVersion", err)
	}
}

// historyHunks: the diff d from its first hunk on, a hunk header's
// function context left out.
func historyHunks(d string) string {
	if at := strings.Index(d, "\n@@ "); at >= 0 {
		d = d[at+1:]
	} else if !strings.HasPrefix(d, "@@ ") {
		return ""
	}
	return regexp.MustCompile(`(?m)^(@@ [^@]* @@).*$`).ReplaceAllString(d, "$1")
}

// historyRemovals: what Deleted hands out for ask, failing on an error.
func historyRemovals(t *testing.T, h storage.History, ask storage.DeletedAsk) []storage.Removal {
	t.Helper()
	var got []storage.Removal
	if err := h.Deleted(context.Background(), ask, func(r storage.Removal) bool { got = append(got, r); return true }); err != nil {
		t.Fatalf("Deleted(%+v): %v", ask, err)
	}
	return got
}

// Deleted: the removals and moves away, newest first, with their last
// texts; one file's, though moved; after a version; ErrNoVersion for one
// not in the line.
func historyDeleted(t *testing.T, h storage.History, v []storage.Version) {
	got := historyRemovals(t, h, storage.DeletedAsk{In: storage.Whole(), Texts: true})
	want := []storage.Removal{
		{Version: v[4], Parent: v[3], At: historyAt.Add(4 * time.Hour), Rel: "main/other/x.md", To: "main/archive/x.md", Text: "# X\n"},
		{Version: v[3], Parent: v[2], At: historyAt.Add(3 * time.Hour), Rel: "main/notes/a.md", Text: "# A\nnew\n"},
		{Version: v[2], Parent: v[1], At: historyAt.Add(2 * time.Hour), Rel: "main/notes/b.md", To: "main/notes/c.md", Text: "# B\nmoved text\n"},
	}
	if len(got) != len(want) {
		t.Fatalf("Deleted of the whole: %+v, want %+v", got, want)
	}
	for i := range want {
		if g := got[i]; g.Version != want[i].Version || g.Parent != want[i].Parent || !g.At.Equal(want[i].At) ||
			g.Rel != want[i].Rel || g.To != want[i].To || g.Text != want[i].Text || g.TextErr != nil {
			t.Errorf("removal %d: %+v, want %+v", i, g, want[i])
		}
	}
	historyDeletedPicks(t, h, v)
}

// historyDeletedPicks: one file's removals, though moved; those after a
// version; ErrNoVersion for one not in the line.
func historyDeletedPicks(t *testing.T, h storage.History, v []storage.Version) {
	if got := historyRemovals(t, h, storage.DeletedAsk{Rel: "main/notes/b.md"}); len(got) != 1 || got[0].To != "main/notes/c.md" || got[0].Text != "" {
		t.Errorf("Deleted of notes/b.md: %+v, want its move, no text (not asked)", got)
	}
	if got := historyRemovals(t, h, storage.DeletedAsk{In: storage.Under("main/notes"), After: v[2]}); len(got) != 1 || got[0].Version != v[3] {
		t.Errorf("Deleted after v2: %+v, want v3's", got)
	}
	if got := historyRemovals(t, h, storage.DeletedAsk{In: storage.Under("main/other")}); len(got) != 1 || got[0].To != "main/archive/x.md" {
		t.Errorf("Deleted in other/: %+v, want the move out of it, with where to", got)
	}
	err := h.Deleted(context.Background(), storage.DeletedAsk{In: storage.Whole(), After: "0000000000000000000000000000000000000001"}, func(storage.Removal) bool { return true })
	if !errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("Deleted after an unknown version: %v, want ErrNoVersion", err)
	}
}

// Unversioned: the files not as the newest version has them, for the
// whole, one file, a part.
func historyUnversionedFiles(t *testing.T, h storage.History, _ []storage.Version) {
	ctx := context.Background()
	show := func(us []storage.Unversioned) []string {
		var out []string
		for _, u := range us {
			out = append(out, string(u.How)+" "+u.Rel)
		}
		slices.Sort(out)
		return out
	}
	for _, c := range []struct {
		ask  storage.UnversionedAsk
		want []string
	}{
		{storage.UnversionedAsk{In: storage.Whole()}, []string{"? main/new.md", "M main/index.md"}},
		{storage.UnversionedAsk{Rel: "main/index.md"}, []string{"M main/index.md"}},
		{storage.UnversionedAsk{In: storage.In("main")}, []string{"? main/new.md", "M main/index.md"}},
		{storage.UnversionedAsk{In: storage.Under("main/notes")}, nil},
	} {
		if got, err := h.Unversioned(ctx, c.ask); err != nil || !slices.Equal(show(got), c.want) {
			t.Errorf("Unversioned(%+v): %q %v, want %q", c.ask, show(got), err, c.want)
		}
	}
}

// historyUntracked: of files on hand, those never taken in
// (storage.UntrackedOf: never versioned, removed); of a broken store an
// error and none, never "untracked".
func historyUntracked(t *testing.T, h storage.History, broke func(*testing.T, storage.History)) {
	ctx := context.Background()
	rels := []string{"main/index.md", "main/new.md", "main/notes/c.md", "main/notes/a.md", "main/_tasks/t.json"}
	if got, err := storage.UntrackedOf(ctx, h, rels); err != nil || !slices.Equal(got, []string{"main/new.md", "main/notes/a.md"}) {
		t.Errorf("UntrackedOf: %q %v", got, err)
	}
	broke(t, h)
	if got, err := storage.UntrackedOf(ctx, h, rels); err == nil || got != nil {
		t.Errorf("UntrackedOf of a broken store: %q %v, want an error and none", got, err)
	}
}

// ZeroScope (trap c): the zero Scope reads nothing, and asks the store
// nothing: so even a broken store answers it with nothing and no error.
func historyZeroScope(t *testing.T, h storage.History, broke func(*testing.T, storage.History)) {
	ctx := context.Background()
	for _, broken := range []bool{false, true} {
		if broken {
			broke(t, h)
		}
		if err := h.Log(ctx, storage.LogAsk{}, func(storage.Change) bool { t.Error("Log of the zero Scope saw a version"); return true }); err != nil {
			t.Errorf("Log of the zero Scope (broken %v): %v", broken, err)
		}
		if err := h.Deleted(ctx, storage.DeletedAsk{}, func(storage.Removal) bool { t.Error("Deleted of the zero Scope saw one"); return true }); err != nil {
			t.Errorf("Deleted of the zero Scope (broken %v): %v", broken, err)
		}
		if got, err := h.Unversioned(ctx, storage.UnversionedAsk{}); err != nil || len(got) != 0 {
			t.Errorf("Unversioned of the zero Scope (broken %v): %v %v", broken, got, err)
		}
	}
}

// BadScope: a scope or file outside the content is ErrBadScope.
func historyBadScope(t *testing.T, h storage.History, _ []storage.Version) {
	ctx := context.Background()
	for _, ask := range []storage.LogAsk{{In: storage.Under(".git")}, {In: storage.Under("main/notes/../..")}, {Rel: "../x.md"}, {Rel: ".zone/config"}} {
		if err := h.Log(ctx, ask, func(storage.Change) bool { return true }); !errors.Is(err, storage.ErrBadScope) {
			t.Errorf("Log(%+v): %v, want ErrBadScope", ask, err)
		}
	}
	if err := h.Deleted(ctx, storage.DeletedAsk{In: storage.Under(".zone")}, func(storage.Removal) bool { return true }); !errors.Is(err, storage.ErrBadScope) {
		t.Errorf("Deleted of .zone: %v, want ErrBadScope", err)
	}
	if _, err := h.Unversioned(ctx, storage.UnversionedAsk{Rel: ".git/HEAD"}); !errors.Is(err, storage.ErrBadScope) {
		t.Errorf("Unversioned of .git/HEAD: %v, want ErrBadScope", err)
	}
}

// historyNoAnswer: err (what's, of a broken store or with an ended
// context) is a failure: not nil, not ErrNotExist (trap a),
// not ErrNoVersion (trap e).
func historyNoAnswer(t *testing.T, what string, err error) {
	t.Helper()
	if err == nil || errors.Is(err, storage.ErrNotExist) || errors.Is(err, storage.ErrNoVersion) {
		t.Errorf("%s: %v, want a failure (neither \"not there\" nor \"no such version\")", what, err)
	}
}

// FailedIsNoAnswer (traps a, b, e): every read of a broken store is an
// error that says neither "not there" nor "no such version", and no
// listing answers empty.
func historyFailed(t *testing.T, h storage.History, v []storage.Version, broke func(*testing.T, storage.History)) {
	ctx := context.Background()
	broke(t, h)
	_, err := h.Head(ctx)
	historyNoAnswer(t, "Head", err)
	_, err = h.Change(ctx, v[1])
	historyNoAnswer(t, "Change", err)
	_, err = h.TextAt(ctx, v[1], "main/notes/a.md")
	historyNoAnswer(t, "TextAt", err)
	_, err = h.TextAt(ctx, v[1], "main/none.md")
	historyNoAnswer(t, "TextAt of a file not there", err)
	// The call's error, or each file's: never a text, nor "not there".
	texts, errs, err := historyTextsRead(t, h, []storage.At{{Version: v[1], Rel: "main/notes/a.md"}, {Version: v[1], Rel: "main/none.md"}})
	if err != nil {
		errs = append(errs, err)
	} else if len(texts) != 2 {
		t.Errorf("TextsAt of a broken store: %d files handed out and no error", len(texts))
	}
	for _, err := range errs {
		historyNoAnswer(t, "TextsAt", err)
	}
	_, err = h.OpenAt(ctx, v[1], "main/notes/a.md")
	historyNoAnswer(t, "OpenAt", err)
	_, err = h.Diff(ctx, storage.DiffAsk{From: v[0], To: v[1], FromRel: "main/notes/a.md"})
	historyNoAnswer(t, "Diff", err)
	historyNoAnswer(t, "Log", h.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Changes", h.Changes(ctx, v, storage.ChangesAsk{}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Log after a version", h.Log(ctx, storage.LogAsk{In: storage.Whole(), After: v[1]}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Log of a file", h.Log(ctx, storage.LogAsk{Rel: "main/notes/a.md"}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Log of an author", h.Log(ctx, storage.LogAsk{In: storage.Whole(), Author: "nobody"}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Log of an author after a version", h.Log(ctx, storage.LogAsk{In: storage.Whole(), Author: "nobody", After: v[1]}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Deleted", h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole(), After: v[1]}, func(storage.Removal) bool { return true }))
	historyNoAnswer(t, "Deleted from the first", h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(storage.Removal) bool { return true }))
	historyNoAnswer(t, "Deleted of a file", h.Deleted(ctx, storage.DeletedAsk{Rel: "main/notes/a.md"}, func(storage.Removal) bool { return true }))
	got, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
	historyNoAnswer(t, "Unversioned", err)
	if got != nil {
		t.Errorf("Unversioned of a broken store handed out %v", got)
	}
}

// WalkFailingPartWay (trap b): a walk that meets a lost version after
// handing out the newer ones is an error, not a short list.
func historyWalkFails(t *testing.T, h storage.History, v []storage.Version, lose func(*testing.T, storage.History, storage.Version)) {
	ctx := context.Background()
	lose(t, h, v[1])
	n := 0
	err := h.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; return true })
	if err == nil || errors.Is(err, storage.ErrNoVersion) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Log past a lost version: %v after %d versions, want a failure", err, n)
	}
	err = h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(storage.Removal) bool { return true })
	if err == nil || errors.Is(err, storage.ErrNoVersion) || errors.Is(err, storage.ErrNotExist) {
		t.Errorf("Deleted past a lost version: %v, want a failure", err)
	}
}

// LostText (trap a, check F1): a text the version lists but the store
// lost is a failure, never "not in this version": by TextAt, OpenAt and a
// removal's TextErr.
func historyLostText(t *testing.T, h storage.History, v []storage.Version, lose func(*testing.T, storage.History, storage.Version, string)) {
	ctx := context.Background()
	lose(t, h, v[2], "main/notes/a.md")
	_, err := h.TextAt(ctx, v[2], "main/notes/a.md")
	historyNoAnswer(t, "TextAt of a lost text", err)
	_, err = h.OpenAt(ctx, v[2], "main/notes/a.md")
	historyNoAnswer(t, "OpenAt of a lost text", err)
	texts, errs, err := historyTextsRead(t, h, []storage.At{{Version: v[2], Rel: "main/notes/c.md"}, {Version: v[2], Rel: "main/notes/a.md"}, {Version: v[0], Rel: "main/notes/a.md"}})
	if err != nil || !slices.Equal(texts, []string{"# B\nmoved text\n", "", "# A\nold\n"}) || errs[0] != nil || errs[2] != nil {
		t.Fatalf("TextsAt with a lost text: %q %v, %v; want the two others", texts, errs, err)
	}
	historyNoAnswer(t, "TextsAt of a lost text", errs[1])
	var got []storage.Removal
	err = h.Deleted(ctx, storage.DeletedAsk{Rel: "main/notes/a.md", Texts: true}, func(r storage.Removal) bool { got = append(got, r); return true })
	if err != nil {
		t.Fatalf("Deleted with a lost text: %v, want the removal with its TextErr", err)
	}
	if len(got) != 1 || got[0].Text != "" || got[0].TextErr == nil || errors.Is(got[0].TextErr, storage.ErrNotExist) {
		t.Errorf("Deleted with a lost text: %+v, want its TextErr a failure, not ErrNotExist", got)
	}
}

// Merge (check F6): a merge's files are those against each parent, each
// once, alike in Log, Change and Changes.
func historyMerge(t *testing.T, h storage.History, v []storage.Version) {
	m := v[len(v)-1]
	c, err := h.Change(context.Background(), m)
	if err != nil || len(c.Parents) != 2 {
		t.Fatalf("Change of the merge: %+v %v, want two parents", c, err)
	}
	logged := historyChanges(t, h, storage.LogAsk{In: storage.Whole(), Files: true, Moves: true, Max: 1})
	if len(logged) != 1 || logged[0].ID != m {
		t.Fatalf("Log's newest: %+v, want the merge", logged)
	}
	if batch := historyBatchRead(t, h, v[len(v)-1:], storage.ChangesAsk{Moves: true}); len(batch) != 1 || !reflect.DeepEqual(batch[0], c) {
		t.Errorf("Changes of the merge: %+v, Change says %+v", batch, c)
	}
	rels := historyRels(c.Files)
	if !slices.Equal(historyRels(logged[0].Files), rels) || len(rels) < 2 || len(slices.Compact(slices.Clone(rels))) != len(rels) {
		t.Errorf("the merge's files: Change %q, Log %q; want them alike, each once, from both lines", rels, historyRels(logged[0].Files))
	}
	historyMergeSimplified(t, h, v, rels)
}

// historyMergeSimplified: a log of a name or a part lists the versions
// git's simplified history does: not a merge that left them as one of
// its lines made them (side.md as the side's, b.md as main's), one that
// changed them against each line yes, its files all its own (rels).
func historyMergeSimplified(t *testing.T, h storage.History, v []storage.Version, rels []string) {
	for _, c := range []struct {
		ask  storage.LogAsk
		want []storage.Version
	}{
		{storage.LogAsk{Rel: "main/side.md", Files: true, Moves: true}, historyPick(v, 2)},
		{storage.LogAsk{Rel: "main/side.md", Lines: true, Max: 1}, historyPick(v, 2)},
		{storage.LogAsk{Rel: "main/b.md"}, historyPick(v, 1, 0)},
		{storage.LogAsk{In: storage.In("main"), Max: 1}, historyPick(v, 3)},
	} {
		if ids := historyIDs(t, h, c.ask); !slices.Equal(ids, c.want) {
			t.Errorf("Log(%+v): %q, want %q", c.ask, ids, c.want)
		}
	}
	counted := historyChanges(t, h, storage.LogAsk{Rel: "main/side.md", Lines: true, Max: 1})
	if len(counted) != 1 || len(counted[0].Files) == 0 || counted[0].Files[0].Added != 1 {
		t.Errorf("Log of side.md's lines, Max 1: %+v, want the side's, its line counted", counted)
	}
	logged := historyChanges(t, h, storage.LogAsk{In: storage.In("main"), Files: true, Moves: true, Max: 1})
	if len(logged) != 1 || logged[0].ID != v[3] || !slices.Equal(historyRels(logged[0].Files), rels) {
		t.Errorf("Log of the top folder's newest: %+v, want the merge with its files %q", logged, rels)
	}
}

// EndedContext: a context ended before a read, or during a walk, is an
// error from every method, never "not there", "no such version" or a
// short list.
func historyEndedContext(t *testing.T, h storage.History, v []storage.Version) {
	ctx, cancel := context.WithCancel(context.Background())
	n := 0
	err := h.Log(ctx, storage.LogAsk{In: storage.Whole()}, func(storage.Change) bool { n++; cancel(); return true })
	historyNoAnswer(t, "Log with its context ended during the walk", err)
	_, err = h.Head(ctx)
	historyNoAnswer(t, "Head", err)
	_, err = h.Change(ctx, v[1])
	historyNoAnswer(t, "Change", err)
	_, err = h.TextAt(ctx, v[1], "main/none.md")
	historyNoAnswer(t, "TextAt", err)
	historyNoAnswer(t, "TextsAt", h.TextsAt(ctx, []storage.At{{Version: v[1], Rel: "main/none.md"}}, func(int, string, error) bool { return true }))
	_, err = h.OpenAt(ctx, v[1], "main/notes/a.md")
	historyNoAnswer(t, "OpenAt", err)
	_, err = h.Diff(ctx, storage.DiffAsk{From: v[0], To: v[1], FromRel: "main/notes/a.md"})
	historyNoAnswer(t, "Diff", err)
	historyNoAnswer(t, "Log", h.Log(ctx, storage.LogAsk{Rel: "main/notes/a.md"}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Changes", h.Changes(ctx, v, storage.ChangesAsk{}, func(storage.Change) bool { return true }))
	historyNoAnswer(t, "Deleted", h.Deleted(ctx, storage.DeletedAsk{In: storage.Whole()}, func(storage.Removal) bool { return true }))
	got, err := h.Unversioned(ctx, storage.UnversionedAsk{In: storage.Whole()})
	historyNoAnswer(t, "Unversioned", err)
	if got != nil {
		t.Errorf("Unversioned with an ended context handed out %v", got)
	}
}
