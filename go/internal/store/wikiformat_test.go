package store

import (
	"fmt"
	"os"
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

// What a wiki's format file says, an older one's at the root: a number, or
// nothing (a new wiki). A
// file that says anything else, or a format a newer Zonewiki wrote, is refused.
func TestWikiFormatRead(t *testing.T) {
	t.Parallel()
	// A raw store: the format files of a folder before its start.
	st, err := NewIn(t.TempDir(), nil, "noshare = #noshare, secret/\n", func(Commit) {}, func(old, s *Settings) {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { settleStore(st) })
	if n, err := st.CheckWikiFormat(); n != 0 || err != nil {
		t.Errorf("without the file: %d, %v", n, err)
	}
	for text, want := range map[string]int{"1\n": 1, " 1 \r\n": 1, "0\n": 0} {
		if err := os.WriteFile(oldFormatPathIn(st.Cfg.Data), []byte(text), 0o666); err != nil {
			t.Fatal(err)
		}
		if n, err := st.CheckWikiFormat(); n != want || err != nil {
			t.Errorf("%q: %d, %v", text, n, err)
		}
	}
	if err := os.Remove(oldFormatPathIn(st.Cfg.Data)); err != nil {
		t.Fatal(err)
	}
	writeFormatFile(t, st, strconv.Itoa(WikiFormat))
	if n, err := st.CheckWikiFormat(); n != WikiFormat || err != nil {
		t.Errorf("%d: %d, %v", WikiFormat, n, err)
	}
	for _, text := range []string{"", "x", "1 2", "1\n2\n", "-1", "+1", "1.0", "format = 1", "9999999999"} {
		writeFormatFile(t, st, text)
		if _, err := st.CheckWikiFormat(); err == nil || !strings.Contains(err.Error(), "can't be read") || strings.Count(err.Error(), "from a backup") != 1 {
			t.Errorf("%q: %v", text, err)
		}
	}
	writeFormatFile(t, st, strconv.Itoa(WikiFormat+1)+"\n")
	_, err = st.CheckWikiFormat()
	if err == nil || !strings.Contains(err.Error(), fmt.Sprintf("format %d (%s), which a newer Zonewiki wrote", WikiFormat+1, FormatFileName)) {
		t.Errorf("a newer format: %v", err)
	}
}
