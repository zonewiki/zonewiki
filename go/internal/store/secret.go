// Secrets: a new one, random (a token, a link's, a session's id), one that
// is given compared with the one kept, in constant time, the key the
// session cookies are signed with, kept in the wiki's folder, and what keeps
// that folder's secrets out of a git repository around it (IgnoreState).

package store

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"zonewiki/internal/atomicfile"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/people"
)

// NewToken: an MCP token, 32 random bytes as hex.
// Open to the doors as it asks no Store.
//
//zone:door
func NewToken() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}

// StateIgnoreName: the file in .zone/ that keeps it out of a repository
// around the wiki (IgnoreState).
// Open to main for the import, which passes over it in a folder it wants
// empty.
//
//zone:door main
const StateIgnoreName = ".gitignore"

// IgnoreState: StateIgnoreName, which has git pass over all of .zone/,
// itself too, written where nothing of the name is there: a repository
// somebody makes in the wiki's folder or above it then takes no session key
// or password hash with a git add. What is there stays, whatever it says; a
// link is neither followed nor replaced. One that can't be written is logged
// and stops nothing. For the start, once nothing refuses the folder and
// before it writes a secret, and for who makes .zone/ before one
// (takeSettingsLock); Zonewiki itself never reads the file.
func (st *Store) IgnoreState() {
	path := st.StatePath(StateIgnoreName)
	_, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		_, err = atomicfile.CreateFrom(path, strings.NewReader("*\n"), 0o644, st.Cfg.Sync)
	}
	if err != nil {
		oplog.Logf("%s can't be written (%v): a git repository made around the wiki would take the files of %s/, the session key "+
			"and the password hashes among them, with git add. Mend that and start again", path, err, people.StateDirName)
	}
}

// SecretKey signs session cookies: one Zonewiki made once and keeps in
// .zone/secret_key in the wiki folder (owner-only, kept out of git), so a
// restart doesn't sign everyone out. A wiki folder Zonewiki can't write to gets
// a new key per start. A key file that is missing, short or has a zero byte
// (a crash of the host can leave one of its full length with zeros) is never
// taken: a new key is made and written over it, synced to disk.
// Who has it can sign in as anyone: no door asks it.
func SecretKey(dataDir string) []byte {
	path := secretKeyPath(dataDir)
	if b, err := os.ReadFile(path); err == nil {
		if k := strings.TrimSpace(string(b)); len(k) >= 32 && !strings.ContainsRune(k, 0) {
			return []byte(k)
		}
	}
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	key := []byte(hex.EncodeToString(raw))
	if os.Mkdir(filepath.Dir(path), 0o777) == nil || pagedisk.IsDir(filepath.Dir(path)) {
		if err := atomicfile.WriteDurable(path, string(key), 0o600); err != nil {
			oplog.Logf("could not keep the session key in %s (%v): everyone signs in again after a restart", path, err)
		}
	}
	return key
}

// secretKeyPath: SecretKey's file in the wiki in dataDir, which only a
// start writes (so a wiki without a format file but with it was served:
// FormatRefusalIn).
func secretKeyPath(dataDir string) string { return filepath.Join(StateDirIn(dataDir), "secret_key") }
