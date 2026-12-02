// A wiki's start: its settings and folder opened and checked, the settings
// file taken and the wiki's format checked, the wiki made ready (git, the
// users' folders, the home page, what an earlier run left, the task
// files), the semantic index started; and what stops a start (fatal).
// main calls them in that order before it makes the server (server.go).
package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// openFolder: the settings (the environment's and the wiki's settings file),
// then the wiki's folder checked before Zonewiki writes anything in it, and
// the uploads' folder made; it returns the settings file.
func (wk *Wiki) openFolder(initWiki bool) *Settings {
	c, s, err := wk.loadConfig(environ)
	if err != nil {
		fatal(err)
	}
	wk.cfg = c
	wk.cfg.Init = wk.cfg.Init || initWiki
	// Before Zonewiki writes anything in the wiki's folder (.zone/, _assets/):
	// a folder it won't use is left as it was.
	for _, check := range []func() error{wk.wikiFolderError, wk.unfinishedImport, wk.newWikiError} {
		if err := check(); err != nil {
			fatal(err)
		}
	}
	_ = os.Mkdir(wk.cfg.Uploads, 0o777)
	return s
}

// startFromSettings: the settings file taken, the wiki's format checked
// (a newer one stops the start) and the links of admins demoted while
// Zonewiki was down ended; it returns the format the wiki was in.
func (wk *Wiki) startFromSettings(s *Settings) int {
	wk.startSettings(s)
	format, err := wk.checkWikiFormat() // a wiki a newer Zonewiki wrote isn't touched (wikiformat.go)
	if err != nil {
		fatal(err)
	}
	wk.endFormerAdminsLinks(s) // demoted or removed while Zonewiki was down
	return format
}

// makeReady: the wiki made ready to serve: the session key, git, the
// users' folders, the excludes, the home page, what an earlier run left
// (drafts, imports), the task files, the format note and the packing.
func (wk *Wiki) makeReady(format int) {
	wk.sessionKey = secretKey(wk.cfg.Data)
	if err := wk.gitSetup(); err != nil {
		fatal(err)
	}
	if err := wk.missingUsers(); err != nil {
		fatal(err)
	}
	excludeState(wk.cfg.Data) // .zone/: the settings file, the secret key, the caches
	noDeltaForUploads(wk.cfg.Data)
	wk.ensureHomePage()
	wk.cleanLeftDrafts()
	wk.clearImports() // what waited when Zonewiki stopped (imports.go)
	wk.setUpTasks()   // the task files as this Zonewiki keeps them (tasksetup.go)
	wk.noteWikiFormat(format)
	wk.packAtStart() // the repository's loose objects, in the background (gitstore.go)
}

// startSemantic: the semantic index, the tests' (--semantic-test) or the
// one ZONE_SEMANTIC_SEARCH asks for, with its worker started.
func (wk *Wiki) startSemantic(spec string) {
	var err error
	if spec != "" {
		if wk.semantic, err = wk.semanticForTest(spec); err != nil {
			fatal(fmt.Errorf("--semantic-test: %w", err))
		}
	} else if wk.semantic = wk.semanticFromEnv(environ); wk.semantic != nil {
		wk.semantic.Start()
	}
}

// fatal says what stops Zonewiki from starting (or serving), and exits.
func fatal(err error) {
	fmt.Fprintln(os.Stderr, "Zonewiki:", err)
	os.Exit(1)
}

// ensureHomePage gives a wiki without index.md (a new one) its home page,
// committed: "/" opens it, and it can't be renamed or deleted.
func (wk *Wiki) ensureHomePage() {
	path := filepath.Join(wk.cfg.Data, "index.md")
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if os.WriteFile(path, []byte("# Home\n\n"), 0o666) == nil {
			wk.gitCommit("", "Create index", path)
		}
	}
}
