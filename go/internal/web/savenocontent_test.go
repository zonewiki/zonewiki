package web

// A save of the editor with no content field at all (the visual editor
// that couldn't write its text posts none): refused, the page as it was;
// an empty content still empties the page.

import (
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"zonewiki/internal/wiki/wikitest"
)

// The browser's FormData post (multipart) without content is refused as
// the urlencoded one; so is a body without a length read past the limit
// (an earlier read of the form took its error: 400, not 413, nothing
// written).
func TestASaveWithoutContentIsRefusedMultipartAndPastTheLimit(t *testing.T) {
	t.Parallel()
	const text = "# Plain\n\nKept words.\n"
	wk := wikitest.New(t, map[string]string{"main/plain": text})
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	save := underPagesLock(sv, sv.apiSave)
	var body strings.Builder
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("merge", "1")
	_ = mw.Close()
	r := withUser(httptest.NewRequest("POST", "/api/save/main/plain", strings.NewReader(body.String())), "alice")
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.SetPathValue("slug", "main/plain")
	w := httptest.NewRecorder()
	save(w, r)
	if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "nothing was saved") {
		t.Errorf("multipart without content: %d %q", w.Code, w.Body.String())
	}
	r = withUser(httptest.NewRequest("POST", "/api/save/main/plain", strings.NewReader(url.Values{"content": {"x"}}.Encode())), "alice")
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetPathValue("slug", "main/plain")
	w = httptest.NewRecorder()
	r.Body = http.MaxBytesReader(w, r.Body, 3)
	save(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("past the limit: %d %q", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/plain"); err != nil || got != text {
		t.Errorf("the page is %q (%v)", got, err)
	}
}

func TestASaveWithoutContentIsRefusedAndAnEmptyOneEmpties(t *testing.T) {
	t.Parallel()
	const text = "# Plain\n\nKept words.\n"
	wk := wikitest.New(t, map[string]string{"main/plain": text})
	wikitest.WithUsers(t, wk, "alice")
	sv := web(wk)
	save := func(form url.Values) *httptest.ResponseRecorder {
		return postForm(underPagesLock(sv, sv.apiSave), "alice", "/api/save/main/plain", "main/plain", form)
	}
	if w := save(url.Values{"merge": {"1"}}); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "nothing was saved") {
		t.Errorf("without content: %d %q", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/plain"); err != nil || got != text {
		t.Errorf("without content: the page is %q (%v)", got, err)
	}
	if w := save(url.Values{"content": {""}}); w.Code >= 400 {
		t.Errorf("with empty content: %d %q", w.Code, w.Body.String())
	}
	if got, err := wk.Pages.PageText(nil, "main/plain"); err != nil || got != "" {
		t.Errorf("with empty content: the page is %q (%v)", got, err)
	}
}
