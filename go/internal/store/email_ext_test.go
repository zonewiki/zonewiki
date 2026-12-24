package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"
)

// A mail in the folder: one line of subject, no carriage return, a name
// that sorts by its time; the 501st is dropped and said so.
func TestSpoolMail(t *testing.T) {
	t.Parallel()
	st := startedStore(t, nil)
	at := time.Date(2026, 11, 25, 19, 32, 48, 5, time.UTC)
	set(t, &st.Clock, func() time.Time { return at })
	if err := st.SpoolMail(Letter{To: "bob@example.org", Subject: "Two\r\nBcc: x@example.org lines", Body: "Hello\r\nthere\n"}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(st.Cfg.Data, ".zone", "outbox")
	files, _ := os.ReadDir(dir)
	if len(files) != 1 || !regexp.MustCompile(`^20261125T193248\.000000005Z-[0-9a-f]{16}\.json$`).MatchString(files[0].Name()) {
		t.Fatalf("files: %v", files)
	}
	b, _ := os.ReadFile(filepath.Join(dir, files[0].Name()))
	var m SpooledMail
	if err := json.Unmarshal(b, &m); err != nil {
		t.Fatal(err)
	}
	want := SpooledMail{To: "bob@example.org", Subject: "Two Bcc: x@example.org lines", Body: "Hello\nthere\n", At: "2026-11-25T19:32:48Z"}
	if !reflect.DeepEqual(m, want) {
		t.Errorf("mail = %+v, want %+v", m, want)
	}
	for i := 1; i < SpoolMax; i++ {
		at = at.Add(time.Second)
		if err := st.SpoolMail(Letter{To: "bob@example.org", Subject: "s", Body: "b"}); err != nil {
			t.Fatal(err)
		}
	}
	err := st.SpoolMail(Letter{To: "carol@example.org", Subject: "One too many", Body: "b"})
	if err == nil || !strings.Contains(err.Error(), "holds 500 mails that nobody fetched: dropped the mail to carol@example.org (One too many)") {
		t.Errorf("the 501st: %v", err)
	}
	if files, _ = os.ReadDir(dir); len(files) != SpoolMax {
		t.Errorf("%d files", len(files))
	}
	// Oldest first by name.
	if first, _ := os.ReadFile(filepath.Join(dir, files[0].Name())); !strings.Contains(string(first), "Two Bcc") {
		t.Errorf("the first file is %s", first)
	}
}
