package store

import (
	"os"
	"strings"
	"testing"
)

// redirectsTaken: where the old page goes ("" nowhere) once st's folder is
// taken with the table text ("" no file).
func redirectsTaken(t *testing.T, st *Store, text, old string) string {
	t.Helper()
	if err := os.RemoveAll(st.StatePath("redirects")); err != nil {
		t.Fatal(err)
	}
	if text != "" {
		placesPut(t, st, "redirects", text)
	}
	if err := os.WriteFile(st.StatePath("format"), []byte("4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil { // a damaged table stops no start
		t.Fatal(err)
	}
	to, _ := st.MovedTo(old)
	return to
}

// The table is read when the folder is taken, and that once: none, or a
// damaged one, leads nowhere and the folder is taken all the same; the one
// of the folder before is forgotten.
func TestTakeFolderReadsTheRedirects(t *testing.T) {
	st := testStore(t, nil)
	const table = "\tmain\nspaces/dev\tdev\n"
	if to := redirectsTaken(t, st, table, "spaces/dev/a"); to != "dev/a" {
		t.Fatalf("spaces/dev/a went to %q", to)
	}
	placesPut(t, st, "redirects", "spaces/dev\tother\n")
	if to, _ := st.MovedTo("spaces/dev/a"); to != "dev/a" {
		t.Errorf("read again: %q", to)
	}
	for _, text := range []string{"", table + "broken\n"} {
		if to := redirectsTaken(t, st, text, "spaces/dev/a"); to != "" {
			t.Errorf("the table %q leads to %q", text, to)
		}
	}
	if err := os.Remove(st.StatePath("redirects")); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(st.StatePath("redirects"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := st.TakeFolder(st.Cfg); err != nil {
		t.Errorf("a table that can't be read: %v", err)
	}
}

// A space deleted for good: no old address leads into the next one of its
// name, also where the file couldn't be written; the others lead on.
func TestBlockSpaceRedirectsBlocksTheTableInMemory(t *testing.T) {
	st := testStore(t, nil)
	redirectsTaken(t, st, "\tmain\nspaces/dev\tdev\nspaces/ops\tops\nspaces/~/al\t~/al/home\n", "x")
	if err := st.BlockSpaceRedirects("dev"); err != nil {
		t.Fatal(err)
	}
	placesPut(t, st, "redirects", "broken\n")
	if err := st.BlockSpaceRedirects("~/al/home"); err == nil || !strings.Contains(err.Error(), "redirect table") {
		t.Fatalf("a broken file: %v", err)
	}
	for old, want := range map[string]string{"spaces/dev/a": "", "spaces/~/al/a": "", "spaces/ops/a": "ops/a", "a": "main/a"} {
		if to, ok := st.MovedTo(old); to != want || ok != (want != "") {
			t.Errorf("%s goes to %q (%v), not %q", old, to, ok, want)
		}
	}
}
