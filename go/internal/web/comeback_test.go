package web

import (
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"zonewiki/internal/pages"
	"zonewiki/internal/refusal"
	"zonewiki/internal/said"
	"zonewiki/internal/shared"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// What a check answers comes back as what it is: a question with its yes
// and beside it the refusal only the landing knew, by its code; a refusal
// alone, the names' own before the landing's; the landing's alone where the
// check refuses nothing or fails; a failure alone, in words that don't tell it.
func TestComebackOfTellsARefusalFromAQuestion(t *testing.T) {
	t.Parallel()
	ask := &shared.AskError{Said: said.Message("Move it to %s?").With("Ops"), Facts: "who sees it"}
	refused := refusal.Refuse(said.Message("%s is taken"), "ops/a")
	changed := pages.ErrMoveChangedMeanwhile.Error()
	for _, c := range []struct {
		name string
		err  error
		code string
		want comeback
	}{
		{"nothing", nil, "", comeback{}},
		{"a question", ask, "", comeback{Ask: "Move it to Ops?", Confirm: ask.Confirm("ops/a")}},
		{"a question wrapped", fmt.Errorf("check: %w", ask), "", comeback{Ask: "Move it to Ops?", Confirm: ask.Confirm("ops/a")}},
		{"a refusal", refused, "", comeback{Refused: "ops/a is taken"}},
		{"the landing's", nil, "changed", comeback{Refused: changed}},
		{"a question and the landing's", ask, "changed", comeback{Refused: changed, Ask: "Move it to Ops?", Confirm: ask.Confirm("ops/a")}},
		{"a refusal and the landing's", refused, "changed", comeback{Refused: "ops/a is taken"}},
		{"a code not on the list", nil, "Send your password", comeback{}},
		{"a failure", errors.New("disk"), "", comeback{Refused: wiki.MsgNothingChanged.With().String()}},
		{"a failure and the landing's", errors.New("disk"), "changed", comeback{Refused: changed}},
	} {
		if got := comebackOf(c.err, "ops/a", c.code); got != c.want {
			t.Errorf("%s: %+v, want %+v", c.name, got, c.want)
		}
	}
}

// A list's dialog says all in one line, the landing's refusal first, and
// nothing of a list that isn't there, isn't theirs or stays as it is.
func TestListAskSaysTheLandingsRefusalFirst(t *testing.T) {
	t.Parallel()
	ask := &shared.AskError{Said: said.Message("Show it to %s?").With("Ops")}
	taken := said.Message("That name is taken")
	changed := pages.ErrMoveChangedMeanwhile.Error()
	for _, c := range []struct {
		name          string
		err           error
		code          string
		said, confirm string
	}{
		{"nothing", nil, "", "", ""},
		{"a question", ask, "", "Show it to Ops?", ask.Confirm("Ops")},
		{"a refusal", refusal.Refuse(taken), "", "That name is taken", ""},
		{"the landing's", nil, "changed", changed, ""},
		{"a question and the landing's", ask, "changed", changed + " Show it to Ops?", ask.Confirm("Ops")},
		{"a refusal and the landing's", refusal.Refuse(taken), "changed", changed + " That name is taken", ""},
		{"unchanged", refusal.RefuseAs(refusal.RefusedUnchanged, taken), "changed", "", ""},
		{"not there", refusal.RefuseAs(refusal.RefusedNotFound, taken), "changed", "", ""},
		{"only read", refusal.RefuseAs(refusal.RefusedReadOnly, taken), "changed", "", ""},
		{"a failure", errors.New("disk"), "", wiki.MsgNothingChanged.With().String(), ""},
		{"a failure and the landing's", errors.New("disk"), "changed", changed, ""},
	} {
		if said, confirm := listAsk(c.err, "Ops", c.code); said != c.said || confirm != c.confirm {
			t.Errorf("%s: %q %q, want %q %q", c.name, said, confirm, c.said, c.confirm)
		}
	}
}

// A dialog back with a question alone, no refusal beside it, opens by
// itself, puts the question with its yes and holds what the question is of:
// closed, the person would learn neither that nothing moved nor why.
func TestADialogBackWithAQuestionAloneOpensOnWhatItAsks(t *testing.T) {
	t.Parallel()
	d := linksDoorsWikiToo(t, map[string]string{"dev/f/c": "# C\n", "ops/x": "# X\n", "~alice/2026-01-02_10-00-00_idea": "# Idea\n"})
	storetest.GitOn(t, d.wk.Store)
	note := "/page/" + d.rel("~alice", "2026-01-02_10-00-00_idea")
	for _, c := range []struct{ id, at, holds string }{
		{"page-rename-dialog", "/page/dev/f/c?rename_name=ops/My+Plan", `value="ops/my-plan"`},
		{"page-promote-dialog", note + "?promote_to=ops/plan", `value="plan"`},
		{"page-append-dialog", note + "?append_page=ops/x&append_heading=Typed", `value="Typed"`},
		{"folder-move-dialog", "/folder/dev/f?move_to=ops/g", `value="g"`},
	} {
		body := d.do("alice", "GET", c.at, nil).Body.String()
		dialog := regexp.MustCompile(`(?s)<dialog id="` + c.id + `".*?</dialog>`).FindString(body)
		tag, form, _ := strings.Cut(dialog, ">")
		if !strings.HasSuffix(tag, " data-open") || !strings.Contains(form, c.holds) || !strings.Contains(form, `name="confirmed" value="ops`) ||
			!strings.Contains(form, `rename-ask" role="alert">`) || strings.Contains(form, `class="rename-error"`) {
			t.Errorf("%s at %s, want it open, holding %s, with its question alone: %.1500s", c.id, c.at, c.holds, dialog)
		}
	}
}

// comebackDialog: the dialog id of alice's view at, unescaped, and whether
// it opens by itself.
func comebackDialog(d *linksDoors, id, at string) (dialog string, open bool) {
	d.t.Helper()
	body := d.do("alice", "GET", at, nil).Body.String()
	dialog = html.UnescapeString(regexp.MustCompile(`(?s)<dialog id="` + id + `".*?</dialog>`).FindString(body))
	if dialog == "" {
		d.t.Fatalf("no %s at %s: %.300s", id, at, body)
	}
	tag, _, _ := strings.Cut(dialog, ">")
	return dialog, strings.HasSuffix(tag, " data-open")
}

// A dialog back with a target whose place can't be looked at opens and says
// that nothing was changed, without the error, which the log has.
func TestADialogBackWhoseCheckFailsSaysSo(t *testing.T) {
	wikitest.OnDiskOnly(t, "a folder in a page file's place")
	d := linksDoorsWiki(t, map[string]string{"dev/f/c": "# C\n", "ops/x": "# X\n", "~alice/2026-01-02_10-00-00_idea": "# Idea\n"})
	for _, at := range []string{"ops/shut.md", "ops/g/c.md"} {
		if err := os.MkdirAll(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(at)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	x := filepath.Join(d.wk.Store.Cfg.Data, "ops", "x.md")
	if err := os.Chmod(x, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(x, 0o644) })
	idea := d.rel("~alice", "2026-01-02_10-00-00_idea")
	for _, c := range []struct{ id, at string }{
		{"page-rename-dialog", "/page/dev/f/c?rename_name=ops/shut"},
		{"page-append-dialog", "/page/" + idea + "?append_page=ops/x&append_heading=Idea"},
		{"page-promote-dialog", "/page/" + idea + "?promote_to=ops/shut"},
		{"folder-move-dialog", "/folder/dev/f?move_to=ops/g"},
	} {
		var dialog string
		var open bool
		logged := serverStateStderr(t, func() { dialog, open = comebackDialog(d, c.id, c.at) })
		if !open || !strings.Contains(dialog, wiki.MsgNothingChanged.With().String()) || strings.Contains(dialog, `name="confirmed" value="ops`) {
			t.Errorf("%s at %s, want it open, saying that nothing was changed: %.1500s", c.id, c.at, dialog)
		}
		if !strings.Contains(logged, "couldn't be checked") {
			t.Errorf("%s: the failure isn't in the log: %q", c.at, logged)
		}
	}
	// The append itself answers its failure, never sent back to a dialog
	// whose check may pass by then and say nothing.
	if w := d.do("alice", "POST", "/append/"+idea, url.Values{"page": {"ops/x"}, "heading": {"Idea"}}); w.Code != http.StatusInternalServerError {
		t.Errorf("an append to a page that can't be read: %d %s, want 500", w.Code, w.Header().Get("Location"))
	}
}

// Move folder back with a target in no space its select offers says so,
// with no yes to it; one in a space alice isn't in is answered as one in no
// space at all.
func TestMoveFolderBackWithASpaceNotOfferedSaysSo(t *testing.T) {
	t.Parallel()
	d := linksDoorsOnStores(t, map[string]string{"dev/f/c": "# C\n", "hidden/g/c": "# C\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice:dev,ops", "bob:hidden", "carol:ops")
	storetest.GitOn(t, d.wk.Store)
	dialog, open := comebackDialog(d, "folder-move-dialog", "/folder/dev/f?move_to=./ops")
	if !open || !strings.Contains(dialog, msgPlaceNotOffered) || strings.Contains(dialog, "rename-ask") || strings.Contains(dialog, `name="confirmed" value="ops`) {
		t.Errorf("asked of ./ops, want it open, saying that no such space is offered, with no question: %.1500s", dialog)
	}
	seen := map[string]string{}
	for _, space := range []string{"hidden", "absent"} {
		dialog, open := comebackDialog(d, "folder-move-dialog", "/folder/dev/f?move_to="+space+"/g")
		if !open {
			t.Errorf("asked of %s, the dialog stays closed", space)
		}
		seen[space] = strings.ReplaceAll(dialog, space, "SPACE")
	}
	if seen["hidden"] != seen["absent"] {
		t.Errorf("a space alice isn't in is told from none:\n%s\n%s", seen["hidden"], seen["absent"])
	}
}

// A tag's Rename… back where its check fails says that nothing was changed,
// or the landing's refusal alone where one came with it, and logs why.
func TestATagsRenameBackWhoseCheckFailsSaysSo(t *testing.T) {
	d := linksDoorsWikiToo(t, map[string]string{"dev/f/c": "# C\n"})
	tasks := `[{"id": "aaaa1111", "title": "Paint", "tags": ["old"]}]`
	wikitest.LandTexts(t, d.wk, "alice", "Tasks", map[string]*string{"ops/_tasks/tasks.json": &tasks})
	wikitest.TasksUnread(t, d.wk, "ops", "tasks.json")
	for query, want := range map[string]string{"": wiki.MsgNothingChanged.With().String(), "&refused=changed": landingRefusedSaid("changed")} {
		var dialog string
		var open bool
		logged := serverStateStderr(t, func() { dialog, open = comebackDialog(d, "tag-rename-dialog", "/tasks?tag=old&rename_name=new"+query) })
		if !open || !strings.Contains(dialog, want) || query != "" && strings.Contains(dialog, "Nothing was changed: what") {
			t.Errorf("%q, want it open, saying %q: %.1500s", query, want, dialog)
		}
		if !strings.Contains(logged, "couldn't be checked") {
			t.Errorf("%q: the failure isn't in the log: %q", query, logged)
		}
	}
}

// A place that can't be looked at in a space alice isn't in is answered as
// one in no space: its failure would tell her that the space is there.
func TestADialogBackTellsNoFailureOfAHiddenSpace(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a folder in a page file's place")
	d := linksDoorsOnStores(t, map[string]string{"dev/f/c": "# C\n", "secluded/x": "# X\n", "~alice/2026-01-02_10-00-00_idea": "# Idea\n"})
	wikitest.WithGroups(t, d.wk, nil, "alice:dev,ops", "bob:secluded", "carol:ops")
	storetest.GitOn(t, d.wk.Store)
	for _, at := range []string{"secluded/shut.md", "secluded/g/c.md"} {
		if err := os.MkdirAll(filepath.Join(d.wk.Store.Cfg.Data, filepath.FromSlash(at)), 0o777); err != nil {
			t.Fatal(err)
		}
	}
	x := filepath.Join(d.wk.Store.Cfg.Data, "secluded", "x.md")
	if err := os.Chmod(x, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(x, 0o644) })
	idea := d.rel("~alice", "2026-01-02_10-00-00_idea")
	for _, c := range []struct{ id, at string }{
		{"page-rename-dialog", "/page/dev/f/c?rename_name=SPACE/shut"},
		{"page-append-dialog", "/page/" + idea + "?append_page=SPACE/x&append_heading=Idea"},
		{"page-append-dialog", "/page/" + idea + "?append_page=SPACE/shut&append_heading=Idea"},
		{"page-promote-dialog", "/page/" + idea + "?promote_to=SPACE/shut"},
		{"folder-move-dialog", "/folder/dev/f?move_to=SPACE/g"},
	} {
		seen := map[string]string{}
		for _, space := range []string{"secluded", "absent"} {
			dialog, open := comebackDialog(d, c.id, strings.ReplaceAll(c.at, "SPACE", space))
			if !open {
				t.Errorf("%s of %s stays closed", c.at, space)
			}
			seen[space] = strings.ReplaceAll(dialog, space, "SPACE")
		}
		if seen["secluded"] != seen["absent"] || strings.Contains(seen["secluded"], "Nothing was changed: what") {
			t.Errorf("%s: a hidden space is told from none:\n%s\n%s", c.at, seen["secluded"], seen["absent"])
		}
	}
}
