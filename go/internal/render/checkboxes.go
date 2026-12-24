// Checkboxes as the parser finds them, so a tick goes to the box the page
// shows (TaskLineKeys, TaskOfView, ToggleNthCheckbox), and two texts are
// told apart by ticks alone (OnlyTicksApart).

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

// TaskLineKeys: a key per checkbox of a page or a task's notes, in rendered
// order, for the view that shows them (data-task-keys) and its ticks
// (mdtext.TaskLineKeys, TaskOfView). frontmatter and logf as taskItems.
func TaskLineKeys(content string, frontmatter bool, logf func(format string, args ...any)) []string {
	return mdtext.TaskLineKeys(content, taskItems(content, frontmatter, logf))
}

// TaskOfView: which of content's checkboxes a view's box is, by the key it
// had there (TaskLineKeys); -1 where none has it: the text changed since,
// and the box is gone or can't be told from another. frontmatter and logf
// as taskItems.
//
// To go one release after the first in which task notes send a key: idx,
// and key nil, a view open since before it sent one, whose box is the one
// at that place.
func TaskOfView(content string, idx int, key *string, frontmatter bool, logf func(format string, args ...any)) int {
	keys := TaskLineKeys(content, frontmatter, logf)
	if key == nil {
		if idx < len(keys) {
			return idx
		}
		return -1
	}
	return slices.Index(keys, *key)
}

// ToggleNthCheckbox ticks or unticks the Nth checkbox (0-based) the text
// renders, recording when it was done (at) and by whom (by, as
// mdtext.ToggleCheckbox). on: ticked or not, as it is to be (nil: the other
// of the two); a box that is so already changes nothing, nor does an index
// past the last. frontmatter and logf as taskItems.
func ToggleNthCheckbox(content string, idx int, on *bool, frontmatter bool, at time.Time, by string, logf func(format string, args ...any)) string {
	items := taskItems(content, frontmatter, logf)
	if idx >= len(items) {
		return content
	}
	it := items[idx]
	if on != nil && *on == (mdtext.SplitLines(content)[it.Index][it.Start:it.End] != " ") {
		return content
	}
	return mdtext.ToggleCheckbox(content, it, at, by)
}

// OnlyTicksApart: was and now, two texts of a page (frontmatter as
// taskItems), differ, and only by ticks: the same lines in the same
// order, each task item's line in now either as was has it or as ticks
// make it of was's (ToggleNthCheckbox, once or more, its stamp now's),
// every other line as it is. Equal texts are not ticks apart (nothing
// differs); a line holding two items is told apart by any change. logf
// as taskItems.
func OnlyTicksApart(was, now string, logf func(format string, args ...any)) bool {
	if was == now {
		return false
	}
	a, b := mdtext.SplitLines(was), mdtext.SplitLines(now)
	ia, ib := itemsByLine(was, logf), itemsByLine(now, logf)
	if len(a) != len(b) || len(ia) != len(ib) {
		return false
	}
	for i := range a {
		if a[i] == b[i] && len(ia[i]) == len(ib[i]) {
			continue
		}
		if len(ia[i]) != 1 || len(ib[i]) != 1 || ia[i][0].Start != ib[i][0].Start || !tickedInto(a[i], ia[i][0], b[i]) {
			return false
		}
	}
	return true
}

// itemsByLine: content's task items (taskItems, frontmatter on) by
// their line.
func itemsByLine(content string, logf func(format string, args ...any)) map[int][]mdtext.TaskLine {
	by := map[int][]mdtext.TaskLine{}
	for _, it := range taskItems(content, true, logf) {
		by[it.Index] = append(by[it.Index], it)
	}
	return by
}

// tickedInto: ticking the item it of the line was (one line), up to three
// times, makes now, each tick stamped with the time and the name now's
// done stamp says (none: a stamp now can't have).
func tickedInto(was string, it mdtext.TaskLine, now string) bool {
	at, by := time.Time{}, ""
	if m := mdtext.TaskMetaSrcRE.FindStringSubmatch(now); m != nil && m[2] != "" {
		at, _ = time.Parse("2006-01-02T15:04:05", m[2])
		by = m[3]
	} else if m := mdtext.TaskDoneOnlyRE.FindStringSubmatch(now); m != nil {
		at, _ = time.Parse("2006-01-02T15:04:05", m[1])
		by = m[2]
	}
	line := was
	for range 3 {
		line = mdtext.ToggleCheckbox(line, mdtext.TaskLine{Start: it.Start, End: it.End}, at, by)
		if line == now {
			return true
		}
	}
	return false
}
