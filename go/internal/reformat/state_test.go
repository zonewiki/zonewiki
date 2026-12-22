package reformat

// The rest of .zone carried over by the format (design-6c section 8,
// piece 6c4b): the config, the drafts, the tasks-checked mark, a renamed
// space's file, log and connections, and what a start clears. Every test
// runs on reformatWatchPlan: an orphan (the removed user ghost's
// folder), a renamed space (dev to devs) and a private space (alice's
// journal).

import (
	"encoding/json"
	"io/fs"
	"maps"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
)

// reformatStateConfig: the config out writes, read as Zonewiki reads it;
// the test failed where it isn't written or doesn't read.
func reformatStateConfig(t *testing.T, out StateOut) *people.Settings {
	t.Helper()
	text, ok := out.Write["config"]
	if !ok {
		t.Fatalf("config not written: %v", slices.Sorted(maps.Keys(out.Write)))
	}
	f, err := people.ParseConfig(string(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	s, err := people.LoadSettings(f)
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return s
}

// A noshare folder that spans spaces (spaces/) goes to every made space
// it held and to the users' prefix (~/), so a home or private space made
// after the format stays hidden as before; a space's own folder to its
// store; one inside a space to its new folder; tags as written.
func TestReformatNoshareSpanningExpanded(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"config": "noshare = #private, spaces/, Spaces/~/Alice/, notes/, spaces/dev/sub/, spaces/dev/\n"})
	s := reformatStateConfig(t, out)
	want := []string{"devs/", "~/", "~/alice/", "main/notes/", "devs/sub/"}
	if !slices.Equal(s.NoshareFolder, want) || !s.NoshareTags["private"] {
		t.Errorf("noshare folders %v, tags %v; want %v and private", s.NoshareFolder, s.NoshareTags, want)
	}
	out = reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"config": "noshare = spaces/\n"})
	s = reformatStateConfig(t, out)
	for _, later := range []string{"~/carol/home/x", "~/alice/later/x", "devs/x"} {
		if !slices.ContainsFunc(s.NoshareFolder, func(f string) bool { return strings.HasPrefix(later, f) }) {
			t.Errorf("%s (a user or private space made after the format) is not hidden by %v", later, s.NoshareFolder)
		}
	}
	if out.Report.NoshareDropped != nil {
		t.Errorf("dropped %v, want none", out.Report.NoshareDropped)
	}
}

// A noshare folder of the users' or of one user's names a prefix, not
// today's spaces: a home or private space made after the format is still
// hidden in sharing mode; a removed user's (ghost) keeps its prefix too.
func TestReformatNoshareUsersPrefixHidesLaterSpaces(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"config": "noshare = spaces/~/, Spaces/~/Alice/, spaces/~/ghost/\n"})
	s := reformatStateConfig(t, out)
	if want := []string{"~/", "~/alice/", "~/ghost/"}; !slices.Equal(s.NoshareFolder, want) {
		t.Fatalf("noshare folders %v, want %v", s.NoshareFolder, want)
	}
	for _, later := range []string{"~/carol/home/x", "~/alice/later/x"} {
		if !slices.ContainsFunc(s.NoshareFolder, func(f string) bool { return strings.HasPrefix(later, f) }) {
			t.Errorf("%s, made after the format, is not hidden by %v", later, s.NoshareFolder)
		}
	}
	if alice := s.NoshareFolder[1]; !strings.HasPrefix("~/alice/later/x", alice) || strings.HasPrefix("~/bob/home/x", alice) {
		t.Errorf("alice's entry %q should hide her later spaces and not bob's", alice)
	}
}

// A noshare folder of a user whose name is no store's under the new
// layout keeps the old entry's form under the users' prefix, never
// dropped nor widened to a list: it hides no less than before.
func TestReformatNoshareUserNoStoreKept(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"config": "noshare = spaces/~/a\\b/\n"})
	s := reformatStateConfig(t, out)
	if want := []string{"~/a\\b/"}; !slices.Equal(s.NoshareFolder, want) || out.Report.NoshareDropped != nil {
		t.Errorf("noshare folders %v, dropped %v; want %v, none dropped", s.NoshareFolder, out.Report.NoshareDropped, want)
	}
}

// A noshare folder of an orphan's (an ended space's) is dropped and
// reported as written: no folder of the new layout holds what it hid;
// one that names no
// folder ("/", which hides nothing) stays as written.
func TestReformatNoshareOrphanDropped(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"config": "noshare = #x, spaces/gone/, /, spaces/dev/\n"})
	if got := string(out.Write["config"]); got != "noshare = #x, /, devs/\n" {
		t.Errorf("config %q", got)
	}
	if !slices.Equal(out.Report.NoshareDropped, []string{"spaces/gone/"}) {
		t.Errorf("dropped %v, want spaces/gone/", out.Report.NoshareDropped)
	}
}

// Every line of the config but the ones the format moves stays byte for
// byte (comments, other keys, users, groups, git-remote); a config with
// nothing to move isn't written at all.
func TestReformatConfigOtherBytesKept(t *testing.T) {
	config := "# the wiki's settings\nbase-url = https://wiki.example.org\n" +
		"git-remote = git@example.org:wiki.git\nnoshare = spaces/dev/\n\n# people\n" +
		"[user alice]\npassword = " + people.HashPassword("alice") + "\n\n[group dev]\nincludes = alice\n"
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"config": config})
	want := strings.Replace(config, "noshare = spaces/dev/", "noshare = devs/", 1)
	if got := string(out.Write["config"]); got != want {
		t.Errorf("config\n%s\nwant\n%s", got, want)
	}
	still := "# nothing moves\nnoshare = #secret\nimprint = https://example.org/imprint\n"
	out = reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"config": still})
	if _, written := out.Write["config"]; written {
		t.Errorf("config written: %q", out.Write["config"])
	}
}

// The imprint and the privacy policy, where they are a wiki path, go
// where their page goes; another site's address stays.
func TestReformatImprintHrefRewritten(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"config": "imprint = /page/imprint\nprivacy = /page/spaces/dev/privacy\n"})
	s := reformatStateConfig(t, out)
	if s.Imprint != "/page/main/imprint" || s.Privacy != "/page/devs/privacy" {
		t.Errorf("imprint %q, privacy %q", s.Imprint, s.Privacy)
	}
	out = reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"config": "imprint = https://example.org/imprint\n"})
	if _, written := out.Write["config"]; written {
		t.Errorf("config written: %q", out.Write["config"])
	}
}

// reformatStateDraft: a draft's file, made from base, at.
func reformatStateDraft(t *testing.T, content, base string, at time.Time) string {
	t.Helper()
	b, err := json.Marshal(pages.LeftDraft{Content: content, Base: base, At: at})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A draft goes under its page's new slug, its text and its base
// rewritten as its page's is (so the next edit merges against the
// rewritten page), its time kept; the old name to the archive.
func TestReformatDraftRekeyedAndRewritten(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	at := time.Now().Add(-time.Hour).UTC().Round(time.Second)
	page := "see [[/a]] and [x](../../a.md)\n"
	out := reformatWatchState(t, pl, map[string]string{
		"drafts/alice/spaces/dev/a.json": reformatStateDraft(t, page+"more\n", page, at)})
	text, ok := out.Write["drafts/alice/devs/a.json"]
	if !ok {
		t.Fatalf("draft not re-keyed: %v", slices.Sorted(maps.Keys(out.Write)))
	}
	var d pages.LeftDraft
	if err := json.Unmarshal(text, &d); err != nil {
		t.Fatal(err)
	}
	rewritten, _ := Text(pl, "spaces/dev/a.md", page)
	if rewritten == page {
		t.Fatalf("the fixture's links aren't rewritten: %q", page)
	}
	if d.Content != rewritten+"more\n" || d.Base != rewritten || !d.At.Equal(at) {
		t.Errorf("draft %+v, want content %q, base %q, at %v", d, rewritten+"more\n", rewritten, at)
	}
	if !slices.Equal(out.Archive, []string{"drafts/alice/spaces/dev/a.json"}) || out.Report.DraftsArchived != nil {
		t.Errorf("archive %v, archived drafts %v; want the old name alone, none reported", out.Archive, out.Report.DraftsArchived)
	}
}

// A draft older than pages keeps one, of an orphan's page, one that
// doesn't parse, and the older of two that take one new name (whichever
// the walk meets first) stay in the archive alone, reported; a file not
// named as a draft is copied.
func TestReformatOldDraftArchiveOnly(t *testing.T) {
	now := time.Now()
	fresh := reformatStateDraft(t, "x", "", now)
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
		"drafts/alice/old.json":                  reformatStateDraft(t, "x", "", now.AddDate(0, 0, -31)),
		"drafts/alice/spaces/~/ghost/x.json":     fresh,
		"drafts/alice/broken.json":               "{",
		"drafts/bob/spaces/Dev/x.json":           reformatStateDraft(t, "older", "", now.Add(-time.Hour)),
		"drafts/bob/spaces/dev/x.json":           reformatStateDraft(t, "newer", "", now),
		"drafts/carol/spaces/Dev/x.json":         reformatStateDraft(t, "newer", "", now),
		"drafts/carol/spaces/dev/x.json":         reformatStateDraft(t, "older", "", now.Add(-time.Hour)),
		"drafts/bob/notes.txt":                   "kept",
		"drafts/_/spaces/~/alice/journal/a.json": fresh,
	})
	archived := []string{"drafts/alice/broken.json", "drafts/alice/old.json", "drafts/alice/spaces/~/ghost/x.json", "drafts/bob/spaces/Dev/x.json", "drafts/carol/spaces/dev/x.json"}
	if got := slices.Sorted(slices.Values(out.Report.DraftsArchived)); !slices.Equal(got, archived) {
		t.Errorf("archived drafts %v, want %v", got, archived)
	}
	written := []string{"drafts/_/~/alice/journal/a.json", "drafts/bob/devs/x.json", "drafts/carol/devs/x.json"}
	if got := slices.Sorted(maps.Keys(out.Write)); !slices.Equal(got, append(slices.Clone(written), "redirects")) {
		t.Errorf("written %v, want %v and the redirect table", got, written)
	}
	for _, name := range written[1:] {
		var d pages.LeftDraft
		if err := json.Unmarshal(out.Write[name], &d); err != nil || d.Content != "newer" {
			t.Errorf("%s has %q (%v), want the newer draft", name, d.Content, err)
		}
	}
	if want := append(slices.Clone(archived), "drafts/_/spaces/~/alice/journal/a.json", "drafts/bob/spaces/dev/x.json", "drafts/carol/spaces/Dev/x.json"); !reflect.DeepEqual(out.Archive, slices.Sorted(slices.Values(want))) {
		t.Errorf("archive %v, want %v", out.Archive, slices.Sorted(slices.Values(want)))
	}
}

// Two drafts that take one new name with the same time: the first in
// the walk's (lexical) order is laid out, the other archived and
// reported, the same on every run; the archive's list is sorted.
func TestReformatDraftSameTimeFirstKept(t *testing.T) {
	now := time.Now()
	for range 3 {
		out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{
			"drafts/bob/spaces/dev/x.json": reformatStateDraft(t, "lower", "", now),
			"drafts/bob/spaces/Dev/x.json": reformatStateDraft(t, "upper", "", now),
		})
		if want := []string{"drafts/bob/spaces/dev/x.json"}; !slices.Equal(out.Report.DraftsArchived, want) {
			t.Errorf("archived drafts %v, want %v", out.Report.DraftsArchived, want)
		}
		var d pages.LeftDraft
		if err := json.Unmarshal(out.Write["drafts/bob/devs/x.json"], &d); err != nil || d.Content != "upper" {
			t.Errorf("laid %q (%v), want the first in walk order (upper)", d.Content, err)
		}
		if want := []string{"drafts/bob/spaces/Dev/x.json", "drafts/bob/spaces/dev/x.json"}; !slices.Equal(out.Archive, want) {
			t.Errorf("archive %v, want %v", out.Archive, want)
		}
	}
}

// The tasks-checked mark that vouched for the old head is carried over,
// and becomes a line a repo naming its first commit, as a start reads it,
// once those are known; one unknown is an error. A mark of another head,
// or where P1's leftover commit touched a task file, goes to the archive,
// and the first start checks.
func TestReformatTasksCheckedPerRepo(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	mark := map[string]string{"tasks-checked": "2 users=true head=h\n"}
	if out := reformatWatchState(t, pl, mark); out.Write["tasks-checked"] != nil || slices.Contains(out.Archive, "tasks-checked") {
		t.Errorf("before the repositories: written %q, archive %v; want the mark copied as it is", out.Write["tasks-checked"], out.Archive)
	}
	out, err := reformatWatchBound(t, pl, mark, reformatWatchFirstShas)
	want := "2 users=true head=d1@devs\n2 users=true head=m1@main\n2 users=true head=ah1@~/alice/home\n" +
		"2 users=true head=aj1@~/alice/journal\n2 users=true head=bh1@~/bob/home\n"
	if got := string(out.Write["tasks-checked"]); err != nil || got != want {
		t.Errorf("tasks-checked\n%s (%v)\nwant\n%s", got, err, want)
	}
	if _, err := reformatWatchBound(t, pl, mark, map[string]string{"main": "m1"}); err == nil || !strings.Contains(err.Error(), "devs") {
		t.Errorf("without devs' first commit: %v; want an error naming devs", err)
	}
	stale := func(in StateIn) StateIn { in.OldHead = "other"; return in }
	none := func(in StateIn) StateIn { in.OldHead = ""; return in }
	touched := func(in StateIn) StateIn { in.LeftoversTouchedTasks = true; return in }
	for i, change := range []func(StateIn) StateIn{stale, none, touched} {
		out, err := State(change(reformatWatchIn(pl, mark)))
		if _, written := out.Write["tasks-checked"]; err != nil || written || !slices.Contains(out.Archive, "tasks-checked") {
			t.Errorf("case %d: written %q, archive %v, error %v; want the mark archived", i, out.Write["tasks-checked"], out.Archive, err)
		}
	}
}

// A renamed space's file goes under its new name, its bytes kept, with a
// line in spaces.log by Zonewiki saying so after the lines there; a
// private space's too; a space not renamed keeps its file.
func TestReformatRenamedSpaceFileAndLog(t *testing.T) {
	pl := reformatWatchPlan(t, map[string]string{"~alice/journal": "diary"})
	in := reformatWatchIn(pl, map[string]string{"spaces/dev": "members = alice:owns\n", "spaces/~alice/journal": "title = Journal\n",
		"spaces/main": "members = everyone\n", "spaces.log": `{"at":"2026-01-01T00:00:00Z","by":"alice","space":"dev"}`})
	in.Now = time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	out, err := State(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(out.Write["spaces/devs"]) != "members = alice:owns\n" || string(out.Write["spaces/~alice/diary"]) != "title = Journal\n" {
		t.Errorf("written %v", slices.Sorted(maps.Keys(out.Write)))
	}
	if !slices.Equal(out.Archive, []string{"spaces/dev", "spaces/~alice/journal"}) {
		t.Errorf("archive %v", out.Archive)
	}
	log := `{"at":"2026-01-01T00:00:00Z","by":"alice","space":"dev"}` + "\n" +
		`{"at":"2026-12-20T10:00:00Z","by":"","space":"devs","renamed":"dev"}` + "\n" +
		`{"at":"2026-12-20T10:00:00Z","by":"","space":"~alice/diary","renamed":"~alice/journal"}` + "\n"
	if got := string(out.Write["spaces.log"]); got != log {
		t.Errorf("spaces.log\n%s\nwant\n%s", got, log)
	}
}

// A connection limited to a renamed space is limited to its new name,
// whose limit names none stays every space, and the file reads as the
// connections still.
func TestReformatGrantFollowsRename(t *testing.T) {
	grants := `[{"id": "g1", "user": "alice", "spaces": ["dev", "main"]}, {"id": "g2", "user": "bob", "spaces": null}]`
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"grants": grants})
	var got []access.Grant
	if err := json.Unmarshal(out.Write["grants"], &got); err != nil {
		t.Fatalf("%s: %v", out.Write["grants"], err)
	}
	if len(got) != 2 || got[0].Spaces == nil || !slices.Equal(*got[0].Spaces, []string{"devs", "main"}) || got[1].Spaces != nil {
		t.Errorf("grants %s", out.Write["grants"])
	}
	if _, err := State(reformatWatchIn(reformatWatchPlan(t, nil), map[string]string{"grants": "{"})); err == nil {
		t.Error("grants that don't read: no error")
	}
}

// What a start clears (aside/<n>, tmp/, imports/, task-files-mixed.json)
// goes to the archive alone; what State doesn't know is copied (neither
// written nor archived).
func TestReformatStateClearedToArchive(t *testing.T) {
	out := reformatWatchState(t, reformatWatchPlan(t, nil), map[string]string{"aside/3/x": "a", "tmp/y": "t", "imports/z": "i",
		"task-files-mixed.json": "{}", "secret_key": "k", "usage/2026-12.json": "{}", "seen/alice.json": "{}"})
	if want := []string{"aside", "imports", "task-files-mixed.json", "tmp"}; !slices.Equal(out.Archive, want) || len(out.Write) != 1 || out.Write["redirects"] == nil { // the redirect table is the one file written
		t.Errorf("archive %v, written %v; want %v and the redirect table alone", out.Archive, slices.Sorted(maps.Keys(out.Write)), want)
	}
}

// reformatStateDeniedFS: an old .zone whose names in denied can't be
// opened (as a file whose mode keeps the format out).
type reformatStateDeniedFS struct {
	fs.FS
	denied []string
}

func (d reformatStateDeniedFS) Open(name string) (fs.File, error) {
	if slices.Contains(d.denied, name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrPermission}
	}
	return d.FS.Open(name)
}

// A state file that is there and can't be read, or doesn't read as its
// kind, stops the run naming it: never read as none, which would lose
// what it says (a noshare folder hiding pages among it).
func TestReformatStateUnreadableRefuses(t *testing.T) {
	pl := reformatWatchPlan(t, nil)
	files := map[string]string{"config": "noshare = spaces/dev/\n", "grants": "[]", "tasks-checked": "x", "tmp/x": "t",
		"drafts/alice/a.json": "{}", "spaces/dev": "members = alice:owns\n", "spaces.log": ""}
	for _, name := range []string{"config", "grants", "tasks-checked", "tmp", "drafts/alice", "drafts/alice/a.json", "spaces/dev", "spaces.log"} {
		in := reformatWatchIn(pl, files)
		in.Old = reformatStateDeniedFS{in.Old, []string{name}}
		if _, err := State(in); err == nil || !strings.Contains(err.Error(), path.Base(name)) {
			t.Errorf("%s unreadable: error %v, want one naming it", name, err)
		}
	}
	if _, err := State(reformatWatchIn(pl, map[string]string{"config": "[user"})); err == nil || !strings.Contains(err.Error(), "config") {
		t.Errorf("config that doesn't parse: error %v", err)
	}
}

// StagedStateError reads the settings file, the connections' file, the
// links, the removed users' names, the repositories' list and a .json file as their readers do,
// and leaves every other file alone.
func TestStagedStateErrorReadsEachKind(t *testing.T) {
	for _, c := range []struct {
		name, text string
		bad        bool
	}{
		{"config", "[user alice]\nrole = admin\n", false},
		{"config", "no-such-key-of-zonewiki = 1\n", true},
		{"grants", "[]\n", false},
		{"grants", "[", true},
		{"grants", "{}\n", true},
		{"grants", "[1]\n", true},
		{"links", "[]\n", false},
		{"links", `[{"user":"dave","kind":"invite"}]`, false},
		{"links", "[", true},
		{"links", `{"user":"dave"}`, true},
		{"removed-users", `["bob"]`, false},
		{"removed-users", "[", true},
		{"removed-users", "null\n", true},
		{"repos", "# made\nmain\tstart\t\n", false},
		{"repos", "main start\n", true},
		{"usage/counts.json", "{}\n", false},
		{"usage/counts.json", "{", true},
		{"removed-lines.log", "{", false},
	} {
		if err := StagedStateError(c.name, []byte(c.text)); (err != nil) != c.bad {
			t.Errorf("%s %q: %v", c.name, c.text, err)
		}
	}
}
