package web

// What a request reads whose user, token or connection went while its body
// was awaited (A change takes effect at once in docs/spec/security.md),
// through the whole handler: the change is made before its first byte. And
// what a call or an upload writes whose token or connection went later, while
// it ran.

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// heldReadsBody: a body whose first byte comes once meanwhile has run (a
// form is read to its last boundary, not to the body's end: no swapBody).
type heldReadsBody struct {
	io.ReadCloser
	meanwhile func() // nil: it has run
}

func (b *heldReadsBody) Read(p []byte) (int, error) {
	if run := b.meanwhile; run != nil {
		b.meanwhile = nil
		run()
	}
	return b.ReadCloser.Read(p)
}

// heldReadsDo: r answered, meanwhile run while its body is awaited.
func heldReadsDo(d *atOnceWiki, r *http.Request, meanwhile func()) *httptest.ResponseRecorder {
	d.t.Helper()
	body := &heldReadsBody{r.Body, meanwhile}
	r.Body = body
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r)
	if body.meanwhile != nil {
		d.t.Fatal("the body wasn't read")
	}
	return w
}

// heldReadsToken: a request with the bearer token.
func heldReadsToken(target, token, kind string, body io.Reader) *http.Request {
	r := httptest.NewRequest("POST", target, body)
	r.Host = "localhost:5000"
	r.Header.Set("Content-Type", kind)
	r.Header.Set("Authorization", "Bearer "+token)
	return r
}

// heldReadsLand: alice's page of the main space, written now.
func heldReadsLand(d *atOnceWiki) {
	d.t.Helper()
	text := "# Later\n\nthe zebrafinch\n"
	wikitest.LandTexts(d.t, d.wk, "alice", "Create", map[string]*string{"main/later.md": &text})
}

const heldReadsCall = `{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "read_page", "arguments": {"slug": "main/later"}}}`

// An assistant's call and its upload do nothing where their token was
// replaced, their connection revoked or their user removed or disabled
// while their body was awaited; a connection given less meanwhile reads by
// what it has now.
func TestAHeldCallOfATokenNoMoreIsRefused(t *testing.T) {
	t.Parallel()
	for name, c := range map[string]struct {
		grant  bool // through a connection, not bob's token
		change func(d *atOnceWiki, grant string)
		status int
		reads  bool
	}{
		"left alone":             {false, func(*atOnceWiki, string) {}, http.StatusOK, true},
		"a connection's, alone":  {true, func(*atOnceWiki, string) {}, http.StatusOK, true},
		"removed":                {false, func(d *atOnceWiki, _ string) { d.change("dana", "/admin/users/bob/remove", url.Values{}) }, http.StatusUnauthorized, false},
		"disabled":               {false, func(d *atOnceWiki, _ string) { d.change("dana", "/admin/users/bob/disable", url.Values{}) }, http.StatusUnauthorized, false},
		"the token replaced":     {false, func(d *atOnceWiki, _ string) { heldReadsSet(d, "mcp-token", people.HashToken("another")) }, http.StatusUnauthorized, false},
		"the connection revoked": {true, func(d *atOnceWiki, id string) { d.change("bob", "/assistant/connections/"+id+"/revoke", url.Values{}) }, http.StatusUnauthorized, false},
		"the connection given less": {true, func(d *atOnceWiki, id string) {
			if ok, err := d.wk.Access.ReachGrant("bob", id, access.Less{}, access.Less{ReadOnly: true, Spaces: &[]string{"dev"}}, func() error { return nil }); !ok || err != nil {
				d.t.Error(ok, err)
			}
		}, http.StatusOK, false},
	} {
		t.Run(name, func(t *testing.T) {
			d := newAtOnceWiki(t)
			heldReadsSet(d, "mcp-token", people.HashToken("bobs"))
			token, id := "bobs", ""
			if c.grant {
				tokens, made, err := d.wk.Access.NewGrant("bob", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
				if err != nil {
					t.Fatal(err)
				}
				token, id = tokens.Access, made
			}
			w := heldReadsDo(d, heldReadsToken("/mcp", token, "application/json", strings.NewReader(heldReadsCall)), func() {
				c.change(d, id)
				heldReadsLand(d)
			})
			if w.Code != c.status || strings.Contains(w.Body.String(), "zebrafinch") != c.reads {
				t.Errorf("%d, want %d: %.300s", w.Code, c.status, w.Body)
			}
		})
	}
}

// heldCallsWait: how long a request is given to come to the page lock the
// test holds. Too short, the change is made before it asks at all: the test
// passes then too.
const heldCallsWait = 200 * time.Millisecond

// heldCallsLocked: r answered, meanwhile run while it waits for the page lock.
func heldCallsLocked(d *atOnceWiki, r *http.Request, meanwhile func()) *httptest.ResponseRecorder {
	d.t.Helper()
	w, done := httptest.NewRecorder(), make(chan struct{})
	d.wk.Shared.WithPagesLocked(func(shared.PagesHeld) {
		go func() { d.h.ServeHTTP(w, r); close(done) }()
		time.Sleep(heldCallsWait)
		meanwhile()
	})
	<-done
	return w
}

// heldCallsSearching: r answered, meanwhile run as its search begins.
func heldCallsSearching(d *atOnceWiki, r *http.Request, meanwhile func()) *httptest.ResponseRecorder {
	d.t.Helper()
	ran := false
	w := httptest.NewRecorder()
	d.h.ServeHTTP(w, r.WithContext(&replacelockContext{Context: r.Context(), searching: func() { ran = true; meanwhile() }}))
	if !ran {
		d.t.Fatal("the search never asked for its request's end")
	}
	return w
}

// heldCallsTool: a call of a tool, as a message at /mcp.
func heldCallsTool(name, args string) string {
	return `{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "` + name + `", "arguments": ` + args + `}}`
}

// heldCallsMoments: when the token or connection changes, and what is asked:
// each would change dev/p, the replace main/later too, and the batch makes a
// task of bob's, which takes no page lock.
var heldCallsMoments = map[string]struct {
	body string
	do   func(d *atOnceWiki, r *http.Request, meanwhile func()) *httptest.ResponseRecorder
}{
	"a call waits for the lock": {heldCallsTool("append_to_page", `{"slug": "dev/p", "content": "Added."}`), heldCallsLocked},
	"a replace searches":        {heldCallsTool("replace_in_pages", `{"find": "zebrafinch", "replace": "goldfinch", "dry_run": false}`), heldCallsSearching},
	"a batch's first call runs": {"[" + heldCallsTool("replace_in_pages", `{"find": "zebrafinch", "replace": "goldfinch"}`) + ", " +
		heldCallsTool("append_to_page", `{"slug": "dev/p", "content": "Added."}`) + ", " + heldCallsTool("create_task", `{"title": "Added"}`) + "]", heldCallsSearching},
}

// A token replaced, a connection ended or given less while a call of it runs
// writes nothing from then on, nor where the connections can't be read; the
// calls before it in a batch keep their answers. An access token refreshed or
// run out meanwhile ends nothing: its connection stands.
func TestACallWritesNothingOnceItsTokenWent(t *testing.T) {
	t.Parallel()
	const ended = "This connection or token was ended or replaced meanwhile"
	type during struct {
		*atOnceWiki
		tokens access.GrantTokens
		id     string
		later  *atomic.Int64 // how far the clock is ahead
	}
	less := func(l access.Less) func(during) {
		return func(d during) {
			if ok, err := d.wk.Access.ReachGrant("bob", d.id, access.Less{}, l, func() error { return nil }); !ok || err != nil {
				d.t.Error(ok, err)
			}
		}
	}
	for name, c := range map[string]struct {
		grant  bool // through a connection, not bob's token
		change func(d during)
		writes bool   // dev/p
		said   string // to the call that would have written it
	}{
		"a token left alone":      {false, func(during) {}, true, ""},
		"a connection left alone": {true, func(during) {}, true, ""},
		"the connection's token refreshed": {true, func(d during) {
			if _, _, err := d.wk.Access.RefreshGrant(d.tokens.Refresh, "a-client", func(string) bool { return true }); err != nil {
				d.t.Error(err)
			}
		}, true, ""},
		"the connection's token run out": {true, func(d during) { d.later.Store(int64(access.AccessLifetime + time.Minute)) }, true, ""},
		"the token replaced":             {false, func(d during) { heldReadsSet(d.atOnceWiki, "mcp-token", people.HashToken("another")) }, false, ended},
		"the connection revoked": {true, func(d during) {
			d.change("bob", "/assistant/connections/"+d.id+"/revoke", url.Values{})
		}, false, ended},
		"the connections unreadable": {true, func(d during) {
			if err := os.WriteFile(filepath.Join(filepath.Dir(d.path), "grants"), []byte("no list"), 0o600); err != nil {
				d.t.Error(err)
			}
		}, false, ended},
		"the connection read-only":     {true, less(access.Less{ReadOnly: true}), false, "This connection only reads"},
		"the connection without dev/p": {true, less(access.Less{Spaces: &[]string{"main"}}), false, ""},
	} {
		for when, m := range heldCallsMoments {
			t.Run(name+" while "+when, func(t *testing.T) {
				t.Parallel()
				d := during{atOnceWiki: newAtOnceWiki(t), later: &atomic.Int64{}}
				wikitest.Set(t, &d.wk.Store.Clock, func() time.Time { return time.Now().Add(time.Duration(d.later.Load())) })
				heldReadsLand(d.atOnceWiki)
				heldReadsSet(d.atOnceWiki, "mcp-token", people.HashToken("bobs"))
				token := "bobs"
				if c.grant {
					var err error
					if d.tokens, d.id, err = d.wk.Access.NewGrant("bob", "Claude", "a-client", "claude.ai", access.Less{}, func(string) bool { return true }); err != nil {
						t.Fatal(err)
					}
					token = d.tokens.Access
				}
				bob := access.AsUser("bob")
				before, tasks := heldCallsText(d.atOnceWiki, "dev/p"), len(d.wk.Tasks.FindTasks(bob, ""))
				if tasks == 0 {
					t.Fatal("bob's tasks aren't found")
				}
				w := m.do(d.atOnceWiki, heldReadsToken("/mcp", token, "application/json", strings.NewReader(m.body)), func() { c.change(d) })
				said := w.Body.String()
				if wrote := heldCallsText(d.atOnceWiki, "dev/p") != before; w.Code != http.StatusOK || wrote != c.writes || !strings.Contains(said, c.said) || strings.Contains(said, ended) != (c.said == ended) {
					t.Errorf("%d, dev/p written: %v, want %v and %q: %s", w.Code, wrote, c.writes, c.said, said)
				}
				if strings.HasPrefix(m.body, "[") {
					if !strings.Contains(said, "Dry run, nothing written: would replace 2 occurrences") {
						t.Errorf("the batch's first call: %s", said)
					}
					// No page and no space: only who writes nothing is refused.
					if made := len(d.wk.Tasks.FindTasks(bob, "")) - tasks; (made == 1) != (c.said == "") {
						t.Errorf("%d tasks made: %s", made, said)
					}
				} else if strings.Contains(m.body, "replace_in_pages") {
					// The page of the space the connection still has is changed.
					if wrote := strings.Contains(heldCallsText(d.atOnceWiki, "main/later"), "goldfinch"); wrote != (c.said == "") {
						t.Errorf("main/later replaced in: %v: %s", wrote, said)
					}
				}
			})
		}
	}
}

// heldCallsText: the page's text.
func heldCallsText(d *atOnceWiki, slug string) string {
	d.t.Helper()
	text, _, err := d.wk.Access.PageStore().Read(d.t.Context(), slug)
	if err != nil {
		d.t.Fatal(err)
	}
	return text
}

// Each call of a batch is asked under the settings as it starts: a token
// replaced on the host, which only the settings file tells until a request
// looks at it, writes no more; a viewer made an editor writes from then on,
// but not with an argument the tool doesn't have, whose name who changes
// nothing isn't told.
func TestABatchsNextCallIsAskedUnderTheSettingsOfThen(t *testing.T) {
	t.Parallel()
	const rightly, misspelt = `{"slug": "dev/p", "content": "Added."}`, `{"slug": "dev/p", "content": "Added.", "headng": "Nowhere"}`
	for name, c := range map[string]struct {
		role   string // bob's, as the batch begins
		args   string // the later call's
		change func(d *atOnceWiki)
		writes bool
		said   string
	}{
		"a token replaced on the host":      {"editor", rightly, heldCallsOnHost, false, "ended or replaced meanwhile"},
		"a viewer left alone":               {"viewer", rightly, func(*atOnceWiki) {}, false, "viewer"},
		"a viewer made an editor":           {"viewer", rightly, func(d *atOnceWiki) { heldReadsSet(d, "role", "editor") }, true, ""},
		"a viewer left alone, misspelt":     {"viewer", misspelt, func(*atOnceWiki) {}, false, "viewer"},
		"a viewer made an editor, misspelt": {"viewer", misspelt, func(d *atOnceWiki) { heldReadsSet(d, "role", "editor") }, false, "append_to_page has no argument headng"},
		"an editor made a viewer, misspelt": {"editor", misspelt, func(d *atOnceWiki) { heldReadsSet(d, "role", "viewer") }, false, "viewer"},
	} {
		t.Run(name, func(t *testing.T) {
			d := newAtOnceWiki(t)
			heldReadsSet(d, "mcp-token", people.HashToken("bobs"))
			heldReadsSet(d, "role", c.role)
			before := heldCallsText(d, "dev/p")
			body := "[" + heldCallsTool("grep_wiki", `{"pattern": "zebrafinch"}`) + ", " + heldCallsTool("append_to_page", c.args) + "]"
			w := heldCallsSearching(d, heldReadsToken("/mcp", "bobs", "application/json", strings.NewReader(body)), func() { c.change(d) })
			if wrote := heldCallsText(d, "dev/p") != before; w.Code != http.StatusOK || wrote != c.writes || !strings.Contains(w.Body.String(), c.said) {
				t.Errorf("%d, written: %v, want %v and %q: %s", w.Code, wrote, c.writes, c.said, w.Body)
			}
			if told := strings.Contains(w.Body.String(), "headng"); told != strings.Contains(c.said, "headng") {
				t.Errorf("told of the argument: %v: %s", told, w.Body)
			}
		})
	}
}

// heldCallsOnHost: bob's token replaced in the settings file, as by a command
// on the host: not in effect until a request looks.
func heldCallsOnHost(d *atOnceWiki) {
	d.t.Helper()
	text, err := os.ReadFile(d.path)
	if err != nil {
		d.t.Error(err)
	}
	wikitest.Rewrite(d.t, d.path, strings.Replace(string(text), people.HashToken("bobs"), people.HashToken("another one"), 1))
}

// An upload whose token was replaced, or whose ticket's token or connection
// went, while the file was on its way or waited for the page lock is refused,
// and nothing is kept of it. So is one whose connection may no longer write
// there.
func TestAHeldUploadOfATokenNoMoreIsRefused(t *testing.T) {
	t.Parallel()
	replaced := func(d *atOnceWiki, _ string) { heldReadsSet(d, "mcp-token", people.HashToken("another")) }
	revoked := func(d *atOnceWiki, id string) {
		d.change("bob", "/assistant/connections/"+id+"/revoke", url.Values{})
	}
	disabled := func(d *atOnceWiki, _ string) { d.change("dana", "/admin/users/bob/disable", url.Values{}) }
	less := func(l access.Less) func(*atOnceWiki, string) {
		return func(d *atOnceWiki, id string) {
			if ok, err := d.wk.Access.ReachGrant("bob", id, access.Less{}, l, func() error { return nil }); !ok || err != nil {
				d.t.Error(ok, err)
			}
		}
	}
	readOnly, without := less(access.Less{ReadOnly: true}), less(access.Less{Spaces: &[]string{"main"}})
	for name, c := range map[string]struct {
		by     string                            // the token or a connection's, or a ticket handed out under one
		change func(d *atOnceWiki, grant string) // nil: none
		status int
		only   string // the one moment it is tried at; "": both
	}{
		"a token":                               {"token", nil, http.StatusOK, ""},
		"a token replaced":                      {"token", replaced, http.StatusUnauthorized, ""},
		"a token's ticket":                      {"token's ticket", nil, http.StatusOK, ""},
		"a token's ticket, it replaced":         {"token's ticket", replaced, http.StatusUnauthorized, ""},
		"a token's ticket, its user disabled":   {"token's ticket", disabled, http.StatusUnauthorized, ""},
		"a connection":                          {"connection", nil, http.StatusOK, ""},
		"a connection, now read-only":           {"connection", readOnly, http.StatusForbidden, ""},
		"a connection, random name, read-only":  {"connection, unique=1", readOnly, http.StatusForbidden, ""},
		"a connection, now without dev":         {"connection", without, http.StatusForbidden, "waiting for the lock"},
		"a connection's ticket":                 {"connection's ticket", nil, http.StatusOK, ""},
		"a connection's ticket, it revoked":     {"connection's ticket", revoked, http.StatusUnauthorized, ""},
		"a connection's ticket, now read-only":  {"connection's ticket", readOnly, http.StatusForbidden, ""},
		"a connection's ticket, it without dev": {"connection's ticket", without, http.StatusForbidden, "waiting for the lock"},
		// Seen where no lock is held: as the file has come, not under the lock.
		"a token replaced on the host": {"token", func(d *atOnceWiki, _ string) { heldCallsOnHost(d) }, http.StatusUnauthorized, "the file on its way"},
	} {
		for when, do := range map[string]func(*atOnceWiki, *http.Request, func()) *httptest.ResponseRecorder{
			"the file on its way": heldReadsDo, "waiting for the lock": heldCallsLocked,
		} {
			if c.only != "" && c.only != when {
				continue
			}
			t.Run(name+", "+when, func(t *testing.T) {
				t.Parallel()
				d := newAtOnceWiki(t)
				heldReadsSet(d, "mcp-token", people.HashToken("bobs"))
				tokens, grant, err := d.wk.Access.NewGrant("bob", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
				if err != nil {
					t.Fatal(err)
				}
				ticket := shared.UploadTicket{User: access.AsUser("bob"), Name: "a.txt", Page: "dev/p"}
				given, path := "bobs", "/api/upload"
				switch c.by {
				case "connection":
					given = tokens.Access
				case "connection, unique=1":
					given, path = tokens.Access, path+"?unique=1"
				case "token's ticket":
					ticket.Token = people.HashToken("bobs")
					given = d.wk.Shared.NewUploadTicket(ticket)
				case "connection's ticket":
					ticket.Grant = grant
					given = d.wk.Shared.NewUploadTicket(ticket)
				}
				form, kind := heldReadsForm(t)
				w := do(d, heldReadsToken(path, given, kind, form), func() {
					if c.change != nil {
						c.change(d, grant)
					}
				})
				_, kept, err := d.wk.Pages.SeeUpload(d.wk.Access.PlaceOf("dev/p"), "a.txt")
				if w.Code != c.status || err != nil || kept != (c.status == http.StatusOK) {
					t.Errorf("%d, want %d; the file is kept: %v (%v): %.300s", w.Code, c.status, kept, err, w.Body)
				}
			})
		}
	}
}

// heldReadsForm: an upload's form of a.txt on dev/p, and its type.
func heldReadsForm(t *testing.T) (form io.Reader, kind string) {
	t.Helper()
	var b bytes.Buffer
	parts := multipart.NewWriter(&b)
	f, err := parts.CreateFormFile("file", "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(f, "hello")
	if err := parts.WriteField("page", "dev/p"); err != nil {
		t.Fatal(err)
	}
	if err := parts.Close(); err != nil {
		t.Fatal(err)
	}
	return &b, parts.FormDataContentType()
}

// heldReadsSet: bob's key in the settings file set, in effect.
func heldReadsSet(d *atOnceWiki, key, value string) {
	d.t.Helper()
	if err := d.wk.Spaces.ChangeSettings("dana", func(f *settingsfile.File) error { f.Set("bob", key, value); return nil }); err != nil {
		d.t.Error(err)
	}
}

// A session's request that reads, held by its body across its user's
// removal, isn't told of a page of the main space written after it: the
// preview's link to it isn't one to a page that is there.
func TestAHeldPreviewOfARemovedUserReadsNothing(t *testing.T) {
	t.Parallel()
	for name, gone := range map[string]bool{"left alone": false, "removed": true} {
		t.Run(name, func(t *testing.T) {
			d := newAtOnceWiki(t)
			if !d.wk.Access.Sees(place.Everyone(), access.AsUser("bob")) {
				t.Fatal("bob isn't in the main space")
			}
			w := heldReadsDo(d, d.call("bob", "POST", "/api/preview?page=main/home", strings.NewReader("[[/main/later]]")), func() {
				if gone {
					d.change("dana", "/admin/users/bob/remove", url.Values{})
				}
				heldReadsLand(d)
			})
			if found := strings.Contains(w.Body.String(), `class="wikilink"`); w.Code != http.StatusOK || found == gone {
				t.Errorf("%d, a link to a page that is there: %v: %s", w.Code, found, w.Body)
			}
		})
	}
}
