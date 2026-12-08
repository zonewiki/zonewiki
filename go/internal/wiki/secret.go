// Secrets: a new one, random (a token, a link's, a session's id), one that
// is given compared with the one kept, in constant time, and the key the
// session cookies are signed with, kept in the wiki's folder.

package wiki

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
)

// NewToken: an MCP token, 32 random bytes as hex.
func NewToken() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// SameSecret compares in constant time, as bytes, so non-ASCII passwords work.
func SameSecret(given, secret string) bool {
	return subtle.ConstantTimeCompare([]byte(given), []byte(secret)) == 1
}

// SecretKey signs session cookies: one Zonewiki made once and keeps in
// .zone/secret_key in the wiki folder (owner-only, kept out of git), so a
// restart doesn't sign everyone out. A wiki folder Zonewiki can't write to gets
// a new key per start. A key file that is missing, short or has a zero byte
// (a crash of the host can leave one of its full length with zeros) is never
// taken: a new key is made and written over it, synced to disk.
func SecretKey(dataDir string) []byte {
	path := filepath.Join(StateDirIn(dataDir), "secret_key")
	if b, err := os.ReadFile(path); err == nil {
		if k := strings.TrimSpace(string(b)); len(k) >= 32 && !strings.ContainsRune(k, 0) {
			return []byte(k)
		}
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	key := []byte(hex.EncodeToString(raw))
	if os.Mkdir(filepath.Dir(path), 0o777) == nil || IsDir(filepath.Dir(path)) {
		if err := atomicfile.WriteDurable(path, string(key), 0o600); err != nil {
			oplog.Logf("could not keep the session key in %s (%v): everyone signs in again after a restart", path, err)
		}
	}
	return key
}
