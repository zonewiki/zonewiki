// Zonewiki's own files: the browser code (public/) and the docs Help and
// zone_help show (README.md, docs/), from a folder on disk or the copies
// built into the binary (package zonefiles, at the repository's root). A
// folder wins: a checkout serves its files as they are edited, and a
// binary on its own serves what it was built with.
package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
	"zonefiles"
)

// builtInPublic: the browser code built into the binary.
var builtInPublic = func() fs.FS {
	sub, err := fs.Sub(zonefiles.FS, "public")
	if err != nil {
		panic(err) // only for a malformed name
	}
	return sub
}()

// publicDir holds the browser code and styles (public/), served as is;
// "": the copy built into the binary (publicFiles).
var publicDir string

// publicFiles: the browser code, from the folder publicDir (--public, or
// public/ found from the binary: findPublic), else the binary's copy.
func publicFiles() fs.FS {
	if publicDir != "" {
		return os.DirFS(publicDir)
	}
	return builtInPublic
}

// findPublic finds public/ from the binary: next to it, or in the checkout
// it was built in (go/zonewiki → public/); "" when there is none, for the
// copy built into it. A folder counts when it holds Zonewiki's entry module
// (zonewiki.js), so a downloaded binary doesn't take some other folder for
// it (macOS's ~/Public is ../public to one in ~/Downloads).
func findPublic() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return publicNear(filepath.Dir(exe))
}

// publicNear: Zonewiki's public/ in dir or beside it (findPublic), or "". Only
// a folder that is whoever runs Zonewiki's, or root's, and that others can't
// write to (ownFolder): the browser runs what is in it as Zonewiki's own code,
// so a binary started in a shared place (/tmp) doesn't take a public/
// someone else put beside it. --public names any folder.
func publicNear(dir string) string {
	for _, p := range []string{filepath.Join(dir, "public"), filepath.Join(dir, "..", "public")} {
		entry := filepath.Join(p, "zonewiki.js")
		if !exists(entry) {
			continue
		}
		if !ownFolder(p) || !ownFolder(entry) {
			logf("not using the browser code in %s (it is another user's, or others can write to it): "+
				"the binary's own copy is served. --public %s uses it all the same.", p, p)
			continue
		}
		return p
	}
	return ""
}

// docsRoot: Zonewiki's docs, README.md and docs/ at their paths in the
// repository: from the folder --docs names (nil when they aren't there:
// Help says it isn't installed), else from beside publicDir's folder (a
// checkout), else the binary's copy.
func docsRoot() fs.FS {
	if docsDir != "" {
		if isDir(filepath.Join(docsDir, "docs", "spec")) {
			return os.DirFS(docsDir)
		}
		return nil
	}
	if publicDir != "" {
		if root := filepath.Dir(publicDir); isDir(filepath.Join(root, "docs", "spec")) {
			return os.DirFS(root)
		}
	}
	return zonefiles.FS
}

// readDoc: a file of the docs (a path in docsRoot), its line ends as "\n".
func readDoc(name string) (string, error) {
	root := docsRoot()
	if root == nil {
		return "", fs.ErrNotExist
	}
	b, err := fs.ReadFile(root, name)
	return newlines(string(b)), err
}

// fsExists: name is in files.
func fsExists(files fs.FS, name string) bool {
	_, err := fs.Stat(files, name)
	return err == nil
}

// modTime: a file's time; the binary's for the files built into it, which
// have none of their own, so a browser keeps them until Zonewiki is updated.
func modTime(st fs.FileInfo) time.Time {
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
