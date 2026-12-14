package content

import (
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/embeds"
)

// The tasks' two kinds as the registry reads them: a [[tasks: …]] names
// the list list= names, as written (none without one), a [[task:…]] the
// id's start; Words gives a [[task:…]] its task's title where every
// reader of the page sees the task (alice's private task on her own page,
// code included), "" where not (the main space's page) and "" for every
// task with no page, and leaves a [[tasks: …]] as written.
func TestTheTaskKindsNameTheirListsAndGiveTitles(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	withGroups(t, cn, nil, "alice:dev")
	task := newTestTask(t, cn, "alice", "Alice's own", true)
	id := task.ID[:8]
	text := "[[tasks: list=Todo view=open]] [[tasks: view=open]] `[[tasks: list=code]]` [[task:" + id + "]]"
	want := []embeds.Ref{{Kind: "tasks", Name: "Todo"}, {Kind: "task", Name: id}}
	if got := cn.Kinds.Refs(text); !reflect.DeepEqual(got, want) {
		t.Errorf("Refs: %v, want %v", got, want)
	}
	for _, c := range []struct{ slug, want string }{
		{"spaces/~/alice/x", "Alice's own"},
		{"notes/x", ""},
		{"", ""},
	} {
		in := "[[tasks: list=todo]] [[task:" + id + "]]\n```\n[[task:" + strings.ToUpper(id) + "]]\n```\n"
		wantText := "[[tasks: list=todo]] " + c.want + "\n```\n" + c.want + "\n```\n"
		if got := cn.Kinds.Words(embeds.Site{Slug: c.slug}, in); got != wantText {
			t.Errorf("Words at %q: %q, want %q", c.slug, got, wantText)
		}
	}
	if got := cn.Kinds.Words(embeds.Site{Slug: "spaces/~/alice/x"}, "no task"); got != "no task" {
		t.Errorf("Words of a text with none: %q", got)
	}
}

// What a visitor's index must not learn: a [[task:…]]'s words depend on
// who reads (ForReaders), a [[tasks: …]]'s do not, and only the single
// task is read inside a task's notes (Inline).
func TestTheTaskKindsSayWhoReadsAndWhere(t *testing.T) {
	t.Parallel()
	cn := testContent(t, nil)
	in := "a [[tasks: list=todo]] b [[task:abcd1234]]"
	if got := cn.Kinds.Strip(in, func(k embeds.Kind) bool { return k.ForReaders() }); got != "a [[tasks: list=todo]] b " {
		t.Errorf("Strip of the reader-dependent kinds: %q", got)
	}
	if got := cn.Kinds.Strip(in, func(k embeds.Kind) bool { return k.Inline() }); got != "a [[tasks: list=todo]] b " {
		t.Errorf("Strip of the inline kinds: %q", got)
	}
}
