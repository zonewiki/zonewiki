package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/refusal"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// The MCP server (mcp.go, mcptools.go, mcpwrite.go, mcptasks.go): the
// protocol's handling, the limits long answers are cut at and the task
// tools' parts, which the API tests (tests/test_mcp.py) can't reach.

// toolsFor gives the test the assistants' tools of its wiki: what answers
// the MCP protocol for wk, whose methods are the tools (mcp.go).
func toolsFor(wk *wiki.Wiki) *Tools { return &Tools{wk: wk} }

// writeHeld: a tool that writes pages (ToolTable's Write) called by a test
// as the door calls it, under the page lock, with the lock's value.
func writeHeld(tl *Tools, write func(*Tools, shared.PagesHeld, jsonobj.Obj, string, asker.Asker) (string, error), args jsonobj.Obj, base string, user asker.Asker) (text string, err error) {
	tl.wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { text, err = write(tl, ph, args, base, user) })
	return text, err
}

// replyText: the reply to msg as JSON text ("null" for none).
func replyText(t *testing.T, wk *wiki.Wiki, msg string, call func(string, jsonobj.Obj) ([]ToolContent, error)) string {
	t.Helper()
	reply, err := toolsFor(wk).HandleMCP(json.RawMessage(msg), asker.Asker{}, call)
	if err != nil {
		t.Fatal(err)
	}
	return jsonobj.Text(reply)
}

// handle: the reply to msg, as JSON reads back (nil for none).
func handle(t *testing.T, wk *wiki.Wiki, msg string, call func(string, jsonobj.Obj) ([]ToolContent, error)) map[string]any {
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

func noTools(string, jsonobj.Obj) ([]ToolContent, error) { panic("not called") }

func TestMCPProtocol(t *testing.T) {
	wk := wikitest.New(t, nil)
	r := handle(t, wk, `{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "2025-06-18"}}`, noTools)
	instructions, _ := field(r, "result", "instructions").(string)
	if field(r, "result", "protocolVersion") != "2025-06-18" || field(r, "result", "serverInfo", "version") != store.Version ||
		!strings.Contains(instructions, "search_wiki") {
		t.Errorf("initialize: %s", jsonobj.Text(r))
	}
	r = handle(t, wk, `{"jsonrpc": "2.0", "id": 1, "method": "initialize", "params": {"protocolVersion": "1999-01-01"}}`, noTools)
	if field(r, "result", "protocolVersion") != ProtocolVersions[0] {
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
	fail := func(string, jsonobj.Obj) ([]ToolContent, error) { return nil, ToolErr("No page 'x'") }
	got := replyText(t, wk, `{"jsonrpc": "2.0", "id": "a", "method": "tools/call", "params": {"name": "read_page", "arguments": {"slug": "x"}}}`, fail)
	if got != `{"jsonrpc":"2.0","id":"a","result":{"content":[{"type":"text","text":"No page 'x'"}],"isError":true}}` {
		t.Errorf("a tool error: %s", got)
	}
}

// A tool that writes pages is entered with Write, which takes the page
// lock's value, and with no Run, so the door can't call it without the
// lock; every other tool has no Write.
func TestToolsThatWritePagesTakeTheLock(t *testing.T) {
	for name, row := range ToolTable {
		if pages := row.Writes == ToolWritesPages; pages != (row.Write != nil) || pages && (row.Run != nil || row.Content != nil) {
			t.Errorf("%s: Writes %d, Write set %v, Run set %v", name, row.Writes, row.Write != nil, row.Run != nil)
		}
	}
}

func TestMCPToolDefinitions(t *testing.T) {
	var names []string
	for _, tool := range mcpTools {
		name, _ := tool["name"].(string)
		names = append(names, name)
		row, ok := ToolTable[name]
		if !ok || row.Run == nil && row.Write == nil && row.Content == nil {
			t.Errorf("%s has no function", name)
		}
		// What the definition tells the client and what Zonewiki does with the
		// tool agree: a tool that isn't read-only says what it writes (so it
		// takes the page lock for pages, and a viewer doesn't get it).
		ann, _ := tool["annotations"].(map[string]any)
		readOnly, declared := ann["readOnlyHint"].(bool)
		if !declared {
			t.Errorf("%s: no readOnlyHint", name)
		}
		if readOnly != (row.Writes == ToolWritesNothing) {
			t.Errorf("%s: readOnlyHint %v, but ToolTable says it writes %d", name, readOnly, row.Writes)
		}
	}
	if len(names) != len(ToolTable) || names[0] != "search_wiki" || names[len(names)-1] != "tell" {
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
	// the browser, their assistant tells for them. From 39100 for the date
	// words in search_tasks' query (2026-12): the Tasks filter's by:, start:
	// and due:, at the assistant's door. From 39300 for read_file's page
	// (2026-12): a link relative to its page, as a page now has it.
	// From 39300 for upload_file's HTML files (2026-12): what a page shows
	// of one, which an assistant has to know before it writes the file.
	// tests/test_mcp.py caps what is served (the same list, compact).
	if len(mcpToolsJSON) > 39500 {
		t.Errorf("the definitions grew to %d bytes: every session loads them", len(mcpToolsJSON))
	}
}

func TestLongGuidesAreCut(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/wiki-guide": "# Wiki guide\n\n" + strings.Repeat("x", 100),
		"main/tickets/CLAUDE": "# Tickets\n\nOne folder per ticket.\n", "main/tickets/bug-1": "# Bug\n"})
	wikitest.Set(t, &guideChars, 20)
	if got := toolsFor(wk).instructionsWithGuide(asker.Asker{}); !strings.HasSuffix(got, "\n\n# Wiki guide\n\nxxxxxx\n\n[… cut here: read_page \"main/wiki-guide\" for the rest]") {
		t.Errorf("instructions: %q", got[len(got)-100:])
	}
	wikitest.Set(t, &folderGuideChars, 10)
	err := toolsFor(wk).checkGuides(jsonobj.Obj{}, []string{"main/tickets/bug-1"}, asker.Asker{})
	if err == nil || !strings.Contains(err.Error(), "# Tickets\n\n\n[… cut here: read_page \"main/tickets/CLAUDE\" for the rest]") {
		t.Errorf("refusal: %v", err)
	}
}

func TestToolListNamesGuidedFolders(t *testing.T) {
	wk := wikitest.New(t, nil)
	desc := func() string {
		for _, tool := range toolsFor(wk).toolList(asker.Asker{}) {
			if tool["name"] == "read_guides" {
				return tool["description"].(string)
			}
		}
		return ""
	}
	if strings.Contains(desc(), "Guides in this wiki") {
		t.Error("guides named without any")
	}
	wk = wikitest.New(t, map[string]string{"main/a/CLAUDE": "# A\n", "main/b/CLAUDE": "# B\n"})
	wikitest.Set(t, &guidedShown, 1)
	if d := desc(); !strings.HasSuffix(d, " Guides in this wiki:\n- main/a/: A\n- … and 1 more folders") {
		t.Errorf("description: %q", d)
	}
	// The main space's own guides are the whole wiki's, named so and first.
	wk = wikitest.New(t, map[string]string{"main/wiki-guide": "# Ours\n", "main/a/CLAUDE": "# A\n", "dev/CLAUDE": "# Dev\n"})
	wikitest.WithGroups(t, wk, nil, "alice:dev")
	wikitest.Set(t, &guidedShown, 3)
	for _, tool := range toolsFor(wk).toolList(access.AsUser("alice")) {
		if d, _ := tool["description"].(string); tool["name"] == "read_guides" && !strings.HasSuffix(d, " Guides in this wiki:\n- the whole wiki: Ours\n- dev/: Dev\n- main/a/: A") {
			t.Errorf("description: %q", d)
		}
	}
}

func TestLinkedFromIsCut(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/golf": "# Golf\n", "main/c": "[[golf]]\n", "main/d": "[[golf]]\n", "main/e": "[[golf]]\n"})
	wikitest.Set(t, &backlinksShown, 2)
	if got := toolsFor(wk).mcpPageLinks("main/golf", "# Golf\n", asker.Asker{}); !strings.HasSuffix(got, "Linked from (3): main/c, main/d, … and 1 more") {
		t.Errorf("got %q", got)
	}
}

// A pattern that backtracks for ages in Python (Python ran it in a process
// of its own, killed after a timeout) is linear in RE2.
func TestCatastrophicRegexIsFast(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/slow": "# Slow\n\n" + strings.Repeat("a", 5000) + "!\n"})
	start := time.Now()
	args, _ := jsonobj.Parse([]byte(`{"find": "(a+)+$", "replace": "x", "regex": true, "dry_run": false}`))
	out, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, args, "", asker.Asker{})
	if err != nil || out != `Nothing matches "(a+)+$" outside code.` || time.Since(start) > 2*time.Second {
		t.Errorf("%q %v in %v", out, err, time.Since(start))
	}
}

func TestReplacementTemplates(t *testing.T) {
	re := regexp.MustCompile(`BUG-(\d+)(?P<rest>x)?`)
	m := re.FindStringSubmatchIndex("BUG-12")
	for tmpl, want := range map[string]string{
		`[[bug-\1]]`:      "[[bug-12]]",
		`\g<1>\g<0>`:      "12BUG-12",
		`\g<01>0`:         "120",
		`<\g<rest>>`:      "<>", // a group that didn't take part
		`a\nb\\c\-d`:      "a\nb\\c\\-d",
		`\t|\r|\\1|\é\>`:  "\t|\r|\\1|\\é\\>",
		`$1 $5 ${x} $$ $`: "$1 $5 ${x} $$ $", // a $ is no group
		`\$1 \\$1 $\1`:    `\$1 \$1 $12`,
	} {
		got, err := goTemplate(tmpl, re)
		if err != nil {
			t.Errorf("%s: %v", tmpl, err)
		} else if got := string(re.ExpandString(nil, got, "BUG-12", m)); got != want {
			t.Errorf("%s: got %q, want %q", tmpl, got, want)
		}
	}
	for _, bad := range []string{`\3`, `\10`, `\101`, `\0`, `\q`, `\a`, `\g<nope>`, `\g<>`, `\g<-1>`, `\g<3>`, `\g<1`, `\g`, `\`, `\q\1`} {
		if got, err := goTemplate(bad, re); err == nil {
			t.Errorf("%s: no error, but %q", bad, got)
		}
	}
	if _, err := goTemplate(`\g<$x>`, re); err == nil || err.Error() != `find has no group "$x"` {
		t.Errorf("a group's name with a $: %v", err)
	}
	ten := regexp.MustCompile(strings.Repeat("()", 9) + "(B)")
	for tmpl, want := range map[string]string{`\10`: "B", `\109`: "B9", `\g<10>0`: "B0"} {
		got, err := goTemplate(tmpl, ten)
		if err != nil || ten.ReplaceAllString("B", got) != want {
			t.Errorf("ten groups, %s: %q, %v, want %q", tmpl, got, err, want)
		}
	}
	if got, err := goTemplate(`\100`, ten); err == nil {
		t.Errorf("ten groups, \\100: no error, but %q", got)
	}
}

// A replacement's $ reaches the page as it is written, with regex and
// without; a bad one is refused.
func TestReplaceKeepsADollar(t *testing.T) {
	for _, regex := range []string{"false", "true"} {
		wk := wikitest.New(t, map[string]string{"main/d": "# D\n\ncost: PRICE\n"})
		args, _ := jsonobj.Parse([]byte(`{"find": "PRICE", "replace": "$5 ${x} $1 $0", "dry_run": false, "regex": ` + regex + `}`))
		if out, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, args, "", asker.Asker{}); err != nil {
			t.Fatalf("regex %s: %q, %v", regex, out, err)
		}
		content, _, err := wk.Access.PageStore().Read(context.Background(), "main/d")
		if want := "# D\n\ncost: $5 ${x} $1 $0\n"; err != nil || content != want {
			t.Errorf("regex %s: got %q, %v, want %q", regex, content, err, want)
		}
	}
	wk := wikitest.New(t, map[string]string{"main/d": "# D\n\ncost: PRICE\n"})
	args, _ := jsonobj.Parse([]byte(`{"find": "PRICE", "replace": "\\a", "regex": true}`))
	if out, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, args, "", asker.Asker{}); err == nil || !strings.HasPrefix(err.Error(), `replace: bad escape \a (`) {
		t.Errorf("a bad escape: %q, %v", out, err)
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
	if got := goPattern(`a\Z\d\\Z`); got != `a\z\d\\Z` {
		t.Errorf("goPattern: %q", got)
	}
}

// Answers names the methods HandleMCP answers, no more and no fewer: a
// later version's probe of one it doesn't is refused by it (laterVersion).
func TestAnswersIsWhatHandleMCPAnswers(t *testing.T) {
	wk := wikitest.New(t, nil)
	call := func(string, jsonobj.Obj) ([]ToolContent, error) { return TextContent("ok"), nil }
	for _, method := range []string{"initialize", "ping", "tools/list", "tools/call", "server/discover",
		"resources/list", "prompts/list", "subscriptions/listen", "logging/setLevel", "completion/complete"} {
		msg := `{"jsonrpc":"2.0","id":1,"method":"` + method + `","params":{"name":"zone_help","arguments":{}}}`
		reply, err := toolsFor(wk).HandleMCP(json.RawMessage(msg), asker.Asker{}, call)
		if err != nil {
			t.Fatal(err)
		}
		notFound := reply.Error != nil && reply.Error.Code == -32601
		if notFound == Answers(method) {
			t.Errorf("%s: method not found %v, Answers %v", method, notFound, Answers(method))
		}
	}
}

// A write that failed part way (a WriteError, here NotCommitted) tells
// the assistant what it left, its Said, never what failed: git's or the
// store's text, which may name a folder on the server.
func TestHandleMCPWriteErrorSaysOnlySaid(t *testing.T) {
	wk := wikitest.New(t, nil)
	failed := errors.New("git commit in /srv/zonewiki/data/spaces/team failed")
	call := func(string, jsonobj.Obj) ([]ToolContent, error) { return nil, pagefiles.NotCommitted(failed) }
	msg := `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"zone_help","arguments":{}}}`
	got := replyText(t, wk, msg, call)
	if strings.Contains(got, "/srv/zonewiki") || !strings.Contains(got, "the change is written but not committed") ||
		!strings.Contains(got, `"isError":true`) {
		t.Errorf("reply: %s", got)
	}
}

// update_task's repeat arguments change only what they name: on a task
// that repeats every 2 weeks after completion, repeat_every alone keeps
// weekly and completion. Without a task (create_task) what isn't given
// is every 1 from the due date, and a repeat_from the tool doesn't know
// is refused.
func TestRepeatFieldsKeepWhatIsntGiven(t *testing.T) {
	task := &access.Task{Recurrence: &tasks.Recurrence{Type: "weekly", Interval: 2, From: "completion"}}
	data := jsonobj.Obj{}
	if err := repeatFields(jsonobj.Obj{"repeat_every": json.RawMessage(`3`)}, task, data); err != nil {
		t.Fatal(err)
	}
	if got := string(data["rec_type"]) + " " + string(data["rec_interval"]) + " " + string(data["rec_from"]); got != `"weekly" 3 "completion"` {
		t.Errorf("repeat_every on a weekly task: %s", got)
	}
	data = jsonobj.Obj{}
	if err := repeatFields(jsonobj.Obj{"repeat": json.RawMessage(`"daily"`)}, nil, data); err != nil {
		t.Fatal(err)
	}
	if got := string(data["rec_type"]) + " " + string(data["rec_interval"]) + " " + string(data["rec_from"]); got != `"daily" 1 "due"` {
		t.Errorf("repeat on a new task: %s", got)
	}
	err := repeatFields(jsonobj.Obj{"repeat": json.RawMessage(`"daily"`), "repeat_from": json.RawMessage(`"start"`)}, nil, jsonobj.Obj{})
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
	wk := wikitest.New(t, nil)
	user := asker.Asker{}
	s, err := toolsFor(wk).taskSearchAsked(jsonobj.Obj{"tag": json.RawMessage(`"#Work, home,"`), "status": json.RawMessage(`"updated"`)}, user)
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
		args jsonobj.Obj
		want string
	}{
		{jsonobj.Obj{"list": json.RawMessage(`"nosuch"`), "status": json.RawMessage(`"gone"`)}, "No list #nosuch (list_tags shows the lists)"},
		{jsonobj.Obj{"status": json.RawMessage(`"gone"`), "order": json.RawMessage(`"title"`)}, "status must be open, closed, all or updated"},
		{jsonobj.Obj{"order": json.RawMessage(`"title"`)}, "order must be deadline or manual"},
	} {
		if _, err := toolsFor(wk).taskSearchAsked(c.args, user); err == nil || err.Error() != c.want {
			t.Errorf("%v: %v, want %q", c.args, err, c.want)
		}
	}
}

// search_tasks' query takes the Tasks filter's date words, read on the
// wiki's today (what they match: TestFilterCases), beside words the search
// ranks by; one inside a "phrase" or after a - is the search's. A word
// that names no day is refused, saying which, rather than finding nothing.
func TestSearchTasksTakesDateWords(t *testing.T) {
	wk := wikitest.New(t, nil)
	day := func(n int) string { return wk.Tasks.Today().AddDate(0, 0, n).Format("2006-01-02") }
	var list string
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) { list = wikitest.TeamList(ph, t, wk, "") })
	task := func(title string, dates ...string) {
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			wikitest.NewTask(ph, t, wk, "", title, false, append(dates, "list", list)...)
		})
	}
	task("alpha overdue", "due_date", day(-2))
	task("bravo today", "due_date", day(0))
	task("charlie starts", "start_date", day(1))
	task("delta later", "due_date", day(5), "start_date", day(3))
	task("echo undated by:tomorrow")
	all := []string{"alpha", "bravo", "charlie", "delta", "echo"}
	tl, user := toolsFor(wk), access.AsUser("")
	for _, c := range []struct{ query, want string }{
		{"by:tomorrow", "alpha bravo charlie"},
		{"due:none", "charlie echo"},
		{"by:tomorrow bravo", "bravo"},
		{`"undated by:tomorrow"`, "echo"},
		{"-due:x by:+5", "alpha bravo charlie delta"},
	} {
		args := jsonobj.Obj{}
		args["query"], _ = json.Marshal(c.query)
		got, err := tl.searchTasks(args, "", user)
		if err != nil {
			t.Fatalf("%s: %v", c.query, err)
		}
		for _, w := range all {
			if strings.Contains(got, w) != strings.Contains(" "+c.want+" ", " "+w+" ") {
				t.Errorf("%s: %s, want %s", c.query, got, c.want)
				break
			}
		}
	}
	for _, q := range []string{"due:xyz", "bravo by:"} {
		args := jsonobj.Obj{}
		args["query"], _ = json.Marshal(q)
		word := strings.Fields(q)[len(strings.Fields(q))-1]
		if _, err := tl.searchTasks(args, "", user); err == nil || !strings.HasPrefix(err.Error(), word+" names no day: a day is today") {
			t.Errorf("%s: %v", q, err)
		}
	}
}

// What the MCP tools take for a section: the parser's headings too.
func TestSectionLinesGoByTheParser(t *testing.T) {
	wk := wiki.NewWiki()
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

// replace_in_pages without a replace, or with a null one, deletes nothing:
// only one given as "" takes the matches out.
func TestReplaceInPagesRefusesAMissingReplace(t *testing.T) {
	const before = "# A\n\nBUG-1\n"
	for _, c := range []struct{ replace, want string }{
		{``, before}, {`"replace": null, `, before}, {`"replace": "", `, "# A\n\n-1\n"},
	} {
		wk := wikitest.New(t, map[string]string{"main/a": before})
		args, _ := jsonobj.Parse([]byte(`{"find": "BUG", ` + c.replace + `"dry_run": false}`))
		_, err := writeHeld(toolsFor(wk), (*Tools).replaceInPages, args, "", asker.Asker{})
		if refused := err != nil && strings.Contains(err.Error(), "replace is missing"); refused != (c.want == before) {
			t.Errorf("%q: %v", c.replace, err)
		}
		if got, _, _ := wk.Access.PageStore().Read(context.Background(), "main/a"); got != c.want {
			t.Errorf("%q: main/a holds %q, want %q", c.replace, got, c.want)
		}
	}
}

// A page edited by hand after replace_in_pages read it (its text made
// from that read) is not overwritten: the write, one commit of all the
// pages, is refused as that page changed meanwhile, and none is written.
func TestReplaceInPagesRefusesAPageChangedSinceItsRead(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nBUG-1\n", "main/b": "# B\n\nBUG-2\n"})
	args, _ := jsonobj.Parse([]byte(`{"find": "BUG", "replace": "ISSUE", "dry_run": false}`))
	tl := toolsFor(wk)
	spec, err := tl.replaceArgs(args, asker.Asker{})
	if err != nil {
		t.Fatal(err)
	}
	hits, _, err := spec.hits(wk, asker.Asker{})
	if err != nil || len(hits) != 2 || hits[1].Slug != "main/b" {
		t.Fatalf("hits %v %v", hits, err)
	}
	byHand := "# B\n\nBUG-2, typed by hand meanwhile.\n"
	wikitest.ByHand(t, wk, "main/b.md", &byHand)
	wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
		_, err = wk.Pages.ReplacePagesOp(ph, asker.Asker{}, replaceWrites(hits), "Replace", "pages before replacing")
	})
	if r, ok := refusal.RefusalOf(err); !ok || r.Kind != refusal.RefusedConflict || !strings.Contains(err.Error(), "“main/b” was changed meanwhile. Read it again and call again.") {
		t.Errorf("%v: want b refused as changed meanwhile, the assistant told to call again", err)
	}
	for slug, want := range map[string]string{"main/a": "# A\n\nBUG-1\n", "main/b": byHand} {
		if got, _, _ := wk.Access.PageStore().Read(context.Background(), slug); got != want {
			t.Errorf("%s holds %q, want %q", slug, got, want)
		}
	}
}
