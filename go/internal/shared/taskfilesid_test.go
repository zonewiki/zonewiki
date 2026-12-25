package shared

import (
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/taskfiles"
	"zonewiki/internal/taskmodel"
)

// A task whose stored id is no folder's name (a task file edited by hand)
// carries no files when it changes space: "../../spaces/dev" would name
// the space dev's folder, whose uploads would go to spaces/ops/spaces/dev.
// (R7k.)
func TestR7kATaskIDNoFolderIsNamedCarriesNoFiles(t *testing.T) {
	cn := moveWiki(t)
	accesstest.PutFile(t, cn.Access, "dev/_assets/a.png", []byte("dev's upload"))
	for _, id := range []string{"../../dev", "../../x", "a/b", "", ".", ".."} {
		for _, m := range []taskfiles.Moved{
			{ID: id, From: taskmodel.SharedOwner(), To: taskmodel.SpaceOwner("ops")},
			{ID: id, From: taskmodel.SpaceOwner("ops"), To: taskmodel.SharedOwner()},
		} {
			writes, _, err := cn.carryTaskFiles([]taskfiles.Moved{m})
			if err != nil || len(writes) != 0 {
				t.Errorf("carryTaskFiles(%+v): %v, %v; want no writes, no error", m, writes, err)
			}
		}
	}
}
