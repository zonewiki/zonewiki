// The spaces' member lists follow a change of the settings only once it is
// in effect (docs/spec/users.md, Entries that name no one): the host may
// save an older text over a change just written, and the lists must not
// follow one the file hasn't got. So saveConfig leaves what is to be done
// after its write as a step (settingsStep), in memory alone, and
// followLists does it after the look: under the settings lock, by what the
// settings file says then. What a stop leaves in the lists names no one.

package spaces

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"slices"
	"strings"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// settingsStep: what a change of the settings that saveConfig wrote leaves
// to be done in the spaces' lists (followLists). Kept in memory for this
// one change: nothing of it is stored.
type settingsStep struct {
	by            string // who made it ("" for the host)
	before, after *people.Settings
	renamed       map[string]string // as saveConfig was told: old → new name
	gone          []string          // the names it ended, a renamed group's old one not among them
	twins         map[string]string // the entries of a renamed group: "@old" → "@new" (twinsOf)
	beside        []string          // the spaces in whose lists a twin was written
	logged        int64             // how long the spaces' log was right before the settings were written (spacesLogEnd)
}

// nothing: the step has nothing to do in a list, nor anyone's coming or
// going to log.
func (st *settingsStep) nothing() bool {
	return len(st.gone) == 0 && len(st.twins) == 0 &&
		(st.before == st.after || !people.NewPeopleChange(st.before, st.after).MovesAny(st.renamed))
}

// names: the names whose entries the step may touch, for the log.
func (st *settingsStep) names() string {
	names := slices.Clone(st.gone)
	for old, name := range st.twins {
		names = append(names, old, name)
	}
	return strings.Join(names, ", ")
}

// renameFound: what the settings file and the lists said of a renaming when
// the lists followed it (followLists).
type renameFound struct {
	end   renameEnd
	stuck bool // the new name couldn't be taken out of every list again
	lost  bool // a list that names the old one had the new one taken out (twinsJudged)
}

// renameEnd: how a renaming ended.
type renameEnd int

const (
	renameNot     renameEnd = iota // it isn't in the file (the zero value: never said done unasked)
	renameMade                     // the group goes by the new name
	renameBoth                     // the file has a group of each name, and the lists' is the old one
	renameUnknown                  // the file can't be read, or its lock not be had
)

// followLists does what the change of step st left to do in the spaces'
// lists, once the settings in effect were looked at (changeSettings), also
// where the change was refused or taken back: the file is what is asked.
// The settings lock is taken again for it, never under ReloadMu, whose
// holder may be waiting for that lock (store's ShareSettings says who), and
// let go before the settings and lists are taken up once more, so that they
// count as this returns; why that look refused a file is in the log.
func (sps *Spaces) followLists(st *settingsStep) renameFound {
	if st.nothing() {
		return renameFound{}
	}
	found := sps.followListsLocked(st)
	_ = sps.takeSettingsNow()
	return found
}

// followListsLocked: followLists' work under the settings lock, taken here.
// Where it can't be had no entry is touched, and who came in and left is
// written as if the change were made (logPeopleMoved): a line too many is
// better than someone let in unseen. The spaces' log isn't asked then: a
// list may be written and its line not yet.
func (sps *Spaces) followListsLocked(st *settingsStep) renameFound {
	h, err := sps.LockSettings()
	if err != nil {
		if names := st.names(); names != "" {
			oplog.Logf("the settings' lock can't be had (%v), so the spaces' member lists are left as they are: they may still name %s", err, names)
		}
		st.logged = -1
		sps.logPeopleMoved(st, nil)
		return renameFound{end: renameUnknown}
	}
	defer h.Unlock()
	return sps.listsByFile(h, st)
}

// listsByFile: the spaces' lists brought to what the settings file says
// now, for the names the change of st ended or renamed, under the settings
// lock h; then the lines of who came in and left by it (logPeopleMoved). A name
// it ended has its entries taken out if the file hasn't got it (saved over,
// or made again since: they stay). Of a renaming's two names in the lists,
// the one the file hasn't got is taken out; where it has both, twinsJudged.
// Where the file can't be read as settings no entry is touched, and who came
// in and left is written as if the change were made (logPeopleMoved).
func (sps *Spaces) listsByFile(h *store.SettingsLock, st *settingsStep) (found renameFound) {
	if st.nothing() {
		return found
	}
	inEffect := sps.Settings() // nil in a command
	now, err := settingsNow(h, len(st.before.Users) > 0 || inEffect != nil && len(inEffect.Users) > 0)
	if err != nil {
		if names := st.names(); names != "" {
			oplog.Logf("%s can't be read after a change of it (%v), so the spaces' member lists are left as they are: they may still name %s", people.ConfigName(), err, names)
		}
		sps.logPeopleMoved(st, nil)
		return renameFound{end: renameUnknown}
	}
	defer sps.logPeopleMoved(st, now)
	is := entryNames(now)
	sps.entriesAfter(h, st.by, slices.DeleteFunc(slices.Clone(st.gone), func(n string) bool { return is[n] }))
	for old, name := range st.twins {
		switch {
		case is[old] && is[name]:
			found = sps.twinsJudged(h, st, old, name)
		case is[old]:
			found.stuck = !sps.entriesAfter(h, st.by, []string{name})
		default:
			sps.entriesAfter(h, st.by, []string{old})
			if is[name] {
				found.end = renameMade
			} // else ended since: whoever ended it takes its entries out
		}
	}
	return found
}

// settingsNow: the settings the settings file makes now, read under its
// lock h, for the names it has and who is in what. An error where that can't
// be told: it can't be read or loaded, or it is gone or names no user where
// there were users (named: before the change or in effect; an emptied file,
// which the reload refuses too). In a wiki without users a file that is gone
// is one with no settings, as a refused naming leaves it. Never the settings
// in effect instead, nor empty ones where there were users, by which every
// name would count as ended.
func settingsNow(h *store.SettingsLock, named bool) (*people.Settings, error) {
	text, there, err := h.Text()
	if err != nil {
		return nil, err
	}
	if !there && named {
		return nil, errors.New("it is gone")
	}
	f, err := people.ParseConfig(text)
	if err != nil {
		return nil, err
	}
	s, err := people.LoadSettings(f)
	if err == nil && len(s.Users) == 0 && named {
		err = errors.New("it names no user")
	}
	return s, err
}

// twinsJudged: a renaming's entries where the settings file has a group of
// the old name and one of the new (each "@name"). It may be a text from
// before the renaming with another group of the new name, whose people the
// twins would let in; or the group was renamed and one of the old name made
// since. The file doesn't say which, so each list with a twin is judged by
// itself: where both names stand, the new one is taken out, unless
// .zone/spaces.log has either taken out of that list since the twins were
// written. Zonewiki takes a name's entries out of every list before it
// makes the name, so the entry there now is a later one, and stays. An
// edit of the settings by hand writes no such line. A log that can't be
// read says nothing, and the twin goes: nobody is let in for want of it.
// The renaming holds where a twin stays.
func (sps *Spaces) twinsJudged(h *store.SettingsLock, st *settingsStep, old, name string) renameFound {
	found := renameFound{end: renameBoth}
	since, _, err := sps.listsSince(st.logged)
	if err != nil {
		oplog.Logf("the spaces log can't be read (%v): a renamed group's new name is taken out of the lists that name both, as another group may have it", err)
	}
	for _, space := range st.beside {
		hasOld, hasNew, err := sps.namedInList(space, old, name)
		if err == nil && !hasNew {
			continue
		}
		oldOut, newOut := slices.Contains(since[space], old), slices.Contains(since[space], name)
		if err == nil && (!hasOld || oldOut || newOut) {
			if !newOut { // the twin itself, not an entry given to another group since
				found.end = renameMade
			}
			continue
		}
		if err == nil {
			_, err = sps.rewriteSpaceMembers(h, st.by, space, map[string]string{name: ""})
			found.lost = found.lost || err == nil
		}
		if err != nil {
			found.stuck = true
			oplog.Logf("%s can't be changed (%v): %s may be in it still, written there for the group %s, and counts for the group that has that name now; take it out by hand",
				people.SpaceFileName(space), err, name, old)
		}
	}
	return found
}

// namedInList: whether the space's list names old, and name, by any reading
// (rewrittenLines); neither where its file is gone.
func (sps *Spaces) namedInList(space, old, name string) (hasOld, hasNew bool, err error) {
	text, there, err := sps.ReadSpaceFile(space)
	if err != nil || !there {
		return false, false, err
	}
	var line people.SpaceLogLine
	if _, err := rewrittenLines(text, map[string]string{old: "", name: ""}, &line); err != nil {
		return false, false, err
	}
	out := takenOut(line)
	return slices.Contains(out, old), slices.Contains(out, name), nil
}

// takenOut: whom the entries a line of the spaces' log has as removed
// named, by the loosest reading (looseWho).
func takenOut(line people.SpaceLogLine) []string { return looseWhos(line.Removed) }

// looseWhos: whom the entries name, each by the loosest reading (looseWho).
func looseWhos(entries []string) []string {
	var out []string
	for _, e := range entries {
		out = append(out, looseWho(e))
	}
	return out
}

// spacesLogEnd: how long .zone/spaces.log is now, 0 where there is none
// yet, -1 where that can't be told.
func (sps *Spaces) spacesLogEnd() int64 {
	f, err := sps.SpacesLog()
	if errors.Is(err, fs.ErrNotExist) {
		return 0
	}
	if err != nil {
		return -1
	}
	defer f.Close()
	end, err := f.Seek(0, io.SeekEnd)
	if err != nil {
		return -1
	}
	return end
}

// listsSince: by space, whom the entries named that were taken out of its
// list (out) and put in it (in) since the spaces' log was logged long
// (spacesLogEnd): by Zonewiki for a name made, ended or renamed, or by who
// manages the space; an edit of the list by hand writes no line. Under the
// settings lock, so no change of a list is under way. An error, and nothing,
// where the log can't be read to its end, or was cut or begun anew since, or
// has a line since that can't be read, which may be of any list.
func (sps *Spaces) listsSince(logged int64) (out, in map[string][]string, err error) {
	if logged < 0 {
		return nil, nil, errors.New("not when the change was made")
	}
	f, err := sps.SpacesLog()
	if logged == 0 && errors.Is(err, fs.ErrNotExist) {
		return nil, nil, nil // none then, and no line since
	}
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	if end, err := f.Seek(0, io.SeekEnd); err != nil {
		return nil, nil, err
	} else if end < logged {
		return nil, nil, errors.New("it is shorter than when the change was made")
	}
	if _, err := f.Seek(logged, io.SeekStart); err != nil {
		return nil, nil, err
	}
	out, in = map[string][]string{}, map[string][]string{}
	skipped, err := eachSpacesLogLine(f, func(text []byte) bool {
		var line people.SpaceLogLine
		if json.Unmarshal(text, &line) != nil {
			return false
		}
		out[line.Space] = append(out[line.Space], takenOut(line)...)
		in[line.Space] = append(in[line.Space], looseWhos(line.Added)...)
		return true
	})
	if err == nil && skipped > 0 {
		err = errors.New("a line since the change is garbled")
	}
	if err != nil {
		return nil, nil, err
	}
	return out, in, nil
}

// ErrRenamedLost: a renaming that is made, though some lists that name a
// group of the old name too had the new one taken out (twinsJudged): no
// refusal, and the Groups page says it (done=renamed-lost).
// Open to the doors, which tell it apart.
//
//zone:door
var ErrRenamedLost = errors.New("renamed, but some spaces' member lists had the new name taken off")

// renameSaid: what whoever renamed the group old to name is told, by what
// was found as the lists followed; nil where it is made and no list lost
// the new name, ErrRenamedLost where one did. No space is named: they may
// not see it.
func (sps *Spaces) renameSaid(user, old, name string, found renameFound) error {
	var err error
	switch found.end {
	case renameUnknown:
		return fmt.Errorf("the settings can't be read just now and may hold the change: see on Groups what @%s is called before you try again.", old)
	case renameBoth:
		oplog.Logf("%s's change of a group: %s has a group %s and a group %s now", user, people.ConfigName(), name, old)
		err = fmt.Errorf("There is a group %s in the settings now, and a group %s too. See on Groups who is in them; the spaces' member lists that named @%s name it still.", name, old, old)
	case renameMade:
		if found.lost {
			return ErrRenamedLost // a new name stuck in a list is the renamed group's: not to be taken off
		}
	default:
		err = sps.SettingsTook(user, "change of a group", func(*people.Settings) bool { return false })
	}
	if err != nil && found.stuck {
		return fmt.Errorf("%w @%s may still be on the spaces' member lists: have it taken off.", err, name)
	}
	return err
}
