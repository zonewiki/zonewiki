package spaces

import (
	"encoding/json"
	"os"
	"testing"
	"time"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// A space deleted for good leaves no share link, also where its deletion
// stops; and as a deletion reads every space's file again, each set of
// settings it puts in effect ends the links of who was taken off another
// space by hand just then, given back since or not, with ReloadMu let go.
func TestADeletionEndsTheShareLinksOnEveryStore(t *testing.T) {
	const folderGone store.Step = "erase-folder"
	onDeleteStores(t, func(t *testing.T, sqlite bool) {
		for name, c := range map[string]struct {
			off, back store.Step // yard's file by hand, without bob and as it was
			stop      bool       // at off
			unread    bool       // from off on the list of the repositories, which fails the deletion on git
		}{
			"before it, back at its intent":  {off: "", back: stepEraseIntent},
			"at its intent, back at its end": {off: stepEraseIntent, back: stepEraseClean},
			"as its folder's step fails":     {off: folderGone, stop: true},
			"at its end":                     {off: stepEraseClean},
			"as the stores can't be read":    {off: stepEraseFile, unread: true},
		} {
			t.Run(name, func(t *testing.T) {
				wk, _ := deleteWiki(t, sqlite, "shed")
				link := func(id, target, by string) access.ShareLink {
					return access.ShareLink{ID: id, Hash: people.HashToken(id), Target: target, By: by, Made: time.Now().Add(-time.Hour), Until: time.Now().Add(time.Hour)}
				}
				b, err := json.Marshal([]access.ShareLink{link("shed", "shed/plan", "alice"), link("bobs", "yard/other", "bob"), link("alices", "yard/other", "alice")})
				mustDo(t, err)
				mustDo(t, os.WriteFile(wk.StatePath("share-links"), b, 0o600)) // by hand: a closed space gets none
				yard := func(members string) {
					mustDo(t, os.WriteFile(wk.StatePath(people.SpaceFilesDir, "yard"), []byte("title = Yard\nmembers = "+members+"\n"), 0o600))
				}
				if c.off == "" {
					yard("alice:owns")
				}
				taken := wk.ListsTaken
				wk.ListsTaken = func(s *people.Settings) {
					if !wk.ReloadMu.TryLock() {
						t.Error("the links end with ReloadMu held")
					} else {
						wk.ReloadMu.Unlock()
					}
					taken(s)
				}
				seen := map[store.Step]bool{}
				wk.Steps = func(at store.Step, _ store.Landing) error {
					switch seen[at] = true; at {
					case c.off:
						if yard("alice:owns"); c.stop {
							return errDeleteStop
						}
						if c.unread {
							mustDo(t, os.WriteFile(wk.StatePath(store.ReposListName), []byte("dev\n"), 0o600))
						}
					case c.back:
						yard("alice:owns, bob:writes")
					}
					return nil
				}
				if _, err := deleteYes(t, wk, "alice", "shed", "shed"); (err != nil) != (c.stop || c.unread && !sqlite) || c.off != "" && !seen[c.off] || c.back != "" && !seen[c.back] {
					t.Fatalf("the deletion: %v, by %v", err, seen)
				}
				links, err := wk.Shares()
				if err != nil || len(links) != 1 || links[0].ID != "alices" {
					t.Errorf("left: %+v, %v; want alice's to the yard alone", links, err)
				}
				if bob := wk.Settings().Spaces().Space("yard"); (len(bob.Entries) == 2) != (c.back != "") {
					t.Errorf("the yard's list in effect: %+v", bob.Entries)
				}
			})
		}
	})
}
