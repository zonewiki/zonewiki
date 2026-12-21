package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
)

// SettingsAt reads the .zone folder it is given, not the wiki's: the
// format's stage is read by it before the switch. A config it can't read
// is an error, never default settings.
func TestSettingsAtReadsTheFolderGiven(t *testing.T) {
	stage := t.TempDir()
	if err := os.WriteFile(filepath.Join(stage, "config"), []byte("[user alice]\npassword = "+people.HashPassword("pw")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := SettingsAt(stage)
	if err != nil {
		t.Fatal(err)
	}
	if s.Users["alice"] == nil {
		t.Fatalf("users %v: alice from the folder given missing", s.Users)
	}
	broken := t.TempDir()
	if err := os.Mkdir(filepath.Join(broken, "config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if s, err := SettingsAt(broken); err == nil {
		t.Fatalf("a config that can't be read gave settings %+v, want an error", s)
	}
}
