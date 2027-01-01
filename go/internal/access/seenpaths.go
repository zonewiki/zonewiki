// Who may see a file by its path, one rule (seesPathIn) for two kinds of
// door: what is on disk now (CanSeePath, SeesFile), and the past as the
// history names it (CanSeeInHistory, and PastSeer for many files of one
// reader). A task's files in the past are taskfilespast.go's.

package access

import (
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/pagefiles"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/storage"
)

// CanSeePath: user may see the file rel (relative to the wiki, slash-
// separated), as git names it in the history: a page by its slug, anything
// else in the wiki (a user's uploads and tasks in ~/<user>/home/_assets/
// and _tasks/ too) like a page there. What lies in a hidden folder no one
// sees in Zonewiki: its own files in .zone/ (the settings file, with its
// password hashes), and whatever else the history holds in one, in the
// users' folder too (~/.x/). Nor does
// anyone see what isn't a clean path (cleanPath): a slip in reading git's
// output hides a file rather than showing it.
//
// It is the rule for every door to what is on disk now; the doors that
// read the past alone (a page's versions, a version, a diff, Changes,
// Deleted Pages, a commit's message) ask CanSeeInHistory.
// Open to the doors: the question itself of who may see a file, for a door
// that has its path.
//
//zone:door
func (ac *Access) CanSeePath(user Asker, rel string) bool {
	// A folder with its "/" is in the place it is in without (PlaceOf
	// takes a clean rel alone).
	return ac.seesPathIn(user, rel, ac.PlaceOf(strings.TrimSuffix(rel, "/")), false, ac.findsOf(user))
}

// CanSeeInHistory: user may see the file rel as the history names it, for
// the doors that read the past alone (a page's versions, a version's text,
// a diff, Changes, Deleted Pages, the names in a commit's message, the news
// of a watched page): CanSeePath, but of the place the history's path is
// in (HistoryPlaceOf), a connection's limits applied as for that place
// now. The same answer for every version of rel, so no commit is asked
// for. Never asked by a door that shows or writes what lies on disk
// (CanSeePath).
func (ac *Access) CanSeeInHistory(user Asker, rel string) bool {
	return ac.seesPathIn(user, rel, ac.HistoryPlaceOf(rel), true, ac.findsOf(user))
}

// PastSeer: CanSeeInHistory of one reader for the many files of the
// commits one door shows them (Changes, a page's History: an import's
// commit or the upgrade's holds tens of thousands, asked again on every
// page whose history holds it): each file asked as ever (seesPathIn), but
// who reads what is kept at a place (FindsPast), the same for every file
// kept there, asked of the place once under the settings in effect
// (under: those it was asked under; others put in effect
// while the request runs are asked anew).
type PastSeer struct {
	Ac    *Access
	Seer  Asker
	under *people.Settings
	finds map[place.Place]bool
}

// PastSeer: a PastSeer of user's.
func (ac *Access) PastSeer(user Asker) *PastSeer {
	return &PastSeer{Ac: ac, Seer: user, finds: map[place.Place]bool{}}
}

// At: CanSeeInHistory(user, rel).
func (ps *PastSeer) At(rel string) bool {
	return ps.Ac.seesPathIn(ps.Seer, rel, ps.Ac.HistoryPlaceOf(rel), true, ps.placeFinds)
}

// placeFinds: FindsPast of the reader, asked once for the settings in
// effect (without its map: every time, as CanSeeInHistory asks it).
func (ps *PastSeer) placeFinds(p place.Place) bool {
	if s := ps.Ac.Settings(); ps.finds != nil && s != ps.under {
		ps.under, ps.finds = s, map[place.Place]bool{}
	}
	finds, asked := ps.finds[p]
	if !asked {
		finds = ps.Ac.FindsPast(p, ps.Seer)
		if ps.finds != nil {
			ps.finds[p] = finds
		}
	}
	return finds
}

// ReadsStore: the reader reads the store key whole, its pages and its
// tasks, so its history as a clone gives it: an account not disabled (no
// visitor, no name the settings don't have) that finds the store's place
// and sees its tasks (an ended space's are closed). The clone judge's
// questions of the reader (clonesStore), without its host's setting. False
// for a key no place's store has, and for a wiki one store keeps whole
// (KeptWhole): whatever can't be told reads as not whole.
func (ps *PastSeer) ReadsStore(key storage.StoreKey) bool {
	if ps.Ac.KeptWhole() || !ps.Ac.hasAccount(ps.Seer) {
		return false
	}
	p, ok := ps.Ac.storePlace(ps.Ac.SettingsUnder(ps.Seer), key)
	return ok && ps.placeFinds(p) && ps.Ac.SeesTasksAt(ps.Seer, p)
}

// seesPathIn: CanSeePath's rule, of the place p the path rel is in (as
// the history holds it: past); finds: FindsPast of user (findsOf, a
// PastSeer's placeFinds). rel is a file's: a page's with its .md.
func (ac *Access) seesPathIn(user Asker, rel string, p place.Place, past bool, finds func(place.Place) bool) bool {
	if !cleanPath(rel) || strings.HasPrefix(rel, ".") && strings.Contains(rel, "/") || strings.Contains(rel, "/.") {
		return false
	}
	// What a place keeps of tasks (its _tasks/), now and in the past, who
	// sees the tasks there: an ended space's members read its pages' past,
	// not its closed lists'.
	if ac.inPlaceTasks(rel, p) && !ac.SeesTasksAt(user, p) {
		return false
	}
	// A task's files: on disk who sees the task, in the space they are kept
	// in (seesTaskFilesAt); in the history who is in the space of the
	// folder by its path (seesTaskFilesPast).
	if id, ok := ac.taskFileIn(rel); ok && past {
		return ac.seesTaskFilesPast(user, id, p)
	} else if ok {
		return ac.seesTaskFilesAt(user, id, p)
	}
	// A file named as the wiki's guide but for its .md (main/CLAUDE, a folder
	// main/AGENTS.md/) is none: a file of the main space's.
	if p.WikiGuide() && !strings.HasSuffix(rel, ".md") {
		p = place.Everyone()
	}
	// Anything else, the main space's too, who is in its place (and the
	// wiki's guide who is in the main space or writes it: FindsPast); and what is
	// kept of tasks only who has an account (hasAccount): a visitor sees
	// no task, so no task file's history either.
	return finds(p) && (!ac.inTasksFolder(rel) || ac.hasAccount(user))
}

// findsOf: FindsPast of user, asked of each place anew.
func (ac *Access) findsOf(user Asker) func(place.Place) bool {
	return func(p place.Place) bool { return ac.FindsPast(p, user) }
}

// inPlaceTasks: rel is in the task folder of the place p (_tasks/ of its
// folder), in any case: what SeesTasksAt decides there.
func (ac *Access) inPlaceTasks(rel string, p place.Place) bool {
	owner, ok := p.TasksOwner()
	if !ok {
		return false
	}
	dir, ok := ac.WikiRel(ac.TaskFiles.Dir(owner))
	return ok && len(rel) > len(dir) && strings.EqualFold(rel[:len(dir)+1], dir+"/")
}

// seesTaskFilesAt: user may see the files of the task id kept in the
// folder of the place p (_tasks/files/<id>/ there), as they lie on disk:
// who sees the task of the id there is in that space now (SeesTaskCopy),
// and no one in a folder whose space has none (one it left, a copy made by
// hand, a carry cut off). The history is seesTaskFilesPast's.
func (ac *Access) seesTaskFilesAt(user Asker, id string, p place.Place) bool {
	owner, ok := p.TasksOwner()
	return ok && ac.SeesTaskCopy(user, id, owner)
}

// TaskFileTold: the error where rel, a file CanSeePath says user doesn't
// see, is a task's in a place whose tasks they see, and whether they see
// that task couldn't be told: the place's task files or the uploads'
// records couldn't be read, or could be again since. Another place's that
// can't be read is no matter, as a task's files are kept where the task is,
// but for a file of theirs that waits for a new task (OwnUnsaved): the task
// may be there.
func (ac *Access) TaskFileTold(user Asker, rel string) error {
	p := ac.PlaceOf(rel)
	id, is := ac.taskFileIn(rel)
	owner, holds := p.TasksOwner()
	if !is || !holds || !ac.SeesTasksAt(user, p) {
		return nil
	}
	_, _, err := ac.TaskFiles.OwnerTasksStrict(owner)
	_, unsaved := ac.UnsavedBy(id)
	waits := ac.Own(p, user) && ac.OwnUnsaved(user, id)
	if err = errors.Join(err, unsaved); err == nil && (waits || ac.CanSeePath(user, rel)) {
		return errTaskFileUnread
	}
	return err
}

// errTaskFileUnread: TaskFileTold's, of a file that can be told again.
var errTaskFileUnread = errors.New("whose a task's file is couldn't be told a moment ago")

// CarriedWith: rel, a change of the commit whose changes are changes, is
// a task's file that went along with its task (Content.carryTaskFiles): the
// commit changed task files too, and user sees the task. An undo takes such
// a file along with the task, whose files go where it goes back to.
func (ac *Access) CarriedWith(user Asker, rel string, changes []history.FileChange) bool {
	id, ok := ac.taskFileIn(rel)
	return ok && ac.SeesTaskFiles(user, id) && slices.ContainsFunc(changes, func(c history.FileChange) bool {
		_, isTasks := ac.TaskFiles.FileOwner(c.Path)
		return isTasks
	})
}

// SeesFile: user may see the file at path (in the wiki, as the code holds
// it): CanSeePath. What a write tells its user it changed, where it changed
// files of others too (a rename's links on another user's private page, a
// tag in a list for some), is counted with it.
func (ac *Access) SeesFile(user Asker, path string) bool {
	rel, ok := pagefiles.RelInside(ac.Cfg.Data, path)
	return ok && ac.CanSeePath(user, filepath.ToSlash(rel))
}

// SeenFiles: of files (paths in the wiki), those user sees (SeesFile).
func (ac *Access) SeenFiles(user Asker, files []string) []string {
	var out []string
	for _, f := range files {
		if ac.SeesFile(user, f) {
			out = append(out, f)
		}
	}
	return out
}

// cleanPath: rel is a path as git names a file with -z (a folder: with a
// "/" after it): relative, no part between its slashes empty, "." or "..",
// no control character or backslash in it (mdtext.BadNameRune) and no
// double quote at its start. Without -z git quotes a name that holds a byte
// outside ASCII, a quote, a backslash or a control character: in double
// quotes, with backslashes ("~/alice/home/K\303\274ndigung.pdf"), and that
// text, read as a path, starts with no private folder: Changes showed
// other users' private files to everyone (2026-11).
func cleanPath(rel string) bool {
	if rel == "" || strings.HasPrefix(rel, "/") || strings.HasPrefix(rel, `"`) {
		return false
	}
	for _, r := range rel {
		if mdtext.BadNameRune(r) {
			return false
		}
	}
	for _, part := range strings.Split(strings.TrimSuffix(rel, "/"), "/") {
		if part == "" || part == "." || part == ".." {
			return false
		}
	}
	return true
}
