package mcp

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// An assistant reads the history from before spaces/ as its user did
// before (docs/spec/mcp.md, An assistant's history): the versions of
// alice's moved page from private/alice/, a page she deleted there before
// the move with its versions and a diff, the old paths named in the recent
// changes; a connection without her private place doesn't, nor does bob.
// Nothing of it is written back: restore_page and undo_changes refuse what
// would land in private/, and restore her page where it is now.
func TestAnAssistantReadsThePastBeforeSpacesAsBefore(t *testing.T) {
	wk := wikitest.OldLayout(t)
	tl := toolsFor(wk)
	alice, bob, noPrivate := wiki.AsUser("alice"), wiki.AsUser("bob"), asker.Asker{Name: "alice", NoPrivate: true}
	at := func(rel string) string { return filepath.Join(wk.Cfg.Data, filepath.FromSlash(rel)) }
	diary := wikitest.Must(wk.PageLog(alice, at("spaces/~/alice/diary.md")))
	old := wikitest.Must(wk.PageLog(alice, at("private/alice/old.md")))
	if len(diary) != 3 || len(old) != 2 {
		t.Fatalf("versions: %d, %d", len(diary), len(old))
	}
	args := func(kv ...string) jsonobj.Obj {
		o := jsonobj.Obj{}
		for i := 0; i+1 < len(kv); i += 2 {
			b, _ := json.Marshal(kv[i+1])
			if kv[i] == "versions" {
				b, _ = json.Marshal([]string{kv[i+1]})
			}
			o[kv[i]] = b
		}
		return o
	}
	for _, c := range []struct {
		who  asker.Asker
		args jsonobj.Obj
		want string // "" for a refusal
	}{
		{alice, args("slug", "spaces/~/alice/diary"), diary[2].Sha[:7]},
		{alice, args("slug", "spaces/~/alice/diary", "version", diary[1].Sha), "+second"},
		{alice, args("slug", "private/alice/old"), "from a folder no one sees now"},
		{alice, args("slug", "private/alice/old", "version", old[1].Sha), "her old words"},
		{alice, args("slug", "groups/dev/gone"), "Create groups/dev/gone"},
		{bob, args("slug", "private/alice/old"), ""},
		{bob, args("slug", "groups/dev/gone"), ""},
		{noPrivate, args("slug", "private/alice/old"), ""},
		{noPrivate, args("slug", "groups/dev/gone"), "Create groups/dev/gone"},
		{alice, args("slug", "groups/apollo/a"), ""}, // a name artemis went by: no group's, as before
	} {
		got, err := tl.history(c.args, "", c.who)
		if c.want == "" && err == nil || c.want != "" && (err != nil || !strings.Contains(got, c.want)) {
			t.Errorf("%s history %s: %q, %v", c.who.Name, c.args, got, err)
		}
		if c.want == "" && strings.Contains(got, "her old words") {
			t.Errorf("%s reads alice's words", c.who.Name)
		}
	}
	recent := func(who asker.Asker) string {
		got, err := tl.history(args("limit", "100"), "", who)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := recent(alice); !strings.Contains(got, "Create private/alice/diary") || !strings.Contains(got, "Rename groups/dev/out to notes/out") {
		t.Errorf("alice's recent changes: %s", got)
	}
	if got := recent(bob); strings.Contains(got, "private/alice") || strings.Contains(got, "groups/dev") || !strings.Contains(got, "Moved in from another space") {
		t.Errorf("bob's recent changes: %s", got)
	}
	if got := recent(noPrivate); strings.Contains(got, "private/alice") || !strings.Contains(got, "Create groups/dev/plan") {
		t.Errorf("the recent changes of alice's connection without her private place: %s", got)
	}
	if _, err := tl.restorePage(args("slug", "private/alice/old", "version", old[1].Sha), "", alice); err == nil || pagefiles.Exists(at("private/alice/old.md")) {
		t.Errorf("restore_page in private/: %v", err)
	}
	if _, err := tl.undoChangesTool(args("versions", old[0].Sha), "", alice); err == nil || pagefiles.Exists(at("private/alice/old.md")) {
		t.Errorf("undo_changes of a deletion in private/: %v", err)
	}
	if _, err := tl.restorePage(args("slug", "spaces/~/alice/diary", "version", diary[2].Sha), "", alice); err != nil {
		t.Fatal(err)
	}
	if text := wikitest.FileText(t, at("spaces/~/alice/diary.md")); text != "# Diary\n\nfirst\n" {
		t.Errorf("her page back to its first version: %q", text)
	}
}
