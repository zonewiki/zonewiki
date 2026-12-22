package store

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"zonewiki/internal/storage"
)

// spacePastPlay: a history played from script, a version a word: ">" p
// moved to s, "<" s moved to p, else a write: its place (p or s) and whose
// it is ("sA"). The boundaries, the newest first, and each write by its
// version.
func spacePastPlay(script string) (bs []storage.SpaceBoundary, writes map[int]string) {
	writes = map[int]string{}
	for i, word := range strings.Fields(script) {
		b := storage.SpaceBoundary{Version: storage.Version(strconv.Itoa(i + 1))}
		switch word {
		case ">":
			b.SpaceMove = storage.SpaceMove{Old: "p", New: "s"}
		case "<":
			b.SpaceMove = storage.SpaceMove{Old: "s", New: "p"}
		default:
			writes[i+1] = word
			continue
		}
		bs = slices.Insert(bs, 0, b)
	}
	return bs, writes
}

// spacePastWrites: the writes that lie in past's stretches, in their
// order: a stretch's bounds are in none.
func spacePastWrites(past SpacePast, writes map[int]string) string {
	number := func(v storage.Version, none int) int {
		if n, err := strconv.Atoi(string(v)); err == nil {
			return n
		}
		return none
	}
	var got []string
	for v := 1; v <= 100; v++ {
		for _, in := range past.Stretches {
			if w := writes[v]; w != "" && w[:1] == string(in.Key) && number(in.After, 0) < v && v < number(in.Before, 101) {
				got = append(got, w)
			}
		}
	}
	return strings.Join(got, " ")
}

// Each space gets its own versions at both keys and none of another's,
// over every history the design replayed: rounds, a private space made
// after or between, a half alone (asked where it went), a move landed
// twice, a way back lost, a space never moved.
func TestSpacePastIsEachSpacesOwn(t *testing.T) {
	for name, c := range map[string]struct {
		script, key, own, passed string
		left                     storage.StoreKey
	}{
		"never moved":                {"sA sA pB", "s", "sA sA", "", ""},
		"no history":                 {"", "s", "", "", ""},
		"shared once":                {"pA > sA", "s", "pA sA", "2", ""},
		"three rounds":               {"pA > sA < pA > sA < pA > sA pB sA", "s", "pA sA pA sA pA sA sA", "10 8 6 4 2", ""},
		"the later private space":    {"pA > sA < pA > sA < pA > sA pB sA", "p", "pB", "", "s"},
		"a private space between":    {"pA > sA pB < pA > sA", "s", "pA sA pA sA", "7 5 2", ""},
		"a half after one round":     {"sA < pA", "s", "", "", "p"},
		"that half, where it went":   {"sA < pA", "p", "sA pA", "2", ""},
		"a half after two rounds":    {"pA > sA < pA > sA < pA", "s", "", "", "p"},
		"that half's past":           {"pA > sA < pA > sA < pA", "p", "pA sA pA sA pA", "8 6 4 2", ""},
		"a new one where it was":     {"sA < pA sB", "s", "sB", "", "p"},
		"landed twice":               {"pA > > sA", "s", "pA sA", "3 2", ""},
		"a way back lost":            {"sA < sA < pA", "p", "sA sA pA", "4 2", ""},
		"boundaries of another pair": {"sA > < sA", "main", "", "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			bs, writes := spacePastPlay(c.script)
			past := spacePastOf(bs, storage.StoreKey(c.key))
			var passed []string
			for _, b := range past.Passed {
				passed = append(passed, string(b.Version))
			}
			if got := spacePastWrites(past, writes); got != c.own || strings.Join(passed, " ") != c.passed || past.Left != c.left {
				t.Errorf("%q passing %q, left to %q; want %q, %q, %q\n%+v", got, passed, past.Left, c.own, c.passed, c.left, past)
			}
			if len(past.Stretches) == 0 || past.Stretches[0].Key != storage.StoreKey(c.key) || past.Stretches[0].Before != "" {
				t.Errorf("the stretches %+v don't begin now, at the key asked", past.Stretches)
			}
		})
	}
}

// On git no boundary is recorded, so nothing is answered in place of a
// past; a space's move needs an intent where it has a folder.
func TestSpacePastOnGit(t *testing.T) {
	set(t, &openStore, nil)
	st, _ := spaceRenameWiki(t)
	if past, err := st.SpacePast("dev"); err == nil {
		t.Errorf("a past on git: %+v, want an error", past)
	}
	for key, want := range map[storage.StoreKey]bool{"dev": true, spaceRenameJournal: false} {
		if need, err := st.SpaceMoveNeedsIntent(key); err != nil || need != want {
			t.Errorf("%s needs an intent: %v, %v; want %v", key, need, err, want)
		}
	}
}
