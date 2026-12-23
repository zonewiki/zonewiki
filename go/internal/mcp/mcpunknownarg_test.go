package mcp

import (
	"encoding/json"
	"strings"
	"testing"
	"zonewiki/internal/asker"
	"zonewiki/internal/jsonobj"
	"zonewiki/internal/shared"
	"zonewiki/internal/wiki/wikitest"
)

// unknownArgCall: the text and isError a call of tool with args answers,
// and whether the tool ran.
func unknownArgCall(t *testing.T, tool string, args map[string]any) (text string, isError, ran bool) {
	t.Helper()
	msg, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": args}})
	if err != nil {
		t.Fatal(err)
	}
	reply := handle(t, wikitest.New(t, nil), string(msg), func(string, jsonobj.Obj) ([]ToolContent, error) {
		ran = true
		return TextContent("ran"), nil
	})
	b, _ := json.Marshal(reply["result"])
	var res struct {
		Content []struct{ Text string }
		IsError bool
	}
	if err := json.Unmarshal(b, &res); err != nil || len(res.Content) != 1 {
		t.Fatalf("%s answers %s, %v", tool, b, err)
	}
	return res.Content[0].Text, res.IsError, ran
}

// Every tool that writes refuses an argument its definition doesn't have,
// naming it, before it runs; one that only reads, an argument beginning
// with "_" (a client's own, as _meta) and one given as null pass.
func TestAWritingToolRefusesAnArgumentItDoesntHave(t *testing.T) {
	for name, tool := range ToolTable {
		text, refused, ran := unknownArgCall(t, name, map[string]any{"nonesuch": "x"})
		if writes := tool.Writes != ToolWritesNothing; refused != writes || ran == writes || strings.Contains(text, "nonesuch") != writes {
			t.Errorf("%s: %s (ran %v), want it refused by name: %v", name, text, ran, writes)
		}
	}
	if text, refused, ran := unknownArgCall(t, "upload_file", map[string]any{"filename": "a.txt", "text": "x", "task": "1"}); !refused || ran ||
		!strings.Contains(text, "upload_file has no argument task") || !strings.Contains(text, "content_base64") {
		t.Errorf("upload_file with task: %s, want it named and what the tool takes", text)
	}
	for _, args := range []map[string]any{{"_meta": map[string]any{"progressToken": 1}}, {"task": nil}, {"filename": "a.txt", "text": "x"}} {
		if text, refused, ran := unknownArgCall(t, "upload_file", args); refused || !ran {
			t.Errorf("upload_file with %v: %s, want it run", args, text)
		}
	}
	for name := range ToolTable { // what the server's own instructions ask for with every write
		if text, refused, ran := unknownArgCall(t, name, map[string]any{"guides": []string{"g"}, "summary": "why", "source": "a mail"}); refused || !ran {
			t.Errorf("%s with guides, summary and source: %s, want it run", name, text)
		}
	}
	for tool, args := range earlierArgs {
		for arg, words := range args {
			if text, refused, ran := unknownArgCall(t, tool, map[string]any{arg: "x"}); !refused || ran || !strings.Contains(text, words) {
				t.Errorf("%s with %s of an earlier tool list: %s, want %q", tool, arg, text, words)
			}
		}
	}
}

// A connection that only reads isn't told of a wrong argument's name first:
// the call goes on to the door that refuses it the tool (web's
// callMCPTool).
func TestAReadOnlyConnectionIsntToldOfAnArgumentsNameFirst(t *testing.T) {
	wk := wikitest.New(t, nil)
	wikitest.WithUsers(t, wk, "alice")
	for _, reads := range []bool{true, false} {
		ran := false
		_, err := toolsFor(wk).HandleMCP(json.RawMessage(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"write_page","arguments":{"text":"x"}}}`),
			asker.Asker{Name: "alice", ReadOnly: reads}, func(string, jsonobj.Obj) ([]ToolContent, error) {
				ran = true
				return nil, ToolErr("only reads")
			})
		if err != nil || ran != reads {
			t.Errorf("only reading %v: the call went on %v, %v", reads, ran, err)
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
		wk.Shared.WithPagesLocked(func(ph shared.PagesHeld) {
			if got, err := toolsFor(wk).replaceInPages(ph, args, "", c.user); err != nil || got != c.want {
				t.Errorf("%+v: %q, %v; want %q", c.user, got, err, c.want)
			}
		})
	}
}
