package content

// git grep's searches of the pages (GrepPages): its time bound, and the
// folders it is told.

import (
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
