package web

import (
	"context"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/layouttest"
	"zonewiki/internal/mcp"
	"zonewiki/internal/people"
	"zonewiki/internal/shared"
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
	t.Parallel()
	wk := wikitest.New(t, nil)
	wk.Store.Settings().Users = map[string]*wiki.User{"alice": {Name: "alice", MCPToken: people.HashToken("hers")}}
	alice, by := access.AsUser("alice"), shared.Handed{Token: people.HashToken("hers")} // what hands the tickets out
	at := wikitest.Clock(t, wk, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	with := func(method, path, bearer string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		return r
	}
	ticket := wk.Shared.NewUploadTicket(shared.UploadTicket{User: alice, Handed: by, Name: "a.png", Page: "plans"})
	if !strings.HasPrefix(ticket, shared.TicketPrefix) {
		t.Fatalf("ticket %q", ticket)
	}
	// Only the upload route takes it, and asking elsewhere doesn't spend it.
	for _, r := range []*http.Request{with("GET", "/api/upload", ticket), with("POST", "/mcp", ticket), with("GET", "/"+layouttest.Uploads(layouttest.Main, "a.png"), ticket)} {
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
	late := wk.Shared.NewUploadTicket(shared.UploadTicket{User: alice, Handed: by, Name: "b.png"})
	*at = at.Add(shared.TicketLifetime)
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", late)); ok {
		t.Error("a ticket works after its five minutes")
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", shared.TicketPrefix)); ok {
		t.Error("no ticket is a ticket")
	}
	// One more than a user may hold ends their oldest, nobody else's; those
	// that ran out are forgotten.
	theirs := wk.Shared.NewUploadTicket(shared.UploadTicket{Handed: by, User: access.AsUser("bob"), Name: "bobs.png"})
	var mine []string
	for range shared.TicketsPerUser + 1 {
		*at = at.Add(time.Second)
		mine = append(mine, wk.Shared.NewUploadTicket(shared.UploadTicket{User: alice, Handed: by, Name: "c.png"}))
	}
	if len(wk.Shared.UploadTickets.ByHash) != shared.TicketsPerUser+1 {
		t.Errorf("%d tickets held", len(wk.Shared.UploadTickets.ByHash))
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", mine[0])); ok {
		t.Error("the oldest ticket outlived one too many")
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", mine[1])); !ok {
		t.Error("a ticket within the limit is gone")
	}
	// bob isn't a user of this wiki: his ticket is none.
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", theirs)); ok {
		t.Error("a ticket of a user who is no more works")
	}
}

// A ticket is spent only through the way in it records, as that way in
// is now: none recorded is none; a connection is its own user's only; a
// user's token is theirs alone, and no ticket spends as no user ("").
func TestUploadTicketsWayIn(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	s := wk.Store.Settings()
	s.Users = map[string]*wiki.User{"alice": {Name: "alice", MCPToken: people.HashToken("hers")}, "bob": {Name: "bob"}}
	_, bobs, err := wk.Access.NewGrant("bob", "Claude", "", "claude.ai", access.Less{}, func(string) bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	spend := func(u shared.UploadTicket) bool {
		r := httptest.NewRequest("POST", "/api/upload", nil)
		r.Header.Set("Authorization", "Bearer "+wk.Shared.NewUploadTicket(u))
		_, ok := web(wk).takeUploadTicket(r)
		return ok
	}
	alice := access.AsUser("alice")
	if spend(shared.UploadTicket{User: alice}) {
		t.Error("a ticket that records no way in spends")
	}
	if spend(shared.UploadTicket{User: alice, Handed: shared.Handed{Grant: bobs}}) {
		t.Error("a ticket of alice's spends through bob's connection")
	}
	if !spend(shared.UploadTicket{User: access.AsUser("bob"), Handed: shared.Handed{Grant: bobs}}) {
		t.Error("bob's connection's ticket doesn't spend")
	}
	if spend(shared.UploadTicket{User: access.AsUser("bob"), Handed: shared.Handed{Token: s.Users["alice"].MCPToken}}) {
		t.Error("a ticket of bob's spends through alice's token")
	}
	hers := shared.UploadTicket{User: alice, Handed: shared.Handed{Token: s.Users["alice"].MCPToken}}
	if !spend(hers) {
		t.Error("alice's token's ticket doesn't spend")
	}
	if spend(shared.UploadTicket{Handed: shared.Handed{Token: s.Users["alice"].MCPToken}}) {
		t.Error("a ticket of no user spends through alice's token")
	}
	s.Users["alice"].Disabled = true
	if spend(hers) {
		t.Error("alice's token's ticket spends once she is disabled")
	}
	s.Users["alice"].Disabled = false
	s.Users = nil
	if spend(hers) {
		t.Error("alice's ticket spends once the wiki has no users")
	}
}

// A list made by an assistant in a space that is being ended waits for the
// end (the page lock, as the route that makes a list does) and is refused after
// it: no list goes into an ended space.
func TestCreateTaskListWaitsForTheEndOfItsSpace(t *testing.T) {
	wk := gardenWiki(t)
	var err error
	endsDuring(t, wk, func() int {
		args := jsonobj.Obj{"name": json.RawMessage(`"seeds"`), "space": json.RawMessage(`"garden"`)}
		_, err = web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "create_task_list", args)
		return 0
	})
	if err == nil || len(wk.Access.TaskFiles.ReadLists(taskmodel.SpaceOwner("garden")).Lists) > 0 {
		t.Errorf("the list went into the ended space: %v", err)
	}
}

// A tool whose table entry says it writes pages (Writes) but is entered
// without Write or Look, or is entered with either but says it writes no
// pages, or with both, is refused, never run: the page lock's value goes
// with those alone.
// Not parallel: it changes the tool table while it runs.
func TestAToolWhoseWriteAndWritesDisagreeIsRefused(t *testing.T) {
	wk := wikitest.New(t, nil)
	was := mcp.ToolTable["write_page"]
	t.Cleanup(func() { mcp.ToolTable["write_page"] = was })
	ran := false
	row := was
	row.Writes = mcp.ToolWritesNothing
	row.Write = func(*mcp.Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error) {
		ran = true
		return "", nil
	}
	mcp.ToolTable["write_page"] = row
	_, err := web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "write_page", jsonobj.Obj{})
	if ran || err == nil {
		t.Errorf("a Write tool that says it writes no pages ran: %v, %v", ran, err)
	}
	ran, row = false, was
	row.Write = nil
	row.Run = func(*mcp.Tools, jsonobj.Obj, string, asker.Asker) (string, error) {
		ran = true
		return "", nil
	}
	mcp.ToolTable["write_page"] = row
	_, err = web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "write_page", jsonobj.Obj{})
	if ran || err == nil {
		t.Errorf("a tool that writes pages without Write ran: %v, %v", ran, err)
	}
	// A Look, which goes with the lock for its write alone: the same.
	look := func(*mcp.Tools, jsonobj.Obj, string, asker.Asker) (string, func(shared.PagesHeld, asker.Asker) (string, error), error) {
		ran = true
		return "", nil, nil
	}
	for what, change := range map[string]func(){
		"a Look that says it writes no pages": func() { row.Write, row.Look, row.Writes = nil, look, mcp.ToolWritesNothing },
		"a tool with Write and Look":          func() { row.Look = look },
	} {
		ran, row = false, was
		change()
		mcp.ToolTable["write_page"] = row
		_, err = web(wk).callMCPTool(withUser(httptest.NewRequest("POST", "/mcp", nil), "alice"), "write_page", jsonobj.Obj{})
		if ran || err == nil || !strings.Contains(err.Error(), "disagree") {
			t.Errorf("%s: ran %v, %v; want refused", what, ran, err)
		}
	}
}

// A request that has ended ends the search of a tool that matches a
// pattern: an error, nothing found and nothing written.
func TestAnEndedRequestEndsAToolsSearch(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/plan": "# Plan\n"})
	wikitest.WithUsers(t, wk, "alice")
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	before := wikitest.DoorsFiles(t, wk)
	for name, args := range map[string]string{
		"grep_wiki":        `{"pattern": "Plan"}`,
		"replace_in_pages": `{"find": "Plan", "replace": "New", "dry_run": false}`,
	} {
		read, ok := jsonobj.Parse([]byte(args))
		if !ok {
			t.Fatal(args)
		}
		r := httptest.NewRequest("POST", "/mcp", nil)
		if out, err := web(wk).callMCPTool(withUser(r.WithContext(ended), "alice"), name, read); err == nil {
			t.Errorf("%s: %v; want an error", name, out)
		}
	}
	if !maps.Equal(wikitest.DoorsFiles(t, wk), before) {
		t.Error("an ended request changed a file")
	}
}

// A connection that only reads is refused every tool that writes for its
// being so: at the door, before a tool looks at anything.
func TestAReadOnlyConnectionIsRefusedAtTheDoor(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, map[string]string{"main/plan": "# Plan\n"})
	wikitest.WithUsers(t, wk, "alice")
	r := withAsker(httptest.NewRequest("POST", "/mcp", nil), access.Less{ReadOnly: true}.Asker("alice"), "")
	before := wikitest.DoorsFiles(t, wk)
	for name, tool := range mcp.ToolTable {
		if tool.Writes == mcp.ToolWritesNothing {
			continue
		}
		args := jsonobj.Obj{"slug": json.RawMessage(`"no/page"`), "content": json.RawMessage(`"# New"`)}
		if _, err := web(wk).callMCPTool(r, name, args); err == nil || err.Error() != wiki.MsgReadOnlyConnection.With().String() {
			t.Errorf("%s: %v", name, err)
		}
	}
	if !maps.Equal(wikitest.DoorsFiles(t, wk), before) {
		t.Error("a refused write changed a file")
	}
}
