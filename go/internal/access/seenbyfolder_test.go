package access

import (
	"strings"
	"testing"
	"zonewiki/internal/taskmodel"
)

// PageSeenBy and ListSeenBy name a space's folder as the wiki's layout
// keeps it: spaces/dev/ and spaces/~/alice/ in one repository, dev/ and
// ~/alice/home/ with a repository per space (format 4), never the other's.
func TestSeenByFolderSaysTheLayoutsFolder(t *testing.T) {
	for _, spaced := range []bool{false, true} {
		ac, dev, own := spacesWiki(t), "spaces/dev", "spaces/~/alice"
		if spaced {
			ac, dev, own = placeSpacedAccess(t), "dev", "~/alice/home"
		}
		for _, c := range []struct{ said, want string }{
			{ac.PageSeenBy(dev + "/x"), "its folder is " + dev + "/)"},
			{ac.PageSeenBy(own + "/x"), "(a private page, in " + own + "/)"},
			{ac.ListSeenBy(taskmodel.UserOwner("alice")), "(a private list, in " + own + "/)"},
		} {
			if !strings.Contains(c.said, c.want) {
				t.Errorf("spaced %v: %q, want %q in it", spaced, c.said, c.want)
			}
		}
	}
}
