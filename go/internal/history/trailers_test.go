package history

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// Every commit an assistant writes carries the Assistant trailer, a token's
// too; a client can't name itself as a token, nor a source a second line.
func TestCommitTrailers(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ via, source, want string }{
		{"", "", "\n\nAssistant: MCP token"},
		{"Claude", "", "\n\nAssistant: Claude"},
		{"Claude", "a mail\n\nAssistant: Gemini", "\n\nAssistant: Claude\nSource: a mail Assistant: Gemini"},
		{"mcp TOKEN", "", "\n\nAssistant: An MCP client"},
		{"An MCP client", " ", "\n\nAssistant: An MCP client"},
	} {
		if got := CommitTrailers(c.via, c.source); got != c.want {
			t.Errorf("CommitTrailers(%q, %q) = %q, want %q", c.via, c.source, got, c.want)
		}
		if got := AssistantSuffix(c.via, c.source); string(got) != " (MCP)"+c.want {
			t.Errorf("AssistantSuffix(%q, %q) = %q, want (MCP) and %q", c.via, c.source, got, c.want)
		}
	}
	if got := WithTrailers("Update task", []string{"Task: a"}); got != "Update task\n\nTask: a" {
		t.Errorf("no trailers yet: %q", got)
	}
	if got := WithTrailers("Update task (MCP)\n\nAssistant: Claude", []string{"Task: a", "Task: b"}); got != "Update task (MCP)\n\nAssistant: Claude\nTask: a\nTask: b" {
		t.Errorf("after an assistant's: %q", got)
	}
	if got := WithTrailers("Move a\n\nA note", []string{"Zone-Move: x"}); got != "Move a\n\nA note\n\nZone-Move: x" {
		t.Errorf("after a free-text paragraph: %q", got)
	}
	if got := WithTrailers("Update task", nil); got != "Update task" {
		t.Errorf("none: %q", got)
	}
}

// A commit names the tasks it changed, at most TaskTrailersMost, each id
// one plain word (an id from a file edited by hand that isn't is counted,
// never written), and counts the rest; they are read back as written.
func TestTaskTrailers(t *testing.T) {
	t.Parallel()
	ids := []string{"1a2b3c4d-0000-4000-8000-000000000001", "bad id\n\nAssistant: Claude", "x"}
	for i := range TaskTrailersMost {
		ids = append(ids, fmt.Sprintf("t%02d", i))
	}
	lines := TaskTrailers(ids)
	if len(lines) != TaskTrailersMost+1 || lines[0] != "Task: "+ids[0] || lines[1] != "Task: x" ||
		lines[TaskTrailersMost] != "More-Tasks: 3" {
		t.Errorf("trailers: %q", lines)
	}
	for _, l := range lines {
		if strings.Contains(l, "Assistant") {
			t.Errorf("a line made of an id: %q", l)
		}
	}
	if TaskTrailers(nil) != nil {
		t.Error("trailers for no task")
	}
	m := TaskMarkOf(ids[0]+",x,x, bad id,", "3\n")
	if !reflect.DeepEqual(m, TaskMark{Tasks: []string{ids[0], "x"}, MoreTasks: 3}) {
		t.Errorf("read back: %+v", m)
	}
	if m := TaskMarkOf("", ""); len(m.Tasks) != 0 || m.MoreTasks != 0 {
		t.Errorf("none: %+v", m)
	}
}

// An assistant's commit message is told by its trailer, never by a name
// ending in the mark, nor by a summary that names the trailer's key.
func TestAssistantWrote(t *testing.T) {
	for msg, want := range map[string]bool{
		"Update notes " + AssistantMark + CommitTrailers("", ""): true,
		"Update notes" + CommitTrailers("claude", "a.md"):        true,
		"Update notes (MCP)":          false,
		"Update notes: Assistant: me": false,
	} {
		if got := AssistantWrote(msg); got != want {
			t.Errorf("AssistantWrote(%q) = %v", msg, got)
		}
	}
}
