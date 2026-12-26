package web

// What a request reads whose user, token or connection went while its body
// was awaited (A change takes effect at once in docs/spec/security.md),
// through the whole handler: the change is made before its first byte.

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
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

// An upload whose token was replaced, or whose ticket's token or connection
// went, while the file was on its way is refused, and nothing is kept of it.
func TestAHeldUploadOfATokenNoMoreIsRefused(t *testing.T) {
	t.Parallel()
	replaced := func(d *atOnceWiki, _ string) { heldReadsSet(d, "mcp-token", people.HashToken("another")) }
	revoked := func(d *atOnceWiki, id string) {
		d.change("bob", "/assistant/connections/"+id+"/revoke", url.Values{})
	}
	disabled := func(d *atOnceWiki, _ string) { d.change("dana", "/admin/users/bob/disable", url.Values{}) }
	for name, c := range map[string]struct {
		by     string                            // the token, or a ticket handed out under it or under a connection
		change func(d *atOnceWiki, grant string) // nil: none
	}{
		"a token":                             {"token", nil},
		"a token replaced":                    {"token", replaced},
		"a token's ticket":                    {"token's ticket", nil},
		"a token's ticket, it replaced":       {"token's ticket", replaced},
		"a token's ticket, its user disabled": {"token's ticket", disabled},
		"a connection's ticket":               {"connection's ticket", nil},
		"a connection's ticket, it revoked":   {"connection's ticket", revoked},
	} {
		t.Run(name, func(t *testing.T) {
			d := newAtOnceWiki(t)
			heldReadsSet(d, "mcp-token", people.HashToken("bobs"))
			_, grant, err := d.wk.Access.NewGrant("bob", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
			if err != nil {
				t.Fatal(err)
			}
			ticket := shared.UploadTicket{User: access.AsUser("bob"), Name: "a.txt", Page: "dev/p"}
			given := "bobs"
			switch c.by {
			case "token's ticket":
				ticket.Token = people.HashToken("bobs")
				given = d.wk.Shared.NewUploadTicket(ticket)
			case "connection's ticket":
				ticket.Grant = grant
				given = d.wk.Shared.NewUploadTicket(ticket)
			}
			form, kind := heldReadsForm(t)
			want := http.StatusOK
			w := heldReadsDo(d, heldReadsToken("/api/upload", given, kind, form), func() {
				if c.change != nil {
					want = http.StatusUnauthorized
					c.change(d, grant)
				}
			})
			_, kept, err := d.wk.Pages.SeeUpload(d.wk.Access.PlaceOf("dev/p"), "a.txt")
			if w.Code != want || err != nil || kept != (want == http.StatusOK) {
				t.Errorf("%d, want %d; the file is kept: %v (%v): %.300s", w.Code, want, kept, err, w.Body)
			}
		})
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
