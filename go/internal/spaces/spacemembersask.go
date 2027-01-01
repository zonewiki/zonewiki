// The question a change of a space's member list is asked with
// (SpaceMembersOp, spacemembers.go): whom it takes the space from, whom it
// shows it to, and who no longer changes it or does now (membersAsk), and
// what a yes to it is a yes to (membersAsked).

package spaces

import (
	"fmt"
	"slices"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/shared"
	"zonewiki/internal/store"
)

// membersAsk: what changing the space sp's list (as sp has it) to the
// entries would do to who sees it and who changes it, as a question:
// whom it takes the space from and whom it shows it to (readers among
// them), for the main space how many pages go dark for who loses it, or
// open to who gains it while nobody is in it;
// then who still reads it but no longer changes it,
// and who changes it now who only read it (RoleChanges). nil when it does
// none of these (a role changed between writes and owns, an entry that
// takes in nobody new). facts: who loses and gains it, who is lowered and
// raised, by name, which the question says by their number past
// spaceNamedMost: what a yes to it is a yes to (membersAsked).
func (sps *Spaces) membersAsk(sp people.Space, entries []people.SpaceEntry) (*said, string) {
	was, after := sps.ListPeople(sp.Name, sp.Entries), sps.ListPeople(sp.Name, entries)
	var lose, gain []string
	for _, name := range was.In() {
		if !slices.Contains(after.In(), name) {
			lose = append(lose, name)
		}
	}
	for _, name := range after.In() {
		if !slices.Contains(was.In(), name) {
			gain = append(gain, name)
		}
	}
	lowered, raised := sps.RoleChanges(was, after)
	var parts sentences
	if sight, ok := sps.sightSaid(sp, entries, lose, gain); ok {
		parts = append(parts, sight)
	}
	if len(lowered) > 0 {
		parts = append(parts, msgSpaceNoLongerWrites.With(peopleSaid(lowered), sp.Title))
	}
	if len(raised) > 0 {
		parts = append(parts, msgSpaceNowWrites.With(peopleSaid(raised), sp.Title))
	}
	var ask said
	switch {
	case len(parts) == 0:
		return nil, ""
	case len(parts) == 1 && len(lose) > 0 && len(gain) == 0:
		ask = msgSpaceAskTakeOut.With(parts)
	case len(parts) == 1 && len(gain) > 0 && len(lose) == 0:
		ask = msgSpaceAskLetIn.With(parts)
	default:
		ask = msgSpaceAskChange.With(parts)
	}
	return &ask, "lose " + strings.Join(lose, ",") + "\ngain " + strings.Join(gain, ",") +
		"\nlowered " + strings.Join(lowered, ",") + "\nraised " + strings.Join(raised, ",")
}

// sightSaid: whom a change of the space sp's list to the entries takes it
// from (lose) and whom it shows it to (gain), as the question's first sentence; ok false
// when neither.
func (sps *Spaces) sightSaid(sp people.Space, entries []people.SpaceEntry, lose, gain []string) (sight said, ok bool) {
	main := sp.Name == place.MainSpaceFile
	switch {
	case len(gain) > 0 && main && sp.NobodyIn():
		return sps.mainOpenedSaid(sp, entries, gain), true
	case len(lose) > 0 && main && len(gain) > 0:
		return msgMainTakesShows.With(peopleSaid(lose), sp.Title, sps.spacePages(nil).said(place.MainSpaceFile), peopleSaid(gain)), true
	case len(lose) > 0 && main:
		return msgMainTakesFrom.With(peopleSaid(lose), sp.Title, sps.spacePages(nil).said(place.MainSpaceFile)), true
	case len(lose) > 0 && len(gain) > 0:
		return msgSpaceTakesShows.With(peopleSaid(lose), sp.Title, peopleSaid(gain)), true
	case len(lose) > 0:
		return msgSpaceTakesFrom.With(peopleSaid(lose), sp.Title), true
	case len(gain) > 0:
		return msgSpaceShowsTo.With(peopleSaid(gain), sp.Title), true
	}
	return sight, false
}

// mainOpenedSaid: what the entries open to gain in the main space sp, which
// nobody is in: how many pages, which nobody saw until now and a hand or an
// import may have put there, or that they couldn't be counted, never 0 for
// that; and, where the entries take in everyone on a public wiki, that
// they open to its visitors too, who are in no list of people, and who
// change them where the wiki and everyone's role let them (PublicEdit).
func (sps *Spaces) mainOpenedSaid(sp people.Space, entries []people.SpaceEntry, gain []string) said {
	pages := sps.spacePages(nil)
	opened := msgMainOpens.With(peopleSaid(gain), sp.Title, pages.said(place.MainSpaceFile))
	if pages.unread(place.MainSpaceFile) {
		opened = msgMainOpensUncounted.With(peopleSaid(gain), sp.Title)
	}
	i := slices.IndexFunc(entries, func(e people.SpaceEntry) bool { return e.Who == place.EveryoneEntry })
	switch {
	case sps.Cfg.Public == "" || i < 0:
		return opened
	case sps.Cfg.Public == store.PublicEdit && entries[i].Role != people.SpaceReads:
		return msgMainOpensPublicEdit.With(opened)
	}
	return msgMainOpensPublic.With(opened)
}

// sentences: a question's sentences, said one after another.
type sentences []said

func (ss sentences) String() string {
	words := make([]string, len(ss))
	for i, s := range ss {
		words[i] = s.String()
	}
	return strings.Join(words, " ")
}

// membersAsked: the question of changing the space was's member list to
// now (membersAsk), nil where it asks nothing, with what its yes is to
// besides its words: the space's name, both lists and the people the
// question named, so a yes to one change is none to another, nor to the
// same change of another space, nor to the same list from another one (a
// change by another owner in between, which the question didn't say), nor
// to other people (a group it names changed), nor, given on a list, to
// mending a file emptied since, which reads as nobody in it too (mends: why
// it can't be read, "" where it can).
func (sps *Spaces) membersAsked(was people.Space, mends string, now []people.SpaceEntry) *shared.AskError {
	ask, facts := sps.membersAsk(was, now)
	if ask == nil {
		return nil
	}
	return &shared.AskError{Said: *ask, Facts: fmt.Sprintf("members of %q\nwas %q\nmends %q\nnow %q\n", was.Name, SpaceListShown(was), mends, SpaceEntriesText(now)) + facts}
}
