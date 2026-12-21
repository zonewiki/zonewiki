package place

import "testing"

// percentDecoded decodes as often as the text still changes, up to its
// rounds: twice encoded is read, five times is not (review 2 of 4b2, F3).
func TestPercentDecodedRounds(t *testing.T) {
	if got, ok := percentDecoded("%257E"); got != "~" || !ok {
		t.Errorf("twice encoded: %q, %v", got, ok)
	}
	if _, ok := percentDecoded("%25252525257E"); ok {
		t.Error("five times encoded read as decoded")
	}
}

// hideOtherStoresKeys: the stores HideOtherStores' tests' wiki keeps.
func hideOtherStoresKeys(k string) bool {
	return k == "main" || k == "dev" || k == "~/alice/journal"
}

// A text landing in main has every word of another store replaced as the
// read side names it (a rel, "~/u/x", "%7E/u/x", "spaces/~/u/x", a URL
// holding one), its own words and a URL naming none kept; the words
// hidden handed back. Under OneStore nothing is replaced.
func TestHideOtherStores(t *testing.T) {
	for _, c := range []struct{ text, want string }{
		{"Edit dev/plan", "Edit a group's page"},
		{"copied from ~/alice/journal/salary", "copied from a private page"},
		{"copied from %7E/alice/journal/salary", "copied from a private page"},
		{"copied from spaces/~/alice/journal/salary", "copied from a private page"},
		{"Edit main/a\n\nSource: https://h/dev/plan", "Edit main/a\n\nSource: https://a group's page"},
		{"Source: https://h/uploads/~alice/journal/x.png", "Source: https://a private page"},
		{"Edit main/dev/plan", "Edit main/dev/plan"},
		{"Source: https://en.wikipedia.org/wiki/x", "Source: https://en.wikipedia.org/wiki/x"},
		{"Edit main/notes", "Edit main/notes"},
	} {
		got, hidden := SpaceStores.HideOtherStores(c.text, "main", hideOtherStoresKeys)
		if got != c.want || (got != c.text) != (len(hidden) > 0) {
			t.Errorf("%q: %q, %v, want %q", c.text, got, hidden, c.want)
		}
	}
	if got, hidden := OneStore.HideOtherStores("Edit dev/plan", "", hideOtherStoresKeys); got != "Edit dev/plan" || hidden != nil {
		t.Errorf("OneStore: %q, %v", got, hidden)
	}
}

// A text landing in alice's journal keeps its own words and a URL of
// alice's own folder, and hides another user's.
func TestHideOtherStoresPrivateKeepsOwn(t *testing.T) {
	got, _ := SpaceStores.HideOtherStores("Edit ~/alice/journal/a from https://h/~alice/x and https://h/~bob/x", "~/alice/journal", hideOtherStoresKeys)
	if want := "Edit ~/alice/journal/a from https://h/~alice/x and https://a private page"; got != want {
		t.Errorf("%q, want %q", got, want)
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
	if got := SpaceStores.HideJudged(text, []JudgedWord{{Word: w, Hidden: true}}, func(string) bool { return true }, nil); got != "a a private page b" {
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
	if got := SpaceStores.HideJudged("a dev/x y z", []JudgedWord{{Word: v, Hidden: true}, {Word: o}}, func(string) bool { return true }, nil); got != "a a group's page z" {
		t.Errorf("overlap: %q", got)
	}
	if got, ok := percentDecoded("%7e%7E"); got != "~~" || !ok {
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
