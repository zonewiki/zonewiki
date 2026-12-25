package content

import (
	"slices"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/storage"
)

// Of what a landing wrote only what its user sees is named to them: no
// page, upload or task file of another's private space.
func TestOnlyWrittenFilesItsUserSeesAreNamed(t *testing.T) {
	t.Parallel()
	cn := importOpContent(t)
	hers, his := layouttest.Own("alice"), layouttest.Own("bob")
	want := []string{"main/p.md", layouttest.Uploads(hers, "x.bin"), layouttest.Tasks(hers, "tasks.json")}
	d := storage.Landed{Written: append(slices.Clone(want), his+"/p.md", layouttest.Uploads(his, "x.bin"), layouttest.Tasks(his, "tasks.json"))}
	if got := cn.seenWritten(access.AsUser("alice"), d); !slices.Equal(got, want) {
		t.Errorf("alice is told of %q, want %q", got, want)
	}
	if len(d.Written) != 6 {
		t.Errorf("the landing's own list was cut to %q", d.Written)
	}
}
