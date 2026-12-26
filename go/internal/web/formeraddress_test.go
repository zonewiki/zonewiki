package web

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// formerAddressTable: .zone/redirects as Zonewiki 0.9's format left it for
// formerAddressWiki.
const formerAddressTable = "\tmain\nspaces/orchard\torchard\nspaces/~/alice\t~/alice/home\nspaces\t\n"

// formerAddressWiki: a wiki that 0.9 changed, started with .zone/redirects
// as put writes it: root an admin, alice in the space orchard, bob in the
// main space alone. orchard/mulberry is no page, but main/orchard/mulberry
// is: that page's address was orchard/mulberry before orchard/ was a space's.
func formerAddressWiki(t *testing.T, put func(path string) error) *wiki.Wiki {
	t.Helper()
	wk := wikitest.New(t, map[string]string{"main/index": "# M\n", "main/garden/quince": "# Beds\n", "main/orchard/mulberry": "# Main's\n",
		"orchard/quince": "# Roadmap\n", "~/alice/home/quince": "# Diary\n"})
	wikitest.WithGroups(t, wk, nil, "root", "alice:orchard", "bob")
	wk.Store.Settings().Users["root"].Role = people.RoleAdmin
	wikitest.RestartedWith(t, wk, "redirects", put)
	return wk
}

// formerAddressAsk: a request of who's: a user's, "alice, sharing" hers in
// sharing mode, "" one signed out.
func formerAddressAsk(t *testing.T, wk *wiki.Wiki) func(who, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	cookies := map[string]string{}
	for _, name := range []string{"root", "alice", "bob"} {
		cookies[name] = gateSession(t, wk, name).String()
	}
	cookies["alice, sharing"] = cookies["alice"] + "; zone-sharing=1"
	h := web(wk).NewHandler()
	return func(who, method, target string) *httptest.ResponseRecorder {
		t.Helper()
		header := http.Header{}
		if c := cookies[who]; c != "" {
			header.Set("Cookie", c)
		}
		var form url.Values
		if method == "POST" {
			form = url.Values{"content": {"# Lost\n"}, "text": {"x"}, "new_name": {"y"}, "heading": {"H"}, "page": {"main/index"}, "to": {"bob"}}
		}
		return gatesDo(t, h, method, "localhost:5000", target, header, form)
	}
}

// formerAddressDoors: every door that takes a page's or a folder's address,
// as "METHOD /path" with SLUG for it, those that write after those that read.
var formerAddressDoors = []string{
	"GET /page/SLUG", "HEAD /page/SLUG", "GET /page/SLUG.md", "GET /page/SLUG?a=1", "GET /page/SLUG?on=main/index", "GET /page/SLUG?from=private",
	"GET /edit/SLUG", "GET /edit/SLUG?section=1", "GET /history/SLUG", "GET /folder/SLUG", "GET /folder/SLUG?sort=edited",
	"GET /revision/SLUG/1a2b3c4", "GET /diff/SLUG/1a2b3c4", "GET /diff-uncommitted/SLUG", "GET /api/page-preview/SLUG", "GET /api/page-preview/SLUG?card=1",
	"GET /SLUG", "GET /SLUG.md", "GET /_assets/SLUG.md", "GET /uploads/SLUG.md", "GET /login?next=/page/SLUG",
	"POST /api/page-hash/SLUG", "POST /edit/SLUG", "POST /api/save/SLUG", "POST /append/SLUG", "POST /rename/SLUG", "POST /promote/SLUG",
	"POST /move-folder/SLUG", "POST /api/toggle-checkbox/SLUG", "POST /tell/SLUG", "POST /delete/SLUG",
}

// formerAddressAs: the answer s to a question for the address slug, with
// SLUG for the address, bare or in a query, and NAME for its last name, also
// as a title.
func formerAddressAs(s, slug string) string {
	name := slug[strings.LastIndex(slug, "/")+1:]
	return strings.NewReplacer(slug, "SLUG", url.QueryEscape(slug), "SLUG", strings.ReplaceAll(slug, "/", "%2f"), "SLUG", name, "NAME", strings.ToUpper(name[:1])+name[1:], "NAME").Replace(s)
}

// An address from before format 4 answers as one that never was, to
// everyone and at every door: the same status, headers and words, whether
// a page they see is where the old one went, one they don't, or none. So
// it is whatever .zone/redirects holds, a table that can't be read too:
// the wiki starts, and the file stays as it is.
func TestAFormerAddressAnswersAsOneThatNeverWas(t *testing.T) {
	t.Parallel()
	write := func(text string) func(string) error {
		return func(path string) error { return os.WriteFile(path, []byte(text), 0o600) }
	}
	for name, put := range map[string]func(string) error{
		"0.9's table":    write(formerAddressTable),
		"no table":       func(string) error { return nil },
		"a broken table": write(formerAddressTable + "broken\n"),
		"a folder":       func(path string) error { return os.Mkdir(path, 0o700) },
	} {
		for _, public := range []string{"", store.PublicEdit} {
			t.Run(name+", public "+public, func(t *testing.T) {
				wk := formerAddressWiki(t, put)
				wk.Store.Cfg.Public = public
				do, table := formerAddressAsk(t, wk), wk.Store.StatePath("redirects")
				was, wasErr := os.ReadFile(table)
				for _, who := range []string{"root", "alice", "alice, sharing", "bob", ""} {
					formerAddressSame(t, who, do)
				}
				if now, err := os.ReadFile(table); string(now) != string(was) || (err == nil) != (wasErr == nil) {
					t.Errorf(".zone/redirects is %q (%v), was %q (%v)", now, err, was, wasErr)
				}
				if w := do("alice", "GET", "/page/orchard/quince"); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Roadmap") {
					t.Errorf("the page where it is now: %d", w.Code)
				}
			})
		}
	}
}

// formerAddressSame asks each door as who for each address of before and
// for one like it that never was.
func formerAddressSame(t *testing.T, who string, do func(who, method, target string) *httptest.ResponseRecorder) {
	t.Helper()
	for _, c := range []struct{ former, never string }{
		{"garden/quince", "garden/quincx"},
		{"garden/quince", "gardex/quince"},
		{"garden", "gardex"},
		{"spaces/orchard/quince", "spaces/orchard/quincx"},
		{"spaces/orchard/quince", "spaces/orcharx/quince"},
		{"spaces/orchard", "spaces/orcharx"},
		{"spaces/~/alice/quince", "spaces/~/alice/quincx"},
		{"spaces/~/alice/quince", "spaces/~/alicx/quince"},
		{"spaces/~/alice", "spaces/~/alicx"},
		{"orchard/mulberry", "orchard/mulberrx"}, // a name in a space of alice's
	} {
		for _, door := range formerAddressDoors {
			method, path, _ := strings.Cut(door, " ")
			inSpace := c.former == "orchard/mulberry"
			if inSpace && method == "POST" {
				continue // alice's save makes the page
			}
			ask := func(slug string) *httptest.ResponseRecorder {
				return do(who, method, strings.ReplaceAll(path, "SLUG", slug))
			}
			w, never := ask(c.former), ask(c.never)
			// Alike as they are (the sidebar of who asks may name a space as
			// the address does), or but for the address repeated.
			said, saidNever := fmt.Sprint(w.Code, w.Header(), w.Body), fmt.Sprint(never.Code, never.Header(), never.Body)
			if said != saidNever && formerAddressAs(said, c.former) != formerAddressAs(saidNever, c.never) {
				t.Errorf("%q, %s: %s answers %d %v %q,\n%s %d %v %q", who, door, c.former, w.Code, w.Header(), w.Body, c.never, never.Code, never.Header(), never.Body)
			}
			if !inSpace && who != "" && method != "POST" && w.Code < 400 && !strings.Contains(door, "/login") {
				t.Errorf("%q, %s: %s answers %d to %q", who, door, c.former, w.Code, w.Header().Get("Location"))
			}
		}
	}
}

// A red link opens the editor of the page it names, told the page it was on
// or where it leads from, also where a former address was spelled so.
func TestARedLinkOpensItsEditor(t *testing.T) {
	t.Parallel()
	do := formerAddressAsk(t, formerAddressWiki(t, func(path string) error { return os.WriteFile(path, []byte(formerAddressTable), 0o600) }))
	for query, want := range map[string]string{"": "", "?on=orchard/quince": "?on=orchard%2Fquince", "?from=group:orchard": "?from=group:orchard"} {
		if w := do("alice", "GET", "/page/orchard/mulberry"+query); w.Code != http.StatusFound || w.Header().Get("Location") != "/edit/orchard/mulberry"+want {
			t.Errorf("%q: %d to %q", query, w.Code, w.Header().Get("Location"))
		}
	}
}
