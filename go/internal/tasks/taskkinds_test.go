package tasks

import (
	"reflect"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/embeds"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/shared/sharedtest"
)

// What a visitor's index must not learn: a [[task:…]]'s words depend on
// who reads (ForReaders), a [[tasks: …]]'s do not, and only the single
// task is read inside a task's notes (Inline).
func TestTheTaskKindsSayWhoReadsAndWhere(t *testing.T) {
	t.Parallel()
	if (tasksKind{}).ForReaders() || (tasksKind{}).Inline() {
		t.Errorf("tasks: ForReaders %v, Inline %v; want false, false", (tasksKind{}).ForReaders(), (tasksKind{}).Inline())
	}
	if !(taskKind{}).ForReaders() || !(taskKind{}).Inline() {
		t.Errorf("task: ForReaders %v, Inline %v; want true, true", (taskKind{}).ForReaders(), (taskKind{}).Inline())
	}
}

// The tasks' two kinds as the registry reads them: a [[tasks: …]] names
// the list list= names, as written (none without one), a [[task:…]] the
// id's start; Words gives a [[task:…]] its task's title where every
// reader of the page sees the task (alice's private task on her own page,
// code included), "" where not (the main space's page) and "" for every
// task with no page, and leaves a [[tasks: …]] as written.
func TestTheTaskKindsNameTheirListsAndGiveTitles(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	accesstest.Groups(t, cn.Access, nil, "alice:dev")
	ph := sharedtest.HoldPages(t, cn)
	task := newTestTask(t, ph, cn, "alice", "Alice's own", true)
	id := task.ID[:8]
	kinds := embeds.Of(cn.TaskKinds()...) // as content.New hands them to the pages
	text := "[[tasks: list=Todo view=open]] [[tasks: view=open]] `[[tasks: list=code]]` [[task:" + id + "]]"
	want := []embeds.Ref{{Kind: "tasks", Name: "Todo"}, {Kind: "task", Name: id}}
	if got := kinds.Refs(text); !reflect.DeepEqual(got, want) {
		t.Errorf("Refs: %v, want %v", got, want)
	}
	for _, c := range []struct{ slug, want string }{
		{layouttest.Own("alice", "x"), "Alice's own"},
		{"notes/x", ""},
		{"", ""},
	} {
		in := "[[tasks: list=todo]] [[task:" + id + "]]\n```\n[[task:" + strings.ToUpper(id) + "]]\n```\n"
		wantText := "[[tasks: list=todo]] " + c.want + "\n```\n" + c.want + "\n```\n"
		if got := kinds.Words(embeds.Site{Slug: c.slug}, in); got != wantText {
			t.Errorf("Words at %q: %q, want %q", c.slug, got, wantText)
		}
	}
	if got := kinds.Words(embeds.Site{Slug: layouttest.Own("alice", "x")}, "no task"); got != "no task" {
		t.Errorf("Words of a text with none: %q", got)
	}
}
