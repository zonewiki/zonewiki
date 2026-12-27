// The way back to the newest whole commit (MendHistory), a step at a time, by
// the saved note alone. Where the way comes to a commit that no line of the note
// made, the history is left to the admin, whatever the branch's log says of it.

package gitrepo

import (
	"errors"
	"slices"
)

// wayBack: the newest whole commit and the ids given up ("": not known). An
// error where a step isn't known, or the commits given up lie more than
// lostSpan apart: no cut's.
func (m *historyMend) wayBack() (to string, given []string, err error) {
	if to, given, err = m.wayStart(); err != nil {
		return "", nil, err
	}
	var times []int64
	if m.torn && len(given) > 0 {
		times = append(times, m.last().At)
	}
	return m.walk(to, given, append(times, m.savedOn(m.id)...))
}

// savedOn: when the landings since the first that found the branch at the
// commit id, or made it, made theirs: an older file of the branch may name what
// they stand on.
func (m *historyMend) savedOn(id string) (times []int64) {
	first := slices.IndexFunc(m.landings, func(l SavedLanding) bool { return id != "" && (l.Head == id || l.Made == id) })
	if first < 0 {
		return nil
	}
	for _, l := range m.landings[first:] {
		if l.Made != "" {
			times = append(times, l.At)
		}
	}
	return times
}

// walk: the way back from to, a step (before) at a time, beside what is given
// up already, whose times are times.
func (m *historyMend) walk(to string, given []string, times []int64) (string, []string, error) {
	for {
		if slices.Contains(given, to) {
			if _, whole := m.commits[to]; !whole && !m.made(to) {
				return "", nil, notKnown(to) // before went on from it to the last landing, which stands on it
			}
			return "", nil, errors.New("the saved note leads round in a circle")
		}
		checked := m.check(to)
		if checked.Code == 0 {
			break
		}
		parent, at, err := m.before(to, checked)
		if err != nil {
			return "", nil, err
		}
		given, m.steps = append(given, to), append(m.steps, backStep{to, parent, at})
		if times = append(times, at); slices.Max(times)-slices.Min(times) > lostSpan {
			return "", nil, errors.New("the commits that would be given up lie more than 10 minutes apart")
		}
		to = parent
	}
	return to, given, nil
}
