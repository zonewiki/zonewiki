package place

import (
	"slices"
	"testing"
)

// PercentDecoded decodes as often as the text still changes, up to its
// rounds: twice encoded is read, five times is not (review 2 of 4b2, F3).
func TestPercentDecodedRounds(t *testing.T) {
	if got, ok := PercentDecoded("%257E"); got != "~" || !ok {
		t.Errorf("twice encoded: %q, %v", got, ok)
	}
	if _, ok := PercentDecoded("%25252525257E"); ok {
		t.Error("five times encoded read as decoded")
	}
}

// hideOtherStoresNames: the places HideOtherStores' tests' settings
// name: main, dev, alice's journal and the users alice and bob; ops,
// client, ghost and the rest none.
func hideOtherStoresNames(k string) bool {
	return k == "main" || k == "dev" || k == "~/alice/journal" || k == "~/alice" || k == "~/bob"
}

// A text landing in main has every path of a place the settings name
// other than main replaced as the read side names it (a rel, "~/u/x",
// "%7E/u/x", "spaces/~/u/x", a URL holding one, a user's folder alone),
// each judged by itself and as its path reads cleaned ("main/../dev/x" is
// dev's; "dev/plan" in "main/dev/plan" and "~/alice/journal/x" in a path
// of main are words of their own); the places hidden handed back. Its
// own words, a URL naming none and a word of no place the settings name
// ("client/server", "and/or", "ops/plan", "~/ghost", a trailer's
// "claude/web") are kept as written. Under OneStore nothing is replaced.
func TestHideOtherStores(t *testing.T) {
	for _, c := range []struct {
		text, want string
		hidden     []string
	}{
		{"Edit dev/plan", "Edit a group's page", []string{"dev"}},
		{"copied from ~/alice/journal/salary", "copied from a private page", []string{"~/alice/journal"}},
		{"copied from %7E/alice/journal/salary", "copied from a private page", []string{"~/alice/journal"}},
		{"copied from spaces/~/alice/journal/salary", "copied from a private page", []string{"~/alice/journal"}},
		{"copied from %7Ealice/journal/salary", "copied from a private page", []string{"~/alice/journal"}},
		{"copied from ~//alice/journal/salary", "copied from a private page", []string{"~/alice/journal"}},
		{"copied from ~/./alice/journal/salary", "copied from a private page", []string{"~/alice/journal"}},
		{"see ~/dev/plan", "see a private page", []string{"dev"}},
		{"see ~dev/plan and %7Edev/x", "see a private page", []string{"dev"}},
		{"see spaces/~/dev/plan", "see a private page", []string{"dev"}},
		{"copied from ~/alice/home/salary", "copied from a private page", []string{"~/alice"}},
		{"Edit main/a\n\nSource: https://h/dev/plan", "Edit main/a\n\nSource: https://a group's page", []string{"dev"}},
		{"Source: https://h/uploads/~alice/journal/x.png", "Source: https://a private page", []string{"~/alice/journal"}},
		{"Edit main/dev/plan", "Edit a private page", []string{"dev"}},
		{"see main/../dev/x", "see a private page", []string{"dev"}},
		{"see main/notes/~/alice/journal/salary", "see a private page", []string{"~/alice/journal"}},
		{"ask ~/bob", "ask a private page", []string{"~/bob"}},
		{"Source: https://en.wikipedia.org/wiki/x", "Source: https://en.wikipedia.org/wiki/x", nil},
		{"Edit main/notes", "Edit main/notes", nil},
		{"Fix client/server bug and/or TCP/IP", "Fix client/server bug and/or TCP/IP", nil},
		{"Edit ops/plan, ask ~/ghost", "Edit ops/plan, ask ~/ghost", nil},
		{"Edit main/a\n\nAssistant: claude/web\nCo-authored-by: Bob <bob@example.com>", "Edit main/a\n\nAssistant: claude/web\nCo-authored-by: Bob <bob@example.com>", nil},
	} {
		got, hidden := SpaceStores.HideOtherStores(c.text, "main", nil, hideOtherStoresNames)
		if got != c.want || !slices.Equal(hidden, c.hidden) {
			t.Errorf("%q: %q, %q, want %q, %q", c.text, got, hidden, c.want, c.hidden)
		}
	}
	if got, hidden := OneStore.HideOtherStores("Edit dev/plan", "", nil, hideOtherStoresNames); got != "Edit dev/plan" || hidden != nil {
		t.Errorf("OneStore: %q, %v", got, hidden)
	}
}

// A text landing in alice's journal keeps its own words, alice's folder
// alone and a URL of alice's own folder, and hides another user's and
// another folder of alice's.
func TestHideOtherStoresPrivateKeepsOwn(t *testing.T) {
	for text, want := range map[string]string{
		"Edit ~/alice/journal/a from https://h/~alice/x and https://h/~bob/x": "Edit ~/alice/journal/a from https://h/~alice/x and https://a private page",
		"see ~/alice and ~/alice/home/x":                                      "see ~/alice and a private page",
	} {
		if got, _ := SpaceStores.HideOtherStores(text, "~/alice/journal", nil, hideOtherStoresNames); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got, hidden := SpaceStores.HideOtherStores("see https://h/~alice/x", "~/alice/journal", nil, hideOtherStoresNames); hidden != nil {
		t.Errorf("own URL: %q, hidden %q", got, hidden)
	}
}

// A path is judged as spelled and as it reads cleaned, and hidden where
// either lies in another place than the landing store's: one cleaning
// into the landing store still names another's page ("main/x/../../dev/y"
// in dev), one spelled in it may clean into another's
// ("~/alice/journal/../home/x" in alice's journal); a user's folder in
// any case is its user's ("~/Bob").
func TestHideOtherStoresSpelledOrCleaned(t *testing.T) {
	for _, c := range []struct {
		key, text, want string
		hidden          []string
	}{
		{"dev", "see main/x/../../dev/y", "see a private page", []string{"main"}},
		{"main", "see dev/../../main/x", "see a group's page", []string{"dev"}},
		{"~/alice/journal", "see ~/alice/journal/../home/x", "see a private page", []string{"~/alice"}},
		{"main", "ask ~/Bob", "ask a private page", []string{"~/bob"}},
		{"main", "ask ~/BOB/", "ask a private page", []string{"~/bob"}},
	} {
		got, hidden := SpaceStores.HideOtherStores(c.text, c.key, nil, hideOtherStoresNames)
		if got != c.want || !slices.Equal(hidden, c.hidden) {
			t.Errorf("%q in %q: %q, %q, want %q, %q", c.text, c.key, got, hidden, c.want, c.hidden)
		}
	}
}

// HiddenAs names a path by what it is under each layout: a task's file,
// a made space's page, any other a private page; under OneStore its
// folders read in any case (FoldTop), and a layout that is neither hides
// every path as a private page.
func TestHiddenAsPerLayout(t *testing.T) {
	for _, c := range []struct {
		l          StoreLayout
		name, want string
	}{
		{OneStore, "_TASKS/files/t1/scan.png", "a task's file"},
		{OneStore, "spaces/~/alice/_tasks/files/t1/x.png", "a task's file"},
		{OneStore, "ſPACES/dev/plan", "a group's page"},
		{OneStore, "spaces/~/alice/x", "a private page"},
		{OneStore, "_tasks/files/t1", "a private page"},
		{SpaceStores, "dev/_tasks/files/t1/x.png", "a task's file"},
		{SpaceStores, "dev/_tasks/files", "a group's page"},
		{SpaceStores, "~/alice/home/x", "a private page"},
		{StoreLayout(9), "dev/plan", "a private page"},
	} {
		if got := c.l.HiddenAs(c.name); got != c.want {
			t.Errorf("%v %q: %q, want %q", c.l, c.name, got, c.want)
		}
	}
	if got := FoldTop("notes/x"); got != "notes/x" {
		t.Errorf("FoldTop: %q", got)
	}
	if _, ok := TaskFileOf("_tasks"); ok {
		t.Error("TaskFileOf: _tasks read as a task's file")
	}
}

// A hidden word right after a user's mark ("spaces/~/", "~") is hidden
// from the mark on, overlapping words as one part, hex escapes read in
// either case, a URL's address hidden by what its judge says.
func TestHideJudgedMarksAndOverlaps(t *testing.T) {
	no := func(string) bool { return false }
	text := "a SPACES/~alice/home/x b"
	w := StoreWord{Word: "alice/home/x", At: len("a SPACES/~"), Rel: "alice/home/x", Store: "alice"}
	if got := SpaceStores.HideJudged(text, []JudgedWord{{Word: w, Hidden: true}}, func(string) bool { return true }, nil); got != "a a private page" {
		t.Errorf("mark: %q", got)
	}
	u := StoreWord{Word: "alice/home/x", At: len("~/"), Rel: "alice/home/x", Store: "alice"}
	if got := SpaceStores.HideJudged("~/alice/home/x", []JudgedWord{{Word: u, Hidden: true}}, no, nil); got != "a private page" {
		t.Errorf("~/: %q", got)
	}
	if spans := URLSpans("://x"); len(spans) != 0 {
		t.Errorf("no scheme: %v", spans)
	}
	v := StoreWord{Word: "dev/x", At: 2, Rel: "dev/x", Store: "dev"}
	o := StoreWord{Word: "x y", At: 6, Rel: "x/y", Store: "x"}
	if got := SpaceStores.HideJudged("a dev/x y z", []JudgedWord{{Word: v, Hidden: true}, {Word: o}}, func(string) bool { return true }, nil); got != "a a group's page" {
		t.Errorf("overlap: %q", got)
	}
	if got, ok := PercentDecoded("%7e%7E"); got != "~~" || !ok {
		t.Errorf("hex: %q", got)
	}
	j := AddressJudge{Kept: func(k string) bool { return k == "dev" || k == "~/bob/home" }, Sees: no, SeesUser: no}
	for text, want := range map[string]string{"h/~/~": "", "h/~bob/home/x": "~/bob/home", "h/~bob/x": "~/bob", "h/%zz": ""} {
		if got, _ := URLAddressHidden(text, j); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
	if got, _ := URLAddressHidden("h/%25252525257E", j); got != "" {
		t.Errorf("too often encoded: %q", got)
	}
}
