package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"zonewiki/internal/plaintest"
)

// secretKeyOf: SecretKey of the wiki in dir, which gives one.
func secretKeyOf(t *testing.T, dir string) []byte {
	t.Helper()
	key, err := SecretKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	return key
}

// A crash of the host soon after a first start can leave .zone/secret_key
// of its full length with zeros: such a key is never taken (every session
// cookie would be signed with a key anyone knows) but made again, as a
// short one is.
func TestSecretKeyZeroFilledIsNotTaken(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	path := filepath.Join(StateDirIn(dir), "secret_key")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	k := secretKeyOf(t, dir)
	if bytes.Contains(k, []byte{0}) {
		t.Fatalf("SecretKey took a key of zero bytes: session cookies are signed with a known key")
	}
	if kept, _ := os.ReadFile(path); !bytes.Equal(kept, k) {
		t.Errorf("the new key isn't kept: %q", kept)
	}
}

// A key Zonewiki makes is written durably, owner-only: its temp file synced
// before the rename, the folder after, so a crash of the host never leaves
// it of its full length with zeros.
func TestSecretKeyIsMadeDurably(t *testing.T) {
	dir := t.TempDir()
	synced := storeSyncs(t)
	secretKeyOf(t, dir)
	path := filepath.Join(StateDirIn(dir), "secret_key")
	if !storeDurablyWritten(synced(), path) {
		t.Errorf("the key wasn't synced before its rename and its folder after: %q", synced())
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v, want 0600", st, err)
	}
}

func TestSecretKeyIsMadeOnceAndKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := secretKeyOf(t, dir)
	path := filepath.Join(dir, ".zone", "secret_key")
	b, _ := os.ReadFile(path)
	st, _ := os.Stat(path)
	if len(key) != 64 || string(b) != string(key) || st.Mode().Perm() != 0o600 {
		t.Fatalf("key %q, file %q, mode %v", key, b, st.Mode())
	}
	if string(secretKeyOf(t, dir)) != string(key) {
		t.Fatal("a restart doesn't keep it")
	}
}

func TestSecretKeyWithoutAWritableWiki(t *testing.T) {
	dir := t.TempDir()
	_ = os.WriteFile(filepath.Join(dir, ".zone"), []byte("not a folder"), 0o666)
	var first, second []byte
	log := plaintest.StderrOf(t, func() { first, second = secretKeyOf(t, dir), secretKeyOf(t, dir) })
	if len(first) != 64 || len(second) != 64 || string(first) == string(second) {
		t.Fatal("works, not kept")
	}
	if strings.Count(log, "could not keep the session key") != 2 {
		t.Errorf("the log doesn't say at each start that the key isn't kept: %q", log)
	}
}

// A key that is there and can't be read is no missing one: an error that
// says what to mend and nothing of the key, and the file stays as it was.
func TestSecretKeyThatCantBeReadIsKept(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	key := secretKeyOf(t, dir)
	path := secretKeyPath(dir)
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("permissions aren't enforced here (root)")
	}
	got, err := SecretKey(dir)
	if got != nil || err == nil || !strings.Contains(err.Error(), path) || !strings.Contains(err.Error(), "start again") || strings.Contains(err.Error(), string(key)) {
		t.Errorf("a key without permission: %d bytes, %v", len(got), err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(secretKeyOf(t, dir), key) {
		t.Error("mended, the key is another one")
	}
	if err := errors.Join(os.Remove(path), os.Mkdir(path, 0o700)); err != nil {
		t.Fatal(err)
	}
	if got, err := SecretKey(dir); got != nil || err == nil {
		t.Errorf("a folder in its place: %d bytes, %v", len(got), err)
	}
}
