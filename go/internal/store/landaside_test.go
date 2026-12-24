package store

import (
	"context"
	"testing"
	"zonewiki/internal/storage"
)

// asideKillLand: the store of the wiki in dir opened as a start opens
// it, and the landing TestLandKilledAfterASetAsideKeepsItOutOfGit kills.
func asideKillLand(t *testing.T, dir string) {
	st, err := NewIn(dir, nil, "", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.StartFolder(st.Settings()); err != nil {
		t.Fatal(err)
	}
	st.Cfg.Caps.History = true
	if err := st.GitSetup(); err != nil {
		t.Fatal(err)
	}
	st.OpenPages(storage.NameRules{Page: func(string) bool { return true }})
	text := "# New\n"
	_, err = st.LandWrites(context.Background(), Landing{User: "alice", Message: "m", Writes: []storage.Write{
		{Rel: "main/place/_x/a.pdf"}, {Rel: "main/index.md", Text: &text}}})
	t.Fatalf("not killed: %v", err)
}
