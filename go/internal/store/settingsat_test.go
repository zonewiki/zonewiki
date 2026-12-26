package store

import (
	"os"
	"path/filepath"
	"testing"
	"zonewiki/internal/people"
)

// SettingsIn reads the .zone folder of the data folder it is given. A
// config it can't read is an error, never default settings.
func TestSettingsInReadsTheFolderGiven(t *testing.T) {
	t.Parallel()
	data := t.TempDir()
	if err := os.Mkdir(StateDirIn(data), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(StateDirIn(data), "config"), []byte("[user alice]\npassword = "+people.HashPassword("pw")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := SettingsIn(data)
	if err != nil {
		t.Fatal(err)
	}
	if s.Users["alice"] == nil {
		t.Fatalf("users %v: alice from the folder given missing", s.Users)
	}
	broken := t.TempDir()
	if err := os.MkdirAll(filepath.Join(StateDirIn(broken), "config"), 0o700); err != nil {
		t.Fatal(err)
	}
	if s, err := SettingsIn(broken); err == nil {
		t.Fatalf("a config that can't be read gave settings %+v, want an error", s)
	}
}
