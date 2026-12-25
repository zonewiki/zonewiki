package shared

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/access/accesstest"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/store/storetest"
)

// A Body planned before a landing makes a space's store (an upload
// carried into it with its task or page) copies its file's bytes after
// it too; one whose file has gone since fails, never an empty copy.
func TestAFileBodyOutlivesTheStoresItWasPlannedOn(t *testing.T) {
	if storetest.KeptWhole() {
		t.Skip("the wiki kept in another store")
	}
	sh := testShared(t, map[string]string{"dev/x": "# X\n"})
	accesstest.Groups(t, sh.Access, nil, "alice:dev")
	storetest.GitOn(t, sh.Store)
	accesstest.WriteSpace(t, sh.Access, "later", "members = alice:owns\n") // listed since the stores were read: not made
	sh.PageStore()                                                         // opened, as a request before opens it
	body, text := sh.FileBody("dev/x.md"), "# First\n"
	if _, err := sh.LandWrites(context.Background(), store.Landing{User: "alice", Message: "First", AsksNoRoom: true,
		Writes: []storage.Write{{Rel: "later/first.md", Text: &text}}}); err != nil {
		t.Fatal(err)
	}
	var got strings.Builder
	if err := body(&got); err != nil || got.String() != "# X\n" {
		t.Errorf("the file's bytes once a store was made: %q, %v", got.String(), err)
	}
	if err := os.Remove(filepath.Join(sh.Cfg.Data, "dev", "x.md")); err != nil {
		t.Fatal(err)
	}
	if err := body(io.Discard); err == nil {
		t.Error("a file that has gone copied as nothing")
	}
}
