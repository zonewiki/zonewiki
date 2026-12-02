package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
)

// The MCP server (mcp.go, mcptools.go, mcpwrite.go, mcptasks.go): the
// protocol's handling, the limits long answers are cut at and the task
// tools' parts, which the API tests (tests/test_mcp.py) can't reach.

// set changes a variable for one test.
func set[T any](t *testing.T, v *T, to T) {
	old := *v
	*v = to
	t.Cleanup(func() { *v = old })
}

// replyText: the reply to msg as JSON text ("null" for none).
func replyText(t *testing.T, wk *Wiki, msg string, call func(string, JSONObj) ([]toolContent, error)) string {
	t.Helper()
	reply, err := toolsFor(wk).handleMCP(json.RawMessage(msg), Asker{}, call)
	if err != nil {
		t.Fatal(err)
	}
	return jsonobj.Text(reply)
}

// handle: the reply to msg, as JSON reads back (nil for none).
func handle(t *testing.T, wk *Wiki, msg string, call func(string, JSONObj) ([]toolContent, error)) map[string]any {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal([]byte(replyText(t, wk, msg, call)), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

// field: a member of nested objects, by path.
func field(v any, path ...string) any {
	for _, k := range path {
		m, _ := v.(map[string]any)
		v = m[k]
	}
	return v
}

func noTools(string, JSONObj) ([]toolContent, error) { panic("not called") }

func TestMCPProtocol(t *testing.T) {
	wk := testWiki(t, nil)
	r := handle(t, wk, `{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18"}}`, noTools)
	instructions, _ := field(r, "result", "instructions").(string)
	if field(r, "result", "protocolVersion") != "2025-06-18" || field(r, "result", "serverInfo", "version") != Version ||
		!strings.Contains(instructions, "search_wiki") {
		t.Errorf("initialize: %s", jsonobj.Text(r))
	}
	r = handle(t, wk, `{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "1999-01-01"}}`, noTools)
	if field(r, "result", "protocolVersion") != protocolVersions[0] {
		t.Error("an unknown version doesn't get the newest")
	}
	for _, msg := range []string{`{"jsonrpc": "2.0", "method": "notifications/initialized"}`, `{"jsonrpc": "2.0", "id": 5, "result": {}}`} {
		if handle(t, wk, msg, noTools) != nil {
			t.Errorf("answered %s", msg)
		}
	}
	if got := replyText(t, wk, `{"jsonrpc": "2.0", "id": 2, "method": "ping"}`, noTools); got != `{"jsonrpc":"2.0","id":2,"result":{}}` {
		t.Errorf("ping: %s", got)
	}
	code := func(msg string) any { return field(handle(t, wk, msg, noTools), "error", "code") }
	for msg, want := range map[string]float64{
		`{"jsonrpc": "2.0", "id": 1, "method": "resources/list"}`: -32601,
		`{"id": 1, "method": "ping"}`:                             -32600,
		`[1]`:                                                     -32600,
		`{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "delete_everything"}}`:           -32602,
		`{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": {"name": "read_page", "arguments": [1]}}`: -32602,
	} {
		if c := code(msg); c != want {
			t.Errorf("%s: code %v", msg, c)
		}
	}
	fail := func(string, JSONObj) ([]toolContent, error) { return nil, toolErr("No page 'x'") }
	got := replyText(t, wk, `{"jsonrpc": "2.0", "id": "a", "method": "tools/call", "params": {"name": "read_page", "arguments": {"slug": "x"}}}`, fail)
	if got != `{"jsonrpc":"2.0","id":"a","result":{"content":[{"type":"text","text":"No page 'x'"}],"isError":true}}` {
		t.Errorf("a tool error: %s", got)
	}
}

func TestMCPToolDefinitions(t *testing.T) {
	var names []string
	for _, tool := range mcpTools {
		name, _ := tool["name"].(string)
		names = append(names, name)
		row, ok := mcpToolTable[name]
		if !ok || row.run == nil && row.content == nil {
			t.Errorf("%s has no function", name)
		}
		// What the definition tells the client and what Zonewiki does with the
		// tool agree: a tool that isn't read-only says what it writes (so it
		// takes PagesMu for pages, and a viewer doesn't get it).
		ann, _ := tool["annotations"].(map[string]any)
		readOnly, declared := ann["readOnlyHint"].(bool)
		if !declared {
			t.Errorf("%s: no readOnlyHint", name)
		}
		if readOnly != (row.writes == toolWritesNothing) {
			t.Errorf("%s: readOnlyHint %v, but mcpToolTable says it writes %d", name, readOnly, row.writes)
		}
	}
	if len(names) != len(mcpToolTable) || names[0] != "search_wiki" || names[len(names)-1] != "tell" {
		t.Errorf("tools: %q", names)
	}
	// Raised from 34000 for rename_page's narrow (2026-11): a move that takes
	// a page from readers wants its own yes; from 34200 for undo_changes
	// (2026-11): what the browser's Changes undoes an assistant undoes too.
	// From 35100 for source on the tools that write text (2026-11): where an
	// assistant's words are from, when not from its user. From 35800 for
	// a task's place in the manual order (2026-11): what a drop in a list
	// does, an assistant does too. From 36600 for history's assistant and
	// outside (2026-11): Changes' filters by connection and by text from
	// elsewhere, at both doors. From 36900 for the name Zonewiki (2026-11).
	// From 36950 for update_task's mine (2026-11): a place in the user's
	// own order of My tasks, which they rank in the browser.
	// From 37150 for watch_page and history's watched (2026-11): what a
	// person watches in the browser, their assistant watches for them.
	// From 38000 for is: and in: in search_wiki's and search_tasks' query
	// (2026-11): the search modal's filters by kind and place, at both doors.
	// From 38100 for tell (2026-11): what a person tells others of a page in
	// the browser, their assistant tells for them.
	// tests/test_mcp.py caps what is served (the same list, compact).
	if len(mcpToolsJSON) > 39100 {
		t.Errorf("the definitions grew to %d bytes: every session loads them", len(mcpToolsJSON))
	}
}

func TestLongGuidesAreCut(t *testing.T) {
	wk := testWiki(t, map[string]string{"wiki-guide": "# Wiki guide\n\n" + strings.Repeat("x", 100),
		"tickets/CLAUDE": "# Tickets\n\nOne folder per ticket.\n", "tickets/bug-1": "# Bug\n"})
	set(t, &guideChars, 20)
	if got := toolsFor(wk).instructionsWithGuide(Asker{}); !strings.HasSuffix(got, "\n\n# Wiki guide\n\nxxxxxx\n\n[… cut here: read_page \"wiki-guide\" for the rest]") {
		t.Errorf("instructions: %q", got[len(got)-100:])
	}
	set(t, &folderGuideChars, 10)
	err := toolsFor(wk).checkGuides(JSONObj{}, []string{"tickets/bug-1"}, Asker{})
	if err == nil || !strings.Contains(err.Error(), "# Tickets\n\n\n[… cut here: read_page \"tickets/CLAUDE\" for the rest]") {
		t.Errorf("refusal: %v", err)
	}
}

func TestToolListNamesGuidedFolders(t *testing.T) {
	wk := testWiki(t, nil)
	desc := func() string {
		for _, tool := range toolsFor(wk).toolList(Asker{}) {
			if tool["name"] == "read_guides" {
				return tool["description"].(string)
			}
		}
		return ""
	}
	if strings.Contains(desc(), "Guides in this wiki") {
		t.Error("guides named without any")
	}
	wk = testWiki(t, map[string]string{"a/CLAUDE": "# A\n", "b/CLAUDE": "# B\n"})
	set(t, &guidedShown, 1)
	if d := desc(); !strings.HasSuffix(d, " Guides in this wiki:\n- a/: A\n- … and 1 more folders") {
		t.Errorf("description: %q", d)
	}
}

func TestLinkedFromIsCut(t *testing.T) {
	wk := testWiki(t, map[string]string{"golf": "# Golf\n", "c": "[[golf]]\n", "d": "[[golf]]\n", "e": "[[golf]]\n"})
	set(t, &backlinksShown, 2)
	if got := toolsFor(wk).mcpPageLinks("golf", "# Golf\n", Asker{}); !strings.HasSuffix(got, "Linked from (3): c, d, … and 1 more") {
		t.Errorf("got %q", got)
	}
}

func TestQueryLogMovesAsideWhenFull(t *testing.T) {
	wk := testWiki(t, map[string]string{"golf": "# Golf\n\nMechaniker, Bremsen.\n"})
	wk.Settings().QueryLog = true
	set(t, &QueryLogMax, 10)
	for _, q := range []string{"git push", "Mechaniker", "Bremsen"} {
		wk.LogQuery(q, "", nil)
	}
	log, _ := os.ReadFile(wk.QueryLogPath())
	old, _ := os.ReadFile(filepath.Join(filepath.Dir(wk.QueryLogPath()), "queries.1.jsonl"))
	if strings.Count(string(log), "\n") != 1 || !strings.Contains(string(log), `"Bremsen"`) || !strings.Contains(string(old), `"Mechaniker"`) {
		t.Errorf("log %q, moved aside %q", log, old)
	}
}

// Zonewiki's own state that holds users' words is its owner's alone to read on
// the host, as the settings file is: the query log (every user's queries,
// and the private pages they found), a task archive's records (private
// tasks' titles), what a user has seen, the semantic cache's pages, who
// pasted a file for a task not made yet.
func TestStateWithUsersWordsIsOwnerOnly(t *testing.T) {
	wk := testWiki(t, map[string]string{"golf": "# Golf\n"})
	wk.Settings().QueryLog = true
	old := filepath.Join(filepath.Dir(wk.QueryLogPath()), "queries.jsonl")
	if err := os.MkdirAll(filepath.Dir(old), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}\n"), 0o644); err != nil { // a log from before
		t.Fatal(err)
	}
	wk.LogQuery("golf", "", nil)
	archive := filepath.Join(wk.Cfg.Data, "private/alice/_tasks/closed-2001-01.json")
	wk.SaveArchiveDocs(archive, "stamp", nil)
	seen := wk.SeenPath("alice")
	if err := os.MkdirAll(filepath.Dir(seen), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(seen, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wk.MarkSeen("alice", &Task{ID: "t1"})
	withUsers(t, wk, "alice")
	if !wk.ClaimUnsaved(AsUser("alice"), "0a1b2c3d-0000-4000-8000-00000000abcd") {
		t.Fatal("no claim")
	}
	for _, path := range []string{wk.QueryLogPath(), wk.ArchiveDocsPath(archive), seen, wk.StatePath("unsaved-files.json")} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm()&0o077 != 0 {
			t.Errorf("%s: %v %v", path, st.Mode(), err)
		}
	}
}

// A pattern that backtracks for ages in Python (Python ran it in a process
// of its own, killed after a timeout) is linear in RE2.
func TestCatastrophicRegexIsFast(t *testing.T) {
	wk := testWiki(t, map[string]string{"slow": "# Slow\n\n" + strings.Repeat("a", 5000) + "!\n"})
	start := time.Now()
	args, _ := jsonobj.Parse([]byte(`{"find": "(a+)+$", "replace": "x", "regex": true, "dry_run": false}`))
	out, err := toolsFor(wk).replaceInPages(args, "", Asker{})
	if err != nil || out != `Nothing matches "(a+)+$" outside code.` || time.Since(start) > 2*time.Second {
		t.Errorf("%q %v in %v", out, err, time.Since(start))
	}
}

func TestGrepTimeout(t *testing.T) {
	wk := testWiki(t, map[string]string{"a": "# A\n"})
	wk.Cfg.GitEnabled = true
	set(t, &GrepTimeout, time.Nanosecond)
	if _, err := wk.GrepPages(Asker{}, "(a+)+$", false); err == nil || !strings.Contains(err.Error(), "took longer than") {
		t.Errorf("err %v", err)
	}
}

// git grep is told folders as patterns: one whose name holds a wildcard is
// itself, and what is below Zonewiki's own folders (_…, .…) isn't searched.
func TestGrepFoldersAreThemselves(t *testing.T) {
	wk := testWiki(t, map[string]string{"top": "needle", "a[1]*?/x": "needle", "a1/x": "hay", "notes/_drafts/y": "needle",
		"notes/.old/z": "needle", "notes/n": "needle"})
	wk.Cfg.GitEnabled = true
	hits, err := wk.GrepPages(Asker{}, "needle", false)
	var slugs []string
	for _, h := range hits {
		slugs = append(slugs, h.Slug)
	}
	if sort.Strings(slugs); err != nil || strings.Join(slugs, " ") != "a[1]*?/x notes/n top" {
		t.Errorf("%v %v", slugs, err)
	}
}

func TestReplacementTemplates(t *testing.T) {
	re := regexp.MustCompile(`BUG-(\d+)(?P<rest>x)?`)
	m := re.FindStringSubmatchIndex("BUG-12")
	for tmpl, want := range map[string]string{
		`[[bug-\1]]`:    "[[bug-12]]",
		`\g<1>\g<0>`:    "12BUG-12",
		`<\g<rest>>`:    "<>", // a group that didn't take part
		`a\nb\\c\-d`:    "a\nb\\c\\-d",
		`\101`:          "A", // octal
		`\10`:           "",  // group 10: an error below
		`plain $1 text`: "plain $1 text",
	} {
		parts, err := parseTemplate(tmpl, re)
		if tmpl == `\10` {
			if err == nil {
				t.Error(`\10 isn't a group`)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tmpl, err)
			continue
		}
		if got := expand(parts, "BUG-12", m); got != want {
			t.Errorf("%s: got %q, want %q", tmpl, got, want)
		}
	}
	for _, bad := range []string{`\2`, `\q`, `\g<nope>`, `\g<1`, `\`} {
		if _, err := parseTemplate(bad, regexp.MustCompile(`(x)`)); err == nil {
			t.Errorf("%s: no error", bad)
		}
	}
}

func TestReplaceLinesLeavesCodeAlone(t *testing.T) {
	re := regexp.MustCompile(regexp.QuoteMeta("BUG"))
	lit := func(string, []int) (string, error) { return "ONE", nil }
	text := "BUG and `BUG`\n```\nBUG\n```\nlast BUG"
	got, changed, _ := replaceLines(text, re, lit, false)
	if got != "ONE and `BUG`\n```\nBUG\n```\nlast ONE" || len(changed) != 2 || changed[1].number != 5 {
		t.Errorf("got %q, %+v", got, changed)
	}
	if got, _, _ := replaceLines(text, re, lit, true); strings.Contains(got, "BUG") {
		t.Errorf("include code: %q", got)
	}
	if got := pyPattern(`a\Z\d`); got != `a\z\d` {
		t.Errorf("pyPattern: %q", got)
	}
}

// mcpKnows names the methods handleMCP answers, no more and no fewer: a
// later version's probe of one it doesn't is refused by it (laterVersion).
func TestMCPKnowsWhatItAnswers(t *testing.T) {
	wk := testWiki(t, nil)
	call := func(string, JSONObj) ([]toolContent, error) { return textContent("ok"), nil }
	for _, method := range []string{"initialize", "ping", "tools/list", "tools/call", "server/discover",
		"resources/list", "prompts/list", "subscriptions/listen", "logging/setLevel", "completion/complete"} {
		msg := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"name":"zone_help","arguments":{}}}`
		reply, err := toolsFor(wk).handleMCP(json.RawMessage(msg), Asker{}, call)
		if err != nil {
			t.Fatal(err)
		}
		notFound := reply.Error != nil && reply.Error.Code == -32601
		if notFound == mcpKnows(method) {
			t.Errorf("%s: method not found %v, mcpKnows %v", method, notFound, mcpKnows(method))
		}
	}
}

// An upload ticket (upload_file without content): one POST /api/upload
// within its five minutes, and no user's assistants hold more than
// TicketsPerUser at once.
func TestUploadTickets(t *testing.T) {
	wk := testWiki(t, nil)
	at := clock(t, wk, time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC))
	with := func(method, path, bearer string) *http.Request {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+bearer)
		return r
	}
	ticket := wk.NewUploadTicket(UploadTicket{Name: "a.png", Page: "plans"})
	if !strings.HasPrefix(ticket, TicketPrefix) {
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
	late := wk.NewUploadTicket(UploadTicket{Name: "b.png"})
	*at = at.Add(TicketLifetime)
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", late)); ok {
		t.Error("a ticket works after its five minutes")
	}
	if _, ok := web(wk).takeUploadTicket(with("POST", "/api/upload", TicketPrefix)); ok {
		t.Error("no ticket is a ticket")
	}
	// One more than a user may hold ends their oldest, nobody else's; those
	// that ran out are forgotten.
	theirs := wk.NewUploadTicket(UploadTicket{User: AsUser("bob"), Name: "bobs.png"})
	var mine []string
	for range TicketsPerUser + 1 {
		*at = at.Add(time.Second)
		mine = append(mine, wk.NewUploadTicket(UploadTicket{Name: "c.png"}))
	}
	if len(wk.UploadTickets.ByHash) != TicketsPerUser+1 {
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

// update_task's repeat arguments change only what they name: on a task
// that repeats every 2 weeks after completion, repeat_every alone keeps
// weekly and completion. Without a task (create_task) what isn't given
// is every 1 from the due date, and a repeat_from the tool doesn't know
// is refused.
func TestRepeatFieldsKeepWhatIsntGiven(t *testing.T) {
	task := &Task{Recurrence: &Recurrence{Type: "weekly", Interval: 2, From: "completion"}}
	data := JSONObj{}
	if err := repeatFields(JSONObj{"repeat_every": json.RawMessage(`3`)}, task, data); err != nil {
		t.Fatal(err)
	}
	if got := string(data["rec_type"]) + " " + string(data["rec_interval"]) + " " + string(data["rec_from"]); got != `"weekly" 3 "completion"` {
		t.Errorf("repeat_every on a weekly task: %s", got)
	}
	data = JSONObj{}
	if err := repeatFields(JSONObj{"repeat": json.RawMessage(`"daily"`)}, nil, data); err != nil {
		t.Fatal(err)
	}
	if got := string(data["rec_type"]) + " " + string(data["rec_interval"]) + " " + string(data["rec_from"]); got != `"daily" 1 "due"` {
		t.Errorf("repeat on a new task: %s", got)
	}
	err := repeatFields(JSONObj{"repeat": json.RawMessage(`"daily"`), "repeat_from": json.RawMessage(`"start"`)}, nil, JSONObj{})
	if err == nil || err.Error() != "repeat_from must be due or completion" {
		t.Errorf("an unknown repeat_from: %v", err)
	}
}

// search_tasks' arguments are read before any task is: tag takes several
// tags, with or without #, in any case; status updated is all the tasks
// with news; the order is the deadline's unless asked. With two wrong
// arguments the one checked first is the one reported: the list before
// the status, the status before the order.
func TestTaskSearchIsAskedBeforeItSearches(t *testing.T) {
	wk := testWiki(t, nil)
	user := Asker{}
	s, err := toolsFor(wk).taskSearchAsked(JSONObj{"tag": json.RawMessage(`"#Work, home,"`), "status": json.RawMessage(`"updated"`)}, user)
	if err != nil {
		t.Fatal(err)
	}
	if !s.want["work"] || !s.want["home"] || len(s.want) != 2 {
		t.Errorf("tags: %v", s.want)
	}
	if s.status != "all" || !s.updated || s.order != "deadline" || s.limit != 50 || s.scope != "" {
		t.Errorf("asked: status %q updated %v order %q limit %d scope %q", s.status, s.updated, s.order, s.limit, s.scope)
	}
	for _, c := range []struct {
		args JSONObj
		want string
	}{
		{JSONObj{"list": json.RawMessage(`"nosuch"`), "status": json.RawMessage(`"gone"`)}, "No list #nosuch (list_tags shows the lists)"},
		{JSONObj{"status": json.RawMessage(`"gone"`), "order": json.RawMessage(`"title"`)}, "status must be open, closed, all or updated"},
		{JSONObj{"order": json.RawMessage(`"title"`)}, "order must be deadline or manual"},
	} {
		if _, err := toolsFor(wk).taskSearchAsked(c.args, user); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
}

// What the MCP tools take for a section: the parser's headings too.
func TestSectionLinesGoByTheParser(t *testing.T) {
	wk := NewWiki()
	lines := func(s string) []string { return mdtext.SplitLines(s) }
	cases := []struct {
		name, text, heading string
		start, end          int
	}{
		{"a setext heading ends a section", "# P\n\n## A\n\na\n\nB\n---\n\nb\n", "A", 2, 6},
		{"a setext heading is one", "## A\n\nB title\n---\n\nb\n\n## C\n", "B title", 2, 7},
		{"not one in a comment", "## A\n\n<!--\n## hidden\n-->\n\nb\n\n## C\n", "A", 0, 8},
		{"not one in frontmatter", "---\n## note\ntags: a\n---\n\n## note\n\nreal\n", "note", 5, 8},
		{"after inline code at a line's start", "```x``` y\n\n## After\n\nb\n", "After", 2, 5},
		{"subsections belong to it", "## A\n\n### B\n\nb\n\n## C\n", "A", 0, 6},
		{"a page break in the text", "## A\n\nx\fy\n\n## B\n", "A", 0, 5},
	}
	for _, c := range cases {
		start, end, ok := toolsFor(wk).sectionLines(lines(c.text), c.heading)
		if !ok || start != c.start || end != c.end {
			t.Errorf("%s: %d-%d %v, want %d-%d", c.name, start, end, ok, c.start, c.end)
		}
	}
	if _, _, ok := toolsFor(wk).sectionLines(lines("<!--\n## hidden\n-->\n"), "hidden"); ok {
		t.Error("a ## in a comment is no heading")
	}
	got, ok := toolsFor(wk).appendAt("## A\n\na\n\n<!--\n## hidden\n-->\n\nb\n\n## C\n", "ADDED", "A")
	if !ok || got != "## A\n\na\n\n<!--\n## hidden\n-->\n\nb\n\nADDED\n\n## C\n" {
		t.Errorf("%v %q", ok, got)
	}
	if got := toolsFor(wk).noHeading("p", "---\n## no\n---\nT\n---\n\n## A ##\n", "x"); got != `p has no heading "x". Its headings: "T", "A".` {
		t.Error(got)
	}
}
