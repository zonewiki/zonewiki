// What a tag's rename that left some of what its user sees with the old tag
// tells them (the web's tag view and MCP's rename_task_tag both say it).
package pages

import (
	"strings"
	"zonewiki/internal/storage"
)

// TagRenamedInPartSaid: what a tag's rename tells its user of what it left:
// made in some stores only (inPart, content's tagRename.InPart, why it
// stopped; any other word says nothing), with tasks or pages they see but
// can't change (kept, its Kept), and with how many tabs and tags of new
// tasks they see (settings, its SettingsKept); "" for none of them.
// Open to the doors as a pure function.
//
//zone:door
func TagRenamedInPartSaid(inPart storage.LeftWhy, kept bool, settings int) string {
	var said []string
	switch inPart {
	case storage.LeftUncommitted:
		said = append(said, msgTagRenamedInPartUncommitted.With().String())
	case storage.LeftNewChanged, storage.LeftOldChanged:
		said = append(said, msgTagRenamedInPartChanged.With().String())
	case storage.LeftFailed:
		said = append(said, msgTagRenamedInPartFailed.With().String())
	}
	if kept {
		said = append(said, msgTagRenamedKept.With().String())
	}
	switch {
	case settings == 1:
		said = append(said, msgTagRenamedTabKept.With().String())
	case settings > 1:
		said = append(said, msgTagRenamedTabs.With(settings).String())
	}
	return strings.Join(said, ". ")
}
