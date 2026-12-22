package reformat

// The watch files re-keyed by the format (design-6c section 8, piece
// 6c4a). Every test runs on reformatWatchPlan: an orphan (the removed
// user ghost's folder), a renamed space (dev to devs) and a private
// space (alice's journal).

import (
	"encoding/json"
	"errors"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"zonewiki/internal/shared"
)

// reformatWatchFirstShas: the first commit of each repo of
// reformatWatchPlan.
var reformatWatchFirstShas = map[string]string{
	"main": "m1", "devs": "d1", "~/alice/home": "ah1", "~/alice/journal": "aj1", "~/bob/home": "bh1", "~/alice/diary": "ad1",
}

// reformatWatchPlan: alice and bob, the made space dev renamed devs,
// alice's private space journal, and renames beyond (a private space's,
// ~alice/journal=diary).
func reformatWatchPlan(t *testing.T, renames map[string]string) *Plan {
	t.Helper()
	rels := []string{"a.md", "spaces/dev/a.md", "spaces/~/alice/x.md", "spaces/~/alice/journal/x.md",
		"spaces/~/bob/x.md", "spaces/~/ghost/x.md"}
	all := map[string]string{"dev": "devs"}
	maps.Copy(all, renames)
	return reformatPlanOf(t, reformatPlanWiki(t), rels, all)
}

// reformatWatchState: State of pl over the old .zone holding the files
// given (name → text), the test failed on an error.
func reformatWatchState(t *testing.T, pl *Plan, files map[string]string) StateOut {
	t.Helper()
	out, err := State(reformatWatchIn(pl, files))
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// reformatWatchBound: reformatWatchState's, then BindFirstShas with
// firstShas on the new .zone (what State writes and what the stage
// copies): State's files with the bound ones over them.
func reformatWatchBound(t *testing.T, pl *Plan, files, firstShas map[string]string) (StateOut, error) {
	t.Helper()
	out := reformatWatchState(t, pl, files)
	zone := fstest.MapFS{}
	for name, text := range files {
		if !slices.Contains(out.Archive, name) {
			zone[name] = &fstest.MapFile{Data: []byte(text)}
		}
	}
	for name, b := range out.Write {
		zone[name] = &fstest.MapFile{Data: b}
	}
	bound, err := BindFirstShas(pl, zone, firstShas)
	maps.Copy(out.Write, bound)
	return out, err
}

// reformatWatchIn: what State reads for pl and the old .zone's files.
func reformatWatchIn(pl *Plan, files map[string]string) StateIn {
	old := fstest.MapFS{}
	for name, text := range files {
		old[name] = &fstest.MapFile{Data: []byte(text)}
	}
	return StateIn{Plan: pl, Old: old, Now: time.Now(), OldHead: "h"}
}

// reformatWatchOf: alice's watch file as out writes it, read as
// Zonewiki reads it.
func reformatWatchOf(t *testing.T, out StateOut) shared.Watched {
	t.Helper()
	text, ok := out.Write["watch/alice.json"]
	if !ok {
		t.Fatalf("watch/alice.json not written: %v", slices.Sorted(maps.Keys(out.Write)))
	}
	var w shared.Watched
	if err := json.Unmarshal(text, &w); err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return w
}

// Each watched page and folder goes where its path goes, the space's own
// folder to its store's whole, an orphan's dropped and counted; of two
// that become one, the earlier watch kept.
func TestReformatWatchRekeyed(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"watch/alice.json": `{"watch": {
		"a": 1, "spaces/dev/a": 2, "spaces/Dev/a": 9, "spaces/~/alice/journal/x": 3, "spaces/~/ghost/x": 4,
		"Spaces/Dev/notes/": 5, "spaces/~/bob/": 6, "docs/": 7, "spaces/dev/": 8, "spaces/~/alice/journal/": 9}}`})
	want := map[string]int64{"main/a": 1, "devs/a": 2, "~/alice/journal/x": 3, "devs/notes/": 5,
		"~/bob/home/": 6, "main/docs/": 7, "devs/": 8, "~/alice/journal/": 9}
	if w := reformatWatchOf(t, out); !maps.Equal(w.Watch, want) {
		t.Errorf("watch %v, want %v", w.Watch, want)
	}
	if out.Report.WatchesDropped != 1 {
		t.Errorf("dropped %d, want 1 (the orphan's)", out.Report.WatchesDropped)
	}
}

// A space closed before the format (no file, no folder left) is no space
// of the new layout: its pages' watches, seen marks and mentions are an
// orphan's, dropped and counted, and stop nothing.
func TestReformatWatchEndedSpaceIsOrphan(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	if moved, ok := pl.Moved("spaces/ops/x.md"); ok {
		t.Errorf("Moved of an ended space's page: %q, want an orphan", moved)
	}
	out, err := State(reformatWatchIn(pl, map[string]string{"watch/alice.json": `{"watch": {"spaces/ops/x": 1, "spaces/ops/": 2, "a": 3},
		"seen": {"spaces/ops/x": {"at": 4, "sha": "o1"}}, "mentions": {"spaces/ops/x": {"at": 5, "by": "bob"}}}`}))
	if err != nil {
		t.Fatal(err)
	}
	w := reformatWatchOf(t, out)
	if !maps.Equal(w.Watch, map[string]int64{"main/a": 3}) || len(w.Seen) != 0 || len(w.Mentions) != 0 {
		t.Errorf("watch %v, seen %v, mentions %v; want main/a alone", w.Watch, w.Seen, w.Mentions)
	}
	if out.Report.WatchesDropped != 3 {
		t.Errorf("dropped %d, want 3", out.Report.WatchesDropped)
	}
}

// A renamed private space's pages and folder, in any case, go to its new
// key, their seen marks to its repo's first commit.
func TestReformatWatchPrivateSpaceRenamed(t *testing.T) {
	out, err := reformatWatchBound(t, reformatWatchPlan(t, map[string]string{"~alice/journal": "diary"}),
		map[string]string{"watch/alice.json": `{"watch": {"spaces/~/Alice/Journal/": 1, "spaces/~/alice/journal/x": 2},
		"seen": {"spaces/~/alice/journal/x": {"at": 3, "sha": "o1"}}}`}, reformatWatchFirstShas)
	if err != nil {
		t.Fatal(err)
	}
	w := reformatWatchOf(t, out)
	if want := map[string]int64{"~/alice/diary/": 1, "~/alice/diary/x": 2}; !maps.Equal(w.Watch, want) {
		t.Errorf("watch %v, want %v", w.Watch, want)
	}
	if want := map[string]shared.SeenAt{"~/alice/diary/x": {At: 3, Sha: "ad1"}}; !maps.Equal(w.Seen, want) {
		t.Errorf("seen %v, want %v", w.Seen, want)
	}
}

// A folder no one folder of the new layout is (spaces/, spaces/~/,
// another user's folder holding a private space, the top) is dropped,
// never put in one of the spaces it spans. A user's own folder becomes a
// folder watch on each space of theirs in it (home and each private
// space), theirs alone as the folder was.
func TestReformatWatchSpanningFolderDropped(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"watch/alice.json": `{"watch": {"spaces/": 1, "spaces/~/": 2, "spaces/~/Alice/": 3, "/": 4, "spaces/~/ghost/": 5,
			"spaces/~/alice/x/": 6}}`,
		"watch/bob.json": `{"watch": {"spaces/~/alice/": 1, "spaces/~/bob/": 2}}`})
	want := map[string]int64{"~/alice/home/": 3, "~/alice/journal/": 3, "~/alice/home/x/": 6}
	if w := reformatWatchOf(t, out); !maps.Equal(w.Watch, want) {
		t.Errorf("alice's watch %v, want %v", w.Watch, want)
	}
	var bob shared.Watched
	if err := json.Unmarshal(out.Write["watch/bob.json"], &bob); err != nil || !maps.Equal(bob.Watch, map[string]int64{"~/bob/home/": 2}) {
		t.Errorf("bob's watch %v, %v; want his home alone", bob.Watch, err)
	}
	if out.Report.WatchesDropped != 5 || !maps.Equal(out.Report.WatchesDroppedBy, map[string]int{"alice": 4, "bob": 1}) {
		t.Errorf("dropped %d, by %v; want alice 4, bob 1", out.Report.WatchesDropped, out.Report.WatchesDroppedBy)
	}
	renamed := reformatWatchOf(t, reformatWatchState(t, reformatWatchPlan(t, map[string]string{"~alice/journal": "diary"}),
		map[string]string{"watch/alice.json": `{"watch": {"spaces/~/alice/": 3}}`}))
	if want := map[string]int64{"~/alice/home/": 3, "~/alice/diary/": 3}; !maps.Equal(renamed.Watch, want) {
		t.Errorf("alice's watch with journal renamed %v, want %v", renamed.Watch, want)
	}
}

// A page's seen commit stays the old history's in State, and goes to the
// first of its new repo, its time kept, in BindFirstShas; a repo with no
// first commit known stops the run.
func TestReformatSeenResetToFirstSha(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	file := `{"watch": {}, "seen": {"a": {"at": 10, "sha": "o1"}, "spaces/dev/a": {"at": 11, "sha": "o2"},
		"spaces/~/alice/journal/x": {"at": 12}, "spaces/~/ghost/x": {"at": 13, "sha": "o3"}}}`
	files := map[string]string{"watch/alice.json": file}
	w := reformatWatchOf(t, reformatWatchState(t, pl, files))
	if want := map[string]shared.SeenAt{"main/a": {At: 10, Sha: "o1"}, "devs/a": {At: 11, Sha: "o2"}, "~/alice/journal/x": {At: 12}}; !maps.Equal(w.Seen, want) {
		t.Errorf("seen before the repositories %v, want %v", w.Seen, want)
	}
	out, err := reformatWatchBound(t, pl, files, reformatWatchFirstShas)
	if err != nil {
		t.Fatal(err)
	}
	w = reformatWatchOf(t, out)
	want := map[string]shared.SeenAt{"main/a": {At: 10, Sha: "m1"}, "devs/a": {At: 11, Sha: "d1"}, "~/alice/journal/x": {At: 12, Sha: "aj1"}}
	if !maps.Equal(w.Seen, want) {
		t.Errorf("seen %v, want %v", w.Seen, want)
	}
	if _, err := reformatWatchBound(t, pl, files, map[string]string{"main": "m1"}); err == nil || !strings.Contains(err.Error(), "devs") || !strings.Contains(err.Error(), "watch/alice.json") {
		t.Errorf("without devs' first commit: %v; want an error naming the file and devs", err)
	}
	if bound, err := BindFirstShas(pl, fstest.MapFS{"watch/alice.json": {Data: []byte(`{"seen": {"a": {"at": 1}}}`)}}, reformatWatchFirstShas); err == nil {
		t.Errorf("a page of no space's: %q, want an error", bound)
	}
}

// Binding changes the commits alone: a file that names none, one of 0
// bytes and one that is no watch file are left; every other key's bytes
// are kept.
func TestReformatBindChangesCommitsAlone(t *testing.T) {
	zone := fstest.MapFS{"config": {Data: []byte("x")}, "watch/bob.json": {Data: []byte(`{"watch": {"main/a": 1}}`)}, "watch/carol.json": {}, "watch/notes.txt": {Data: []byte("{")},
		"watch/alice.json": {Data: []byte(`{"seen": {"main/a": {"at": 1, "sha": "o"}}, "mail": [ "x" ], "future": {"a" :  [1,  2]}}`)}}
	bound, err := BindFirstShas(reformatWatchPlan(t, nil), zone, reformatWatchFirstShas)
	if err != nil || len(bound) != 1 {
		t.Fatalf("bound %q (%v), want alice's alone", bound, err)
	}
	for _, want := range []string{`"sha": "m1"`, `"mail": [ "x" ]`, `"future": {"a" :  [1,  2]}`} {
		if got := string(bound["watch/alice.json"]); !strings.Contains(got, want) {
			t.Errorf("%s not in\n%s", want, got)
		}
	}
}

// A mention keeps its time, who and the rest, its commit cleared; an
// orphan's is dropped and counted.
func TestReformatMentionsShaCleared(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"watch/alice.json": `{"watch": {}, "mentions": {
		"spaces/dev/a": {"at": 5, "by": "bob", "sha": "o1", "told": true, "note": "look"}, "spaces/~/ghost/x": {"at": 6, "by": "bob"}}}`})
	want := map[string]shared.PageMention{"devs/a": {At: 5, By: "bob", Told: true, Note: "look"}}
	if w := reformatWatchOf(t, out); !maps.Equal(w.Mentions, want) {
		t.Errorf("mentions %v, want %v", w.Mentions, want)
	}
	if out.Report.WatchesDropped != 1 {
		t.Errorf("dropped %d, want 1", out.Report.WatchesDropped)
	}
}

// What Mark read took is re-keyed as the mentions and seen are.
func TestReformatReadUndoRekeyed(t *testing.T) {
	out, err := reformatWatchBound(t, reformatWatchPlan(t, nil), map[string]string{"watch/alice.json": `{"watch": {},
		"read": {"at": 7, "mentions": {"a": {"at": 1, "by": "bob", "sha": "o1"}, "spaces/~/ghost/x": {"at": 2, "by": "bob"}},
		"seen": {"spaces/~/alice/x": {"at": 3, "sha": "o2"}}}}`}, reformatWatchFirstShas)
	if err != nil {
		t.Fatal(err)
	}
	w := reformatWatchOf(t, out)
	want := &shared.MarkReadUndo{At: 7, Mentions: map[string]shared.PageMention{"main/a": {At: 1, By: "bob"}},
		Seen: map[string]shared.SeenAt{"~/alice/home/x": {At: 3, Sha: "ah1"}}}
	if !reflect.DeepEqual(w.Read, want) {
		t.Errorf("read %+v, want %+v", w.Read, want)
	}
}

// A followed list's key names its owner, which no layout spells: it
// changes only where its space is renamed (D4 reads list addresses as
// links; an owner's text holds no folder).
func TestReformatListFollowKeysFollowD4(t *testing.T) {
	file := map[string]string{"watch/alice.json": `{"watch": {}, "lists": {"#team": "t1", "alice#todo": "t2",
		"@dev#x": "t3", "@Dev#z": "t7", "@ops#y": "t4", "alice/journal#j": "t5", "bob/journal#k": "t6"}}`}
	w := reformatWatchOf(t, reformatWatchState(t, reformatWatchPlan(t, nil), file))
	want := map[string]string{"#team": "t1", "alice#todo": "t2", "@devs#x": "t3", "@devs#z": "t7", "@ops#y": "t4", "alice/journal#j": "t5", "bob/journal#k": "t6"}
	if !maps.Equal(w.Lists, want) {
		t.Errorf("lists %v, want %v", w.Lists, want)
	}
	w = reformatWatchOf(t, reformatWatchState(t, reformatWatchPlan(t, map[string]string{"~alice/journal": "diary"}), file))
	want["alice/diary#j"] = "t5"
	delete(want, "alice/journal#j")
	if !maps.Equal(w.Lists, want) {
		t.Errorf("lists with journal renamed %v, want %v", w.Lists, want)
	}
}

// An ask to join a renamed space follows it; another stays.
func TestReformatAsksFollowRename(t *testing.T) {
	w := reformatWatchOf(t, reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"watch/alice.json": `{"watch": {},
		"asks": {"dev/bob": {"at": 1, "members": "m"}, "ops/bob": {"at": 2, "members": "n", "read": true}, "Dev/carol": {"at": 3}}}`}))
	want := map[string]shared.SpaceAsk{"devs/bob": {At: 1, Members: "m"}, "ops/bob": {At: 2, Members: "n", Read: true}, "devs/carol": {At: 3}}
	if !maps.Equal(w.Asks, want) {
		t.Errorf("asks %v, want %v", w.Asks, want)
	}
}

// Keys the format doesn't rewrite, and those this version doesn't know,
// are kept byte for byte; a file with nothing to re-key, and an empty
// one, are left to be copied as they are.
func TestReformatWatchUnknownKeysKept(t *testing.T) {
	kept := map[string]string{"future": `{"a" :  [1,  2]}`, "mail": `[ "mentions" ]`, "editor": `"visual"`, "unfollowed": `["t1",
		"t2"]`, "lists": `{"#team": "t"}`}
	var file strings.Builder
	file.WriteString(`{"watch": {"a": 1}`)
	for _, k := range slices.Sorted(maps.Keys(kept)) {
		file.WriteString(`, "` + k + `": ` + kept[k])
	}
	file.WriteString("}")
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"watch/alice.json": file.String(),
		"watch/bob.json": `{"watch": {}, "mail": ["x"]}`, "watch/carol.json": "", "watch/notes.txt": "{"})
	if names := slices.Sorted(maps.Keys(out.Write)); !slices.Equal(names, []string{"redirects", "watch/alice.json"}) {
		t.Errorf("written %v, want alice's alone", names)
	}
	text := string(out.Write["watch/alice.json"])
	for _, k := range slices.Sorted(maps.Keys(kept)) {
		if !strings.Contains(text, `"`+k+`": `+kept[k]) {
			t.Errorf("%s: not kept as it was in\n%s", k, text)
		}
	}
	w := reformatWatchOf(t, out)
	if again, err := json.Marshal(w); err != nil || !strings.Contains(string(again), `"future":{"a":[1,2]}`) {
		t.Errorf("read back: %s, %v; want future kept", again, err)
	}
	if !maps.Equal(w.Watch, map[string]int64{"main/a": 1}) || w.Editor != "visual" {
		t.Errorf("read back %+v", w)
	}
}

// reformatWatchBrokenFS: an fs whose file bad can't be read.
type reformatWatchBrokenFS struct {
	files fstest.MapFS
	bad   string
}

// Open: the file name, or an error for bad.
func (f reformatWatchBrokenFS) Open(name string) (fs.File, error) {
	if name == f.bad {
		return nil, fs.ErrPermission
	}
	return f.files.Open(name)
}

// A watch file that can't be read or parsed, or a watch folder that
// can't be listed, stops the run naming it: never read as no watches.
func TestReformatWatchUnreadableRefuses(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	for name, files := range map[string]map[string]string{
		"watch/alice.json": {"watch/alice.json": `{"watch": {"a": 1}`},
		"watch/bob.json":   {"watch/bob.json": `{"watch": "a"}`},
		"watch":            {"watch": "a file"},
	} {
		if out, err := State(reformatWatchIn(pl, files)); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%v: %+v, %v; want an error naming %s", files, out, err, name)
		}
	}
	in := reformatWatchIn(pl, map[string]string{"watch/alice.json": `{"watch": {"a": 1}}`})
	in.Old = reformatWatchBrokenFS{in.Old.(fstest.MapFS), "watch/alice.json"}
	if out, err := State(in); !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), "watch/alice.json") {
		t.Errorf("unreadable: %+v, %v; want the error naming the file", out, err)
	}
}

// A .zone without a watch folder has no watch files to carry over; a
// known key that is null stays null, and a list or ask key of no owner
// or asker (no "#", no "/") is kept as it is beside one that is re-keyed.
func TestReformatWatchNullsAndBareKeysKept(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	if out := reformatWatchState(t, pl, map[string]string{}); len(out.Write) != 1 || out.Write["redirects"] == nil {
		t.Errorf("no watch folder: written %v, want the redirect table alone", slices.Sorted(maps.Keys(out.Write)))
	}
	w := reformatWatchOf(t, reformatWatchState(t, pl, map[string]string{"watch/alice.json": `{"watch": null, "seen": null,
		"lists": {"bare": "t1", "@dev#x": "t2"}, "asks": {"bare": {"at": 1}, "dev/bob": {"at": 2}}}`}))
	if w.Watch != nil || w.Seen != nil {
		t.Errorf("watch %v, seen %v; want both null as they were", w.Watch, w.Seen)
	}
	if want := map[string]string{"bare": "t1", "@devs#x": "t2"}; !maps.Equal(w.Lists, want) {
		t.Errorf("lists %v, want %v", w.Lists, want)
	}
	if want := map[string]shared.SpaceAsk{"bare": {At: 1}, "devs/bob": {At: 2}}; !maps.Equal(w.Asks, want) {
		t.Errorf("asks %v, want %v", w.Asks, want)
	}
}
