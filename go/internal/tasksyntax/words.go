// Words of the task syntax: a task's short title, a name list as a
// text's value, a text cut to a length.

package tasksyntax

import (
	"unicode/utf8"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/taskmodel"
)

// ShortTitle: a task's title, plain and short ("" for none): how Changes
// and an undo name it.
func ShortTitle(t *taskmodel.Task) string { return CutRunes(mdtext.PlainTaskTitle(t.Title), 80, "…") }

// NameList: names in a row (anna, bo), or a single name, as the value of a
// text's %s where another value of the same %s is a said: what names say
// is themselves, in any language. String gives them as they are
// (fmt.Stringer).
type NameList string

func (n NameList) String() string { return string(n) }

// CutRunes: s to its first n characters, with tail when it was longer.
func CutRunes(s string, n int, tail string) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + tail
}
