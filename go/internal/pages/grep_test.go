package pages

// The searches of the pages (GrepPages): its time bound, the scope the
// store is told, and Go's regexp where git isn't installed.

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/clientregex"
	"zonewiki/internal/plaintest"
)

func TestGrepTimeout(t *testing.T) {
	cn := testPages(t, map[string]string{"main/a": "# A\n"})
	cn.Cfg.Caps.History = true
	plaintest.Set(t, &clientregex.Timeout, time.Nanosecond)
	if _, err := cn.GrepPages(t.Context(), access.Asker{}, "(a+)+$", false); err == nil || !strings.Contains(err.Error(), "took longer than") {
		t.Errorf("err %v", err)
	}
}

// git grep is told folders as patterns: one whose name holds a wildcard is
// itself, and what is below Zonewiki's own folders (_…, .…) isn't searched.
func TestGrepFoldersAreThemselves(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/top": "needle", "main/a[1]*?/x": "needle", "main/a1/x": "hay", "main/notes/_drafts/y": "needle",
		"main/notes/.old/z": "needle", "main/notes/n": "needle"})
	cn.Cfg.Caps.History = true
	hits, err := cn.GrepPages(t.Context(), access.Asker{}, "needle", false)
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	if sort.Strings(slugs); err != nil || strings.Join(slugs, " ") != "main/a[1]*?/x main/notes/n main/top" {
		t.Errorf("%v %v", slugs, err)
	}
}

// A folder the grep would be told of that can't be listed (here a chain
// of folders past the system's longest path, which root can't list
// either) refuses the grep: never fewer folders, or fewer pages left out
// at the top, read as all.
func TestGrepRefusesWhereTheFoldersCantBeListed(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/top": "needle", "main/notes/n": "needle"})
	cn.Cfg.Caps.History = true
	r, err := os.OpenRoot(filepath.Join(cn.Cfg.Data, "main"))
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
	if hits, err := cn.GrepPages(t.Context(), access.Asker{}, "needle", false); err == nil {
		t.Errorf("grepped past a folder it can't list: %v", hits)
	}
}

// Without git, the pattern is a Go regexp (RE2) over the pages' texts,
// hits by slug: "." any character; one RE2 doesn't read is a refusal
// that says why.
func TestGrepWithoutGitIsAGoRegexp(t *testing.T) {
	t.Parallel()
	cn := testPages(t, map[string]string{"main/b": "a.b", "main/a": "# A\naxb\n", "main/c": "ab"})
	cn.Cfg.Caps.History = false
	hits, err := cn.GrepPages(t.Context(), access.Asker{}, "a.b", false)
	if fmt.Sprint(hits) != "[{main/a 2 axb} {main/b 1 a.b}]" || err != nil {
		t.Errorf("%v %v", hits, err)
	}
	if hits, err := cn.GrepPages(t.Context(), access.Asker{}, "a(?=b)", false); hits != nil || err == nil || !strings.Contains(err.Error(), "(?=") {
		t.Errorf("look-around: %v %v", hits, err)
	}
}

// TestGrepRefusesWhereTheFoldersCantBeListed on SQLite: where the store
// can't list its folders (Folders), or the pages of those the asker sees
// (Names), the grep is refused, never fewer folders read as all.
func TestOnSQLiteTheGrepRefusesWhereTheStoreCantList(t *testing.T) {
	cn, fail := x3FailingWiki(t, "", nil)
	accesstest.Land(t, cn.Access, "alice", "Create", map[string]string{"main/top.md": "needle\n", "main/notes/n.md": "needle\n"})
	if hits, err := cn.GrepPages(t.Context(), access.Asker{}, "needle", false); err != nil || len(hits) != 2 {
		t.Fatalf("the grep, the store listing: %v, %v", hits, err)
	}
	for _, f := range []string{"Folders", "Names"} {
		*fail = f
		if hits, err := cn.GrepPages(t.Context(), access.Asker{}, "needle", false); err == nil {
			t.Errorf("grepped past a store whose %s failed: %v", f, hits)
		}
	}
	*fail = ""
}

// Where each space is a store, a search while the store table refuses (a start's
// TakeFolder before its scan) is refused, never "no hits": what it would
// read can't be listed.
func TestGrepRefusedStoreTable(t *testing.T) {
	pg := r5SplitPages(t)
	alice := access.AsUser("alice")
	if hits, err := pg.GrepPages(t.Context(), alice, "B", false); err != nil || len(hits) == 0 {
		t.Fatalf("before the refusal: %d hits, %v", len(hits), err)
	}
	cutTempsJoin18Refuse(t, pg)
	if hits, err := pg.GrepPages(t.Context(), alice, "B", false); err == nil {
		t.Errorf("with the table refused: %d hits, no error", len(hits))
	}
}
