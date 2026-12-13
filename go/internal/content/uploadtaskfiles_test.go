package content

import (
	"testing"
	"zonewiki/internal/place"
)

// No upload read (OpenUpload, StatUpload) reaches a task file or registry,
// whatever the place and the name, now that the store's file rule takes
// them: a task's place whose id is no folder's name ("../lists", which
// would make the uploads folder a list's folder "_assets") keeps no
// uploads (KeptFolder), so UploadPath names none. (Review b6-3a1b, F2.)
func TestNoUploadReadReachesATaskFile(t *testing.T) {
	cn := moveWiki(t)
	for rel, text := range map[string]string{
		"_tasks/tasks.json": `[{"id":"m1","title":"main"}]`, "_tasks/lists.json": `{"lists":[]}`,
		"spaces/~/alice/_tasks/tasks.json": `[{"id":"a1","title":"alice"}]`,
		"_tasks/lists/_assets/tasks.json":  `[{"id":"l1","title":"list named _assets"}]`,
		"spaces/dev/_tasks/closed.json":    `[]`,
	} {
		putFile(t, cn, rel, []byte(text))
	}
	odd := []place.Place{place.PlaceOfTask(".."), place.PlaceOfTask("../lists"), place.PlaceOfTask("x/../../lists")}
	places := append([]place.Place{cn.PlaceOf("index"), cn.PlaceOf("_tasks/x"), cn.PlaceOf("spaces/~/alice/_tasks/x"),
		cn.PlaceOf("spaces/dev/_tasks/x"), cn.PlaceOf("_tasks/lists/x"), place.PlaceOfTask("m1")}, odd...)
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
