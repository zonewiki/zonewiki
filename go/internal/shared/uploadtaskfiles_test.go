package shared

import (
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/place"
	"zonewiki/internal/taskmodel"
)

// No upload read (OpenUpload, StatUpload) reaches a task file or registry,
// whatever the place and the name, now that the store's file rule takes
// them: a task's place whose id is no folder's name ("../lists", which
// would make the uploads folder a list's folder "_assets") keeps no
// uploads (KeptFolder), so UploadPath names none. (Review b6-3a1b, F2.)
func TestNoUploadReadReachesATaskFile(t *testing.T) {
	cn := moveWiki(t)
	for rel, text := range map[string]string{
		layouttest.TasksFile(layouttest.Main): `[{"id":"m1","title":"main"}]`, layouttest.ListsFile(layouttest.Main): `{"lists":[]}`,
		layouttest.TasksFile(layouttest.Own("alice")):                     `[{"id":"a1","title":"alice"}]`,
		layouttest.TasksFile(layouttest.Main, "_assets"):                  `[{"id":"l1","title":"list named _assets"}]`,
		layouttest.ClosedFile(layouttest.Space("dev"), layouttest.Latest): `[]`,
	} {
		accesstest.PutFile(t, cn.Access, rel, []byte(text))
	}
	odd := []place.Place{place.PlaceOfTask("..", taskmodel.SharedOwner()), place.PlaceOfTask("../lists", taskmodel.SharedOwner()), place.PlaceOfTask("x/../../lists", taskmodel.SharedOwner())}
	places := append([]place.Place{cn.PlaceOf("index"), cn.PlaceOf(layouttest.Tasks(layouttest.Main, "x")), cn.PlaceOf(layouttest.Tasks(layouttest.Own("alice"), "x")),
		cn.PlaceOf(layouttest.Tasks(layouttest.Space("dev"), "x")), cn.PlaceOf(layouttest.ListDir(layouttest.Main, "x")), place.PlaceOfTask("m1", taskmodel.SharedOwner())}, odd...)
	for _, p := range places {
		for _, name := range []string{"tasks.json", "lists.json", "closed.json", "../tasks.json", "_tasks/tasks.json"} {
			if f, err := cn.OpenUpload(p, name); err == nil {
				f.Close()
				t.Errorf("OpenUpload(%+v, %q) opened a file", p, name)
			}
			if _, err := cn.StatUpload(p, name); err == nil {
				t.Errorf("StatUpload(%+v, %q) found a file", p, name)
			}
		}
	}
	for _, p := range odd {
		if rel, ok := cn.UploadPath(p, "f.txt"); ok {
			t.Errorf("UploadPath(%+v) = %q", p, rel)
		}
	}
}
