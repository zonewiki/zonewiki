// Zonewiki's own files: the browser code (public/) and the docs Help and
// zone_help show (README.md, docs/), from a folder on disk or the copies
// built into the binary (package zonefiles, at the repository's root). A
// folder wins: a checkout serves its files as they are edited, and a
// binary on its own serves what it was built with.

package shared

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
	"zonefiles"
	"zonewiki/internal/oplog"
	"zonewiki/internal/pagedisk"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/store"
)

// BuiltInPublic: the browser code built into the binary.
// Open to the doors, as the web's file tests swap it.
//
//zone:door
var BuiltInPublic = func() fs.FS {
	sub, err := fs.Sub(zonefiles.FS, "public")
	if err != nil {
		panic(err) // only for a malformed name
	}
	return sub
}()

// PublicDir holds the browser code and styles (public/), served as is;
// "": the copy built into the binary (PublicFiles).
// Open to the doors, as the start sets it and the web's file tests swap it.
//
//zone:door
var PublicDir string

// PublicFiles: the browser code, from the folder PublicDir (--public, or
// public/ found from the binary: FindPublic), else the binary's copy.
// Open to the doors, which serve them: no page.
//
//zone:door
func PublicFiles() fs.FS {
	if PublicDir != "" {
		return os.DirFS(PublicDir)
	}
	return BuiltInPublic
}

// FindPublic finds public/ from the binary: next to it, or in the checkout
// it was built in (go/zonewiki → public/); "" when there is none, for the
// copy built into it. A folder counts when it holds Zonewiki's entry module
// (zonewiki.js), so a downloaded binary doesn't take some other folder for
// it (macOS's ~/Public is ../public to one in ~/Downloads).
// Open to the doors for the start: no page.
//
//zone:door
func FindPublic() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return PublicNear(filepath.Dir(exe))
}

// PublicNear: Zonewiki's public/ in dir or beside it (FindPublic), or "". Only
// a folder that is whoever runs Zonewiki's, or root's, and that others can't
// write to (store.OwnFolder): the browser runs what is in it as Zonewiki's own code,
// so a binary started in a shared place (/tmp) doesn't take a public/
// someone else put beside it. --public names any folder.
func PublicNear(dir string) string {
	for _, p := range []string{filepath.Join(dir, "public"), filepath.Join(dir, "..", "public")} {
		entry := filepath.Join(p, "zonewiki.js")
		if !pagedisk.Exists(entry) {
			continue
		}
		if !store.OwnFolder(p) || !store.OwnFolder(entry) {
			oplog.Logf("not using the browser code in %s (it is another user's, or others can write to it): "+
				"the binary's own copy is served. --public %s uses it all the same.", p, p)
			continue
		}
		return p
	}
	return ""
}

// DocsRoot: Zonewiki's docs, README.md and docs/ at their paths in the
// repository: from the folder --docs names (nil when they aren't there:
// Help says it isn't installed), else from beside PublicDir's folder (a
// checkout), else the binary's copy.
// Open to the doors for Help: Zonewiki's own docs, no page.
//
//zone:door
func DocsRoot() fs.FS {
	if DocsDir != "" {
		if pagedisk.IsDir(filepath.Join(DocsDir, "docs", "spec")) {
			return os.DirFS(DocsDir)
		}
		return nil
	}
	if PublicDir != "" {
		if root := filepath.Dir(PublicDir); pagedisk.IsDir(filepath.Join(root, "docs", "spec")) {
			return os.DirFS(root)
		}
	}
	return zonefiles.FS
}

// ReadDoc: a file of the docs (a path in DocsRoot), its line ends as "\n".
// Open to the doors for Help: Zonewiki's own docs, no page.
//
//zone:door
func ReadDoc(name string) (string, error) {
	root := DocsRoot()
	if root == nil {
		return "", fs.ErrNotExist
	}
	b, err := fs.ReadFile(root, name)
	return pagefiles.Newlines(string(b)), err
}

// fsExists: name is in files.
func fsExists(files fs.FS, name string) bool {
	_, err := fs.Stat(files, name)
	return err == nil
}

// ModTime: a file's time; the binary's for the files built into it, which
// have none of their own, so a browser keeps them until Zonewiki is updated.
// Open to the doors as a pure function of a file.
//
//zone:door
func ModTime(st fs.FileInfo) time.Time {
	if t := st.ModTime(); !t.IsZero() {
		return t
	}
	return builtTime()
}

// builtTime: when the binary's file was written (the time Zonewiki started if
// that can't be told).
var builtTime = sync.OnceValue(func() time.Time {
	if exe, err := os.Executable(); err == nil {
		if st, err := os.Stat(exe); err == nil {
			return st.ModTime()
		}
	}
	return time.Now()
})

// PublicStamp: the browser code's stamp, which its URLs carry
// (/public/<stamp>/…, web's servePublic): a short hash of the binary's
// copy, vendor/ too, so an update or a rollback that changes a file gives
// another one; "" when it is served from a folder (PublicDir), whose files
// change as they are edited.
// Open to the doors, which write the URLs: no page.
//
//zone:door
func PublicStamp() string {
	if PublicDir != "" {
		return ""
	}
	return builtInStamp()
}

// builtInStamp: the binary's copy's stamp, hashed once (its files don't
// change while it runs).
var builtInStamp = sync.OnceValue(func() string { return publicStampOf(BuiltInPublic) })

// publicStampOf: 12 hex digits of the SHA-256 of files' names and bytes.
func publicStampOf(files fs.FS) string {
	h := sha256.New()
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(files, name)
		fmt.Fprintf(h, "%s\x00%d\x00", name, len(data))
		h.Write(data)
		return err
	})
	if err != nil {
		panic(err) // the binary's own files, which can always be read
	}
	return hex.EncodeToString(h.Sum(nil))[:12]
}
