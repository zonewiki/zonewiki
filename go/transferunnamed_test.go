package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/store"
	"zonewiki/internal/wiki"
)

// A wiki not named yet, exported and imported, is not named yet where it
// arrives: its format file says so, and the import doesn't say that it
// wants its users back. A named one's arrives as 4, without the word.
func TestTransferUnnamedStaysUnnamed(t *testing.T) {
	userAddLostSkip(t)
	for _, format := range []string{"4 unnamed\n", "4\n"} {
		dir := t.TempDir()
		userAddLostStarted(t, dir, "").Settle()
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte(format), 0o600); err != nil {
			t.Fatal(err)
		}
		file, to := transferSpacesExport(t, dir), filepath.Join(t.TempDir(), "w")
		var out, errs bytes.Buffer
		getenv := func(k string) string { return map[string]string{"ZONE_DATA": to}[k] }
		if code := importMain(wiki.NewWiki(), []string{file}, getenv, strings.NewReader(""), &out, &errs); code != 0 {
			t.Fatalf("%q: the import: %d %s", format, code, errs.String())
		}
		if got := userAddLostText(t, to, store.FormatFileName); got != format {
			t.Errorf("%q arrives as %q", format, got)
		}
		if wanted := strings.Contains(out.String(), "Zonewiki doesn't start on it without"); wanted != (format == "4\n") {
			t.Errorf("%q: its users said wanted: %v: %s", format, wanted, out.String())
		}
	}
}

// An export of a wiki whose format file can't be read is refused: the
// archive can't say its format, nor whether it is named.
func TestTransferUnnamedUnreadRefuses(t *testing.T) {
	userAddLostSkip(t)
	dir := t.TempDir()
	wk := userAddLostStarted(t, dir, "")
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(store.FormatFileName)), []byte("4 un\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	r := &exportRun{}
	if err := r.readFormat(wk); err == nil || !strings.Contains(err.Error(), "whether the wiki is named") {
		t.Errorf("%v, want refused", err)
	}
}
