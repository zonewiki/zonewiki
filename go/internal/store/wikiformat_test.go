package store

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func writeFormatFile(t *testing.T, st *Store, text string) {
	t.Helper()
	if err := os.WriteFile(st.FormatPath(), []byte(text), 0o666); err != nil {
		t.Fatal(err)
	}
}

// What .zone-format says: a number, or nothing (a new wiki). A
// file that says anything else, or a format a newer Zonewiki wrote, is refused.
func TestWikiFormatRead(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	if n, err := st.CheckWikiFormat(); n != 0 || err != nil {
		t.Errorf("without the file: %d, %v", n, err)
	}
	for text, want := range map[string]int{"1\n": 1, " 1 \r\n": 1, "0\n": 0, strconv.Itoa(WikiFormat): WikiFormat} {
		writeFormatFile(t, st, text)
		if n, err := st.CheckWikiFormat(); n != want || err != nil {
			t.Errorf("%q: %d, %v", text, n, err)
		}
	}
	for _, text := range []string{"", "x", "1 2", "1\n2\n", "-1", "+1", "1.0", "format = 1", "9999999999"} {
		writeFormatFile(t, st, text)
		if _, err := st.CheckWikiFormat(); err == nil || !strings.Contains(err.Error(), "can't be read") {
			t.Errorf("%q: %v", text, err)
		}
	}
	writeFormatFile(t, st, strconv.Itoa(WikiFormat+1)+"\n")
	_, err := st.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("format %d (.zone-format), which a newer Zonewiki wrote", WikiFormat+1)) {
		t.Errorf("a newer format: %v", err)
	}
}

// A newer format in a folder without a repository at its root (a newer
// Zonewiki's archive imported, which keeps a repository per space) is
// refused without the advice to revert commits that aren't there; with
// the root's repository, that advice stands; a root's .git that can't be
// looked at is refused with neither.
func TestImp9NewerFormatWithoutRootRepository(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	git := filepath.Join(st.Cfg.Data, ".git")
	if _, err := os.Lstat(git); !os.IsNotExist(err) {
		t.Fatalf("the test's store has a .git: %v", err)
	}
	writeFormatFile(t, st, strconv.Itoa(WikiFormat+1)+"\n")
	_, err := st.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") || strings.Contains(err.Error(), "revert the") ||
		!strings.Contains(err.Error(), "no repository at the root") {
		t.Errorf("without the root's repository: %v", err)
	}
	if err := os.Symlink(filepath.Join(st.Cfg.Data, "gone"), git); err != nil {
		t.Fatal(err)
	}
	_, err = st.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") || strings.Contains(err.Error(), "revert") {
		t.Errorf("with a .git that can't be looked at: %v", err)
	}
	if err := os.Remove(git); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(git, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CheckWikiFormat(); err == nil || !strings.Contains(err.Error(), "revert the commits") {
		t.Errorf("with the root's repository: %v", err)
	}
}

// A newer format without a repository at the root but beside the
// archive this Zonewiki's own zonewiki format --unserved leaves
// (FormatArchiveDirName) is refused with the way back from that format
// (the snapshot taken before it, or about.json by hand), not with an
// archive to import; an archive that can't be looked for gets the
// refusal alone.
func TestImp9NewerFormatBesideTheFormatsArchive(t *testing.T) {
	t.Parallel()
	st := testStore(t, nil)
	writeFormatFile(t, st, strconv.Itoa(ReposFormat)+"\n")
	state := StateDirIn(st.Cfg.Data)
	if err := os.MkdirAll(filepath.Join(state, filepath.FromSlash(FormatArchiveDirName)), 0o777); err != nil {
		t.Fatal(err)
	}
	_, err := st.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") || !strings.Contains(err.Error(), "snapshot taken before") ||
		!strings.Contains(err.Error(), "about.json") || strings.Contains(err.Error(), "import that archive") || strings.Contains(err.Error(), "revert the") {
		t.Errorf("beside the format's archive: %v", err)
	}
	st2 := testStore(t, nil)
	writeFormatFile(t, st2, strconv.Itoa(ReposFormat)+"\n")
	if err := os.MkdirAll(StateDirIn(st2.Cfg.Data), 0o777); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(StateDirIn(st2.Cfg.Data), "archive"), nil, 0o666); err != nil {
		t.Fatal(err)
	}
	_, err = st2.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), "which a newer Zonewiki wrote") || strings.Contains(err.Error(), "import that archive") ||
		strings.Contains(err.Error(), "snapshot") || strings.Contains(err.Error(), "revert the") {
		t.Errorf("an archive that can't be looked for: %v", err)
	}
}
