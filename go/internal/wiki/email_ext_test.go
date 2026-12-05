package wiki_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
	"zonewiki/internal/wiki"
	"zonewiki/internal/wiki/wikitest"
)

// A mail in the folder: one line of subject, no carriage return, a name
// that sorts by its time; the 501st is dropped and said so.
func TestSpoolMail(t *testing.T) {
	t.Parallel()
	wk := wikitest.New(t, nil)
	at := time.Date(2026, 11, 25, 19, 32, 48, 5, time.UTC)
	wikitest.Set(t, &wk.Clock, func() time.Time { return at })
	if err := wk.SpoolMail("bob@example.org", "Two\r\nBcc: x@example.org lines", "Hello\r\nthere\n"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(wk.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !regexp.MustCompile(`^20261125T193248\.000000005Z-[0-9a-f]{16}\.json$`).MatchString(files[0].Name()) {
		t.Fatalf("files: %v", files)
	}
	b, _ := os.ReadFile(filepath.Join(dir, files[0].Name()))
	var m wiki.SpooledMail
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	want := wiki.SpooledMail{To: "bob@example.org", Subject: "Two Bcc: x@example.org lines", Body: "Hello\nthere\n", At: "2026-11-25T19:32:48Z"}
	if m != want {
		t.Errorf("mail = %+v, want %+v", m, want)
	}
	for i := 1; i < wiki.SpoolMax; i++ {
		at = at.Add(time.Second)
		if err := wk.SpoolMail("bob@example.org", "s", "b"); err != nil {
			t.Fatal(err)
		}
	}
	err := wk.SpoolMail("carol@example.org", "One too many", "b")
	if err == nil || !strings.Contains(err.Error(), "holds 500 mails that nobody fetched: dropped the mail to carol@example.org (One too many)") {
		t.Errorf("the 501st: %v", err)
	}
	if files, _ = os.ReadDir(dir); len(files) != wiki.SpoolMax {
		t.Errorf("%d files", len(files))
	}
	// Oldest first by name.
	if first, _ := os.ReadFile(filepath.Join(dir, files[0].Name())); !strings.Contains(string(first), "Two Bcc") {
		t.Errorf("the first file is %s", first)
	}
}
