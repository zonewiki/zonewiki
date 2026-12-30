// The pins of the sidebar as they are kept, a row of keys in the user's own
// order: the spaces' (Watched.Pins) and the lists' (their registry) alike.

package shared

import "slices"

// NonePinned: no pin counts: known, which gives a key's own form, or "" for
// what the user has no such space or list for, knows none of them.
// Open to the doors as a pure function: nothing read.
//
//zone:door
func NonePinned(pins []string, known func(string) string) bool {
	return !slices.ContainsFunc(pins, func(pin string) bool { return known(pin) != "" })
}

// PinsBegun: pins as a change of them made in the sidebar's edit mode finds
// them: while none counts (NonePinned), those it has ticked, shown, are
// pinned with it, so that no line goes. The others stay, as they work again
// once their space or list is back.
// Open to the doors as a pure function: nothing read.
//
//zone:door
func PinsBegun(pins, shown []string, known func(string) string) []string {
	out := slices.Clone(pins)
	if !NonePinned(pins, known) {
		return out
	}
	for _, key := range shown {
		if key = known(key); key != "" && !slices.Contains(out, key) {
			out = append(out, key)
		}
	}
	return out
}

// PinsReordered: pins with those known in the order wanted names them, those
// it leaves out after them; one not known stays where it is in the row.
// changed: those known are in another order than before.
// Open to the doors as a pure function: nothing read.
//
//zone:door
func PinsReordered(pins, wanted []string, known func(string) string) (out []string, changed bool) {
	var was, now []string
	for _, pin := range pins {
		if key := known(pin); key != "" && !slices.Contains(was, key) {
			was = append(was, key)
		}
	}
	for _, key := range append(slices.Clone(wanted), was...) {
		if key = known(key); slices.Contains(was, key) && !slices.Contains(now, key) {
			now = append(now, key)
		}
	}
	changed = !slices.Equal(was, now)
	for _, pin := range pins {
		if known(pin) == "" {
			out = append(out, pin)
		} else if len(now) > 0 { // none left: one pinned twice (a hand edit) is so once
			out, now = append(out, now[0]), now[1:]
		}
	}
	return out, changed
}
