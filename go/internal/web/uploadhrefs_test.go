package web

import (
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// uploadHrefsPost: alice's (or who's) POST /api/upload of name with the
// form's fields kv: the status and the answer's url.
func uploadHrefsPost(t *testing.T, wk *wiki.Wiki, who, name string, kv ...string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	web(wk).apiUpload(w, uploadHrefsRequest(who, name, kv...))
	var answer struct{ URL string }
	_ = json.Unmarshal(w.Body.Bytes(), &answer)
	return w.Code, answer.URL
}

// uploadHrefsRequest: who's POST /api/upload of name with the form's
// fields kv.
func uploadHrefsRequest(who, name string, kv ...string) *http.Request {
	var body strings.Builder
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", name)
	_, _ = fw.Write([]byte("bytes of " + name))
	for i := 0; i+1 < len(kv); i += 2 {
		_ = mw.WriteField(kv[i], kv[i+1])
	}
	_ = mw.Close()
	r := withUser(httptest.NewRequest("POST", "/api/upload", strings.NewReader(body.String())), who)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return r
}

// /api/upload answers a file for a page with the link relative from the
// page's file (a main page, a group's, a private space's), which the
// editors insert as it is and the page's render reads as that very file's
// address; a task's file, or one for no page, by its address. A page
// whose place isn't the uploader's gets nothing.
func TestAPIUploadAnswersTheLinkRelativeFromItsPage(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	sv := web(wk)
	for _, c := range []struct{ page, file, want, rendered string }{
		{"main/plans", "a.png", "_assets/a.png", "/uploads/main/a.png"},
		{"main/recipes/soup", "My Deck.pdf", "../_assets/My%20Deck.pdf", "/uploads/main/My%20Deck.pdf"},
		{"dev/recipes/soup", "d.png", "../_assets/d.png", "/uploads/dev/d.png"},
		{"~/alice/home/notes/x", "o.png", "../_assets/o.png", "/uploads/~alice/o.png"},
		{"~/alice/journal/day", "j.png", "_assets/j.png", "/uploads/~alice/journal/j.png"},
	} {
		code, got := uploadHrefsPost(t, wk, "alice", c.file, "page", c.page)
		if code != http.StatusOK || got != c.want {
			t.Errorf("an upload for %s: %d %q; want %q", c.page, code, got, c.want)
			continue
		}
		if u, ok := sv.uploadLinks(c.page + ".md")(got); !ok || u != c.rendered {
			t.Errorf("%s renders %q as %q, %v; want %q", c.page, got, u, ok, c.rendered)
		}
	}
	if code, got := uploadHrefsPost(t, wk, "alice", "s.png", "page", "dev/x", "unique", "1"); code != http.StatusOK || !regexp.MustCompile(`^_assets/[0-9a-f]{32}\.png$`).MatchString(got) {
		t.Errorf("a clipboard image for a page of dev: %d %q", code, got)
	}
	// No page: kept in main's uploads (UploadPlace), answered by its address,
	// UploadURL's older form (/_assets/…, not the wiki root's files).
	if code, got := uploadHrefsPost(t, wk, "alice", "n.png"); code != http.StatusOK || got != "/_assets/n.png" {
		t.Errorf("an upload for no page: %d %q", code, got)
	}
	const task = "0b6f3c2e-8a1d-4c5e-9f00-123456789abc"
	if code, got := uploadHrefsPost(t, wk, "alice", "t.png", "page", "main/plans", "task", task, "new", "1"); code != http.StatusOK || !strings.HasPrefix(got, "/") || !strings.HasSuffix(got, "/"+task+"/_assets/t.png") {
		t.Errorf("a task's file: %d %q", code, got)
	}
	if code, got := uploadHrefsPost(t, wk, "bob", "b.png", "page", "dev/x"); code != http.StatusNotFound || got != "" {
		t.Errorf("bob's upload for a page of dev: %d %q", code, got)
	}
}

// In sharing mode /api/upload refuses a file for a page that isn't the
// uploader's without naming a space of theirs, in the same words whether
// or not the page's space is there; without it the refusal names their
// folders, and no one else's, as before.
func TestAPIUploadRefusedInSharingModeNamesNoSpace(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	wikitest.WithGroups(t, wk, nil, "alice:dev", "bob:ops", "root")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		if _, err := wk.Spaces.MakePrivateSpaceOp(ph, access.AsUser("alice"), "journal", ""); err != nil {
			t.Fatal(err)
		}
	})
	refused := func(who, page, cookie string) string {
		var body strings.Builder
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "a.png")
		_, _ = fw.Write([]byte("bytes"))
		_ = mw.WriteField("page", page)
		_ = mw.Close()
		r := withUser(httptest.NewRequest("POST", "/api/upload", strings.NewReader(body.String())), who)
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		web(wk).apiUpload(w, r)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s for %s, cookie %q: %d", who, page, cookie, w.Code)
		}
		return strings.TrimSuffix(w.Body.String(), "\n")
	}
	const none = "that folder is in no space of yours"
	for _, c := range []struct{ who, page, cookie, want string }{
		{"alice", "~/bob/home/x", "zone-sharing=1", none},
		{"alice", "/~/bob/nosuch/x/", "zone-sharing=1", none},
		{"alice", "ops/x", "zone-sharing=1", none},
		{"alice", "nosuch/x", "zone-sharing=1", none},
		{"alice", "~/bob/home/x", "", `"~/bob/home/x": of ~/, only your own folders ~/alice/home/, ~/alice/journal/ are yours to read or write`},
		{"alice", "ops/x", "zone-sharing=0", `"ops/x": of the wiki's top, only the folders of the spaces you are in are yours to read or write (dev/)`},
		{"bob", "~/alice/journal/x", "", `"~/alice/journal/x": of ~/, only your own folder ~/bob/home/ is yours to read or write`},
		{"root", "~/alice/journal/x", "", `"~/alice/journal/x": of ~/, only your own folder ~/root/home/ is yours to read or write`},
	} {
		if got := refused(c.who, c.page, c.cookie); got != c.want {
			t.Errorf("%s for %s, cookie %q: %q, want %q", c.who, c.page, c.cookie, got, c.want)
		}
	}
}

// In sharing mode an upload to a space its user only reads is refused
// without the space's title; without it the refusal names it.
func TestAPIUploadToAReadSpaceInSharingModeSaysNoTitle(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"dev/x": "# X\n"})
	gitDoorSpaceFile(t, wk, "dev", "title = Secret plans\nmembers = bob:owns, alice:reads\n")
	wikitest.WithGroups(t, wk, nil, "alice", "bob") // the file taken up
	for cookie, named := range map[string]bool{"zone-sharing=1": false, "zone-sharing=0": true} {
		var body strings.Builder
		mw := multipart.NewWriter(&body)
		fw, _ := mw.CreateFormFile("file", "a.png")
		_, _ = fw.Write([]byte("bytes"))
		_ = mw.WriteField("page", "dev/x")
		_ = mw.Close()
		r := withUser(httptest.NewRequest("POST", "/api/upload", strings.NewReader(body.String())), "alice")
		r.Header.Set("Content-Type", mw.FormDataContentType())
		r.Header.Set("Cookie", cookie)
		w := httptest.NewRecorder()
		web(wk).apiUpload(w, r)
		if got := w.Body.String(); w.Code != http.StatusForbidden || strings.Contains(got, "Secret plans") != named || strings.TrimSpace(got) == "" {
			t.Errorf("cookie %s: %d %q; the title named: want %v", cookie, w.Code, got, named)
		}
	}
}
