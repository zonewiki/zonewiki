package wiki

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/access"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// spacesWiki: membersWiki (alice in dev and ops, so in product; bob in
// design, so in product; carol in dev, disabled; dana an admin in no
// group; vera a viewer in ops), with erin, who waits for approval and is in
// dev, and frank, an editor in no group; each group's space as the
// fixtures write it (@<group>:writes).
func spacesWiki(t *testing.T) *Wiki {
	t.Helper()
	wk := membersWiki(t)
	s := wk.Store.Settings()
	s.Users["erin"] = &User{Name: "erin", Groups: []string{"dev"}, Disabled: true, Pending: true}
	s.Users["frank"] = &User{Name: "frank"}
	s.JoinGroups()
	return wk
}

// writeSpace: the space name's file is text, written past Zonewiki and
// taken up as a running Zonewiki takes it up.
func writeSpace(t *testing.T, wk *Wiki, name, text string) {
	t.Helper()
	p := wk.Store.StatePath(people.SpaceFilesDir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	wk.Access.TakeSpacesNow()
}

// spaceAskers: who asks, by a name for the tables.
func spaceAskers() map[string]access.Asker {
	return map[string]access.Asker{
		"alice": access.AsUser("alice"), "bob": access.AsUser("bob"), "carol": access.AsUser("carol"), "dana": access.AsUser("dana"),
		"vera": access.AsUser("vera"), "erin": access.AsUser("erin"), "frank": access.AsUser("frank"), "visitor": access.AsUser(store.Visitor),
		"zonewiki": {}, "stranger": access.AsUser("stranger"),
	}
}
