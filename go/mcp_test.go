package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The tickets the MCP tool upload_file hands out, as the upload route takes
// them (mcpfilesweb.go).

// An upload ticket (upload_file without content): one POST /api/upload
// within its five minutes, and no user's assistants hold more than
// TicketsPerUser at once.
func TestUploadTickets(t *testing.T) {
	wk := wikitest.New(t, nil)
	at := wikitest.Clock(t, wk, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	with := func(method, path, bearer string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		return r
	}
	ticket := wk.NewUploadTicket(wiki.UploadTicket{Name: "a.png", Page: "plans"})
	if !strings.HasPrefix(ticket, wiki.TicketPrefix) {
		t.Fatalf("ticket %q", ticket)
	}
	// Only the upload route takes it, and asking elsewhere doesn't spend it.
	for _, r := range []*http.Request{with("GET", "/api/upload", ticket), with("POST", "/mcp", ticket), with("GET", "/_assets/a.png", ticket)} {
		if _, ok := web(wk).takeUploadTicket(r); ok {
			t.Errorf("%s %s takes a ticket", r.Method, r.URL.Path)
		}
	}
	if got, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", ticket)); !ok || got.Name != "a.png" || got.Page != "plans" {
		t.Fatalf("takeUploadTicket = %+v, %v", got, ok)
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", ticket)); ok {
		t.Error("a ticket works twice")
	}
	late := wk.NewUploadTicket(wiki.UploadTicket{Name: "b.png"})
	*at = at.Add(wiki.TicketLifetime)
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", late)); ok {
		t.Error("a ticket works after its five minutes")
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", wiki.TicketPrefix)); ok {
		t.Error("no ticket is a ticket")
	}
	// One more than a user may hold ends their oldest, nobody else's; those
	// that ran out are forgotten.
	theirs := wk.NewUploadTicket(wiki.UploadTicket{User: wiki.AsUser("bob"), Name: "bobs.png"})
	var mine []string
	for range wiki.TicketsPerUser + 1 {
		*at = at.Add(time.Second)
		mine = append(mine, wk.NewUploadTicket(wiki.UploadTicket{Name: "c.png"}))
	}
	if len(wk.UploadTickets.ByHash) != wiki.TicketsPerUser+1 {
		t.Errorf("%d tickets held", len(wk.UploadTickets.ByHash))
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", mine[0])); ok {
		t.Error("the oldest ticket outlived one too many")
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", mine[1])); !ok {
		t.Error("a ticket within the limit is gone")
	}
	// bob isn't a user of this wiki (it has none): his ticket is none.
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", theirs)); ok {
		t.Error("a ticket of a user who is no more works")
	}
}
