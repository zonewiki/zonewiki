package web

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/search"
	"zonewiki/internal/shared"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// /search and /api/search beside a space that can't be read: who doesn't
// see it gets the healthy wiki's answer, who does the sentence.
func TestSearchPastAnUnreadSpaceOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev")
	text := "# D\n\nThe ferry of dev.\n"
	wikitest.LandTexts(t, wk, "bob", "Add dev's page", map[string]*string{"dev/a.md": &text})
	targets := []string{"/api/search?q=ferry", "/search?q=ferry"}
	before := map[string]string{}
	for _, target := range targets {
		w := team15aGet(t, wk, "alice", target)
		if before[target] = w.Body.String(); w.Code != http.StatusOK || !strings.Contains(before[target], "main/a") {
			t.Fatalf("%s: %d %s", target, w.Code, w.Body)
		}
	}
	wikitest.Unlisted(t, wk, "dev", "dev/a")
	for _, target := range targets {
		if w := team15aGet(t, wk, "alice", target); w.Code != http.StatusOK || w.Body.String() != before[target] || w.Header().Get("Zone-Search-Part") != "" {
			t.Errorf("%s, alice: %d %s\nwant as before: %s", target, w.Code, w.Body, before[target])
		}
		if w := team15aGet(t, wk, "bob", target); w.Code != http.StatusInternalServerError || strings.TrimSpace(w.Body.String()) != wiki.MsgPartUnread.With().String() ||
			w.Header().Get("Zone-Search-Part") != "1" { // the dialog then says so
			t.Errorf("%s, bob: %d %v %s", target, w.Code, w.Header(), w.Body)
		}
	}
}

// One page, folder, task file or registry of lists that can't be read:
// /search says in a line and /api/search in a header that results may be
// missing, where the search takes what lies there, and with nothing found
// too, to who sees that place, in sharing mode only where it is surely for
// sharing, which a page unread isn't where a tag could say no; anyone else, a
// visitor among them, is answered as in the healthy wiki, to the byte, and so
// is everyone once it can be read again. The search dialog's page list says it
// too, of the pages alone, as their links are counted there.
func TestTheWebsSearchSaysWhatItLeftOutToWhoSeesIt(t *testing.T) {
	t.Parallel()
	wikitest.OnDiskOnly(t, "a file and a folder with a mode")
	const line = "A part of the wiki couldn't be read just now, so some results may be missing."
	words, none, unlinked, notes := "q=ferry", "q=zeppelin", "q=ferry&unlinked=1", "q=ferry&notes=1"
	long := "q=" + strings.Repeat("ferry+", 100) + "&unlinked=1" // longer than what is read of a query
	inMain := "q=" + strings.Repeat("x", 492) + "+in:main"       // its filter the last that is read
	unlinkedIn := "q=ferry+in:main&unlinked=1"                   // a page elsewhere may link to one there
	list := "/api/pages-list"                                    // its link counts lack those of a page unread
	asks := []string{words, none, unlinked, notes, long, inMain, unlinkedIn, list}
	bob, everyone := []string{"bob", "bob, sharing"}, []string{"alice", "bob", "bob, sharing", ""}
	for name, c := range map[string]struct {
		rel   string // what is broken
		page  bool   // by its mode, else by its text
		sees  []string
		tells []string
		tags  map[string]bool // that say a page isn't for sharing
	}{
		"a page":                 {"dev/b.md", true, bob, []string{words, none, unlinked, long, unlinkedIn, list}, nil},
		"a page, tags unread":    {"dev/b.md", true, []string{"bob"}, []string{words, none, unlinked, long, unlinkedIn, list}, map[string]bool{"secret": true}},
		"a page not for sharing": {"dev/hid/c.md", true, []string{"bob"}, []string{words, none, unlinked, long, unlinkedIn, list}, nil},
		"a page of everyone's":   {"main/a.md", true, everyone, []string{words, none, unlinked, long, inMain, unlinkedIn, list}, nil},
		"a folder":               {"dev/sub", true, bob, []string{words, none, unlinked, long, unlinkedIn, list}, nil},
		"a note":                 {"~/bob/home/2026-10-28_09-00-00_n.md", true, bob, []string{words, none, unlinked, notes, long, unlinkedIn, list}, nil},
		"tasks":                  {"dev/_tasks/lists/general/tasks.json", false, bob, []string{words, none}, nil},
		"lists":                  {"dev/_tasks/lists.json", false, bob, []string{words, none, inMain}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			wk := wikitest.New(t, map[string]string{"main/index": "# M\n", "main/a": "# A\n\nThe ferry leaves.\n"})
			wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
			wk.Store.Cfg.Public = store.PublicView
			wk.Store.Settings().NoshareFolder, wk.Store.Settings().NoshareTags = []string{"dev/hid/"}, c.tags
			storetest.GitOn(t, wk.Store, "dev")
			for rel, text := range map[string]string{"dev/b.md": "# B\n\nThe ferry of dev.\n", "dev/hid/c.md": "# C\n\nA hidden ferry.\n",
				"dev/sub/d.md": "# D\n\nA small ferry.\n", "~/bob/home/2026-10-28_09-00-00_n.md": "# N\n\nMy ferry.\n"} {
				wikitest.LandTexts(t, wk, "bob", "Add a page", map[string]*string{rel: &text})
			}
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
			})
			cookies := map[string]string{"alice": gateSession(t, wk, "alice").String(), "bob": gateSession(t, wk, "bob").String()}
			cookies["bob, sharing"] = cookies["bob"] + "; zone-sharing=1"
			h := web(wk).NewHandler()
			healthy := map[string]string{}
			round := func(when string, broken bool) {
				t.Helper()
				for _, who := range everyone {
					for _, ask := range asks {
						targets := []string{"/api/search?" + ask, "/search?" + ask}
						switch ask {
						case notes:
							targets = targets[:1] // /search has no such filter
						case list:
							targets = []string{list}
						}
						for _, target := range targets {
							header := http.Header{}
							if cookies[who] != "" {
								header.Set("Cookie", cookies[who])
							}
							w := gatesDo(t, h, "GET", "localhost:5000", target, header, nil)
							at, body := fmt.Sprintf("%s, %q, %s…%s", when, who, target[:min(len(target), 12)], ask[max(0, len(ask)-30):]), w.Body.String()
							told := w.Header().Get("Zone-Search-Part") == "1"
							if strings.HasPrefix(target, "/search?") {
								told = strings.Contains(body, line)
							}
							want := broken && slices.Contains(c.sees, who) && slices.Contains(c.tells, ask)
							switch key := who + target; {
							case w.Code != http.StatusOK || told != want:
								t.Errorf("%s: %d, told %v, want %v", at, w.Code, told, want)
							case healthy[key] == "":
								healthy[key] = body
							case broken && (slices.Contains(c.sees, who) || c.tags != nil && who == "bob, sharing"):
								// what couldn't be read is missing
							case body != healthy[key]:
								t.Errorf("%s: %s\nwant as before: %s", at, body, healthy[key])
							}
						}
					}
				}
			}
			round("healthy", false)
			path := filepath.Join(wk.Store.Cfg.Data, filepath.FromSlash(c.rel))
			if c.page {
				was, err := os.Stat(path)
				if err != nil {
					t.Fatal(err)
				}
				mend := func() { _ = os.Chmod(path, was.Mode()) }
				t.Cleanup(mend)
				if err := os.Chmod(path, 0); err != nil {
					t.Fatal(err)
				}
				round("broken", true)
				mend()
			} else {
				was, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("{nonsense"), 0o600); err != nil {
					t.Fatal(err)
				}
				round("broken", true)
				if err := os.WriteFile(path, was, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			round("mended", false)
		})
	}
}

// A text that fails only as the results are shown, over the kept index, is
// told too: the web asks once all was read.
func TestTheWebsSearchSaysATextItCouldntReadAgainOnSQLite(t *testing.T) {
	if !storetest.KeptWhole() {
		t.Skip("a page whose read fails is a double's of the SQLite store")
	}
	sqlite := storetest.OpenerInUse().Open
	fail, wrap := storetest.Failing(t)
	storetest.WrapStores(t, func(testing.TB) func(string, storage.NameRules, bool) (storage.Store, error) { return sqlite }, "", wrap)
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
	storetest.GitOn(t, wk.Store, "dev")
	text := "# B\n\nThe ferry of dev.\n"
	wikitest.LandTexts(t, wk, "bob", "Add a page", map[string]*string{"dev/b.md": &text})
	const target = "/api/search?q=ferry"
	alices, bobs := team15aGet(t, wk, "alice", target), team15aGet(t, wk, "bob", target)
	if !strings.Contains(bobs.Body.String(), "dev/b") || bobs.Header().Get("Zone-Search-Part") != "" {
		t.Fatalf("bob: %v %s", bobs.Header(), bobs.Body)
	}
	wikitest.ForgetTexts(wk)
	*fail = "Read dev/b"
	if w := team15aGet(t, wk, "bob", target); strings.Contains(w.Body.String(), "dev/b") || w.Header().Get("Zone-Search-Part") != "1" {
		t.Errorf("bob: %v %s; want told, without the page", w.Header(), w.Body)
	}
	if w := team15aGet(t, wk, "alice", target); w.Body.String() != alices.Body.String() || w.Header().Get("Zone-Search-Part") != "" {
		t.Errorf("alice: %v %s; want as before", w.Header(), w.Body)
	}
	*fail = ""
}

// /changes beside a space whose tasks can't be read: who doesn't see it gets
// the healthy wiki's page, byte for byte but the nonce and the changes' ages, though a commit
// names a task deleted for good ("other tasks").
func TestChangesPastUnreadTasksOnSQLiteToo(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
	wikitest.WithGroups(t, wk, nil, "alice", "bob:dev", "carol")
	wk.Store.Settings().Users["carol"].Role = "admin"
	storetest.GitOn(t, wk.Store, "dev")
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		kept := wikitest.NewTask(ph, t, wk, "alice", "Kept", false, "list", "general").ID
		gone := wikitest.NewTask(ph, t, wk, "alice", "Goner", false, "list", "general").ID
		wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
		if _, _, err := wk.Tasks.TagTasks(access.AsUser("alice"), []string{kept, gone}, []string{"wet"}, nil, "Tag both", nil); err != nil {
			t.Fatal(err)
		}
		if err := wk.Tasks.DeleteTask(access.AsUser("alice"), gone, ""); err != nil {
			t.Fatal(err)
		}
	})
	varies := regexp.MustCompile(`nonce="[^"]*"|title="\d+ (second|minute)s? ago"`)
	changes := func(who string) string {
		w := team15aGet(t, wk, who, "/changes")
		return fmt.Sprint(w.Code, " ", varies.ReplaceAllString(w.Body.String(), ""))
	}
	before := map[string]string{"alice": changes("alice"), "carol": changes("carol")}
	wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
	for who, was := range before {
		if !strings.HasPrefix(was, "200 ") || !strings.Contains(was, "other tasks") {
			t.Errorf("%s, all read: %s", who, was)
		}
		if got := changes(who); got != was {
			t.Errorf("%s: %s\nwant as before: %s", who, got, was)
		}
	}
}

// dev's tasks fail once a search has asked whether all could be read: it is
// refused after it for bob, who sees dev, not for alice.
func TestASearchIsRefusedForWhatFailsMeanwhileOnSQLiteToo(t *testing.T) {
	t.Parallel()
	for _, who := range []string{"alice", "bob"} {
		t.Run(who, func(t *testing.T) {
			wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nThe ferry leaves.\n"})
			wikitest.WithGroups(t, wk, nil, "alice", "bob:dev")
			storetest.GitOn(t, wk.Store, "dev")
			wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
				wikitest.NewTask(ph, t, wk, "bob", "Sink the ferry", false, "list", "dev/general")
			})
			rq := &shared.Req{User: access.AsUser(who)}
			if err := wk.Search.PagesListed(rq); err != nil {
				t.Fatal(err)
			}
			wikitest.TasksUnread(t, wk, "dev", "lists/general/tasks.json")
			if _, _, err := web(wk).searched(rq, "ferry", false, 10, false); errors.Is(err, search.ErrPartUnread) != (who == "bob") {
				t.Errorf("%v", err)
			}
		})
	}
}
