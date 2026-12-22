package access

import (
	"testing"
	"zonewiki/internal/place"
	"zonewiki/internal/store"
)

// Every version the main space's _tasks/files/ holds is the main space's,
// a task's deleted for good among them, whose task no file tells of: bob,
// in the main space, reads it, a visitor doesn't, and dev's folder's past
// stays dev's.
func TestTheMainTaskFoldersWholePastIsTheMainSpaces(t *testing.T) {
	t.Parallel()
	ac := movedGitAccess(t)
	rel, devRel := "main/_tasks/files/t-gone/_assets/g.txt", "dev/_tasks/files/t-dev/_assets/spec.txt"
	text := "g"
	accessLandTexts(t, ac, "alice", "Add", map[string]*string{rel: &text})
	added := movedHeadSHA(t, ac, "main")
	accessLandTexts(t, ac, "alice", "Delete", map[string]*string{rel: nil})
	accessLandTexts(t, ac, "alice", "Add dev's", map[string]*string{devRel: &text})
	if !ac.CanSeeInHistoryAt(AsUser("bob"), rel, added) || !ac.CanSeeInHistory(AsUser("bob"), rel) {
		t.Errorf("bob doesn't read the main space's task file %s as committed at %.9s", rel, added)
	}
	if ac.CanSeeInHistoryAt(AsUser(store.Visitor), rel, added) {
		t.Error("a visitor reads a task's file in the past")
	}
	if ac.CanSeeInHistory(AsUser("bob"), devRel) || !ac.CanSeeInHistory(AsUser("alice"), devRel) {
		t.Error("dev's folder's past isn't dev's")
	}
	// Made public, a visitor (in the main space as its everyone) neither;
	// nor bob once the main space is alice's alone.
	ac.Cfg.Public = store.PublicView
	for members, who := range map[string]string{"everyone": store.Visitor, "alice": "bob"} {
		writeSpace(t, ac, place.MainSpaceFile, "members = "+members+"\n")
		if !ac.CanSeeInHistoryAt(AsUser("alice"), rel, added) || ac.CanSeeInHistoryAt(AsUser(who), rel, added) || ac.CanSeeInHistory(AsUser(who), rel) {
			t.Errorf("members = %s: alice doesn't read %s, or %s does", members, rel, who)
		}
	}
}
