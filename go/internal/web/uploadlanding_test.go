package web

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// apiUpload's "replace?" question: a name no upload can have is 400; a
// folder the store can't look at (EACCES) is 500, nothing written, never
// "not taken" (no question asked, the file written over).
func TestUploadLandingQuestionCantLookIs500(t *testing.T) {
	wk := gardenWiki(t)
	beds := wk.PlaceOf("spaces/garden/beds")
	if _, _, status := web(wk).uploadTaken(beds, ".git"); status != http.StatusBadRequest {
		t.Errorf("a name no upload can have: %d", status)
	}
	dir := filepath.Join(wk.Cfg.Data, "spaces/garden/_assets")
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
	if _, taken, status := web(wk).uploadTaken(beds, "a.png"); status != http.StatusInternalServerError {
		t.Errorf("a folder the store can't look at: taken %v, %d", taken, status)
	}
}

// A file put at the name after the "replace?" question saw none is
// answered with the question again (409, the dialog's conflict), the file
// there kept.
func TestUploadLandingMeanwhileAsksAgain(t *testing.T) {
	wk := gardenWiki(t)
	beds := wk.PlaceOf("spaces/garden/beds")
	seen, taken, status := web(wk).uploadTaken(beds, "a.png")
	if taken || status != 0 {
		t.Fatalf("nothing there yet: %v %d", taken, status)
	}
	path := filepath.Join(wk.Cfg.Data, "spaces/garden/_assets/a.png")
	if err := os.MkdirAll(filepath.Dir(path), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("theirs"), 0o666); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	r := withUser(httptest.NewRequest("POST", "/api/upload", nil), "alice")
	ok := web(wk).saveUpload(w, r, "a.png", func(via string) error {
		return wk.StoreUpload(userOf(r), beds, "a.png", strings.NewReader("mine"), via, seen)
	})
	if ok || w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), `"conflict":true`) {
		t.Errorf("an upload over a file put there since: %v %d %s", ok, w.Code, w.Body)
	}
	if got, _ := os.ReadFile(path); string(got) != "theirs" {
		t.Errorf("the file put there since holds %q", got)
	}
}
