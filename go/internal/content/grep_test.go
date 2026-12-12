package content

// git grep's searches of the pages (GrepPages): its time bound, and the
// folders it is told.

import (
	"os"
	"sort"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/history"
)

func TestGrepTimeout(t *testing.T) {
	cn := testContent(t, map[string]string{"a": "# A\n"})
	cn.Cfg.GitEnabled = true
	set(t, &history.GrepTimeout, time.Nanosecond)
	if _, err := cn.GrepPages(access.Asker{}, "(a+)+$", false); err == nil || !strings.Contains(err.Error(), "took longer than") {
		t.Errorf("err %v", err)
	}
}

// git grep is told folders as patterns: one whose name holds a wildcard is
// itself, and what is below Zonewiki's own folders (_…, .…) isn't searched.
func TestGrepFoldersAreThemselves(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"top": "needle", "a[1]*?/x": "needle", "a1/x": "hay", "notes/_drafts/y": "needle",
		"notes/.old/z": "needle", "notes/n": "needle"})
	cn.Cfg.GitEnabled = true
	hits, err := cn.GrepPages(access.Asker{}, "needle", false)
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	if sort.Strings(slugs); err != nil || strings.Join(slugs, " ") != "a[1]*?/x notes/n top" {
		t.Errorf("%v %v", slugs, err)
	}
}

// A folder the grep would be told of that can't be listed (here a chain
// of folders past the system's longest path, which root can't list
// either) refuses the grep: never fewer folders, or fewer pages left out
// at the top, read as all.
func TestGrepRefusesWhereTheFoldersCantBeListed(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"top": "needle", "notes/n": "needle"})
	cn.Cfg.GitEnabled = true
	r, err := os.OpenRoot(cn.Cfg.Data)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if err := r.Mkdir("deep", 0o755); err != nil {
		t.Fatal(err)
	}
	cur, err := r.OpenRoot("deep")
	for i := 0; err == nil && i < 20; i++ { // 20 × 251 bytes: past PATH_MAX (4096)
		name := strings.Repeat("d", 250)
		if err = cur.Mkdir(name, 0o755); err == nil {
			next, e := cur.OpenRoot(name)
			cur.Close()
			cur, err = next, e
		}
	}
	if err != nil {
		t.Fatal(err)
	}
	cur.Close()
	if hits, err := cn.GrepPages(access.Asker{}, "needle", false); err == nil {
		t.Errorf("grepped past a folder it can't list: %v", hits)
	}
}
