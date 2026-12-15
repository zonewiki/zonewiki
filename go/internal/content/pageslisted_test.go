package content

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"zonewiki/internal/pages"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
)

// PageThere tells a page there, one not there and one whose file can't be
// looked at (a folder in its place) apart: the last an error, neither
// answer. IsNoPage is "not there" alone.
func TestPageThereKeepsAFailureApart(t *testing.T) {
	storeOnDiskOnly(t, "a folder named as a page's file")
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n"})
	if err := os.MkdirAll(filepath.Join(cn.Cfg.Data, "b.md"), 0o777); err != nil {
		t.Fatal(err)
	}
	if there, err := cn.PageThere(nil, "a"); !there || err != nil {
		t.Errorf("a: %v, %v", there, err)
	}
	if there, err := cn.PageThere(nil, "none"); there || err != nil {
		t.Errorf("none: %v, %v", there, err)
	}
	if there, err := cn.PageThere(nil, "b"); there || err == nil || pages.IsNoPage(err) {
		t.Errorf("b, a folder: %v, %v", there, err)
	}
	if _, err := cn.PageText(nil, "none"); !pages.IsNoPage(err) {
		t.Errorf("the text of none: %v", err)
	}
	if pages.IsNoPage(errors.New("x")) || pages.IsNoPage(context.Canceled) || !pages.IsNoPage(storage.ErrNotExist) {
		t.Error("IsNoPage takes another error for not there")
	}
}

// ListedFacts: every page with its facts, and the request keeps them as
// its listing (PageFiles) where it had none; one it had stays. A listing
// that failed as a whole is an error, and seeds nothing.
func TestListedFactsSeedsTheRequestsListing(t *testing.T) {
	t.Parallel()
	cn := testContent(t, map[string]string{"a": "# A\n", "n/b": "# B\n"})
	rq := &shared.Req{}
	got, err := cn.ListedFacts(rq)
	if err != nil {
		t.Fatal(err)
	}
	var slugs []string
	for _, p := range got {
		slugs = append(slugs, p.Slug)
		if p.Info.Slug != p.Slug || p.Info.Modified.IsZero() || p.Info.Size == 0 {
			t.Errorf("%s: facts %+v", p.Slug, p.Info)
		}
	}
	if !slices.Contains(slugs, "a") || !slices.Contains(slugs, "n/b") {
		t.Errorf("listed %v", slugs)
	}
	if len(rq.Files) != len(got) {
		t.Errorf("the request's listing: %d files of %d", len(rq.Files), len(got))
	}
	kept := &shared.Req{}
	kept.Files = rq.Files[:1]
	if _, err := cn.ListedFacts(kept); err != nil || len(kept.Files) != 1 {
		t.Errorf("a listing the request had: %d files, %v", len(kept.Files), err)
	}
	ended, cancel := context.WithCancel(context.Background())
	cancel()
	failed := &shared.Req{Ctx: ended}
	if got, err := cn.ListedFacts(failed); err == nil || got != nil || failed.Files != nil {
		t.Errorf("a listing that failed: %v, %v, %d files", got, err, len(failed.Files))
	}
}
