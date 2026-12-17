// Checkboxes as the parser finds them, so a tick goes to the box the page
// shows (TaskLineKeys, ToggleNthCheckbox), and two texts are told apart
// by ticks alone (OnlyTicksApart).

package render

// A text's checkboxes as the markdown parser finds them, as sections.go
// finds headings: the Nth box a page (or a task's notes) shows is the Nth
// here by construction, so a tick and the page view's keys go to the box
// the reader sees. A "- [ ]" line the render shows no box for (in an HTML
// comment, raw HTML, indented code, a fence in a quote or a list) shifts no
// number. The editor's previews tick by the same marks
// (TaskMarkOffsets); only a card's count of subtasks counts by lines, in
// the browser (js/mdtext.js taskCheckboxOffsets).

import (
	"slices"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"

	"zonewiki/internal/mdtext"
)

// taskItems: content's checkboxes in rendered order, each as its line
// (mdtext.SplitLines) and the bytes of its mark there. frontmatter: a
// page's text, whose leading frontmatter is no markdown (its render leaves
// it out too); a task's notes have none. logf: where a box the parser has
// without its mark in the text is told (none should be).
func taskItems(content string, frontmatter bool, logf func(format string, args ...any)) []mdtext.TaskLine {
	if !strings.Contains(content, "[ ]") && !strings.Contains(content, "[x]") && !strings.Contains(content, "[X]") {
		return nil // no box, and no parse for it (a page view asks for its keys)
	}
	body := content
	if frontmatter {
		_, body = mdtext.ParseFrontmatter(content)
	}
	offset := len(content) - len(body)
	m := blockRenderers.Get().(*mdRenderer)
	defer blockRenderers.Put(m)
	m.transformer.env = &Env{}
	doc := m.md.Parser().Parse(text.NewReader([]byte(body)))
	m.transformer.env = nil
	var marks []int // in content
	_ = ast.Walk(doc, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if _, ok := n.(*checkbox); !entering || !ok {
			return ast.WalkContinue, nil
		}
		// The item's first line starts past its "[ ]" and the space after
		// it (taskTransformer).
		at := -1
		if lines := n.Parent().Lines(); lines.Len() > 0 {
			start := lines.At(0).Start
			if end := strings.LastIndexByte(body[:start], ']'); end >= 2 && body[end-2] == '[' &&
				strings.Trim(body[end+1:start], " \t") == "" {
				at = end - 1
			}
		}
		if at < 0 {
			logf("checkbox: no mark where the parser has one")
			return ast.WalkContinue, nil
		}
		marks = append(marks, offset+at)
		return ast.WalkContinue, nil
	})
	var items []mdtext.TaskLine
	start := 0
	for i, line := range mdtext.SplitLines(content) {
		for len(marks) > 0 && marks[0] < start+len(line) {
			items = append(items, mdtext.TaskLine{Index: i, Start: marks[0] - start, End: marks[0] - start + 1})
			marks = marks[1:]
		}
		start += len(line)
	}
	return items
}

// TaskMarkOffsets: where content's checkboxes' marks are, in rendered
// order, as the browser counts a text's characters (UTF-16 code units): an
// editor's preview ticks the Nth box it shows at the Nth of them
// (js/mdedit.js toggleCheckboxInTextarea, js/tasknotes.js). logf as
// taskItems.
func TaskMarkOffsets(content string, frontmatter bool, logf func(format string, args ...any)) []int {
	lines := mdtext.SplitLines(content)
	out := []int{}
	units, line := 0, 0 // the units before line
	for _, it := range taskItems(content, frontmatter, logf) {
		for ; line < it.Index; line++ {
			units += len(utf16.Encode([]rune(lines[line])))
		}
		out = append(out, units+len(utf16.Encode([]rune(lines[line][:it.Start]))))
	}
	return out
}

// TaskLineKeys: a key per checkbox of a page, in rendered order, for the
// page view (data-task-keys) and its ticks (mdtext.TaskLineKeys). logf as
// taskItems.
func TaskLineKeys(content string, logf func(format string, args ...any)) []string {
	return mdtext.TaskLineKeys(content, taskItems(content, true, logf))
}

// ToggleNthCheckbox ticks or unticks the Nth checkbox (0-based) the text
// renders, recording when it was done (at); an index past the last
// changes nothing. frontmatter and logf as taskItems.
func ToggleNthCheckbox(content string, idx int, frontmatter bool, at time.Time, logf func(format string, args ...any)) string {
	items := taskItems(content, frontmatter, logf)
	if idx >= len(items) {
		return content
	}
	return mdtext.ToggleCheckbox(content, items[idx], at)
}

// OnlyTicksApart: was and now, two texts of a page (frontmatter as
// taskItems), differ, and only by ticks: the same lines in the same
// order, their task items alike but for the checkbox's mark and the
// tick's stamps (mdtext.TaskLineBody), everything else as it is. Equal
// texts are not ticks apart (nothing differs). logf as taskItems.
func OnlyTicksApart(was, now string, logf func(format string, args ...any)) bool {
	if was == now {
		return false
	}
	return slices.Equal(ticklessLines(was, logf), ticklessLines(now, logf))
}

// ticklessLines: content's lines (mdtext.SplitLines), each task item's
// as mdtext.TaskLineBody has it and its line end, marked as one (no
// other line looks like it). Two items on one line: each body blanks its
// own mark alone, so a tick of either tells the lines apart.
func ticklessLines(content string, logf func(format string, args ...any)) []string {
	lines := mdtext.SplitLines(content)
	out := slices.Clone(lines)
	for _, it := range taskItems(content, true, logf) {
		line := lines[it.Index]
		out[it.Index] = "\x00" + mdtext.TaskLineBody(line, it) + line[len(strings.TrimRight(line, "\n")):]
	}
	return out
}
