package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/wiki/wikitest"
)

// Every tool that writes refuses an argument its definition doesn't have,
// naming it; one that only reads, an argument beginning with "_" (a client's
// own, as _meta) and one given as null pass. That the door asks before the
// tool runs: web's TestABatchsNextCallIsAskedUnderTheSettingsOfThen.
func TestAWritingToolRefusesAnArgumentItDoesntHave(t *testing.T) {
	refusedOf := func(tool, args string) string {
		t.Helper()
		given, ok := jsonobj.Parse(json.RawMessage(args))
		if !ok {
			t.Fatalf("no object: %s", args)
		}
		if err := UnknownArgs(tool, given); err != nil {
			return err.Error()
		}
		return ""
	}
	for name, tool := range ToolTable {
		text := refusedOf(name, `{"nonesuch": "x"}`)
		if writes := tool.Writes != ToolWritesNothing; strings.Contains(text, "nonesuch") != writes || (text != "") != writes {
			t.Errorf("%s: %q, want it refused by name: %v", name, text, writes)
		}
		// What the server's own instructions ask for with every write.
		if text := refusedOf(name, `{"guides": ["g"], "summary": "why", "source": "a mail"}`); text != "" {
			t.Errorf("%s with guides, summary and source: %s, want it run", name, text)
		}
	}
	if text := refusedOf("upload_file", `{"filename": "a.txt", "text": "x", "task": "1"}`); !strings.Contains(text, "upload_file has no argument task") || !strings.Contains(text, "content_base64") {
		t.Errorf("upload_file with task: %q, want it named and what the tool takes", text)
	}
	for _, args := range []string{`{"_meta": {"progressToken": 1}}`, `{"task": null}`, `{"filename": "a.txt", "text": "x"}`} {
		if text := refusedOf("upload_file", args); text != "" {
			t.Errorf("upload_file with %s: %s, want it run", args, text)
		}
	}
}

// replace_in_pages that finds nothing says "in pages you may change" where
// its user reads a page there they can't change, and only there.
func TestReplaceFindsNothingInPagesTheUserMayChange(t *testing.T) {
	wk := wikitest.New(t, map[string]string{"main/a": "# A\n\nword\n"})
	wikitest.WithUsers(t, wk, "alice")
	for _, c := range []struct {
		user       asker.Asker
		find, want string
	}{
		{asker.Asker{Name: "alice", ReadOnly: true}, "word", `Nothing matches "word" outside code in pages you may change.`},
		{asker.Asker{Name: "alice"}, "other", `Nothing matches "other" outside code.`},
	} {
		args := jsonobj.Obj{}
		args.Set("find", c.find)
		args.Set("replace", "new")
		if got, err := replaceNow(toolsFor(wk), args, "", c.user); err != nil || got != c.want {
			t.Errorf("%+v: %q, %v; want %q", c.user, got, err, c.want)
		}
	}
}
