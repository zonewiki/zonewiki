package spaces

import (
	"strconv"
	"testing"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// A wiki the start made in format 4 with users in its settings (NameNow
// in ReposFormat, StartKind's madeWiki) is named: the main space's first
// list written, and its format stays 4, never noted as an older one.
func TestMadeWikiNamedAtStartKeepsFormat4(t *testing.T) {
	wk := spacesNamingWiki(t, 0, true)
	if _, err := wk.WriteWikiFormat(store.ReposFormat); err != nil { // kept out of git
		t.Fatal(err)
	}
	if err := wk.NameAtStart(store.ReposFormat, store.NameNow); err != nil {
		t.Fatal(err)
	}
	if got := spacesFileText(t, wk, wk.StatePath(people.SpaceFilesDir, place.MainSpaceFile)); got != "members = everyone:writes, admins:owns\n" {
		t.Errorf("the main space's file: %q", got)
	}
	if got := spacesFileText(t, wk, wk.FormatPath()); got != strconv.Itoa(store.ReposFormat)+"\n" {
		t.Errorf("the format file: %q, want %d", got, store.ReposFormat)
	}
}
