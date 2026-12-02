package main

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// The access code (AGENTS.md, Key Constraints: One permission model) is
// four files, each with what it alone says: go/place.go what a place is and
// where it is kept, go/membership.go who is in one, go/access.go who may
// see and change what, and go/placewords.go how a place is said and shown.
// The guards here hold the rest of the package, and each of the four for
// what is another's, to it: what only one file should say (may this user
// write at all: access.go; where the kept folders are: place.go; who is in
// a group: membership.go) and what only the files that tell the kinds of
// place apart should say (which kind a place is, and whose: place.go,
// membership.go, placewords.go) is counted wherever else it is said,
// function by function, and compared with a list of where it is said
// today. Each guard names the files it leaves out (accessFile, placeFile,
// membershipFile, accessFiles, kindFiles). One guard leaves out none: what
// a connection was given less decides in one function of membership.go, so
// it is counted there too.
//
// A list is today's exceptions, not a permission: a use in a function that
// isn't listed fails, one more in a function that is fails, and so does an
// entry whose uses are gone or fewer, so a list only gets shorter. Each
// test's message says what to ask instead.
//
// Not watched: a function that asks the access code is itself a door. New
// code that decides who sees or changes something by calling one
// (isQuicknote, isPrivateHome, isGroupHome, mayUndoUpload, uploadOf,
// mayDiscuss …), or from a value such a function worked out, names nothing
// that is counted here and passes. So a list, and such a function, is also
// where a review looks: it answers for what it was written for, and not for
// a new question.
//
// Not seen either, so each of these passes:
//
//   - the packages in go/internal/ (the task store is told where an owner's
//     files are, ownerFolder, and asks an owner itself: Owner.Shared),
//     the templates and the browser's code;
//   - a place's folder, or a path, taken apart as text
//     (strings.HasPrefix(p.folder(), …)), or asked which folder of them all
//     it is in to tell a group's from a user's (notYours and notYoursFolder
//     choose their words by inGroupsFolder);
//   - an owner read as a place's kind (Owner.Group, Owner.Personal,
//     Task.Private, ListInfo.Group), which TestAnOwnerIsAskedNotSpelled
//     holds to asking the owner;
//   - a place asked through an interface;
//   - a place made by a literal of a type parameter whose constraint has
//     its fields, from a variable of an unnamed struct of its fields that
//     is filled field by field and handed on as a place, or written
//     through package unsafe;
//   - the settings read past the functions named here (isViewer,
//     asker.ReadOnly, User.Groups), and the task store's hook called by its
//     field (taskFiles.MayWrite).
//
// And of a kept folder's name:
//
//   - the bare word in a constant or variable of the code's own;
//   - a join called through a function value (j := filepath.Join;
//     j("groups", u));
//   - the bare word put into a path another way (strings.Join, a
//     strings.Builder, a []string);
//   - the folder in the middle of a string, which doesn't start with it
//     (root + "/private/" + u, "in private/%s", a regular expression), and
//     so a route's pattern or URL ("GET /groups/{group}", "/groups/" + g):
//     the routes are spelled where they are registered, not asked of
//     place.go;
//   - a listed use of usersFolder() or groupsFolder() changed, at the same
//     count, from naming the folder to joining a name to it.
//
// The bare word isn't counted wherever it stands, since it is also a form's
// field, a key of the settings file and of JSON, a module's name, a tool's
// argument and an index's folder (searchindex.go groupIndexes). A review
// still has to look.
//
// What the lists cost: the kept-folder guard counts a message's text too,
// when it names a folder, and a listed function that is split or renamed
// moves its entry. So a number changes with the code now and then, after a
// look at whether an access decision moved with it.

// A write asks about what it writes: canWrite with the page, canWriteList
// with the list, and where a door knows only where it writes (a place's
// uploads, a user's own pins, a registry) place.writes or mayWriteTasksAt
// with that place. changesNothing and mayWriteTasks say only that the user
// may write at all: they are left for where there is no place to ask with,
// and the list says for each why there is none.
func TestAWriteIsAskedWithWhatItWrites(t *testing.T) {
	today := map[string]int{
		"changes.go undoOffers":                1, // no Undo at all, before a commit is looked at: the commits are of many places
		"importsweb.go server.importForm":      1, // Import pages' form, on which the place is chosen
		"importsweb.go server.importUpload":    1, // before the upload is read, which says the place
		"mcpguides.go tools.toolList":          1, // which tools a connection is given: a tool is of no place
		"mcpweb.go server.callMCPTool":         1, // a writing tool, refused before it reads what it is to write
		"pageops.go renameTagOp":               1, // a tag is in no one list: its rename writes every place's tasks
		"routes.go server.apiPagesList":        1, // is Import pages listed: its place is chosen on the form
		"routes.go server.tasksPageViewOf":     2, // the Tasks page's menu: pins, New list…, Rename tag…, of no one place
		"tasklists.go createListOp":            1, // before the name is checked and the list's owner chosen
		"tasklists.go listForWrite":            1, // its message, also for a list that isn't there
		"tasklogic.go newTaskStore":            1, // handed to the task store, which asks it at every write, of several owners' files at once
		"tasks.go reorderTasks":                1, // before the tasks are read
		"tasks.go taskUndoLocked":              1, // before the tasks are read
		"tasksapi.go server.apiImport":         1, // before the file's lists are known
		"tasksembed.go server.buildTasksEmbed": 2, // Import… in a view of no one list; Updates' Mark all read, kept in no place
		"views.go server.mayDiscuss":           1, // is Discuss… offered: the task's list is chosen in its dialog
	}
	s := readSource(t)
	found := s.outside(accessFile, func(n ast.Node) bool { return s.named(n, "changesNothing", "mayWriteTasks") })
	holdTo(t, accessFile, found, today, "changesNothing or mayWriteTasks, which ask only whether the user may write at all",
		"Ask canWrite(user, slug) for a page or canWriteList(user, l) for a list, which ask who sees its place too, "+
			"or place.writes(user) / mayWriteTasksAt(user, place) with the place the write goes to; "+
			"what is offered on a page is asked the same way, of the page, list or place it is offered for.")
}

// The files a guard doesn't count, each for its own rule. accessFile:
// access.go, where who may see and change what is decided, and so whether a
// user may write at all. placeFile: place.go, where each place keeps what
// is its. membershipFile: membership.go, where the settings are asked who
// is in a group. accessFiles: the three together, for what all of them may
// name (the folder of all the users' or all the groups' folders, an asker's
// groups by their names). kindFiles: the files that tell the kinds of place
// apart, place.go, membership.go and placewords.go (how a place is said and
// shown), which the kind guard leaves out: access.go is held by it as any
// other file.
var (
	accessFile     = []string{"access.go"}
	placeFile      = []string{"place.go"}
	membershipFile = []string{"membership.go"}
	accessFiles    = []string{"place.go", "membership.go", "access.go"}
	kindFiles      = []string{"place.go", "membership.go", "placewords.go"}
)

// The place a write is asked with is the one it writes: placeOf(slug),
// ownerPlace(owner), an upload's. One made up on the spot to have something
// to ask with (everyone(), place{…}) answers for no write, so it is counted
// where it is handed to place.writes or mayWriteTasksAt, and listed where
// what is written really is everyone's. Not seen: a made-up place handed on
// in a variable.
func TestAWriteIsAskedWithItsOwnPlace(t *testing.T) {
	today := map[string]int{
		"tasksembed.go server.embedSettingsFor":  1, // All tasks' settings, as setAllTasksParams asks
		"tasksembed.go server.noListHTML":        1, // the form makes a shared list
		"tasksembed.go server.setAllTasksParams": 1, // All tasks' settings are in the shared registry
	}
	s := readSource(t)
	madeUp := func(e ast.Expr) bool {
		switch x := ast.Unparen(e).(type) {
		case *ast.CallExpr:
			return s.named(x.Fun, "everyone")
		case *ast.CompositeLit:
			return s.named(x.Type, "place")
		}
		return false
	}
	found := s.outside(accessFile, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return false
		}
		if sel, ok := call.Fun.(*ast.SelectorExpr); ok && s.of(sel, "place", "writes") {
			return madeUp(sel.X)
		}
		fun := call.Fun
		if sel, ok := fun.(*ast.SelectorExpr); ok {
			fun = sel.Sel // wk.mayWriteTasksAt(…)
		}
		return s.named(fun, "mayWriteTasksAt") && slices.ContainsFunc(call.Args, madeUp)
	})
	holdTo(t, accessFile, found, today, "place.writes or mayWriteTasksAt asked with a place made up on the spot (everyone(), place{…})",
		"Ask with the place that is written: placeOf(slug) for a page or a file, ownerPlace(owner) for a task, a list or a registry. "+
			"Where there is none, the write is asked of the user (mayWriteTasks, changesNothing) and listed in TestAWriteIsAskedWithWhatItWrites.")
}

// Where the users' and the groups' folders are is place.go's to say: a
// place's folder (place.folder, userFolder, groupFolder, ownerFolder;
// privateFolder, an asker's own, is made of userFolder), whether a path is
// in one of the two (inUsersFolder, inGroupsFolder), whose a path is
// (placeOf), and every pattern that spells such a path. A path put together
// elsewhere from privateDir or groupsDir, in access.go and membership.go
// too, is a second copy of the rule. Counted: privateDir, groupsDir, keptDirs, a
// field PrivateDir or GroupsDir (as the task store once had), a string that
// starts with "private/" or "groups/", and the bare word "private" or
// "groups" where a path is put together from it (handed to path.Join,
// filepath.Join or fmt.Sprint, Sprintf or Sprintln, or added with +).
//
// The name of the folder of them all (usersFolder, groupsFolder) is for
// what takes that folder whole: lists it, compares with it, names it in a
// message. Every use of either outside the access files is listed, however
// it is written (called, handed on as a function value), so a new one is
// looked at when it is added: whatever joins a name to one (+ "/" + g, a
// Sprintf, strings.Join, a variable, a nested Join) fails as a use the list
// doesn't have, with no guess at how a path is spelled. What the list can't
// tell is a listed use changed, at the same count, from naming the folder
// to joining a name.
func TestTheKeptFoldersAreBuiltInOnePlace(t *testing.T) {
	s := readSource(t)
	parts := map[ast.Expr]bool{} // what a path is put together from: seen before its literals are
	found := s.outside(placeFile, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if s.imported(x.Fun, "path", "Join") || s.imported(x.Fun, "path/filepath", "Join") || s.imported(x.Fun, "fmt", "Sprint", "Sprintf", "Sprintln") {
				for _, arg := range x.Args {
					parts[ast.Unparen(arg)] = true
				}
			}
		case *ast.BinaryExpr:
			if x.Op == token.ADD {
				parts[ast.Unparen(x.X)], parts[ast.Unparen(x.Y)] = true, true
			}
		case *ast.AssignStmt:
			if x.Tok == token.ADD_ASSIGN {
				parts[ast.Unparen(x.Rhs[0])] = true
			}
		case *ast.BasicLit:
			v, err := strconv.Unquote(x.Value)
			if x.Kind != token.STRING || err != nil {
				return false
			}
			return strings.HasPrefix(v, privateDir+"/") || strings.HasPrefix(v, groupsDir+"/") ||
				parts[x] && (v == privateDir || v == groupsDir)
		case *ast.Ident:
			// The task store's fields, by their names: they are another package's.
			return x.Name == "PrivateDir" || x.Name == "GroupsDir" || s.named(n, "privateDir", "groupsDir", "keptDirs")
		}
		return false
	})
	holdTo(t, placeFile, found, map[string]int{}, "privateDir, groupsDir or keptDirs (or a path spelled out), from which a kept folder is put together",
		"Ask place.go: placeOf(path) for whose a path is, place.folder(), privateFolder(user), userFolder(name), groupFolder(group) "+
			"or ownerFolder(owner) for where a place keeps its pages, inUsersFolder or inGroupsFolder for whether a path is in one; "+
			"a pattern that spells such a path goes in place.go, beside privateNameRE. What is missing is a function in place.go, beside them.")

	today := map[string]int{
		"commands.go userCommand.remove":    3, // its messages: without users private/ is an ordinary folder
		"configfile.go takeSettings":        1, // the same, why a change waits for a restart
		"groups.go groupNameUsed":           1, // the folders in groups/, by their names
		"groups.go groupTakenMsg":           1, // a message
		"mcpargs.go tools.notYours":         5, // a refusal, naming the folder
		"merge.go commitOthersDrafts":       2, // what lies uncommitted in the two folders
		"pages.go pageFolders":              1, // groups/ itself, no folder for a page
		"server.go server.logStartWarnings": 6, // the start's warnings
	}
	found = s.outside(accessFiles, func(n ast.Node) bool { return s.named(n, "usersFolder", "groupsFolder") })
	holdTo(t, accessFiles, found, today, "usersFolder() or groupsFolder(), the name of the folder of them all",
		"Name or list that folder whole only: a place's folder is userFolder(name) or groupFolder(group), "+
			"whether a path is in it inUsersFolder or inGroupsFolder, never one of these with a name joined to it or compared with a part of a path.")
}

// Which kind a place is (a user's, a group's, everyone's, no one's, a
// task's) and whose, is asked in place.go, membership.go and placewords.go
// (kindFiles): elsewhere, in access.go too, the place answers (shared,
// personal, forMembers, own, sees, theirs, within, folder, home, uploads …)
// or a function of placewords.go says it in words or marks, so in the Go
// code a place's kind is read in those three files alone
// (what tells kinds apart without a place, a path's first folder, a task's
// owner or a link's ?from=, isn't seen here, nor are the templates and the
// browser's code, which draw the marks themselves). Nor is a place made
// elsewhere with its fields:
// one comes from placeOf, placeAt, ownerPlace, taskPlace or everyone(), and
// place{} is no one's. A place made is told by its type, however that is
// written: a literal with elements of place (place{ofGroup, g},
// place{kind: 2}, &place{…}, the {…} of a []place, a [n]place or a
// map[k]place, a literal of another name of the type), or of a type made
// of the same fields (type loc place, struct{kind placeKind; name string}),
// and any conversion to place or *place. Not seen: a literal of a type
// parameter whose constraint is such a struct, a variable of an unnamed
// struct of those fields that is filled field by field and handed on as a
// place (no literal, no conversion), and memory written through package
// unsafe.
//
// What a place says of whose it is, under names of its own (author,
// listsOwner, indexName; markedAs, placeName and newFrom of placewords.go,
// the last read back by its "group:" where a new page is offered), is for
// what each was written for, not a way back to the kind: every use outside
// those files is listed, function by function, so a new one is looked at
// when it is added.
func TestAPlacesKindIsNamedInOnePlace(t *testing.T) {
	s := readSource(t)
	placeType := s.pkg.Scope().Lookup("place").Type()
	isPlace := func(t types.Type) bool { // a place, a pointer to one, or a type of its fields
		if t == nil {
			return false
		}
		if p, ok := types.Unalias(t).(*types.Pointer); ok {
			t = p.Elem()
		}
		return types.Identical(types.Unalias(t).Underlying(), placeType.Underlying())
	}
	found := s.outside(kindFiles, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CompositeLit:
			return len(x.Elts) > 0 && isPlace(s.info.Types[x].Type)
		case *ast.CallExpr:
			fun := s.info.Types[x.Fun]
			return fun.IsType() && isPlace(fun.Type)
		}
		return s.named(n, "ofUser", "ofGroup", "ofEveryone", "ofNoOne", "ofTask") || s.of(n, "place", "kind", "name", "user", "group")
	})
	holdTo(t, kindFiles, found, map[string]int{}, "a place's kind (ofUser, ofGroup …, p.kind), whose it is (p.name, p.user(), p.group()), or a place made with its fields (place{…}, place(…))",
		"Ask the place what the code wants to know (shared, personal, forMembers, own, sees, theirs, within, folder, home, uploads); "+
			"what no method answers yet becomes a method of place in place.go (or, where it takes who asks, in membership.go), and what says a place in words or marks a function in placewords.go, "+
			"never a switch on its kind elsewhere. A place comes from placeOf, placeAt, ownerPlace, taskPlace or everyone().")

	whose := map[string]int{
		"merge.go commitOthersDrafts":           1, // author: whose a draft found uncommitted is, for its commit
		"pageops.go linkNewOp":                  1, // newFrom: the place a link's new page is offered from
		"render.go server.wikilinker":           1, // newFrom: the same, in the link to a page that isn't there
		"retrieval.go acceptsWhere":             1, // placeName: the place search's in: names
		"searchindex.go indexCache.placePath":   1, // indexName: where a group's index files are kept
		"routes.go server.apiPagesList":         1, // markedAs: the page list's marks
		"routes.go server.newPageOfferOf":       1, // newFrom: is the offer the one the link made
		"routes.go server.pageViewOf":           1, // markedAs: the page view's marks
		"tasklists.go listRenamePlan.scanPages": 1, // listsOwner: whose pages a list's rename rewrites
		"views.go server.pageMenu":              1, // markedAs: the page menu's group, its Share… from it
	}
	found = s.outside(kindFiles, func(n ast.Node) bool {
		return s.named(n, "markedAs", "placeName", "newFrom") || s.of(n, "place", "author", "listsOwner", "indexName")
	})
	holdTo(t, kindFiles, found, whose, "whose a place is, under a name of its own (place.author, listsOwner, indexName, markedAs, placeName, newFrom)",
		"Each answers for what it was written for: ask the place what the code wants to know (personal, forMembers, sees, own …), "+
			"or give place a method in place.go that answers it; never read whose a place is from one of these to tell its kind.")
}

// Who is in a place is one question, place.member in membership.go, which
// answers for an asker and is where a connection's limits are applied;
// sees, own, theirs, canSee, canSeeTask and canSeeList ask it, and so do
// the places an asker is in (groupPlaces) and a place's people (placeSeers,
// losers, listMembers). Who is in a group is another: the settings' fact
// about people, asked by a name (memberOf, groupsOf, groupIn,
// groupMembers), which knows no connection: counted wherever it is asked
// outside membership.go (in place.go, access.go and placewords.go too). An
// asker's groups by their names are counted outside the access files. Each
// has its own list.
//
// The settings' fact, people: left for what is about the people of a group
// as the settings have them (the Groups page and the zonewiki group
// commands, which read the settings handed to them, a change that waits
// included, not the ones in effect that a place asks; a group's people in
// words), never for whether an asker sees a page, a task or a list. The
// Groups page shows its own parts by it (a group's people and its link to
// the pages, to who is in the group), to the person signed in, by a
// session: no connection's token reaches it.
// TestWhatIsTheirsIsAskedInOnePlace (asker_test.go) holds the narrower rule
// with fewer exceptions: the settings are asked with an asker's name only
// in the lines it lists.
//
// The groups of an asker by their names (groupsFor; inGroup, which nothing
// outside the access files asks any more): the access code's own answer,
// with the connection's limits, so no way round them; listed because a name is all
// that a form's choices, a menu or a connection's grant can show, and
// outside the access code a place isn't asked whose it is. What turns such
// a name back into a place (a folder, a task owner) asks for the places
// instead (groupPlaces, placeAt, Store.Owners).
func TestMembershipIsAskedInOnePlace(t *testing.T) {
	people := map[string]int{
		"settingsedit.go groupLine":       1, // a group in a line, of the settings handed in: zonewiki group list, the Groups page's message after a change
		"settingsedit.go leftGroup":       2, // who a change to a group takes out: between the settings before and after
		"groupsweb.go server.groupLinks":  3, // the Groups page: each group's people, and whether the person in the browser is one, as the latest settings have it
		"groupsweb.go server.groupsDone":  2, // the Groups page's messages: to who is in the group by the latest settings, and who of those named left it
		"groupsweb.go server.groupsRoute": 1, // the same, after leaving: no longer in it by the latest settings
		"groupsweb.go server.showGroups":  1, // the Groups page: the groups of the person in the browser first, by the latest settings
		"private.go groupWho":             1, // a group's people, in words, by the group's name
		"tell.go tellables":               1, // who of a page's readers is in a group: people known by name, not who asks
		"users.go Settings.groupMembers":  1, // how the settings work it out
		"users.go Settings.memberOf":      1, // the same
	}
	names := map[string]int{
		"importsweb.go server.showImport":  1, // Import pages' form: the groups it offers
		"oauth.go server.chooseReach":      1, // the groups a connection can be given: a grant keeps their names
		"private.go shareTargets":          1, // Share…'s dialog names the group a page would go to
		"routes.go server.pageRoutes":      1, // New page's form: the groups it offers
		"routes.go server.tasksPageViewOf": 1, // New list…'s form: the groups it offers
		"tell.go tellables":                1, // Tell…'s menu names the groups
		"views.go server.moduleLinks":      1, // the Groups module's link and its tip
		"views.go server.page":             1, // every page's layout: search's Where menu
	}
	s := readSource(t)
	found := s.outside(membershipFile, func(n ast.Node) bool {
		return s.of(n, "Settings", "memberOf", "groupsOf", "groupIn", "groupMembers")
	})
	holdTo(t, membershipFile, found, people, "who is in a group, asked of the settings (memberOf, groupsOf, groupIn, groupMembers)",
		"Ask the place: placeOf(slug).sees(user), canSee, canSeeTask or canSeeList for what an asker sees, placeSeers(place) or listMembers "+
			"for a place's people; what is missing is a function in membership.go, which takes the asker (never the settings with an asker's name).")
	found = s.outside(accessFiles, func(n ast.Node) bool { return s.named(n, "inGroup", "groupsFor") })
	holdTo(t, accessFiles, found, names, "an asker's groups by their names (groupsFor, inGroup)",
		"Ask the place whether the asker sees it (placeAt(folder), ownerPlace(owner), placeOf(slug), then place.sees), "+
			"and groupPlaces(user) for the places to list or whose folders are wanted; groupsFor is for a name that is shown.")
}

// What a connection was given less than its user sees (asker.NoPrivate,
// asker.OnlyGroups: HasPrivate, HasGroup, Narrowed) decides in one function,
// place.member, which every question about who is in a place asks: read
// anywhere else, a limit holds at that door and not at the next. Counted in
// every file, membership.go too: a call of HasPrivate, HasGroup, Narrowed or
// WithGroups and a read of NoPrivate or OnlyGroups on anything that isn't
// one of this package's own types (a grant's less has fields of those names:
// what a connection was given, kept as data in grants.go and shown and
// chosen in oauth.go and on the Assistants page, none of which decides who
// sees what), and those fields set in an asker written out. Not seen:
// asker.Groups, which says nothing without OnlyGroups, a limit read in
// go/internal/ (the asker's own package), and code that decides by a
// function that asks here (lacksPrivate, hasPrivate). One read asks only
// whether there is a limit, not what it reaches: watchesFolder, where a person
// names any folder to watch and a connection given less only one it sees
// (canSee, so place.member decides which), asked for a watch set or ended
// and for one a folder's move would carry.
func TestAConnectionsLimitsDecideInOnePlace(t *testing.T) {
	today := map[string]int{
		"membership.go place.member":               2, // the one place they decide: HasPrivate for a user's place, HasGroup for a group's
		"membership.go place.tasksEveryReaderSees": 1, // WithGroups(nil): makes an asker of no group to ask as, for what every reader sees
		"watch.go watchesFolder":                   1, // Narrowed: that there is a limit at all, then canSee for what it reaches; for a folder's watch alone
		"grants.go less.asker":                     2, // makes a connection's asker from its grant: NoPrivate set, WithGroups
	}
	s := readSource(t)
	found := s.outside(nil, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			if !slices.Contains([]string{"HasPrivate", "HasGroup", "Narrowed", "WithGroups", "NoPrivate", "OnlyGroups"}, x.Sel.Name) {
				return false
			}
			if s.info.Selections[x] != nil {
				return false // a field of one of the package's own types: a grant's
			}
			id, _ := x.X.(*ast.Ident)
			_, imported := s.info.Uses[id].(*types.PkgName)
			return !imported
		case *ast.CompositeLit:
			if !s.named(x.Type, "asker") {
				return false
			}
			for _, e := range x.Elts {
				if kv, ok := e.(*ast.KeyValueExpr); ok {
					if key, ok := kv.Key.(*ast.Ident); ok && (key.Name == "NoPrivate" || key.Name == "OnlyGroups") {
						return true
					}
				}
			}
		}
		return false
	})
	holdTo(t, []string{"place.member (membership.go)"}, found, today, "what a connection was given less (HasPrivate, HasGroup, Narrowed, NoPrivate, OnlyGroups, WithGroups)",
		"Ask the place: place.own or place.sees for one thing, hasPrivate or lacksPrivate for the asker's own private place, "+
			"groupPlaces or groupsFor for their groups; a limit is applied in place.member and nowhere else.")
}

// What a place is, and where it is kept, doesn't depend on who asks: place.go
// answers for a path, an owner or a place alone, and who is in a place
// (membership.go) and who may see or change what is kept there (access.go)
// are asked with an asker, in those files. So nothing in place.go names an
// asker: not the type, not asUser, not a question of place that takes one
// (member, sees, own, theirs, writes). Not seen: an asker that comes from a
// function's result and is handed on without its type being written.
func TestAPlaceIsWhatItIsWhoeverAsks(t *testing.T) {
	s := readSource(t)
	for _, name := range placeFile {
		ast.Inspect(s.files[name], func(n ast.Node) bool {
			if n != nil && (s.named(n, "asker", "asUser") || s.of(n, "place", "member", "sees", "own", "theirs", "writes")) {
				t.Errorf("%s: %s names who asks. What a place is doesn't depend on that: "+
					"who is in a place goes in membership.go, who may see or change what is kept there in access.go.", s.fset.Position(n.Pos()), name)
			}
			return true
		})
	}
}

// holdTo: what was found outside the files inside names is what the list
// says, function by function: no use the list doesn't have, and no entry
// the source doesn't have any more.
func holdTo(t *testing.T, inside []string, found map[string][]string, today map[string]int, what, instead string) {
	t.Helper()
	wheres := make([]string, 0, len(found)+len(today))
	for where := range found {
		wheres = append(wheres, where)
	}
	for where := range today {
		if found[where] == nil {
			wheres = append(wheres, where)
		}
	}
	slices.Sort(wheres)
	for _, where := range wheres {
		at, listed := found[where], today[where]
		switch {
		case listed == 0:
			t.Errorf("%s: %s, outside %s, in a function that isn't among today's exceptions (%s).\n%s",
				where, what, strings.Join(inside, " and "), strings.Join(at, ", "), instead)
		case len(at) > listed:
			t.Errorf("%s: %d times %s, where today's exceptions have %d (%s): one that is new.\n%s",
				where, len(at), what, listed, strings.Join(at, ", "), instead)
		case len(at) < listed:
			t.Errorf("%s: listed here with %d, and the source has %d now: %s. The list only gets shorter: "+
				"lower the number, or take the entry out when none is left.", where, listed, len(at), what)
		}
	}
}

// source: the package's source but its tests, parsed and its names resolved
// (go/types), so that a guard asks what a name is, not how it is spelled:
// p.kind of a place, not the kind of a refusal; privateDir the constant, not
// a variable someone called so.
type source struct {
	fset  *token.FileSet
	files map[string]*ast.File
	info  *types.Info
	pkg   *types.Package
}

// noImports: every import as an empty package. The guards ask about names
// of this package alone, so what the others hold stays unknown here (and
// what is made from it has no type: source.of says how that is read).
type noImports struct{}

func (noImports) Import(p string) (*types.Package, error) {
	pkg := types.NewPackage(p, path.Base(p))
	pkg.MarkComplete()
	return pkg, nil
}

func readSource(t *testing.T) *source {
	t.Helper()
	s := &source{fset: token.NewFileSet(), files: map[string]*ast.File{}, info: &types.Info{
		Uses: map[*ast.Ident]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Types: map[ast.Expr]types.TypeAndValue{}}}
	names, _ := filepath.Glob("*.go")
	var files []*ast.File
	for _, name := range names {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(s.fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		s.files[name] = f
		files = append(files, f)
	}
	// Its errors are the other packages' names, which noImports doesn't have.
	conf := types.Config{Importer: noImports{}, Error: func(error) {}}
	s.pkg, _ = conf.Check("main", s.fset, files, s.info)
	if s.pkg == nil || s.function("placeOf") == nil || s.member("place", "kind") == nil || s.member("Settings", "memberOf") == nil {
		t.Fatal("the package's names weren't resolved: the guards would pass whatever the source says")
	}
	for _, name := range slices.Concat(accessFile, placeFile, membershipFile, accessFiles, kindFiles) {
		if s.files[name] == nil {
			t.Fatalf("%s isn't there: accessFile, placeFile, membershipFile, accessFiles and kindFiles name the files the guards leave out", name)
		}
	}
	return s
}

// named: n is one of the package's own names (a function, constant or
// variable declared at its top), used.
func (s *source) named(n ast.Node, names ...string) bool {
	id, ok := n.(*ast.Ident)
	if !ok || !slices.Contains(names, id.Name) {
		return false
	}
	obj := s.info.Uses[id]
	return obj != nil && (obj.Parent() == s.pkg.Scope() || obj == s.function(id.Name))
}

// function: a function of the package by its name: one declared at its top,
// a method of Wiki, which is what a function that reaches a wiki's state
// is (wiki.go), a method of server, which is what one of a web file is
// (server.go), or a method of tools, which is what one of an mcp file is
// (mcp.go). nil when there is none.
func (s *source) function(name string) types.Object {
	if obj, ok := s.pkg.Scope().Lookup(name).(*types.Func); ok {
		return obj
	}
	for _, typ := range []string{"Wiki", "server", "tools"} {
		if obj, ok := s.member(typ, name).(*types.Func); ok {
			return obj
		}
	}
	return nil
}

// of: n is x.name, with name one of names and what it selects typ's own
// field or method of that name. It is asked of what is selected, not of
// x's type, so a member reached through a struct that embeds typ, a pointer
// or another name of the type (type loc = place) is typ's too. Where
// nothing is known of x here (it is made from another package's), x.name
// counts as well: better a use to look at than one passed over.
func (s *source) of(n ast.Node, typ string, names ...string) bool {
	sel, ok := n.(*ast.SelectorExpr)
	if !ok || !slices.Contains(names, sel.Sel.Name) {
		return false
	}
	if selected := s.info.Selections[sel]; selected != nil {
		return selected.Obj() == s.member(typ, sel.Sel.Name)
	}
	if id, ok := sel.X.(*ast.Ident); ok {
		if _, imported := s.info.Uses[id].(*types.PkgName); imported {
			return false // another package's name: taskmodel.GroupOwner
		}
	}
	return true
}

// member: the field or method name of the package's type typ (nil when it
// has none).
func (s *source) member(typ, name string) types.Object {
	tn, ok := s.pkg.Scope().Lookup(typ).(*types.TypeName)
	if !ok {
		return nil
	}
	obj, _, _ := types.LookupFieldOrMethod(tn.Type(), true, s.pkg, name)
	return obj
}

// imported: fun is one of names of the package imported from path
// (filepath.Join).
func (s *source) imported(fun ast.Expr, path string, names ...string) bool {
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok || !slices.Contains(names, sel.Sel.Name) {
		return false
	}
	id, _ := sel.X.(*ast.Ident)
	pkg, ok := s.info.Uses[id].(*types.PkgName)
	return ok && pkg.Imported().Path() == path
}

// outside: where the source outside the files inside names (accessFile,
// kindFiles …) has what is asks for: "file.go function" (a method as
// "type.method"; a constant, variable or type declared at the top of a
// file by its name) to each position there. Declarations of one name in a
// file add up under that name.
func (s *source) outside(inside []string, is func(ast.Node) bool) map[string][]string {
	found := map[string][]string{}
	for name, f := range s.files {
		if slices.Contains(inside, name) {
			continue
		}
		for _, d := range f.Decls {
			for _, decl := range declared(d) {
				where := name + " " + decl.name
				ast.Inspect(decl.node, func(n ast.Node) bool {
					if n != nil && is(n) {
						p := s.fset.Position(n.Pos())
						found[where] = append(found[where], fmt.Sprintf("%s:%d", p.Filename, p.Line))
					}
					return true
				})
			}
		}
	}
	return found
}

// declared: what a declaration at the top of a file declares, by name: a
// function (a method as "type.method", also of a type with parameters), or
// each constant, variable and type, with all that is written in it (a
// variable's function, a struct's fields). That is all a file has but its
// imports, which name packages, not folders. Every declaration is handed
// back, each once and whole: two of one name in a file (its init functions,
// variables called _, in one block or apart) come as two, which
// outside counts together as one entry; one that names several
// (var a, b = …) comes under its first name.
func declared(d ast.Decl) []declaration {
	var out []declaration
	switch x := d.(type) {
	case *ast.FuncDecl:
		name := x.Name.Name
		// A method of Wiki is a function that is handed its wiki: named as
		// a function, so that a list's entry stays what it was when one
		// becomes the other. A method of server, a web file's (server.go),
		// or of tools, an mcp file's (mcp.go), is named with its type as any
		// other method: server.page, tools.readPage.
		if x.Recv != nil && len(x.Recv.List) == 1 && receiver(x.Recv.List[0].Type) != "Wiki" {
			name = receiver(x.Recv.List[0].Type) + "." + name
		}
		out = append(out, declaration{name, x})
	case *ast.GenDecl:
		for _, spec := range x.Specs {
			switch sp := spec.(type) {
			case *ast.ValueSpec:
				out = append(out, declaration{sp.Names[0].Name, sp})
			case *ast.TypeSpec:
				out = append(out, declaration{sp.Name.Name, sp})
			case *ast.ImportSpec:
			default:
				panic(fmt.Sprintf("a declaration the guards don't read: %T", spec))
			}
		}
	default:
		panic(fmt.Sprintf("a declaration the guards don't read: %T", d))
	}
	return out
}

// declaration: a name declared at the top of a file and all of what
// declares it.
type declaration struct {
	name string
	node ast.Node
}

// receiver: the name of a method's type: T of T, *T, T[K] and *T[K, V].
func receiver(t ast.Expr) string {
	for {
		switch x := t.(type) {
		case *ast.StarExpr:
			t = x.X
		case *ast.ParenExpr:
			t = x.X
		case *ast.IndexExpr:
			t = x.X
		case *ast.IndexListExpr:
			t = x.X
		case *ast.Ident:
			return x.Name
		default:
			panic(fmt.Sprintf("a receiver the guards don't read: %T", t))
		}
	}
}
