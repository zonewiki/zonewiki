package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/commitwords"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// apiUpload's "replace?" question: a name no upload can have is 400; a
// folder the store can't look at (EACCES) is 400, as StoreUpload's own
// refusal is ("can't be written now"), nothing written, never "not taken"
// (no question asked, the file written over).
func TestUploadLandingQuestionCantLookIs400(t *testing.T) {
	t.Parallel()
	wk := gardenWiki(t)
	page := "# Beds\n"
	// garden's store is made by its first write: before, the store answers
	// "not there" under garden/ and asks no folder.
	wikitest.LandTexts(t, wk, "alice", "garden's first page", map[string]*string{layouttest.Space("garden", "beds.md"): &page})
	beds := wk.Access.PlaceOf(layouttest.Space("garden", "beds"))
	status := func(err error) int {
		pe, ok := refusal.RefusalOf(err)
		if !ok {
			t.Fatalf("no refusal: %v", err)
		}
		return refusalStatus(pe.Kind)
	}
	if _, _, err := wk.Pages.SeeUpload(beds, ".git"); status(err) != http.StatusBadRequest {
		t.Errorf("a name no upload can have: %v", err)
	}
	wikitest.OnDiskOnly(t, "a folder whose mode refuses its listing")
	dir := filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Space("garden")))
	if err := os.MkdirAll(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "a.png"), []byte("kept"), 0o666); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o777) })
	if _, err := os.ReadDir(dir); err == nil {
		t.Skip("the folder can still be read (root without the cap drop)")
	}
	if _, taken, err := wk.Pages.SeeUpload(beds, "a.png"); status(err) != http.StatusBadRequest || !strings.Contains(err.Error(), "can't be written now") {
		t.Errorf("a folder the store can't look at: taken %v, %v", taken, err)
	}
}

// A file put at the name after the "replace?" question saw none is
// answered with the question again (409, the dialog's conflict), the file
// there kept.
func TestUploadLandingMeanwhileAsksAgain(t *testing.T) {
	t.Parallel()
	wk := gardenWiki(t)
	page := "# Beds\n"
	// garden's store is made by its first write, which a hand's file there before refuses.
	wikitest.LandTexts(t, wk, "alice", "garden's first page", map[string]*string{layouttest.Space("garden", "beds.md"): &page})
	beds := wk.Access.PlaceOf(layouttest.Space("garden", "beds"))
	seen, taken, err := wk.Pages.SeeUpload(beds, "a.png")
	if taken || err != nil {
		t.Fatalf("nothing there yet: %v %v", taken, err)
	}
	path := filepath.Join(wk.Store.Cfg.Data, layouttest.Uploads(layouttest.Space("garden"), "a.png"))
	suiteByHand(t, wk, path, "theirs")
	w := httptest.NewRecorder()
	r := withUser(httptest.NewRequest("POST", "/api/upload", nil), "alice")
	ok := web(wk).saveUpload(w, r, "a.png", func(ph shared.PagesHeld, _ *http.Request, via commitwords.Subject) error {
		return wk.Pages.StoreUpload(ph, userOf(r), beds, "a.png", strings.NewReader("mine"), via, seen)
	})
	if ok || w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"conflict":true`) {
		t.Errorf("an upload over a file put there since: %v %d %s", ok, w.Code, w.Body)
	}
	if got := suiteStoreText(t, wk, path); got != "theirs" {
		t.Errorf("the file put there since holds %q", got)
	}
}
