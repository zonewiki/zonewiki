package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/plaintest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

var (
	shareMadeRE   = regexp.MustCompile(`<code>(http[^<]*/share/[0-9a-f]{64})</code>`)
	shareRevokeRE = regexp.MustCompile(`data-revoke="([^"]+)"`)
)

// shareLinkIDs: the ids of the links .zone/share-links has; none without it.
func shareLinkIDs(t *testing.T, wk *wiki.Wiki) (ids []string) {
	t.Helper()
	kept, err := os.ReadFile(wk.Store.StatePath("share-links"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	var links []struct{ ID string }
	if err := errors.Join(err, json.Unmarshal(kept, &links)); err != nil {
		t.Fatal(err)
	}
	for _, l := range links {
		ids = append(ids, l.ID)
	}
	return ids
}

// A member makes a link in the dialog: its address is in the answer alone, on
// base-url and not the request's host, and neither in the page after, the
// spaces' log nor the server's; its id then revokes it, by its own space's
// address alone.
func TestAShareLinkIsMadeShownOnceAndRevoked(t *testing.T) {
	wk, _ := brokenPastWeb(t)
	wk.Store.Cfg.ShareLinks = true
	wk.Store.Settings().BaseURL = "https://wiki.example.org"
	h := web(wk).NewHandler()
	do := func(user, method, target string, form url.Values) (int, string, http.Header) {
		t.Helper()
		header := http.Header{}
		if user != "" {
			header.Set("Cookie", gateSession(t, wk, user).String())
		}
		res := gatesDo(t, h, method, "localhost:5000", target, header, form)
		return res.Code, res.Body.String(), res.Header()
	}
	var address string
	logged := plaintest.StderrOf(t, func() {
		for _, c := range []struct {
			target, folder, at string
			said               string
		}{
			{"zeta/p", "", "/page/zeta/p", "reads this page and the files it shows, as they were uploaded."},
			{"zeta/f", "1", "/folder/zeta/f", "reads every page in <code>zeta/f/</code>, also those added later, with a list of their titles and the files they show, as they were uploaded."},
		} {
			if _, body, _ := do("alice", "GET", c.at, nil); !strings.Contains(body, c.said) || !strings.Contains(body, `<option value="30" selected>`) {
				t.Errorf("%s offers no share link", c.at)
			}
			form := url.Values{"target": {c.target}, "folder": {c.folder}, "days": {"30"}}
			if code, _, _ := do("alice", "POST", "/spaces/dev/links", form); code != http.StatusNotFound {
				t.Errorf("%s by another space's address: %d", c.target, code)
			}
			code, body, header := do("alice", "POST", "/spaces/zeta/links", form)
			made := shareMadeRE.FindStringSubmatch(body)
			if code != http.StatusOK || made == nil || !strings.HasPrefix(made[1], "https://wiki.example.org/share/") || header.Get("Cache-Control") != "no-store" || header.Get("Location") != "" {
				t.Fatalf("%s: %d %v %s", c.target, code, header, body)
			}
			address = strings.TrimPrefix(made[1], "https://wiki.example.org")
			if code, _, _ := do("", "GET", address, nil); code != http.StatusOK {
				t.Errorf("%s opened signed out: %d", c.target, code)
			}
			_, again, _ := do("alice", "GET", c.at, nil)
			revoke := shareRevokeRE.FindStringSubmatch(again)
			if revoke == nil || strings.Contains(again, address) {
				t.Fatalf("%s after it was made: the address is there %v, Revoke %v", c.at, strings.Contains(again, address), revoke)
			}
			if code, _, _ := do("alice", "POST", strings.Replace(revoke[1], "/zeta/", "/dev/", 1), nil); code != http.StatusNotFound {
				t.Errorf("revoked by another space's address: %d", code)
			}
			if code, body, _ := do("alice", "POST", revoke[1], nil); code != http.StatusOK || strings.TrimSpace(body) != `{"ok":true}` {
				t.Errorf("revoked: %d %s", code, body)
			}
			if code, _, _ := do("", "GET", address, nil); code != http.StatusNotFound {
				t.Errorf("%s opened after it was revoked: %d", c.target, code)
			}
			kept, err := os.ReadFile(wk.Store.StatePath(people.SpacesLogName))
			if err != nil || strings.Contains(string(kept), strings.TrimPrefix(address, "/share/")) || strings.Contains(string(kept), c.target) {
				t.Errorf("the spaces' log: %v\n%s", err, kept)
			}
		}
	})
	if strings.Contains(logged, strings.TrimPrefix(address, "/share/")) {
		t.Errorf("the address is in the server's log:\n%s", logged)
	}
	if _, body, _ := do("alice", "GET", "/spaces", nil); !strings.Contains(body, "revoked a share link") || !strings.Contains(body, "made a share link") {
		t.Error("Changes say nothing of the links")
	}
	form := url.Values{"target": {"zeta/p"}, "days": {"7"}}
	for range pages.ShareLinksPerHour - 2 { // two were made above
		do("alice", "POST", "/spaces/zeta/links", form)
	}
	if code, body, _ := do("alice", "POST", "/spaces/zeta/links", form); code != http.StatusTooManyRequests || strings.TrimSpace(body) != "You made 10 share links in the last hour: try again later." {
		t.Errorf("one more in the hour: %d %s", code, body)
	}
}

// Who isn't offered a share link has no word of it on the page and no route
// that makes one: a visitor, an admin outside, sharing mode; and no one while
// share links are off.
func TestAShareLinkIsOfferedToNoOneElse(t *testing.T) {
	t.Parallel()
	for _, on := range []bool{true, false} {
		wk, _ := brokenPastWeb(t)
		wk.Store.Cfg.ShareLinks = on
		h := web(wk).NewHandler()
		for _, c := range []struct {
			user, space string
			sharing     bool
			offered     bool
		}{{"alice", "zeta", false, on}, {"alice", "zeta", true, false}, {"dana", "zeta", false, false}, {"alice", "dev", false, false}} {
			header := http.Header{"Cookie": {gateSession(t, wk, c.user).String()}}
			if c.sharing {
				header.Set("Cookie", header.Get("Cookie")+"; zone-sharing=1")
			}
			for _, at := range []string{"/page/" + c.space + "/p", "/folder/" + c.space + "/f"} {
				body := gatesDo(t, h, "GET", "localhost:5000", at, header, nil).Body.String()
				if got := strings.Contains(strings.ToLower(body), "share link") || strings.Contains(body, "share-link"); got != c.offered {
					t.Errorf("on %v: %s, sharing %v, at %s: offered %v, want %v", on, c.user, c.sharing, at, got, c.offered)
				}
			}
			form := url.Values{"target": {c.space + "/p"}, "days": {"7"}}
			want := http.StatusNotFound
			if c.offered {
				want = http.StatusOK
			}
			if res := gatesDo(t, h, "POST", "localhost:5000", "/spaces/"+c.space+"/links", header, form); res.Code != want {
				t.Errorf("on %v: %s, sharing %v, makes one: %d, want %d", on, c.user, c.sharing, res.Code, want)
			}
		}
		if ids := shareLinkIDs(t, wk); len(ids) != map[bool]int{true: 1}[on] {
			t.Errorf("on %v: %d links made", on, len(ids))
		}
	}
}

// Only a browser signed in to the wiki makes and revokes links: no
// assistant's token, no page of another site, no name the wiki isn't reached
// by, which without base-url would be the address's. Then who may not is
// told why, and a links' file that can't be read makes and ends none.
func TestAShareLinkIsMadeFromTheWikisPagesAlone(t *testing.T) {
	wk, _ := brokenPastWeb(t)
	wk.Store.Cfg.ShareLinks = true
	gitDoorSpaceFile(t, wk, "zeta", "members = alice:owns, bob:reads\n")
	wikitest.Share(t, wk, "alice", "zeta/f/", 7)
	tokens, _, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	h, revoke := web(wk).NewHandler(), "/spaces/zeta/links/"+shareLinkIDs(t, wk)[0]+"/revoke"
	form := url.Values{"target": {"zeta/p"}, "days": {"7"}}
	post := func(who, host, origin, target string) (int, string) {
		t.Helper()
		header := http.Header{}
		if who == "assistant" {
			header.Set("Authorization", "Bearer "+tokens.Access)
		} else {
			header.Set("Cookie", gateSession(t, wk, who).String())
		}
		if origin != "" {
			header.Set("Origin", origin)
		}
		res := gatesDo(t, h, "POST", host, target, header, form)
		return res.Code, res.Body.String()
	}
	for _, target := range []string{"/spaces/zeta/links", revoke} {
		for _, c := range []struct {
			who, host, origin string
			want              int
		}{
			{"assistant", "localhost:5000", "", http.StatusFound}, // to the login
			{"alice", "localhost:5000", "http://other.example", http.StatusForbidden},
			{"alice", "other.example", "http://other.example", http.StatusBadRequest},
			{"alice", "localhost.other.example", "", http.StatusBadRequest},
		} {
			if code, body := post(c.who, c.host, c.origin, target); code != c.want || strings.Contains(body, "/share/") {
				t.Errorf("%+v at %s: %d %s", c, target, code, body)
			}
		}
	}
	if code, body := post("bob", "localhost:5000", "", "/spaces/zeta/links"); code != http.StatusForbidden || strings.TrimSpace(body) != "You can read zeta but not change it: you read it alone. Ask one of its owners." {
		t.Errorf("who only reads makes one: %d %s", code, body)
	}
	if code, _ := post("bob", "localhost:5000", "", revoke); code != http.StatusNotFound {
		t.Errorf("who only reads revokes one: %d", code)
	}
	if n := len(shareLinkIDs(t, wk)); n != 1 {
		t.Fatalf("%d links after what was refused, want the one", n)
	}
	code, body := post("alice", "localhost:5000", "http://localhost:5000", "/spaces/zeta/links")
	if made := shareMadeRE.FindStringSubmatch(body); code != http.StatusOK || made == nil || !strings.HasPrefix(made[1], "http://localhost:5000/share/") || !strings.Contains(body, "works on this computer only") {
		t.Errorf("without base-url: %d %s", code, body)
	}
	if err := os.WriteFile(wk.Store.StatePath("share-links"), []byte(`[{"id": "quokka"}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	plaintest.StderrOf(t, func() {
		for _, target := range []string{"/spaces/zeta/links", revoke} {
			if code, body := post("alice", "localhost:5000", "", target); code != http.StatusInternalServerError || strings.TrimSpace(body) != "Internal Server Error" {
				t.Errorf("the links unreadable, %s: %d %s", target, code, body)
			}
		}
		for _, at := range []string{"/page/zeta/p", "/folder/zeta/f"} {
			body := gatesDo(t, h, "GET", "localhost:5000", at, http.Header{"Cookie": {gateSession(t, wk, "alice").String()}}, nil).Body.String()
			if !strings.Contains(body, "Whether a share link shows this can&rsquo;t be told just now") || strings.Contains(body, "Make the link") {
				t.Errorf("the links unreadable: %s doesn't say so, or offers to make one", at)
			}
		}
	})
}

// A page that is no longer for sharing once its link is written, before the
// answer: the link is revoked again and its maker told that there is none;
// where it can't be revoked, that is an error, not "no such page".
func TestAShareLinkToWhatWasHiddenMeanwhileIsRevoked(t *testing.T) {
	for _, stuck := range []bool{false, true} {
		wk, _ := brokenPastWeb(t)
		wk.Store.Cfg.ShareLinks = true
		wk.Store.Settings().NoshareTags = map[string]bool{"noshare": true}
		h, cookie, lock := web(wk).NewHandler(), gateSession(t, wk, "alice").String(), wk.Store.StatePath("share-links.lock")
		hidden := false
		wk.Store.Clock = func() time.Time { // asked for the log's line, once the link is written
			if _, err := os.Stat(wk.Store.StatePath("share-links")); err == nil && !hidden {
				hidden = true
				noshare := "---\ntags: noshare\n---\n# P\n"
				wikitest.ByHand(t, wk, "zeta/p.md", &noshare)
				if stuck {
					if err := errors.Join(os.Remove(lock), os.Mkdir(lock, 0o700)); err != nil {
						t.Error(err)
					}
				}
			}
			return time.Now()
		}
		plaintest.StderrOf(t, func() {
			res := gatesDo(t, h, "POST", "localhost:5000", "/spaces/zeta/links", http.Header{"Cookie": {cookie}}, url.Values{"target": {"zeta/p"}, "days": {"7"}})
			code, said, left := http.StatusConflict, "No link was made: this can't be shared any more.", 0
			if stuck {
				code, said, left = http.StatusInternalServerError, "Internal Server Error", 1
			}
			if got := strings.TrimSpace(res.Body.String()); !hidden || res.Code != code || got != said || len(shareLinkIDs(t, wk)) != left {
				t.Errorf("not to be revoked %v: hidden %v, %d %q and %d links, want %d %q and %d", stuck, hidden, res.Code, got, len(shareLinkIDs(t, wk)), code, said, left)
			}
		})
	}
}

// shareManagePart: what /spaces shows user of the space's Manage…, or its
// whole row without one.
func shareManagePart(t *testing.T, h http.Handler, header http.Header, space string) string {
	t.Helper()
	res := gatesDo(t, h, "GET", "localhost:5000", "/spaces", header, nil)
	if res.Code != http.StatusOK {
		t.Fatalf("/spaces: %d", res.Code)
	}
	_, row, found := strings.Cut(res.Body.String(), `<li data-space="`+space+`">`)
	if !found {
		t.Fatalf("no row of %s", space)
	}
	row, _, _ = strings.Cut(row, "\n  </li>")
	return row
}

// A list saved without a change of an entry, as a wiki for one person's first
// is, says so among its space's changes, by whom.
func TestManageSaysAListWasSavedAddingNobody(t *testing.T) {
	wk, do := brokenPastWeb(t)
	line := `{"at":"2027-01-01T08:00:00Z","by":"alice","space":"main"}` + "\n"
	if err := os.WriteFile(wk.Store.StatePath(people.SpacesLogName), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	if page := do("dana", "GET", "/spaces", nil).Body.String(); !strings.Contains(page, "<strong>alice</strong> saved the list, adding nobody</li>") {
		t.Errorf("Spaces doesn't say it: %s", page)
	}
}

// Manage… of a space lists its share links to who owns it, each with what it
// opens and Revoke, never an address; to an admin outside without any word of
// what it opens; to no one else. Archive and Close… say that they end with the
// space. Links that can't be read are said to be so, and off there is no word.
func TestManageListsASpacesShareLinks(t *testing.T) {
	wk, _ := brokenPastWeb(t)
	wk.Store.Cfg.ShareLinks = true
	gitDoorSpaceFile(t, wk, "zeta", "members = alice:owns, bob:writes\n")
	h := web(wk).NewHandler()
	part := func(user string) string {
		t.Helper()
		return shareManagePart(t, h, http.Header{"Cookie": {gateSession(t, wk, user).String()}}, "zeta")
	}
	const ends = "Its share links end for good."
	says := func(row string) bool {
		return strings.Contains(strings.ToLower(row), "share link") || strings.Contains(row, "data-revoke")
	}
	if row := part("alice"); says(row) || !strings.Contains(row, "Changes to its member list<") {
		t.Errorf("without a link, Manage… says: %s", row)
	}
	token, _ := wikitest.Share(t, wk, "bob", "zeta/p", 7)
	wikitest.Share(t, wk, "bob", "zeta/f/", 30)
	ids := shareLinkIDs(t, wk)
	row := part("alice")
	for _, want := range []string{"The page <code>zeta/p</code>, until", "The folder <code>zeta/f/</code>, until", ", by bob</span>",
		"/spaces/zeta/links/" + ids[0] + "/revoke", "/spaces/zeta/links/" + ids[1] + "/revoke", "Revoke the link to zeta/p until"} {
		if !strings.Contains(row, want) {
			t.Errorf("its owner isn't told %q: %s", want, row)
		}
	}
	if strings.Count(row, ends) != 2 || strings.Contains(row, token) || strings.Contains(row, "/share/") {
		t.Errorf("its owner: %d times that the links end, an address: %s", strings.Count(row, ends), row)
	}
	row = part("dana")
	if strings.Count(row, "<li><span>Until ") != 2 || strings.Count(row, "data-revoke") != 2 || strings.Contains(row, "zeta/p") || strings.Contains(row, "zeta/f") ||
		strings.Contains(row, "The page") || strings.Contains(row, "The folder") {
		t.Errorf("an admin outside: %s", row)
	}
	if row := part("bob"); says(row) {
		t.Errorf("who made them, and owns nothing: %s", row)
	}
	// The page tagged since: its owner is told why the link opens nothing, its
	// maker on the page itself, where no other is offered; nobody else.
	const asleep = "Opens nothing now: what it shows isn&rsquo;t for sharing."
	wk.Store.Settings().NoshareTags = map[string]bool{"noshare": true}
	tagged := "---\ntags: noshare\n---\n# P\n"
	wikitest.LandTexts(t, wk, "bob", "Edit", map[string]*string{"zeta/p.md": &tagged})
	if row := part("alice"); strings.Count(row, asleep) != 1 {
		t.Errorf("a link asleep, its space's owner isn't told: %s", row)
	}
	if row := part("dana"); strings.Contains(row, "Opens nothing") {
		t.Errorf("a link asleep, an admin outside: %s", row)
	}
	for user, want := range map[string]bool{"bob": true, "alice": false} {
		body := gatesDo(t, h, "GET", "localhost:5000", "/page/zeta/p", http.Header{"Cookie": {gateSession(t, wk, user).String()}}, nil).Body.String()
		if got := strings.Contains(body, asleep) && strings.Contains(body, "Your links to this page:") && strings.Contains(body, ids[0]+"/revoke"); got != want ||
			strings.Contains(body, "Make the link") || strings.Contains(body, "Links that show this page") {
			t.Errorf("the page tagged, %s finds the link there: %v, want %v", user, got, want)
		}
	}
	sharing := http.Header{"Cookie": {gateSession(t, wk, "alice").String() + "; zone-sharing=1"}}
	if row := shareManagePart(t, h, sharing, "zeta"); says(row) {
		t.Errorf("in sharing mode: %s", row)
	}
	// An admin outside ends one; the changes then speak of it.
	revoke := "/spaces/zeta/links/" + ids[0] + "/revoke"
	if res := gatesDo(t, h, "POST", "localhost:5000", revoke, http.Header{"Cookie": {gateSession(t, wk, "dana").String()}}, nil); res.Code != http.StatusOK {
		t.Errorf("an admin outside revokes one: %d", res.Code)
	}
	if row := part("alice"); strings.Contains(row, ids[0]) || !strings.Contains(row, "Changes to its member list and share links<") {
		t.Errorf("after it was revoked: %s", row)
	}
	tokens, _, err := wk.Access.NewGrant("alice", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if res := gatesDo(t, h, "GET", "localhost:5000", "/spaces", http.Header{"Authorization": {"Bearer " + tokens.Access}}, nil); res.Code != http.StatusFound {
		t.Errorf("an assistant's token at /spaces: %d", res.Code)
	}
	if err := os.WriteFile(wk.Store.StatePath("share-links"), []byte("[{"), 0o600); err != nil {
		t.Fatal(err)
	}
	plaintest.StderrOf(t, func() {
		for user, want := range map[string]bool{"alice": true, "dana": true, "bob": false} {
			if got := strings.Contains(part(user), "Which share links there are can't be told just now."); got != want {
				t.Errorf("the links unreadable, %s is told: %v, want %v", user, got, want)
			}
		}
	})
	wk.Store.Cfg.ShareLinks = false
	h = web(wk).NewHandler()
	logged := plaintest.StderrOf(t, func() {
		row = strings.ReplaceAll(strings.ReplaceAll(part("alice"), "revoked a share link", ""), "member list and share links", "")
	})
	if says(row) || logged != "" {
		t.Errorf("off, the links' file looked at (%q) or spoken of: %s", logged, row)
	}
}
