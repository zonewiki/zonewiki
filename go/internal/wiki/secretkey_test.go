package wiki

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// A crash of the host soon after a first start can leave .zone/secret_key
// of its full length with zeros: such a key is never taken (every session
// cookie would be signed with a key anyone knows) but made again, as a
// short one is.
func TestSecretKeyZeroFilledIsNotTaken(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(StateDirIn(dir), "secret_key")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, 64), 0o600); err != nil {
		t.Fatal(err)
	}
	k := SecretKey(dir)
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
	synced := selectiveSyncs(t, nil)
	SecretKey(dir)
	path := filepath.Join(StateDirIn(dir), "secret_key")
	if !durablyWritten(synced(), path) {
		t.Errorf("the key wasn't synced before its rename and its folder after: %q", synced())
	}
	if st, err := os.Stat(path); err != nil || st.Mode().Perm() != 0o600 {
		t.Errorf("key file: %v %v, want 0600", st, err)
	}
}
