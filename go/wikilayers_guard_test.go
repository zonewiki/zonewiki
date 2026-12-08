package main

import (
	"fmt"
	"go/ast"
	"go/build"
	"go/types"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"zonewiki/internal/wiki"
)

// The layers inside go/internal/wiki, which layers_guard_test.go's header
// tells about. Bottom first (wikiLayers); each file of the package is in
// one (wikiLayerOf), and a declaration should use only what is declared in
// its own layer or below. Today the package is one tangle, and the uses
// that point up are listed (wikiUpward): the list only gets shorter, so the
// tangle can be taken apart and doesn't grow meanwhile.

// wikiLayers: the layers of go/internal/wiki, bottom first.
//
//   - base: the wiki itself (Wiki, its settings, clock, storage, git), the
//     refusals and their catalog, mail, the files Zonewiki keeps.
//   - access: places, who is in one, who may see and change what, users
//     and groups.
//   - tasks: tasks and lists.
//   - pages: pages and their writes, uploads, notes, links, guides,
//     history, the manual.
//   - search: the indexes, the ranking, semantic search.
//   - news: watching, mentions, what is told and mailed.
//   - spaces: spaces made, moved and given away, sign-up, the settings'
//     edits.
//   - start: what runs at start: the upgrades, imports, getting started.
var wikiLayers = []string{"base", "access", "tasks", "pages", "search", "news", "spaces", "start"}

// wikiLayerOf: every file of go/internal/wiki but its tests, by its name,
// with its layer. The files go build leaves out here (wikiNotBuilt) are
// listed too, though only those it takes are read.
var wikiLayerOf = map[string]string{
	// base
	"clock.go":           "base",
	"commitwords.go":     "base",
	"config.go":          "base",
	"configfile.go":      "base",
	"ctime_linux.go":     "base",
	"ctime_other.go":     "base",
	"doc.go":             "base",
	"filelock_other.go":  "base",
	"filelock_unix.go":   "base",
	"gitstore.go":        "base",
	"jsonalias.go":       "base",
	"log.go":             "base",
	"mail.go":            "base",
	"messages.go":        "base",
	"messages_lists.go":  "base",
	"messages_notes.go":  "base",
	"messages_pages.go":  "base",
	"messages_people.go": "base",
	"messages_spaces.go": "base",
	"messages_tasks.go":  "base",
	"ownfolder_other.go": "base",
	"ownfolder_unix.go":  "base",
	"refusal.go":         "base",
	"secret.go":          "base",
	"spool.go":           "base",
	"storage.go":         "base",
	"throttle.go":        "base",
	"usage.go":           "base",
	"versions.go":        "base",
	"wiki.go":            "base",
	"wikiformat.go":      "base",
	"words.go":           "base",
	// access
	"access.go":       "access",
	"grants.go":       "access",
	"groups.go":       "access",
	"membership.go":   "access",
	"ownerholds.go":   "access",
	"place.go":        "access",
	"placefolders.go": "access",
	"placewords.go":   "access",
	"private.go":      "access",
	"spacefile.go":    "access",
	"users.go":        "access",
	// tasks
	"listfollow.go":    "tasks",
	"listrename.go":    "tasks",
	"taskaddress.go":   "tasks",
	"taskalias.go":     "tasks",
	"taskby.go":        "tasks",
	"taskfilespast.go": "tasks",
	"tasklists.go":     "tasks",
	"tasklogic.go":     "tasks",
	"tasks.go":         "tasks",
	"taskseen.go":      "tasks",
	"tasksetup.go":     "tasks",
	"tasksyntax.go":    "tasks",
	// pages
	"changes.go":       "pages",
	"deletedpages.go":  "pages",
	"files.go":         "pages",
	"folders.go":       "pages",
	"guides.go":        "pages",
	"lastchange.go":    "pages",
	"links.go":         "pages",
	"manual.go":        "pages",
	"merge.go":         "pages",
	"moveuploads.go":   "pages",
	"pageops.go":       "pages",
	"pages.go":         "pages",
	"quicknotes.go":    "pages",
	"repointlinks.go":  "pages",
	"uploads.go":       "pages",
	"uploadtickets.go": "pages",
	// search
	"retrieval.go":   "search",
	"searchdocs.go":  "search",
	"searchindex.go": "search",
	"searchrank.go":  "search",
	"semantic.go":    "search",
	// news
	"digest.go":   "news",
	"mentions.go": "news",
	"notify.go":   "news",
	"tell.go":     "news",
	"watch.go":    "news",
	// spaces
	"settingsedit.go":  "spaces",
	"signup.go":        "spaces",
	"spaceask.go":      "spaces",
	"spaceentries.go":  "spaces",
	"spacemoves.go":    "spaces",
	"spaceops.go":      "spaces",
	"spacetransfer.go": "spaces",
	"spaceview.go":     "spaces",
	// start
	"gettingstarted.go":     "start",
	"imports.go":            "start",
	"startup.go":            "start",
	"upgrade_listnames.go":  "start",
	"upgrade_spacefiles.go": "start",
	"upgrade_spaces.go":     "start",
	"upgrade_steps.go":      "start",
}

// wikiNotBuilt: the files of go/internal/wiki go build leaves out on Linux,
// where the guards run, so that the guard doesn't read them: each is
// another system's stand-in for a file beside it (ctime_linux.go,
// filelock_unix.go, ownfolder_unix.go) and holds no more than it. A file of
// logic only another system builds would pass unread, so any other file
// left out fails.
var wikiNotBuilt = []string{"ctime_other.go", "filelock_other.go", "ownfolder_other.go"}

// wikiUpward: today's uses that point up, each "lower -> higher: name": a
// declaration in a file of the lower layer uses name, declared in a file of
// the higher. A method is named with its type (Wiki.CanSee, Place.Sees), a
// field as its struct (PageFile for p.Slug).
// The list only gets shorter.
var wikiUpward = []string{
	"access -> news: Wiki.WatchesMoved",
	"access -> pages: Exists",
	"access -> pages: GuideFiles",
	"access -> pages: GuideReading",
	"access -> pages: GuideReading.pulled",
	"access -> pages: GuideSlug",
	"access -> pages: IsDir",
	"access -> pages: NotCommitted",
	"access -> pages: PageFile",
	"access -> pages: PullsNearestFirst",
	"access -> pages: ReadText",
	"access -> pages: RelInside",
	"access -> pages: Req",
	"access -> pages: ResolvePath",
	"access -> pages: TokenVia",
	"access -> pages: Wiki.IsProtected",
	"access -> pages: Wiki.IsQuicknote",
	"access -> pages: Wiki.IterPages",
	"access -> pages: Wiki.SafePath",
	"access -> pages: Wiki.SortedPages",
	"access -> pages: Wiki.keepPendingPages",
	"access -> pages: Wiki.unsavedBy",
	"access -> pages: Wiki.walkPages",
	"access -> pages: Wiki.wikiGuidePulls",
	"access -> pages: Wiki.writeFile",
	"access -> pages: WrittenAnyway",
	"access -> pages: errDetail",
	"access -> pages: errOr",
	"access -> pages: linksLeft",
	"access -> pages: unsafeRefusal",
	"access -> spaces: LeftGroup",
	"access -> spaces: SetGroups",
	"access -> spaces: SetIncludes",
	"access -> spaces: SetOwners",
	"access -> spaces: SettingsOf",
	"access -> spaces: Wiki.ChangeSettings",
	"access -> spaces: Wiki.MayMakeSpace",
	"access -> spaces: Wiki.changeSettings",
	"access -> spaces: Wiki.moveQuestion",
	"access -> spaces: entryUsers",
	"access -> spaces: mainSpaceFile",
	"access -> spaces: missing",
	"access -> spaces: nameList",
	"access -> spaces: namesAnd",
	"access -> spaces: namesOr",
	"access -> start: Wiki.mainSpaceFileThere",
	"access -> start: entryWords",
	"access -> start: groupEntries",
	"access -> start: groupSpaceEntries",
	"access -> start: spacesFormat",
	"access -> tasks: AskError.Confirm",
	"access -> tasks: AskError.Text",
	"access -> tasks: ListInfo",
	"access -> tasks: ListInfo.Group",
	"access -> tasks: ListInfo.Private",
	"access -> tasks: Owner",
	"access -> tasks: SortedKeys",
	"access -> tasks: Task",
	"access -> tasks: Wiki.MayPutAt",
	"access -> tasks: Wiki.ResolveTaskRefs",
	"access -> tasks: Wiki.resolveTaskRefsWhere",
	"access -> tasks: Wiki.seesTaskFilesPast",
	"access -> tasks: Wiki.spaceListNames",
	"access -> tasks: addressMain",
	"access -> tasks: addressPrivate",
	"access -> tasks: placeWords",
	"access -> tasks: sharedWord",
	"base -> access: Asker",
	"base -> access: AuthCode",
	"base -> access: Grant",
	"base -> access: GroupNameRE",
	"base -> access: GroupNameWhy",
	"base -> access: NoGroupsName",
	"base -> access: ParseGroups",
	"base -> access: ParseHash",
	"base -> access: ParseNames",
	"base -> access: Place",
	"base -> access: PublicEdit",
	"base -> access: PublicView",
	"base -> access: ReservedNameMsg",
	"base -> access: ReservedNames",
	"base -> access: RoleAdmin",
	"base -> access: RoleEditor",
	"base -> access: RoleViewer",
	"base -> access: Roles",
	"base -> access: Settings.JoinGroups",
	"base -> access: SpacesFolder",
	"base -> access: UploadFolderGlobs",
	"base -> access: User",
	"base -> access: UserNameRE",
	"base -> access: Visitor",
	"base -> access: VisitorAuthor",
	"base -> access: Wiki.OnePast",
	"base -> access: Wiki.VisibleSlugs",
	"base -> access: Wiki.endGoneUsersGrants",
	"base -> access: Wiki.seenFolders",
	"base -> access: Wiki.takeSpaces",
	"base -> access: Wiki.unseenAtTop",
	"base -> access: loadSpaceBook",
	"base -> access: peopleMemo",
	"base -> access: spaceBook",
	"base -> access: spaceFilesDir",
	"base -> access: spacesChange",
	"base -> news: Watched",
	"base -> news: Wiki.WatchesMoved",
	"base -> news: Wiki.kickDigests",
	"base -> news: Wiki.mentionsBefore",
	"base -> news: Wiki.tellMentions",
	"base -> news: digestSent",
	"base -> news: oneLine",
	"base -> pages: ChangeFacts",
	"base -> pages: CommitMark",
	"base -> pages: CommitWhat",
	"base -> pages: DeletedPage",
	"base -> pages: Exists",
	"base -> pages: GuideReading",
	"base -> pages: IsDir",
	"base -> pages: LinksPerHour",
	"base -> pages: NotCommitted",
	"base -> pages: PageFile",
	"base -> pages: ReadText",
	"base -> pages: UploadTicket",
	"base -> pages: Wiki.CommitOthersDrafts",
	"base -> pages: Wiki.ForgetDrafts",
	"base -> pages: Wiki.SafePath",
	"base -> pages: Wiki.SortedPages",
	"base -> pages: Wiki.commitRepointed",
	"base -> pages: Wiki.endFormerAdminsLinks",
	"base -> pages: Wiki.keepDrafts",
	"base -> pages: Wiki.moveWithLinks",
	"base -> pages: Wiki.placesOf",
	"base -> pages: Wiki.repointedApart",
	"base -> pages: baseList",
	"base -> pages: commitMarkOf",
	"base -> pages: lastCommit",
	"base -> pages: markFormat",
	"base -> pages: moreLinksLeft",
	"base -> pages: noshareEntry",
	"base -> pages: ownStateCommit",
	"base -> pages: pageMetaEntry",
	"base -> pages: taskMark",
	"base -> pages: taskMarkOf",
	"base -> pages: tasksFormat",
	"base -> pages: unsavedFile",
	"base -> pages: viaTrailerKey",
	"base -> search: IndexCache",
	"base -> search: PageCache",
	"base -> search: SearchDoc",
	"base -> search: TextCache",
	"base -> search: taskDocFile",
	"base -> search: tokenCache",
	"base -> spaces: ValidEmail",
	"base -> spaces: domainRE",
	"base -> spaces: errSettingsMoved",
	"base -> spaces: hourlyCap",
	"base -> spaces: newHourlyCap",
	"base -> spaces: signupsPerClient",
	"base -> spaces: signupsPerHour",
	"base -> start: Wiki.usersCame",
	"base -> start: spacesFormat",
	"base -> tasks: IsTaskFile",
	"base -> tasks: Look",
	"base -> tasks: SortedKeys",
	"base -> tasks: Wiki.newTaskStore",
	"base -> tasks: Wiki.noteTaskCommit",
	"base -> tasks: listFollowIndex",
	"base -> tasks: spaceListBook",
	"base -> tasks: taskFilesPast",
	"base -> tasks: userCounts",
	"news -> spaces: SpaceAsk",
	"news -> spaces: SpaceAsk.fresh",
	"pages -> news: Watched",
	"pages -> news: Watched.Covers",
	"pages -> news: Watched.pathspecs",
	"pages -> news: Wiki.MayWatch",
	"pages -> news: Wiki.WatchesOf",
	"pages -> search: repeatTokens",
	"pages -> spaces: Wiki.ChangeSettings",
	"pages -> spaces: Wiki.checkReaders",
	"pages -> spaces: hourlyCap.Take",
	"pages -> start: repointedAtUpgrade",
	"spaces -> start: entryWords",
	"spaces -> start: errUsersAtStart",
	"tasks -> news: AssignedBefore",
	"tasks -> news: Watched",
	"tasks -> news: Wiki.TellAssigned",
	"tasks -> news: Wiki.TellMentioned",
	"tasks -> news: Wiki.WatchesOf",
	"tasks -> news: Wiki.changeWatches",
	"tasks -> news: Wiki.loadWatches",
	"tasks -> news: Wiki.signedIn",
	"tasks -> news: Wiki.tellComment",
	"tasks -> news: Wiki.watchers",
	"tasks -> news: namesIn",
	"tasks -> pages: Exists",
	"tasks -> pages: IsDir",
	"tasks -> pages: NotCommitted",
	"tasks -> pages: PageFile",
	"tasks -> pages: ReadText",
	"tasks -> pages: Wiki.CommitAuthorOf",
	"tasks -> pages: Wiki.DraftAuthor",
	"tasks -> pages: Wiki.carryTaskFiles",
	"tasks -> pages: Wiki.commitApart",
	"tasks -> pages: Wiki.dropUnsaved",
	"tasks -> pages: Wiki.followsInto",
	"tasks -> pages: Wiki.keepPendingPages",
	"tasks -> pages: Wiki.pagesToRewrite",
	"tasks -> pages: Wiki.repointedApart",
	"tasks -> pages: Wiki.unsavedBy",
	"tasks -> pages: Wiki.writeFiles",
	"tasks -> pages: fileErr",
	"tasks -> pages: fileWrite",
	"tasks -> pages: fileWrites",
	"tasks -> pages: mendInto",
	"tasks -> pages: parseWikilink",
	"tasks -> pages: placeFiles",
	"tasks -> pages: shortTitle",
	"tasks -> pages: taskTrailers",
	"tasks -> pages: undoWindow",
	"tasks -> pages: wikilink",
	"tasks -> pages: withTrailers",
	"tasks -> search: SearchDoc",
	"tasks -> search: SearchDoc.WholeTask",
	"tasks -> search: Wiki.TaskSearchDocs",
	"tasks -> spaces: ConfirmValue",
	"tasks -> spaces: QuestionDigest",
	"tasks -> spaces: Wiki.leavesAsked",
	"tasks -> spaces: Wiki.listMoveQuestion",
	"tasks -> spaces: Wiki.listTasksQuestion",
	"tasks -> spaces: Wiki.taskMoveAsked",
	"tasks -> spaces: mainSpaceFile",
	"tasks -> spaces: nameList",
}

// TestTheWikisLayersPointDown: every file of go/internal/wiki is in
// wikiLayerOf, and what its declarations use of the package (functions,
// methods, types, variables, constants, and fields, each counted as the
// declaration it is a field of: its struct) is declared in its own layer
// or below, or listed in wikiUpward; no more and no fewer than listed.
// Wiki and its fields are declared in wiki.go, the bottom layer's, so every
// layer may use them.
func TestTheWikisLayersPointDown(t *testing.T) {
	rank := map[string]int{}
	for i, layer := range wikiLayers {
		rank[layer] = i
	}
	s, _ := readTypedSource(t)
	wikiLayersCoverTheFiles(t, s, rank)
	fields := wikiFields(s)
	found := map[string][]string{} // "lower -> higher: name": the declarations that use it, "file.go name"
	for path, f := range s.files {
		dir, file := filepath.Split(path)
		if filepath.ToSlash(dir) != "internal/wiki/" {
			continue
		}
		for _, d := range f.Decls {
			if g, ok := d.(*ast.GenDecl); ok && len(g.Specs) > 0 {
				if _, isImport := g.Specs[0].(*ast.ImportSpec); isImport {
					continue
				}
			}
			for _, decl := range declared(d) {
				ast.Inspect(decl.node, func(n ast.Node) bool {
					id, ok := n.(*ast.Ident)
					if !ok {
						return true
					}
					name, layer := wikiObjectLayer(s, fields, s.info.Uses[id])
					if name != "" && rank[layer] > rank[wikiLayerOf[file]] {
						key := wikiLayerOf[file] + " -> " + layer + ": " + name
						if where := file + " " + decl.name; !slices.Contains(found[key], where) {
							found[key] = append(found[key], where)
						}
					}
					return true
				})
			}
		}
	}
	if os.Getenv("ZONE_GUARD_LIST") != "" {
		t.Log("\n" + listed(found, func(key string) string { return fmt.Sprintf("%q,", key) }))
	}
	today := map[string]bool{}
	for _, key := range wikiUpward {
		if today[key] {
			t.Errorf("%s is listed twice in wikiUpward", key)
		}
		today[key] = true
	}
	for _, key := range wiki.SortedKeys(found) {
		if !today[key] {
			slices.Sort(found[key])
			t.Errorf("%s: used by %s, a use that points up, and not among today's.\n"+
				"A layer of go/internal/wiki uses only what is declared in its own or a lower one (wikiLayers). "+
				"Cut the use rather than list it: move what is used down, or what uses it up, or hand it in from above "+
				"(a parameter, a field of Wiki set at start). wikiUpward only gets shorter.",
				key, strings.Join(found[key], ", "))
		}
	}
	for _, key := range wikiUpward {
		if found[key] == nil {
			t.Errorf("%s: listed in wikiUpward, and no declaration uses it any more. The list only gets shorter: take the entry out.", key)
		}
	}
}

// wikiLayersCoverTheFiles: wikiLayerOf names every file of go/internal/wiki
// but its tests, each with a layer of wikiLayers, and no file that is gone;
// on Linux, the files the source s leaves out (go build's choice) are
// wikiNotBuilt's.
func wikiLayersCoverTheFiles(t *testing.T, s *source, rank map[string]int) {
	t.Helper()
	names, _ := filepath.Glob("internal/wiki/*.go")
	if len(names) == 0 {
		t.Fatal("no Go files in internal/wiki: the guard would read nothing there")
	}
	there := map[string]bool{}
	for _, name := range names {
		if file := filepath.Base(name); !strings.HasSuffix(file, "_test.go") {
			there[file] = true
			if _, ok := wikiLayerOf[file]; !ok {
				t.Errorf("internal/wiki/%s: a file without a layer. Add it to wikiLayerOf, in the layer of what it holds (wikiLayers says what each holds).", file)
			}
			read := s.files["internal/wiki/"+file] != nil
			if build.Default.GOOS == "linux" && read == slices.Contains(wikiNotBuilt, file) {
				t.Errorf("internal/wiki/%s: go build takes it here: %v, and wikiNotBuilt says the opposite. "+
					"A file only another system builds isn't read by the guards: keep in it no more than a stand-in "+
					"for a file Linux builds, and list it in wikiNotBuilt; a file that is built again comes out of the list.", file, read)
			}
		}
	}
	for _, file := range wiki.SortedKeys(wikiLayerOf) {
		if _, ok := rank[wikiLayerOf[file]]; !ok {
			t.Errorf("internal/wiki/%s: its layer %q isn't one of wikiLayers.", file, wikiLayerOf[file])
		}
		if !there[file] {
			t.Errorf("internal/wiki/%s: listed in wikiLayerOf, and the file is gone: take the entry out.", file)
		}
	}
}

// wikiObjectLayer: a package-level object of go/internal/wiki, a method
// of a type declared there or a field of one, by its name (a method with its
// type's: Place.Sees; a field by its struct's, as fields says), and the
// layer of the file it is declared in. Anything else (a local, a package
// imported, another package's object) is "".
func wikiObjectLayer(s *source, fields map[types.Object]string, obj types.Object) (name, layer string) {
	if obj == nil || obj.Pkg() != s.wiki {
		return "", ""
	}
	name = obj.Name()
	if v, ok := obj.(*types.Var); ok && v.IsField() {
		if name = fields[v.Origin()]; name == "" {
			return "", "" // a field of a struct declared outside the package's files (none) or inside a function's
		}
	} else if fn, ok := obj.(*types.Func); ok && fn.Signature().Recv() != nil {
		recv := fn.Signature().Recv().Type()
		if p, ok := recv.(*types.Pointer); ok {
			recv = p.Elem()
		}
		named, ok := recv.(*types.Named)
		if !ok {
			return "", "" // a method of an interface written out, which only its own declaration names
		}
		name = named.Obj().Name() + "." + name
	} else if obj.Parent() != s.wiki.Scope() {
		return "", ""
	}
	dir, file := filepath.Split(s.fset.Position(obj.Pos()).Filename)
	if filepath.ToSlash(dir) != "internal/wiki/" {
		return "", ""
	}
	return name, wikiLayerOf[file]
}

// wikiFields: every field declared in a top-level declaration of a file of
// go/internal/wiki, with the name of that declaration (its struct's, or the
// variable's or function's whose struct written out holds it), so that a
// use of a field counts as one of its struct, in the struct's layer.
func wikiFields(s *source) map[types.Object]string {
	fields := map[types.Object]string{}
	for path, f := range s.files {
		if dir, _ := filepath.Split(path); filepath.ToSlash(dir) != "internal/wiki/" {
			continue
		}
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				ast.Inspect(decl.node, func(n ast.Node) bool {
					if id, ok := n.(*ast.Ident); ok {
						if v, ok := s.info.Defs[id].(*types.Var); ok && v.IsField() {
							fields[v] = decl.name
						}
					}
					return true
				})
			}
		}
	}
	return fields
}
