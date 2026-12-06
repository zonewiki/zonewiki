package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/taskmodel"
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
	wk.Settings().MCPToken = wiki.HashToken("the wiki's token")
	by := wiki.Handed{Token: wk.Settings().MCPToken} // what hands the tickets out
	at := wikitest.Clock(t, wk, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	with := func(method, path, bearer string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		return r
	}
	ticket := wk.NewUploadTicket(wiki.UploadTicket{Handed: by, Name: "a.png", Page: "plans"})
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
	late := wk.NewUploadTicket(wiki.UploadTicket{Handed: by, Name: "b.png"})
	*at = at.Add(wiki.TicketLifetime)
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", late)); ok {
		t.Error("a ticket works after its five minutes")
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", wiki.TicketPrefix)); ok {
		t.Error("no ticket is a ticket")
	}
	// One more than a user may hold ends their oldest, nobody else's; those
	// that ran out are forgotten.
	theirs := wk.NewUploadTicket(wiki.UploadTicket{Handed: by, User: wiki.AsUser("bob"), Name: "bobs.png"})
	var mine []string
	for range wiki.TicketsPerUser + 1 {
		*at = at.Add(time.Second)
		mine = append(mine, wk.NewUploadTicket(wiki.UploadTicket{Handed: by, Name: "c.png"}))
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

// A ticket is spent only through the way in it records, as that way in
// is now: none recorded is none; a connection is its own user's only; a
// user's token is theirs alone, and not a wiki's of the same hash once
// the wiki has no users (nor the other way round).
func TestUploadTicketsWayIn(t *testing.T) {
	wk := wikitest.New(t, nil)
	s := wk.Settings()
	s.Users = map[string]*wiki.User{"alice": {Name: "alice", MCPToken: wiki.HashToken("hers")}, "bob": {Name: "bob"}}
	_, bobs, err := wk.NewGrant("bob", "Claude", "", "claude.ai", wiki.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	spend := func(u wiki.UploadTicket) bool {
		r := httptest.NewRequest("POST", "/api/upload", nil)
		r.Header.Set("Authorization", "Bearer "+wk.NewUploadTicket(u))
		_, ok := web(wk).takeUploadTicket(r)
		return ok
	}
	alice := wiki.AsUser("alice")
	if spend(wiki.UploadTicket{User: alice}) {
		t.Error("a ticket that records no way in spends")
	}
	if spend(wiki.UploadTicket{User: alice, Handed: wiki.Handed{Grant: bobs}}) {
		t.Error("a ticket of alice's spends through bob's connection")
	}
	if !spend(wiki.UploadTicket{User: wiki.AsUser("bob"), Handed: wiki.Handed{Grant: bobs}}) {
		t.Error("bob's connection's ticket doesn't spend")
	}
	if spend(wiki.UploadTicket{User: wiki.AsUser("bob"), Handed: wiki.Handed{Token: s.Users["alice"].MCPToken}}) {
		t.Error("a ticket of bob's spends through alice's token")
	}
	hers := wiki.UploadTicket{User: alice, Handed: wiki.Handed{Token: s.Users["alice"].MCPToken}}
	if !spend(hers) {
		t.Error("alice's token's ticket doesn't spend")
	}
	s.Users, s.MCPToken = nil, s.Users["alice"].MCPToken
	if spend(hers) {
		t.Error("alice's ticket spends once the wiki has no users, its token the wiki's")
	}
	wikis := wiki.UploadTicket{Handed: wiki.Handed{Token: s.MCPToken}}
	s.Users = map[string]*wiki.User{"alice": {Name: "alice", MCPToken: s.MCPToken}}
	if spend(wikis) {
		t.Error("the wiki's ticket spends once it has users")
	}
}

// A list made by an assistant in a space that is being ended waits for the
// end (PagesMu, as the route that makes a list does) and is refused after
// it: no list goes into an ended space.
func TestCreateTaskListWaitsForTheEndOfItsSpace(t *testing.T) {
	wk := gardenWiki(t)
	var err error
	endsDuring(t, wk, func() int {
		args := jsonobj.Obj{"name": json.RawMessage(`"seeds"`), "space": json.RawMessage(`"garden"`)}
		_, err = web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "create_task_list", args)
		return 0
	})
	if err == nil || len(wk.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists) > 0 {
		t.Errorf("the list went into the ended space: %v", err)
	}
}

// A restore of a list from the Moved out of a space that is being ended
// (which may end: the list left it) waits for the end, through the route
// and through update_task, and is refused after it: the list isn't made
// again in the ended space. Other task writes need a list there, which
// the end refuses while any is (spaceListsLeft).
func TestARestoreFromMovedOutWaitsForTheEndOfItsSpace(t *testing.T) {
	for _, door := range []string{"route", "update_task"} {
		t.Run(door, func(t *testing.T) {
			wk := gardenWiki(t)
			alice := wiki.AsUser("alice")
			if _, err := wk.CreateListOp(alice, "beds", false, false, "garden", ""); err != nil {
				t.Fatal(err)
			}
			if _, err := wk.CreateTask(alice, wiki.JSONObj{"title": json.RawMessage(`"Sow the beans"`), "list": json.RawMessage(`"garden/beds"`)}, ""); err != nil {
				t.Fatal(err)
			}
			_, err := wk.SetListPlaceOp(alice, "garden/beds", "", "", "")
			var ask *wiki.AskError
			if !errors.As(err, &ask) {
				t.Fatalf("asked nothing: %v", err)
			}
			if _, err := wk.SetListPlaceOp(alice, "garden/beds", "", ask.Digest(), ""); err != nil {
				t.Fatal(err)
			}
			entries, err := wk.MovedOut(alice, "garden/beds")
			if err != nil || len(entries) != 1 {
				t.Fatalf("Moved out: %v %v", entries, err)
			}
			id := entries[0].ID
			endsDuring(t, wk, func() int {
				if door == "route" {
					mux := http.NewServeMux()
					web(wk).tasksRoutes(mux)
					w := httptest.NewRecorder()
					body := `{"list": "garden/beds", "id": "` + id + `"}`
					mux.ServeHTTP(w, withUser(httptest.NewRequest("POST", "/api/tasks/moved-out/restore", strings.NewReader(body)), "alice"))
					return w.Code
				}
				args := jsonobj.Obj{"status": json.RawMessage(`"restore"`), "list": json.RawMessage(`"garden/beds"`), "id": json.RawMessage(`"` + id + `"`)}
				web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "update_task", args)
				return 0
			})
			if lists := wk.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists; len(lists) > 0 {
				t.Errorf("a list in the ended space: %v", lists[0].Name)
			}
		})
	}
}
