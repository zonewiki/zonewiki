package tasks

import (
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
	"zonewiki/internal/taskmodel"
)

// Under SpaceStores the API's task says the space its texts' links
// resolve from (place.OwnerSpace) for every task that has one: the main
// space's and a user's own too; none for an owner of no space.
func TestAnAPITaskSaysItsLinksSpace6b2c(t *testing.T) {
	t.Parallel()
	cn := testTasks(t, nil)
	cn.SplitStores(place.SpaceStores, []storage.StoreKey{"main", "dev"})
	for o, want := range map[taskmodel.Owner]string{
		taskmodel.SpaceOwner("dev"):  `"space":"dev"`,
		taskmodel.SharedOwner():      `"space":"main"`,
		taskmodel.UserOwner("alice"): `"space":"~/alice/home"`,
		{}:                           "",
	} {
		b, err := APITask{Task: &access.Task{ID: "t", Title: "T", Owner: o}, Cn: cn}.MarshalJSON()
		if err != nil {
			t.Fatal(err)
		}
		if got := strings.Count(string(b), `"space"`); want == "" && got != 0 || want != "" && (got != 1 || !strings.Contains(string(b), want)) {
			t.Errorf("%v: %s; want %s", o, b, want)
		}
	}
}
