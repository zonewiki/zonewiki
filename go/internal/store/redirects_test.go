package store

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// redirectsTaken: where the old page goes ("" nowhere) once st's folder is
// taken with the table text ("" no file) and its stores are read.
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
	redirectsStart(t, st, func() {})
	to, _ := st.MovedTo(old)
	return to
}

// redirectsStart: st's folder taken and its stores read, as a start does,
// with meanwhile between the two, where a start waits for the folder's lock.
func redirectsStart(t *testing.T, st *Store, meanwhile func()) {
	t.Helper()
	s := st.Settings()
	if err := st.TakeFolder(st.Cfg); err != nil { // a damaged table stops no start
		t.Fatal(err)
	}
	meanwhile()
	if _, err := st.StartStores(s); err != nil {
		t.Fatal(err)
	}
}

// The table is read when the stores are, and that once: none, or a damaged
// one, leads nowhere and the wiki starts all the same; the one of the
// folder before is forgotten.
func TestStartStoresReadsTheRedirects(t *testing.T) {
	st := startedStore(t, nil)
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
	redirectsStart(t, st, func() {}) // a table that can't be read
}

// The table is the one there once the folder's lock is held: a Zonewiki
// still ending when the folder was taken may have blocked a deleted
// space's rules since.
func TestTheRedirectsAreReadUnderTheFoldersLock(t *testing.T) {
	st := startedStore(t, nil)
	redirectsTaken(t, st, "\tmain\nspaces/dev\tdev\n", "x")
	redirectsStart(t, st, func() { placesPut(t, st, "redirects", "\tmain\nspaces/dev\t\n") })
	if to, ok := st.MovedTo("spaces/dev/a"); ok {
		t.Errorf("a rule blocked meanwhile leads to %q", to)
	}
	if to, _ := st.MovedTo("a"); to != "main/a" {
		t.Errorf("the other rule leads to %q", to)
	}
}

// A damaged table's line may name a private space: the log gives its file
// and number alone.
func TestADamagedRedirectTablesLineStaysOutOfTheLog(t *testing.T) {
	st := startedStore(t, nil)
	for _, bad := range []string{"spaces/~/alice/secret-diary\n", "spaces/~/alice/secret-diary\ta\nspaces/~/alice/Secret-Diary\tb\n"} {
		said := finishStderr(t, func() { redirectsTaken(t, st, "\tmain\n"+bad, "x") })
		line := "line " + strconv.Itoa(1+strings.Count(bad, "\n"))
		if !strings.Contains(said, ".zone/redirects") || !strings.Contains(said, line) || strings.Contains(strings.ToLower(said), "diary") {
			t.Errorf("%q: the log says %q, want %s", bad, said, line)
		}
	}
}

// A space deleted for good: no old address leads into the next one of its
// name, also where the file couldn't be written; the others lead on.
func TestBlockSpaceRedirectsBlocksTheTableInMemory(t *testing.T) {
	st := startedStore(t, nil)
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
