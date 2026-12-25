package content

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store/storetest"
)

// x5Moves: on the SQLite store, each of rels moved to to(rel) in one
// version of user's with message (a Write from the old name, uploads
// too), landed by hand (accesstest.LandByHand), as a hand that moves files and
// commits them does on git; the version's id.
func x5Moves(t testing.TB, cn *Content, user, message string, rels []string, to func(string) string) string {
	t.Helper()
	writes := make([]storage.Write, 0, len(rels))
	for _, rel := range rels {
		writes = append(writes, storage.Write{Rel: to(rel), From: rel})
	}
	return accesstest.LandByHand(t, cn.Access, user, message, writes)
}

// x5Back: the id of the version back versions before the wiki's last,
// following first parents (accesstest.Back; git: rev-parse HEAD~back).
func x5Back(t testing.TB, cn *Content, back int) string {
	t.Helper()
	if !storetest.KeptWhole() {
		return strings.TrimSpace(r5Git(t, cn, "rev-parse", fmt.Sprintf("HEAD~%d", back)).Stdout)
	}
	return accesstest.Back(t, cn.Access, back)
}

// x5Show: the version back versions before the wiki's last as git show
// --name-only --format=%s shows it: its subject, a blank line, the files
// it changed one a line in the order of their names (accesstest.HeadFiles); on
// git that show.
func x5Show(t testing.TB, cn *Content, back int) string {
	t.Helper()
	if !storetest.KeptWhole() {
		return r5Git(t, cn, "show", "--name-only", "--format=%s", fmt.Sprintf("HEAD~%d", back)).Stdout
	}
	v := x5Back(t, cn, back)
	c, err := cn.r5History().Change(context.Background(), storage.Version(v))
	if err != nil {
		t.Fatal(err)
	}
	subject, _, _ := strings.Cut(c.Message, "\n")
	return subject + "\n\n" + strings.Join(accesstest.HeadFiles(t, cn.Access, v), "\n") + "\n"
}
