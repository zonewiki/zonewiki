// The format's rewrite of the .zone state files for the new layout
// (design-6c section 8): the stage's hook, filled by 6c4a (the watch
// files, watch.go) and 6c4b (the rest, here).

package reformat

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"slices"
	"strings"
	"time"

	"zonewiki/internal/access"
	"zonewiki/internal/pages"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/spaces"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/tasks"
)

// StateOut: what State makes of the old .zone. Every file of it that
// neither Write nor Archive names, the stage copies into the new .zone
// byte for byte, so that a file the format doesn't know is kept. But
// the stage itself skips, and never copies nor archives, what is its own
// or rebuilt: format-stage/ (the stage's own folder, which would copy
// into itself), the format file (the switch's tombstone), format-journal.json, archive/, the lock files (*.lock) and index/
// (removed and rebuilt after the switch, design-6c section 8 and P10).
// State never names these.
type StateOut struct {
	// Write: the files of the new .zone that State makes (re-keyed,
	// rewritten, new), by their names relative to .zone, slash-separated.
	// One of the same name as an old file replaces it.
	Write map[string][]byte
	// Archive: the old .zone's files and folders (names relative to it)
	// that go to the archive alone, not into the new .zone: an orphan's
	// draft, aside/<n>, tmp/, imports/, a file Write replaced under
	// another name.
	Archive []string
	// Report: what the summary says of the state files.
	Report StateReport
}

// StateReport: what State tells the run's summary (design-6c section 9).
type StateReport struct {
	WatchesDropped int // watch entries dropped: of a folder spanning spaces, or an orphan's
	// WatchesDroppedBy: WatchesDropped by whose watch file they were in,
	// so that an admin can tell whom; nil where none was dropped.
	WatchesDroppedBy map[string]int
	// NoshareDropped: the config's noshare folders that are an orphan's,
	// as written: no folder of the new layout holds what they hid.
	NoshareDropped []string
	// NoshareMoved: each noshare folder entry the format wrote as
	// others (spaces/ as each made space's and ~/), as written, to what
	// it wrote; nil where none.
	NoshareMoved map[string][]string
	// DraftsArchived: the drafts left in the archive alone (older than
	// pages' 30 days, an orphan's page's, one that doesn't parse, the
	// older of two that take one new name), by their names relative to
	// .zone, sorted. A draft that can't be read refuses the run instead.
	DraftsArchived []string
}

// StateIn: what State reads. A later input is a new field, so that
// what the stage calls stays as it is.
type StateIn struct {
	Plan *Plan
	// Old: the old .zone, read only; the stage hands it os.DirFS, a
	// test fstest.MapFS.
	Old fs.FS
	// Now: what a draft's age is told by.
	Now time.Time
	// OldHead: the sha of the old repo's head the plan was made from:
	// what the old tasks-checked mark must vouch for.
	OldHead string
	// LeftoversTouchedTasks: whether P1's leftover commit changed a task
	// file; then the tasks-checked mark isn't carried over (the first
	// start checks them all).
	LeftoversTouchedTasks bool
}

// State: the new .zone for in.Plan from in.Old (design-6c section 8).
// Pure: it reads Old alone and writes nothing; the stage writes
// StateOut. The watch files are re-keyed (watchFiles), the config's
// folders and links moved (config), the drafts re-keyed and rewritten
// (drafts), a tasks-checked mark that vouches for nothing left out
// (tasksChecked), a
// renamed space's file, log line and connections' limits renamed
// (spaceRenames), the redirect table written where a file moves
// (redirects), and what a start clears goes to the archive (cleared);
// every other file is copied as it is. The spaces' repositories needn't be
// made yet: the seen marks and the tasks-checked mark still name the old
// history's commits, until BindFirstShas. An error names the file that
// can't be carried over, and the run stops on it: never read as none.
func State(in StateIn) (StateOut, error) {
	out := StateOut{Write: map[string][]byte{}}
	watches, dropped, err := watchFiles(in)
	if err != nil {
		return StateOut{}, err
	}
	maps.Copy(out.Write, watches)
	out.Report.WatchesDroppedBy = dropped
	for _, n := range dropped {
		out.Report.WatchesDropped += n
	}
	for _, step := range []func(StateIn, *StateOut) error{config, drafts, tasksChecked, spaceRenames, redirects, cleared} {
		if err := step(in, &out); err != nil {
			return StateOut{}, err
		}
	}
	if len(out.Write) == 0 {
		out.Write = nil
	}
	slices.Sort(out.Archive)
	return out, nil
}

// StateKept: the old .zone's entry name (relative to it, slash-separated;
// a folder where dir) is one the stage carries over (copies, or State
// writes or archives): not the stage's own or rebuilt ones of StateOut's
// list: the stage's folder, the format file (the switch writes its own,
// the tombstone, which a copy or the archive's rename would replace),
// the journal, archive/, index/ and the lock files at the top of .zone.
func StateKept(name string, dir bool) bool {
	top, _, _ := strings.Cut(name, "/")
	switch {
	case top == store.FormatStageDirName || top == "archive" || top == "index" || name == store.FormatJournalName,
		name == path.Base(store.FormatPathIn(".")):
		return false
	case !dir && name == top && path.Ext(name) == ".lock":
		return false
	}
	return true
}

// stateFile: the old .zone's file name, its bytes; false where it isn't
// there. An error where it is there and can't be read.
func stateFile(in StateIn, name string) ([]byte, bool, error) {
	b, err := fs.ReadFile(in.Old, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("%s can't be read, so it can't be carried over: %w", name, err)
	}
	return b, true, nil
}

// configName: the settings file in .zone (people.ConfigName's).
var configName = path.Base(people.ConfigName())

// StagedStateError: why the new .zone's file name (relative to it,
// slash-separated), its bytes b, doesn't parse as its reader reads it:
// the settings file (people.ParseConfig), the connections (access'
// ReadGrants: a list of Grant), the links (spaces' ReadLinks: a list of
// WelcomeLink), the removed users' names (a list of names, never null,
// as sign-up reads them), the list of the repositories made (the store's,
// ReposListError) and every other .json file (JSON). Nil where it
// parses, or is of none of these. The format asks it of each staged file
// before the switch, so a file every command would fail on never moves
// in.
func StagedStateError(name string, b []byte) error {
	switch {
	case name == configName:
		_, err := people.ParseConfig(string(b))
		return err
	case name == grantsName:
		return json.Unmarshal(b, new([]access.Grant))
	case name == linksName:
		return json.Unmarshal(b, new([]spaces.WelcomeLink))
	case name == removedUsersName:
		var names []string
		if err := json.Unmarshal(b, &names); err != nil {
			return err
		}
		if names == nil {
			return errors.New("holds no list of names")
		}
		return nil
	case name == store.ReposListName:
		return store.ReposListError(b)
	case path.Ext(name) == ".json":
		return json.Unmarshal(b, new(json.RawMessage))
	}
	return nil
}

// linksName and removedUsersName: the links' file and the removed users'
// names in .zone (spaces' linksPath and removedUsersPath), JSON without
// .json.
const (
	linksName        = "links"
	removedUsersName = "removed-users"
)

// config: the settings file with its noshare folders moved (noshare) and
// the imprint and privacy links that are a wiki path moved as a page's
// link is (place.Convert from the top), each through the settings
// writer the commands use (settingsfile's Set), every other byte as it
// was; not written where nothing changes.
func config(in StateIn, out *StateOut) error {
	b, ok, err := stateFile(in, configName)
	if !ok || err != nil {
		return err
	}
	f, err := people.ParseConfig(string(b))
	if err != nil {
		return fmt.Errorf("%s can't be carried over: %w", configName, err)
	}
	changed := false
	if v, set := f.Top["noshare"]; set {
		value, dropped, moved := in.Plan.noshare(v.Value)
		out.Report.NoshareDropped, out.Report.NoshareMoved = dropped, moved
		if value != v.Value {
			f.Set("", "noshare", value)
			changed = true
		}
	}
	link := place.Convert(place.FromNowhere(place.OneStore), place.FromNowhere(place.SpaceStores), in.Plan.Moved)
	for _, key := range []string{"imprint", "privacy"} {
		v, set := f.Top[key]
		if !set {
			continue
		}
		if to, ok := link.Href(strings.TrimSpace(v.Value)); ok {
			f.Set("", key, to)
			changed = true
		}
	}
	if changed {
		out.Write[configName] = []byte(f.Text())
	}
	return nil
}

// noshare: the noshare value spec with each folder entry ("<folder>/")
// replaced by where its folder goes (noshareFolders), every tag and each
// entry that names no folder ("/") as written; and the folder entries
// dropped as an orphan's, as written, and those written as others (by
// their old entry). spec itself where nothing changes.
func (pl *Plan) noshare(spec string) (string, []string, map[string][]string) {
	var items, dropped []string
	var moved map[string][]string
	changed := false
	for _, item := range strings.Split(spec, ",") {
		item = strings.TrimSpace(item)
		folder := strings.ToLower(strings.Trim(item, "/"))
		if item == "" || !strings.HasSuffix(item, "/") || strings.HasPrefix(item, "#") || folder == "" {
			items = append(items, item) // a tag, or what people's reading hides nothing by
			continue
		}
		to := pl.noshareFolders(folder)
		if len(to) == 0 {
			dropped = append(dropped, item)
		} else if !slices.Equal(to, []string{item}) {
			if moved == nil {
				moved = map[string][]string{}
			}
			moved[item] = to
		}
		changed = changed || !slices.Equal(to, []string{item})
		for _, f := range to {
			if !slices.Contains(items, f) {
				items = append(items, f)
			}
		}
	}
	if !changed {
		return spec, dropped, moved
	}
	return strings.Join(slices.DeleteFunc(items, func(s string) bool { return s == "" }), ", "), dropped, moved
}

// noshareFolders: where a noshare folder of the old layout (as people
// reads it: lower case, no slashes around) goes, each written as a
// noshare folder entry. The users' folder (spaces/~/) and a user's
// (spaces/~/alice/) to the one prefix the new layout keeps those private
// trees under (~/, ~/alice/: usersPrefix), so a home or private space
// made after the format is hidden as the old entry hid it; a folder
// that holds the users' (spaces/) to that prefix (~/) and every made
// space it holds today; another that holds spaces' folders or is a
// space's own to every store it holds today, a fixed list; any other to the
// folder Moved gives; none for an orphan's. Names folded as the old
// layout and noshare fold them (place.FoldName).
func (pl *Plan) noshareFolders(folder string) []string {
	clean := place.FoldName(path.Clean(folder))
	users, spans, ok := usersPrefix(clean)
	if ok && !spans {
		return []string{users + "/"}
	}
	var held []string
	for _, sp := range pl.Spaces {
		if spans && sp.Place.Personal() {
			continue // under the users' prefix, added below
		}
		if old := place.FoldName(sp.Old); old == clean || strings.HasPrefix(old, clean+"/") {
			held = append(held, place.StoreFolder(sp.Key)+"/")
		}
	}
	if spans {
		held = append(held, users+"/")
	}
	if len(held) > 0 {
		return held
	}
	if moved, ok := pl.Moved(folder); ok {
		return []string{moved + "/"}
	}
	return nil
}

// usersPrefix: the folder the new layout keeps the private trees under
// that the old layout's folder (folded) holds: the users' (spaces/~ to ~)
// or one user's (spaces/~/alice to ~/alice), whether or not that user is
// there today, and as the old entry named them where a user's name is no
// store's under the new layout (it hides no less); spans where the folder
// holds the users' folder and more (spaces), whose made spaces are then
// the caller's to add; false for any other folder.
func usersPrefix(folder string) (prefix string, spans, ok bool) {
	users, _ := place.OneStore.UsersFolder()
	newUsers, _ := place.SpaceStores.UsersFolder()
	if folder == users || strings.HasPrefix(users, folder+"/") {
		return newUsers, folder != users, true
	}
	user, ok := strings.CutPrefix(folder, users+"/")
	if !ok || user == "" || strings.Contains(user, "/") {
		return "", false, false
	}
	if prefix, ok := place.SpaceStores.PrivateStoresFolder(user); ok {
		return prefix, false, true
	}
	return newUsers + "/" + user, false, true
}

// draftsDir: the folder of the drafts users left, in .zone
// (pages.LeftDraftsDir's).
const draftsDir = "drafts"

// drafts: each draft a user left (drafts/<user>/<slug>.json) under its
// page's new slug, its text and its base rewritten as its page's text is
// (Text, from the old rel): the base is then the rewritten page's text
// where the draft was made from the page's text at the old head, so the
// next edit merges against the rewritten page and a save drops it as
// before. Where two drafts take one new name (spaces/Dev/x and
// spaces/dev/x), the newer by its time is laid out. A draft that doesn't
// parse, one older than pages keeps a draft, one of a page that is an
// orphan's, and the older of two that take one name: left in the archive
// alone and reported, never laid out. A file not named as a draft is
// copied as it is; one that can't be read refuses the run.
func drafts(in StateIn, out *StateOut) error {
	laid := map[string]draftMoved{} // by new name
	err := fs.WalkDir(in.Old, draftsDir, func(name string, e fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) && name == draftsDir {
			return fs.SkipDir
		}
		if err != nil {
			return err
		}
		user, file, _ := strings.Cut(strings.TrimPrefix(name, draftsDir+"/"), "/")
		slug, isDraft := strings.CutSuffix(file, ".json")
		if e.IsDir() || !isDraft || slug == "" {
			return nil
		}
		b, err := fs.ReadFile(in.Old, name)
		if err != nil {
			return err
		}
		to, ok := in.Plan.draftRekeyed(slug, b, in.Now)
		to.from = name
		newName := path.Join(draftsDir, user, strings.TrimSuffix(to.rel, ".md")+".json")
		if lost, any := layDraft(laid, newName, to, ok); any {
			out.Archive = append(out.Archive, lost)
			out.Report.DraftsArchived = append(out.Report.DraftsArchived, lost)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("the drafts users left can't be read, so they can't be carried over: %w", err)
	}
	for newName, d := range laid {
		out.Write[newName] = d.text
		if newName != d.from {
			out.Archive = append(out.Archive, d.from)
		}
	}
	slices.Sort(out.Report.DraftsArchived)
	return nil
}

// layDraft: lays the draft to (ok: draftRekeyed laid it out) under
// newName in laid, the newer by its time where another took that name
// first (on a tie the first, in the walk's lexical order); the old name of the draft that goes to the archive alone, if any.
func layDraft(laid map[string]draftMoved, newName string, to draftMoved, ok bool) (string, bool) {
	other, taken := laid[newName]
	switch {
	case !ok:
		return to.from, true
	case !taken:
		laid[newName] = to
		return "", false
	case to.at.After(other.at):
		laid[newName] = to
		return other.from, true
	}
	return to.from, true
}

// draftMoved: a draft as draftRekeyed makes it: its page's new rel, the
// file's text, the draft's time, and the old file's name (drafts').
type draftMoved struct {
	rel  string
	text []byte
	at   time.Time
	from string
}

// draftRekeyed: the draft of the page slug (the file's text b) moved and
// rewritten for the new layout; false where it stays in the archive
// alone: it doesn't parse, is expired at now, or its page is an orphan's.
func (pl *Plan) draftRekeyed(slug string, b []byte, now time.Time) (draftMoved, bool) {
	var d pages.LeftDraft
	if err := json.Unmarshal(b, &d); err != nil || d.ExpiredAt(now) {
		return draftMoved{}, false
	}
	oldRel := slug + ".md"
	newRel, ok := pl.Moved(oldRel)
	if !ok {
		return draftMoved{}, false
	}
	d.Content, _ = Text(pl, oldRel, d.Content)
	if d.Base != "" {
		d.Base, _ = Text(pl, oldRel, d.Base)
	}
	text, err := json.Marshal(d)
	return draftMoved{rel: newRel, text: text, at: d.At}, err == nil
}

// tasksCheckedName: the tasks-checked mark in .zone (tasks'
// TasksCheckedPath).
const tasksCheckedName = "tasks-checked"

// tasksChecked: the mark that the task files are as a start leaves them
// carried over as it is where it vouched for the old head the plan was
// made from and P1's leftover commit touched no task file: BindFirstShas
// then says it per repo. Else no mark (the old one to the archive), and
// the first start reads them all.
func tasksChecked(in StateIn, out *StateOut) error {
	b, ok, err := stateFile(in, tasksCheckedName)
	if !ok || err != nil {
		return err
	}
	if in.OldHead == "" || in.LeftoversTouchedTasks || string(tasks.TasksMarkHeads(string(b))[""]) != in.OldHead {
		out.Archive = append(out.Archive, tasksCheckedName)
	}
	return nil
}

// BindFirstShas: the files of the new .zone (zone, as State's and the
// stage's copy made it) that name a commit of the old history, naming the
// first commit of each space's repository instead (firstShas, by key), now
// that these are made: the watch files' seen marks (watchedBound) and the
// tasks-checked mark, a line a repo (tasks.TasksCheckedMark). By their
// names in .zone, those that change alone. Pure, as State. An error where
// a space one of them needs has no first commit: never a mark left naming
// a commit the new wiki hasn't.
func BindFirstShas(pl *Plan, zone fs.FS, firstShas map[string]string) (map[string][]byte, error) {
	bound, err := eachWatchFile(zone, func(_ string, raw []byte) ([]byte, error) { return watchedBound(raw, firstShas) })
	if err != nil {
		return nil, err
	}
	if _, err := fs.Stat(zone, tasksCheckedName); errors.Is(err, fs.ErrNotExist) {
		return bound, nil
	} else if err != nil {
		return nil, fmt.Errorf("%s can't be read: %w", tasksCheckedName, err)
	}
	heads := map[storage.StoreKey]storage.Version{}
	for _, sp := range pl.Spaces {
		first, ok := storage.ParseVersionAt(firstShas[sp.Key]) // a bare commit's id, as the repo named it
		if !ok || first.Store != "" {
			return nil, fmt.Errorf("%s can't be carried over: no first commit is known for the repo %s", tasksCheckedName, sp.Key)
		}
		heads[storage.StoreKey(sp.Key)] = first.ID
	}
	if bound == nil {
		bound = map[string][]byte{}
	}
	bound[tasksCheckedName] = []byte(tasks.TasksCheckedMark(heads))
	return bound, nil
}

// grantsName: the connections' file in .zone (access' GrantsPath).
const grantsName = "grants"

// spaceRenames: for each space the run renames, its file in
// .zone/spaces/ under its new name (its bytes as they are: a file names
// no space), a line in spaces.log saying so, by Zonewiki (people's
// SpaceLogLine, Renamed), and every connection's limit to a renamed made
// space following it (access.GrantsRenamed; a private space is in no
// limit).
func spaceRenames(in StateIn, out *StateOut) error {
	var log []byte
	made := map[string]string{} // a made space's old name → its new
	for _, sp := range in.Plan.Spaces {
		if !sp.Renamed {
			continue
		}
		from, to, isMade := in.Plan.renamedNames(sp)
		if isMade {
			made[from] = to
		}
		oldName, newName := path.Join(people.SpaceFilesDir, from), path.Join(people.SpaceFilesDir, to)
		b, ok, err := stateFile(in, oldName)
		if err != nil {
			return err
		}
		if !ok {
			continue // a space of a folder alone: no file to rename
		}
		out.Write[newName] = b
		out.Archive = append(out.Archive, oldName)
		line, _ := json.Marshal(people.SpaceLogLine{At: in.Now.UTC().Format("2006-01-02T15:04:05Z"), Space: to, Renamed: from})
		log = append(append(log, line...), '\n')
	}
	if log != nil {
		was, _, err := stateFile(in, people.SpacesLogName)
		if err != nil {
			return err
		}
		if len(was) > 0 && !bytes.HasSuffix(was, []byte("\n")) {
			was = append(was, '\n')
		}
		out.Write[people.SpacesLogName] = append(was, log...)
	}
	return grantsRenamed(in, out, made)
}

// grantsRenamed: the connections' file with each limit's made spaces
// renamed as made says (old name → new); not written where none is
// renamed or nothing changes.
func grantsRenamed(in StateIn, out *StateOut, made map[string]string) error {
	if len(made) == 0 {
		return nil
	}
	b, ok, err := stateFile(in, grantsName)
	if !ok || err != nil {
		return err
	}
	to, err := access.GrantsRenamed(b, func(name string) string {
		if to, ok := made[name]; ok {
			return to
		}
		return name
	})
	if err != nil {
		return fmt.Errorf("%s can't be carried over: %w", grantsName, err)
	}
	if !bytes.Equal(to, b) {
		out.Write[grantsName] = to
	}
	return nil
}

// redirects: the redirect table (place.RedirectsName): a rule for each
// space's old folder to its new store's folder (Moved's key, which the
// run's renames are in), and one for spaces that blocks the main space's
// rule over what the old layout read as no one's. Written only where the plan
// moves a file, in this write with the rest.
func redirects(in StateIn, out *StateOut) error {
	moved := false
	for rel := range in.Plan.old {
		if _, ok := in.Plan.Moved(rel); ok {
			moved = true
			break
		}
	}
	if !moved {
		return nil
	}
	var lines []string
	for _, sp := range in.Plan.Spaces {
		lines = append(lines, place.RedirectsLine(sp.Old, sp.Key))
	}
	slices.Sort(lines)
	lines = append(lines, place.RedirectsSpacesBlock())
	out.Write[place.RedirectsName] = []byte(strings.Join(lines, ""))
	return nil
}

// clearedNames: what a start clears in .zone, which the format leaves in
// the archive alone: the folder a write puts files aside in (aside/<n>;
// a kept-<n> in it refuses the run before), the temporary and import
// folders, and the record of the task files a start found mixed.
var clearedNames = []string{"aside", "tmp", "imports", "task-files-mixed.json"}

// cleared: each of clearedNames there in the old .zone to the archive.
func cleared(in StateIn, out *StateOut) error {
	for _, name := range clearedNames {
		_, err := fs.Stat(in.Old, name)
		switch {
		case err == nil:
			out.Archive = append(out.Archive, name)
		case !errors.Is(err, fs.ErrNotExist):
			return fmt.Errorf("%s can't be read, so it can't be carried over: %w", name, err)
		}
	}
	return nil
}
