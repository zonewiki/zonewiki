package shared

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/taskmodel"
	"zonewiki/internal/tasksyntax"
)

// moveAskedOf: what alice's move asks (MoveQuestion), who sees the spaces
// it names: never refused.
func moveAskedOf(t *testing.T, cn *Shared, moves map[string]string, copied map[place.Place]map[string]string, plain map[string][]string) *AskError {
	t.Helper()
	ask, err := cn.MoveQuestion(access.AsUser("alice"), moves, copied, plain, nil)
	if err != nil {
		t.Fatalf("alice's move %v is refused: %v", moves, err)
	}
	return ask
}

// Who doesn't see a space a move's question names, taken off it since the
// door asked, is refused by every question, told no name and no title of
// it; never answered that the move asks nothing, which would let it go on.
func TestAMovesQuestionIsRefusedToWhoIsTakenOffASpaceItNames(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "left", "title = Secret now\nmembers = alice:owns, frank:writes\n")
	accesstest.WriteSpace(t, cn.Access, "stays", "title = Stays\nmembers = alice:owns, bob:writes\n")
	accesstest.WriteSpace(t, cn.Access, "~alice/home", "title = Secret now\n")
	left, stays := layouttest.Space("left", "x"), layouttest.Space("stays", "x")
	list := func(space string) tasksyntax.ListInfo {
		owner := taskmodel.SpaceOwner(space)
		return tasksyntax.ListInfo{Name: "todo", Ref: tasksyntax.ListRef(owner, "todo"), Owner: owner}
	}
	questions := map[string]func(user access.Asker) (*AskError, error){
		"a page out": func(user access.Asker) (*AskError, error) {
			return cn.MoveQuestion(user, map[string]string{left: stays}, nil, nil, nil)
		},
		"a page in": func(user access.Asker) (*AskError, error) {
			return cn.MoveQuestion(user, map[string]string{stays: left}, nil, nil, nil)
		},
		"a page out of alice's personal space": func(user access.Asker) (*AskError, error) {
			return cn.MoveQuestion(user, map[string]string{layouttest.Own("alice", "x"): stays}, nil, nil, nil)
		},
		"links made plain within it": func(user access.Asker) (*AskError, error) {
			return cn.MoveQuestion(user, map[string]string{left: left + "2"}, nil, map[string][]string{left: {"[[a]]"}}, nil)
		},
		"a list out": func(user access.Asker) (*AskError, error) {
			return cn.ListMoveQuestion(user, list("left"), nil, taskmodel.SpaceOwner("stays"))
		},
		"a list's tasks in": func(user access.Asker) (*AskError, error) {
			return cn.ListTasksQuestion(user, list("stays"), list("left"), nil)
		},
	}
	for name, question := range questions {
		if ask, err := question(access.AsUser("alice")); err != nil || ask == nil || !strings.Contains(ask.Text(), "Secret now") {
			t.Errorf("%s: alice, in both, is asked %v, %v", name, ask, err)
		}
		ask, err := question(access.AsUser("bob"))
		if rf, ok := refusal.RefusalOf(err); ask != nil || !ok || rf.Kind != refusal.RefusedReadOnly || strings.Contains(rf.Text(), "Secret") || strings.Contains(rf.Text(), "frank") {
			t.Errorf("%s: bob, not in one, gets %v, %v, want it refused, naming nothing", name, ask, err)
		}
	}
}

// A question worked out while the settings change is asked again, whole, of
// those in effect after it: bob, taken off the space meanwhile, is refused,
// and the words read of the new set go nowhere.
func TestAMovesQuestionIsAskedAgainWhereTheSettingsChange(t *testing.T) {
	cn := spacesWiki(t)
	accesstest.WriteSpace(t, cn.Access, "left", "title = Team\nmembers = alice:owns, bob:writes\n")
	left, runs := access.SpacePlace("left"), 0
	ask, err := cn.questionOfOneSet(access.AsUser("bob"), []place.Place{left}, func(*people.Settings) *AskError {
		if runs++; runs == 1 {
			accesstest.WriteSpace(t, cn.Access, "left", "title = Secret now\nmembers = alice:owns, frank:writes\n")
		}
		title, _, _ := cn.SpaceWords(left)
		return &AskError{Said: msgMoveAskThen.With(title, "")}
	})
	if rf, ok := refusal.RefusalOf(err); ask != nil || !ok || strings.Contains(rf.Text(), "Secret") || runs != 1 {
		t.Errorf("bob gets %v, %v after %d runs, want it refused after one", ask, err, runs)
	}
}
