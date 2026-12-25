package tasks

// A list's move across stores says a part in a third store (a page of
// the place it goes to kept in another store than its registry) in that
// store's own words, naming neither the place the list went to nor its
// group (docs/spec/rendering.md, A change across several repositories).

import (
	"strings"
	"testing"

	"zonewiki/internal/commitwords"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// board moved from main to dev: main's part says it went away, dev's
// (the registry's store) the move's words, a part in ops re-pointing
// a page "Re-point links and pins to a moved list".
func TestListMoveThirdStorePartSaysItsOwnWords(t *testing.T) {
	tk := r5MarkSplit(t)
	plan := &listRenamePlan{l: tasksyntax.ListInfo{Name: "board", Owner: taskmodel.SharedOwner()}, to: taskmodel.SpaceOwner("dev")}
	message := commitwords.ListMovedTo.Say("board", "the space dev")
	seq := tk.listMoveSequence(plan, message)
	for key, want := range map[storage.StoreKey]commitwords.Subject{
		"main": commitwords.ListMovedAway.Say("board"),
		"dev":  message,
		"ops":  commitwords.MovedListPointed.Say(),
	} {
		got := seq.Say(store.SequencePart{Key: key, Puts: true})
		if got != want {
			t.Errorf("the part in %s says %q, want %q", key, got, want)
		}
		if key == "ops" && strings.Contains(string(got), "dev") {
			t.Errorf("ops's part names dev: %q", got)
		}
	}
}
