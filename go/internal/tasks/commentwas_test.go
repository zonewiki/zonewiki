package tasks

import (
	"fmt"
	"testing"
	"zonewiki/internal/access"
)

// An edit that says the text it started from is refused where the comment
// says another by then, with nothing written; not where that is what it writes
// (sent again), nor for line ends and blanks around the text. One that says
// nothing is written, as a description's is. Who may not change it learns
// nothing of its text.
func TestACommentsEditSaysWhatItStartedFrom(t *testing.T) {
	for name, tc := range map[string]struct {
		who       access.Asker
		cid, was  string
		text, err string
	}{
		"the text it has":     {access.AsUser("bob"), "c2", "His", "New", "<nil>"},
		"as a form gives it":  {access.AsUser("bob"), "c2", " His\r\n", "New", "<nil>"},
		"another":             {access.AsUser("bob"), "c2", "Hi", "New", "Someone changed this comment while you were editing it. Copy what you wrote, close the dialog and open the task again."},
		"another, no one's":   {access.AsUser("alice"), "c3", "Older", "New", "Someone changed this comment while you were editing it. Copy what you wrote, close the dialog and open the task again."},
		"sent again":          {access.AsUser("bob"), "c2", "Older", "His", "<nil>"},
		"another's, by a try": {access.AsUser("alice"), "c2", "Older", "New", fmt.Sprint(errNotYourComment)},
	} {
		t.Run(name, func(t *testing.T) {
			cn := undoCommentWiki(t)
			before := commentsHeld(t, cn, sameIDWritten)
			_, err := cn.EditComment(tc.who, sameIDWritten, tc.cid, &Comment{Text: tc.was}, tc.text)
			if fmt.Sprint(err) != tc.err {
				t.Errorf("%v, want %s", err, tc.err)
			}
			if now := commentsHeld(t, cn, sameIDWritten); err != nil && now != before {
				t.Error("refused, and written:", now)
			}
		})
	}
	cn := undoCommentWiki(t)
	if _, err := cn.EditComment(access.AsUser("bob"), sameIDWritten, "c2", nil, "New"); err != nil {
		t.Error("without was:", err)
	}
}
