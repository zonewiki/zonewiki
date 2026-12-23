package pages

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// PageThere tells a page there, one not there and one whose file can't be
// looked at (a folder in its place) apart: the last an error, neither
// answer. IsNoPage is "not there" alone.
func TestPageThereKeepsAFailureApart(t *testing.T) {
	storeOnDiskOnly(t, "a folder named as a page's file")
	t.Parallel()
	cn := testPages(t, map[string]string{"main/a": "# A\n"})
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "main", "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	if there, err := cn.PageThere(nil, "main/a"); !there || err != nil {
		t.Errorf("a: %v, %v", there, err)
	}
	if there, err := cn.PageThere(nil, "main/none"); there || err != nil {
		t.Errorf("none: %v, %v", there, err)
	}
	if there, err := cn.PageThere(nil, "main/b"); there || err == nil || IsNoPage(err) {
		t.Errorf("b, a folder: %v, %v", there, err)
	}
	if _, err := cn.PageText(nil, "main/none"); !IsNoPage(err) {
		t.Errorf("the text of none: %v", err)
	}
	if IsNoPage(errors.New("x")) || IsNoPage(context.Canceled) || !IsNoPage(storage.ErrNotExist) {
		t.Error("IsNoPage takes another error for not there")
	}
}

// ListedTitle: the title as rq listed the page, though it was saved since;
// in sharing mode the one of now.
func TestListedTitleIsOfNowInSharingModeAlone(t *testing.T) {
	storeOnDiskOnly(t, "a page saved by hand")
	t.Parallel()
	cn := testPages(t, map[string]string{"main/s": "# Telling\n"})
	rq := &shared.Req{}
	stats, _, err := rq.ShownStats(cn.Shared)
	if err != nil || len(stats) != 1 || cn.ListedTitle(rq, stats[0]) != "Telling" {
		t.Fatalf("listed: %v, %v", stats, err)
	}
	if err := os.WriteFile(filepath.Join(cn.Cfg.Data, "main", "s.md"), []byte("# Plain now\n"), 0o666); err != nil {
		t.Fatal(err)
	}
	if got := cn.ListedTitle(rq, stats[0]); got != "Telling" {
		t.Errorf("saved since: titled %q, want as listed", got)
	}
	if got := cn.ListedTitle(&shared.Req{Sharing: true}, stats[0]); got != "Plain now" {
		t.Errorf("saved since, in sharing mode: titled %q, want the title of now", got)
	}
}
