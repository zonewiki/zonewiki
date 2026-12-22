package main

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"os"
	"strings"
	"testing"
)

// Each file in Zonewiki's own folder (.zone/) has one owner, the package
// that reads and writes it and answers for it to the rest (B6.7a): the
// settings file store, the grants and the spaces' files access, what a
// user watches, has seen and left content, and so on (zoneFileOwners). A
// file's path is made in its owner alone: every call of the store's
// StatePath, named by its leading constant parts ("watch", "index/tasks"),
// and every use of an exported path function of an owner
// (zoneFilePathFuncs) is counted where it isn't the owner's, and so is,
// outside store and people, a path made past them: StatePath named but
// not called there (a method value), the state folder's path (StateDirIn,
// but inside filepath.Base: its name in a message) and the folder's name
// (people.StateDirName, ".zone") as a part of a filepath.Join.
// zoneFileElsewhere lists today's, each with why; the list only gets
// shorter. Not seen: the tests (which plant the files), wiki/wikitest
// (outside the typed source: its ConfigPath uses are the tests' wiki), a
// name in a message (a constant in a string), the files' names
// re-exported as constants (spaces' SpaceFilesFolder and SpacesLogFile,
// for the commands' transfer), and a path built from the folder's name
// some other way (concatenated by hand, or handed in from outside). A
// StatePath call whose name no owner has fails too: a new .zone file gets
// its owner here.
func TestEachZoneFileHasOneOwner(t *testing.T) {
	s := readTypedSource(t)
	statePath, _, _ := types.LookupFieldOrMethod(types.NewPointer(s.store.Scope().Lookup("Store").Type()), true, s.store, "StatePath")
	if _, ok := statePath.(*types.Func); !ok {
		t.Fatal("the store has no method Store.StatePath: the guard would pass whatever the source says. Name what makes a .zone path now.")
	}
	seen := map[string]bool{}
	found := map[string][]string{}
	for name, f := range s.files {
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				z := zoneFileWalk{s: s, statePath: statePath, called: map[*ast.Ident]bool{}}
				ast.Inspect(decl.node, func(n ast.Node) bool {
					if strings.HasPrefix(name, "internal/store/") || strings.HasPrefix(name, "internal/people/") {
						z.ownStateDir = true // the state folder's own: store makes it, people names it
					}
					file, owner, ok := z.of(n)
					if !ok {
						return true
					}
					seen[file] = true
					p := s.fset.Position(n.Pos())
					switch {
					case file == "" || strings.HasPrefix(file, "?"):
						where, what := name+" "+decl.name, cmp.Or(strings.TrimPrefix(file, "?"), "a name not constant")
						found[where] = append(found[where], fmt.Sprintf("%s:%d (%s)", p.Filename, p.Line, what))
					case owner == "":
						t.Errorf("%s:%d: .zone/%s has no owner in zoneFileOwners: give it one, the package that reads and writes it", p.Filename, p.Line, file)
					case !strings.HasPrefix(name, owner):
						found[name+" "+decl.name] = append(found[name+" "+decl.name], fmt.Sprintf("%s:%d (%s)", p.Filename, p.Line, file))
					}
					return true
				})
			}
		}
	}
	for fn := range zoneFilePathFuncs {
		if !seen[fn] {
			t.Errorf("zoneFilePathFuncs names %s, which the source has no use of: the guard would pass whatever the source says. Name the path function now.", fn)
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(where string) string { return fmt.Sprintf("%q: %d,", where, len(found[where])) }))
	}
	today := map[string]int{}
	for where, e := range zoneFileElsewhere {
		today[where] = e.n
		if strings.TrimSpace(e.why) == "" {
			t.Errorf("%s: a .zone file's path outside its owner without a reason", where)
		}
	}
	holdTo(t, nil, found, today, "a .zone file's path made outside its owner (zoneFileOwners)",
		"Ask the owner (content's HasWatchFile, access's SpaceFileNames, store's LockSettings, …), or give it a function that answers.")
}

// zoneFileWalk: what of one declaration names a .zone path; called holds
// the names a call of StatePath or filepath.Base was seen with, which an
// Ident met after its call isn't counted again for.
type zoneFileWalk struct {
	s           *source
	statePath   types.Object
	called      map[*ast.Ident]bool
	ownStateDir bool
}

// of: n makes a .zone path: a call of StatePath (file: its leading
// constant parts, "/"-joined), a use of a path function of
// zoneFilePathFuncs (file: its name there), or, outside store and people,
// a path made past them: StatePath not called where it is named (a method
// value), the state folder's path (store's StateDirIn, but as
// filepath.Base's argument, its name in a message), or its name as a part
// of a filepath.Join (people.StateDirName, ".zone"); with the file's
// owner, "" where none has it; file "" where no name is known, and one
// starting "?" (what was found) for a path made past StatePath: both
// counted wherever they are.
func (z *zoneFileWalk) of(n ast.Node) (file, owner string, ok bool) {
	s := z.s
	switch x := n.(type) {
	case *ast.CallExpr:
		fn := zoneCallee(s, x)
		switch {
		case fn == z.statePath:
			z.called[zoneCalleeIdent(x)] = true
			file = zoneFileName(s, x.Args)
			return file, zoneFileOwner(file), true
		case fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "path/filepath" && fn.Name() == "Base":
			for _, arg := range x.Args {
				if c, isCall := arg.(*ast.CallExpr); isCall && zoneIsStateDirIn(zoneCallee(s, c)) {
					z.called[zoneCalleeIdent(c)] = true
				}
			}
		case fn != nil && fn.Pkg() != nil && fn.Pkg().Path() == "path/filepath" && fn.Name() == "Join" && !z.ownStateDir:
			for _, arg := range x.Args {
				if v := s.info.Types[arg].Value; v != nil && v.Kind() == constant.String && strings.HasPrefix(constant.StringVal(v)+"/", ".zone/") {
					return "?a path joined of the state folder's name", "", true
				}
			}
		}
	case *ast.Ident:
		obj := s.info.Uses[x]
		if obj == z.statePath && !z.called[x] {
			return "?StatePath not called where it is named", "", true
		}
		if zoneIsStateDirIn(obj) && !z.called[x] && !z.ownStateDir {
			return "?the state folder's path (StateDirIn)", "", true
		}
		fn, isFunc := obj.(*types.Func)
		if !isFunc || fn.Signature().Recv() == nil {
			return "", "", false
		}
		recv := fn.Signature().Recv().Type()
		if p, isPtr := recv.(*types.Pointer); isPtr {
			recv = p.Elem()
		}
		named, isNamed := types.Unalias(recv).(*types.Named)
		if !isNamed {
			return "", "", false
		}
		file = named.Obj().Name() + "." + fn.Name()
		owner, ok = zoneFilePathFuncs[file]
		return file, owner, ok
	}
	return "", "", false
}

// zoneCallee: the object the call names (a function, a method), nil for
// any other call.
func zoneCallee(s *source, c *ast.CallExpr) types.Object {
	if id := zoneCalleeIdent(c); id != nil {
		return s.info.Uses[id]
	}
	return nil
}

// zoneCalleeIdent: the name the call is made by (f, x.f), nil for another
// form.
func zoneCalleeIdent(c *ast.CallExpr) *ast.Ident {
	switch f := c.Fun.(type) {
	case *ast.Ident:
		return f
	case *ast.SelectorExpr:
		return f.Sel
	}
	return nil
}

// zoneIsStateDirIn: obj is store's StateDirIn.
func zoneIsStateDirIn(obj types.Object) bool {
	fn, ok := obj.(*types.Func)
	return ok && fn.Name() == "StateDirIn" && fn.Pkg() != nil && fn.Pkg().Path() == "zonewiki/internal/store"
}

// zoneFileName: the leading constant parts of StatePath's arguments,
// "/"-joined; of a sum (a constant + a name), its first constant, and none
// after it.
func zoneFileName(s *source, args []ast.Expr) string {
	var parts []string
	for _, arg := range args {
		for {
			b, isSum := arg.(*ast.BinaryExpr)
			if !isSum || b.Op != token.ADD || s.info.Types[arg].Value != nil {
				break
			}
			arg = b.X
		}
		v := s.info.Types[arg].Value
		if v == nil || v.Kind() != constant.String {
			break
		}
		parts = append(parts, constant.StringVal(v))
		if arg != args[len(parts)-1] {
			break
		}
	}
	return strings.Join(parts, "/")
}

// zoneFileOwner: the owner of file, by the longest name of zoneFileOwners
// it starts with ("index/tasks/x" content's, "index/spaces" search's).
func zoneFileOwner(file string) string {
	for name := file; name != "."; name = pathDir(name) {
		if owner, ok := zoneFileOwners[name]; ok {
			return owner
		}
	}
	return ""
}

// pathDir: name without its last "/"-part, "." for one part.
func pathDir(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[:i]
	}
	return "."
}

// zoneFileOwners: each file and folder of .zone/ by its name under
// StatePath, with its owner's folder (from go/).
var zoneFileOwners = map[string]string{
	"config": "internal/store/", "format.lock": "internal/store/", "tmp": "internal/store/", "usage": "internal/store/", "outbox": "internal/store/", "sequences": "internal/store/", "moves": "internal/store/",
	"redirects": "internal/store/", "archive": "internal/store/",
	"outbox-": "internal/store/", // outbox-<name>.tmp, a spooled mail being written
	"grants":  "internal/access/", "unsaved-files.json": "internal/access/", "spaces": "internal/access/", "spaces.log": "internal/access/",
	"watch": "internal/shared/", "seen": "internal/tasks/", "drafts": "internal/pages/", "last-change": "internal/pages/", "tasks-checked": "internal/tasks/",
	"index/tasks": "internal/tasks/",
	"index":       "internal/search/", "queries.jsonl": "internal/search/",
	"digest.json": "internal/news/", "wake": "internal/news/",
	"links": "internal/spaces/", "removed-users": "internal/spaces/",
	"signed-out": "internal/web/", "confirms": "internal/web/",
	"spaces-move.json": "internal/wiki/", "imports": "internal/wiki/",
}

// zoneFilePathFuncs: the exported functions that make a .zone file's
// path, by "Type.Method", with their owner's folder; an unexported one is
// its package's alone.
var zoneFilePathFuncs = map[string]string{
	"Store.ConfigPath":       "internal/store/",
	"Access.GrantsPath":      "internal/access/",
	"Tasks.TasksCheckedPath": "internal/tasks/",
	"Shared.WatchPath":       "internal/shared/",
	"Tasks.SeenPath":         "internal/tasks/",
	"Pages.LeftDraftsDir":    "internal/pages/",
	"Search.QueryLogPath":    "internal/search/",
}

// zoneFileElsewhere: today's paths of a .zone file made outside its owner,
// by function, with how many and why; ZONE_GUARD_LIST=1 go test -run
// TestEachZoneFileHasOneOwner -v prints what the source has.
var zoneFileElsewhere = map[string]struct {
	n   int
	why string
}{
	"internal/adopt/journal.go stateFile":                {1, "adopt's journal and lock in a wiki adopt runs beside, from a package that holds no Store (design-8: no git, no Store)"},
	"format.go formatRun.checkOlderStep":                 {1, "0.8's journal (spaces-move.json, wiki's) looked for in a stopped wiki, which the format refuses as the start does (cutOffMove), no Wiki made"},
	"format.go formatRun.checkAside":                     {1, "gitstore's .zone/aside looked at in a stopped wiki for kept-<n>, as the start's sweep (sweepAsides)"},
	"format.go formatRun.checkDevice":                    {1, ".zone itself, whether on the root's mount: no file of it"},
	"formatstage.go formatRun.stageDir":                  {1, "the format's own stage (.zone/format-stage), on a stopped wiki with no Wiki made"},
	"formatstage.go formatRun.journalPath":               {1, "the format's own journal (format-journal.json), as store.ReadFormatProgress reads it"},
	"formatswitch.go formatRun.zonePath":                 {1, "the format's switch on a stopped wiki, no Wiki made: the old .zone listed, its entries moved to the archive, the staged ones into it"},
	"formatstage.go formatRun.stage":                     {1, "the old .zone handed whole to reformat.State, which carries its files into the stage"},
	"formatstage.go formatRun.walkKeptState":             {1, "the old .zone's files the format keeps, walked to copy them into the stage and to size them for the disk check"},
	"formatstage.go formatRun.dropEmptied":               {1, "the old .zone's folder beside each one the stage left empty, which stays where it was empty too"},
	"format.go formatRun.checkSpaceFiles":                {1, "the spaces' files (people's) listed in a stopped wiki, each a file, before the settings read them (SettingsIn), no Wiki made"},
	"commands.go openConfig":                             {1, "the settings file read by a command (user, space) as the store's format, people.ReadConfigFile"},
	"eval.go evalNewQueries":                             {1, "the eval command's input, the query log search writes: a command's own file"},
	"internal/pages/cuttemps.go sweepAsides":             {1, "the start's sweep of what a stopped landing left in gitstore's .zone/aside, by its age"},
	"internal/content/namehistory.go HasWatchFile":       {1, "whether a name had a watch file, for a name's history beside its seen marks (namehistory.go): shared's WatchPath, which Content embeds"},
	"internal/content/namehistory.go HasSeenFile":        {1, "whether a name had a file of tasks seen, for a name's history beside its watch file (namehistory.go): the tasks' SeenPath, which Content embeds"},
	"internal/content/namehistory.go HasLeftDrafts":      {1, "whether a name had drafts left, for a name's history beside its watch file (namehistory.go): the pages' LeftDraftsDir, which Content embeds"},
	"internal/gitstore/aside.go asides.folder":           {1, "gitstore's own .zone/aside, its landings' folder (the store, below StatePath's Store)"},
	"internal/spaces/settingsedit.go changeSettings":     {1, zoneSettingsFirstRead},
	"internal/store/configfile.go Store.SwapSpacesNow":   {1, "store loads the space book again for a deletion for good, as at load and reload (access writes the spaces' files)"},
	"internal/store/configfile.go Store.StartSettings":   {1, "store, the settings' reader, loads the space book with them at load and reload (access writes the spaces' files)"},
	"internal/store/startkind.go Store.neverNamedShown":  {5, "whether the files only a wiki with users gets are there (the spaces' files, their log, the connections: access; the links, the removed users' names: spaces), for the words of a start refused before any of them is asked"},
	"internal/store/spaceerase.go Store.lastChangeTable": {1, "a space's deletion for good removes its store key's last-change table (pages reads it) with its folder, under the deletion's locks"},
	"transfercut.go exportRun.copySettings":              {2, zoneTransfer},
	"transfercut.go dropClonedState":                     {1, zoneTransfer},
	"transfer.go exportRun.makeTmp":                      {1, zoneTransfer},
	"transfermove.go importRun.moveSteps":                {1, zoneTransfer},
	"transfer.go importRun.readSettings":                 {1, zoneTransfer},
	"transfer.go importRun.writeState":                   {3, zoneTransfer},
	"transferstate.go exportSpaceFiles":                  {4, zoneTransfer},
	"transferstate.go exportUserFiles":                   {2, zoneTransfer},
	"transferstate.go exportLastChange":                  {2, zoneTransfer},
	"transferstate.go readSpaceFiles":                    {2, zoneTransfer},
	"transferstate.go readUserFiles":                     {1, zoneTransfer},
	"transferstate.go spaceFiles.write":                  {2, zoneTransfer},
	"transferstate.go userFiles.write":                   {1, zoneTransfer},
}

// Why a .zone file's path is made outside its owner, or a read of it stays
// in storageReadsStay.
const (
	zoneTransfer          = "git by nature, a command's own files: export and import carry .zone's files as they are"
	zoneSettingsFirstRead = "the settings file: store's, its first read, compared again under the lock"
	zoneOwnFile           = ".zone: a file of its owner, until a State"
	zoneLocal             = ".zone: local under every store (the indexes, the query log, an import waiting)"
)
