package tasklogic

import (
	"strings"
	"testing"
)

// What a card says of a task's news: the latest, all of it in words, and
// the latest comment that says something, on one line and cut.
func TestCardOf(t *testing.T) {
	t.Parallel()
	if got := CardOf(nil); got != nil {
		t.Errorf("no news: %+v", got)
	}
	comment := func(by, at, text string) News { return News{Kind: NewsComment, By: by, At: at, Text: text} }
	for name, c := range map[string]struct {
		all  []News
		want CardNews
	}{
		"the latest comment, not the first": {
			[]News{comment("bob", "2026-03-12T09:00", "x"), comment("bob", "2026-03-12T09:01", "y"), comment("carl", "2026-03-12T09:02", " a\n\n b ")},
			CardNews{Kind: "comment", By: "carl", At: "2026-03-12T09:02", Said: "bob commented twice · carl commented", CommentBy: "carl", Comment: "a b"}},
		"a comment before what came last": {
			[]News{comment("bob", "2026-03-12T09:00", "x"), comment("carl", "2026-03-12T09:01", " \n"), {Kind: newsClosed, By: "carl", At: "2026-03-12T09:02"}},
			CardNews{Kind: "closed", By: "carl", At: "2026-03-12T09:02", Said: "bob commented · carl commented · carl closed it", CommentBy: "bob", Comment: "x"}},
		"given stays the news": {
			[]News{{Kind: newsGiven, By: "bob", At: "2026-03-12T09:00"}, {Kind: newsDue, By: "carl", At: "2026-03-12T09:01"}},
			CardNews{Kind: "given", By: "bob", At: "2026-03-12T09:00", Said: "bob gave it to you · carl changed the due date"}},
		"a long comment": {
			[]News{comment("bob", "2026-03-12T09:00", strings.Repeat("ü", 500))},
			CardNews{Kind: "comment", By: "bob", At: "2026-03-12T09:00", Said: "bob commented", CommentBy: "bob", Comment: strings.Repeat("ü", 400)}},
	} {
		if got := CardOf(c.all); got == nil || *got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
	// To an assistant the user is "the user", and the parts stand in a sentence.
	all := []News{{Kind: newsGiven, By: "bob"}, {Kind: newsDue, By: "bob"}}
	if got := NewsText(all, "the user", ", "); got != "bob gave it to the user, bob changed the due date" {
		t.Errorf("to an assistant: %q", got)
	}
}
