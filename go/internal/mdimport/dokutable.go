// A DokuWiki table as a markdown table (Tables, in A DokuWiki in
// docs/spec/editor.md): its rows' cells split where DokuWiki splits them,
// the first row the header when it is one, an alignment by spaces kept
// when a column agrees on it.

package mdimport

import (
	"strings"

	"zonewiki/internal/mdtext"
)

// dokuCell: a cell of a DokuWiki table's row.
type dokuCell struct {
	text   string // as written, its spaces trimmed
	header bool   // opened by "^"
	align  string // "right" or "center" by its spaces, "" left
	merged bool   // ":::" (a row span) or nothing at all (a column span)
}

// newCell: the cell raw, its text between two separators.
func newCell(raw string, header bool) dokuCell {
	text := strings.TrimSpace(raw)
	c := dokuCell{text: text, header: header, merged: raw == "" || text == ":::"}
	left := len(raw)-len(strings.TrimLeft(raw, " ")) >= 2
	right := len(raw)-len(strings.TrimRight(raw, " ")) >= 2
	switch {
	case left && right:
		c.align = "center"
	case left:
		c.align = "right"
	}
	return c
}

// splitRow: a table row's cells, split at "^" and "|" outside a link
// or a media reference ([[a|b]], {{a|b}}).
func splitRow(line string) []dokuCell {
	line = strings.TrimRight(line, " \t")
	var cells []dokuCell
	start, depth := 1, 0
	for i := 1; i <= len(line); i++ {
		if i < len(line) {
			switch two := line[i:min(i+2, len(line))]; {
			case two == "[[" || two == "{{":
				depth, i = depth+1, i+1
				continue
			case (two == "]]" || two == "}}") && depth > 0:
				depth, i = depth-1, i+1
				continue
			case depth > 0 || line[i] != '|' && line[i] != '^':
				continue
			}
		}
		raw := line[start:i]
		if i == len(line) && strings.TrimSpace(raw) == "" {
			break
		}
		cells = append(cells, newCell(raw, line[start-1] == '^'))
		start = i + 1
	}
	return cells
}

// table: the table from lines[i]. Its first row is the header when all
// its cells are "^" ones (a short one padded), else the header is empty (markdown has none
// without one); a header cell elsewhere is a bold cell, a merged one
// empty, both reported.
func (p *dokuPage) table(lines []string, i int, o *mdOut) int {
	var rows [][]dokuCell
	width := 0
	for ; i < len(lines); i++ {
		body := mdtext.LineBody(lines[i])
		if body == "" || body[0] != '^' && body[0] != '|' {
			break
		}
		rows = append(rows, splitRow(body))
		width = max(width, len(rows[len(rows)-1]))
	}
	head := "|" + strings.Repeat("  |", width)
	if headed(rows[0]) {
		head, rows = p.row(rows[0], width, true), rows[1:]
	}
	out := []string{head, alignRow(rows, width)}
	for _, r := range rows {
		out = append(out, p.row(r, len(r), false))
	}
	o.block(out...)
	return i
}

func headed(row []dokuCell) bool {
	for _, c := range row {
		if !c.header {
			return false
		}
	}
	return true
}

// row: cells as a markdown table's row of width cells (the header's of
// the table's width; a body row only its own: GFM fills a short one), the
// "|" the converter writes in them escaped (escapeText writes the text's
// as "&#124;").
func (p *dokuPage) row(cells []dokuCell, width int, head bool) string {
	out := make([]string, width)
	for j, c := range cells {
		text := strings.ReplaceAll(oneLine(p.inline(c.text)), "|", `\|`)
		switch {
		case c.merged:
			text = ""
			p.lost("`:::` or `||`", "a merged table cell, is an empty cell")
		case c.header && !head && text != "":
			text = "**" + text + "**"
			p.lost("`^`", "a header cell outside a table's first row, is a bold cell")
		}
		out[j] = text
	}
	return "| " + strings.Join(out, " | ") + " |"
}

// alignRow: the delimiter row of rows (those under the header), a
// column's alignment the one all its cells with text agree on, else none.
func alignRow(rows [][]dokuCell, width int) string {
	aligns := make([]*string, width) // a column's agreed alignment, nil before its first cell
	disagree := make([]bool, width)
	for _, r := range rows {
		for j, c := range r {
			switch {
			case c.merged || c.text == "":
			case aligns[j] == nil:
				aligns[j] = &r[j].align
			case *aligns[j] != c.align:
				disagree[j] = true
			}
		}
	}
	out := make([]string, width)
	for j := range out {
		out[j] = "---"
		if aligns[j] != nil && !disagree[j] {
			out[j] = map[string]string{"": "---", "right": "--:", "center": ":-:"}[*aligns[j]]
		}
	}
	return "|" + strings.Join(out, "|") + "|"
}
