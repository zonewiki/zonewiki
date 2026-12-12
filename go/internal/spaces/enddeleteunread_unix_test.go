//go:build unix

package spaces

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/content"
	"zonewiki/internal/refusal"
)

// An end that deletes the pages, where the space's listing skipped an
// entry (a socket named as a page, a folder below that can't be listed),
// is refused before its question, which would count the pages it could
// list (none, past a listing error) and go ahead past the rest: nothing
// is deleted, an edit not yet committed stays on disk, the space isn't
// ended, and the refusal names the space's folder, not the entry nor the
// wiki's folder on the host (planSpaceEnd).
func TestAnEndThatDeletesStopsWhereAPageCantBeListed(t *testing.T) {
	privateChecksEach(t, func(t *testing.T, skip func(*testing.T, *spacesTestWiki, string)) {
		wk := spacesOpsWiki(t)
		edited := []byte("# Beds\n\nedited, not committed\n")
		spacesPutFile(t, wk, "spaces/garden/beds.md", edited)
		skip(t, wk, "spaces/garden/deep/odd.md")
		alice := access.AsUser("alice")
		want := content.MsgFolderDeleteUnread.With("spaces/garden").String()
		wk.PagesMu.Lock()
		_, asked := wk.EndSpaceOp(alice, "garden", SpacePagesDelete, "", "", "", false)
		wk.PagesMu.Unlock()
		var ask *content.AskError
		if errors.As(asked, &ask) || asked == nil || asked.Error() != want {
			t.Errorf("the question: %v, not the refusal %q", asked, want)
		}
		_, err := spacesEndIt(t, wk, alice, "garden", SpacePagesDelete, "", "")
		spacesS3Refused(t, "End", err)
		if re, ok := refusal.RefusalOf(err); !ok || re.Kind != refusal.RefusedInvalid || err.Error() != want {
			t.Errorf("End: told %v, not the refusal %q", err, want)
		}
		if err != nil && (strings.Contains(err.Error(), wk.Cfg.Data) || strings.Contains(err.Error(), "odd")) {
			t.Errorf("End: the answer names the host's folder or the entry: %v", err)
		}
		if got, err := os.ReadFile(filepath.Join(wk.Cfg.Data, "spaces", "garden", "beds.md")); string(got) != string(edited) {
			t.Errorf("beds.md: %q, %v; the edit not kept", got, err)
		}
		if sp, _ := wk.Space("garden"); sp.Ended {
			t.Error("the garden ended")
		}
	})
}
