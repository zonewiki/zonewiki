// What a tag's rename that left some of what its user sees with the old tag
// tells them (the web's tag view and MCP's rename_task_tag both say it).
package pages

import "strings"

// TagRenamedInPartSaid: what a tag's rename tells its user of what it left:
// made in some stores only (inPart, content's tagRename.InPart: "later" or
// "left"; any other says nothing), and with tasks or pages they see but
// can't change (kept, its Kept); "" for neither.
func TagRenamedInPartSaid(inPart string, kept bool) string {
	var said []string
	switch inPart {
	case "later":
		said = append(said, msgTagRenamedInPartLater.With().String())
	case "left":
		said = append(said, msgTagRenamedInPartLeft.With().String())
	}
	if kept {
		said = append(said, msgTagRenamedKept.With().String())
	}
	return strings.Join(said, ". ")
}
