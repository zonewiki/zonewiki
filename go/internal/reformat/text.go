// The format's rewrite of a page's or a task's text for the new layout
// (design-6c section 3): the stage's hook, filled by 6c2.

package reformat

// TextReport: what Text did to a text: how many links it rewrote, and
// the links it left as written (unresolved, or to an orphan).
type TextReport struct {
	Rewritten int
	Left      []string
}

// Text: the text of the file at oldRel (a page, a task's file) as the
// new layout needs it, its links rewritten by the plan pl. The stage's
// hook (6c3a calls it); its rewrite is 6c2's. Until then the text as it
// is.
func Text(pl *Plan, oldRel, text string) (string, TextReport) {
	return text, TextReport{}
}
