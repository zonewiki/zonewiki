// Who a new wiki is for, as whoever names it answers: "Just me" leaves the
// main space with nobody in it (members =), "Me and others" gives it its
// first list. When the question may be asked (WhoForAsked, JustMeRefused),
// and the answer written beside the first user (keepWhoFor): under the
// settings lock, right before the settings file, so that no naming finds
// the user without it. The naming then leaves the list as it is (nameWiki).

package spaces

import (
	"context"
	"errors"
	"path"
	"slices"
	"strings"
	"zonewiki/internal/access"
	"zonewiki/internal/oplog"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/storage"
	"zonewiki/internal/store"
)

// WhoFor: who a new wiki is for, the answer its naming is handed.
// Open to the doors as a type they hand on.
//
//zone:door
type WhoFor int

const (
	// NotSaid: no answer: the main space is as any naming leaves it, with
	// its first list where it has none.
	//
	//zone:door
	NotSaid WhoFor = iota
	// JustMe: nobody is in the main space until an admin adds somebody.
	//
	//zone:door
	JustMe
	// MeAndOthers: the main space's first list (people.MainFirstList).
	//
	//zone:door
	MeAndOthers
)

// answerNotKept: why an answer isn't kept, in the words for who gave it.
// Nothing of the settings is written then.
type answerNotKept struct{ said error }

// Error: the words.
func (e answerNotKept) Error() string { return e.said.Error() }

// Unwrap: the refusal, for refusal.RefusalOf.
func (e answerNotKept) Unwrap() error { return e.said }

// AnswerNotKept: err, NameWikiFor's or SaveConfigFor's, says that the answer
// can't be kept, and so that no user was added: its text is for who gave
// the answer, and to do the same again may be answered otherwise.
// Open to the doors: /setup shows the text on its form.
//
//zone:door
func AnswerNotKept(err error) bool { return errors.As(err, new(answerNotKept)) }

// WhoForAsked: nil where /setup asks who the wiki is for: it is new
// (JustMeRefused) and no visitor may come (ZONE_PUBLIC). Else why not, for
// the host's log alone, as it names files; the wiki is then named without
// an answer. A look that failed is a reason too. Whether the wiki can be
// named at all is NamingRefused's, asked before.
func (sps *Spaces) WhoForAsked() error {
	if sps.Cfg.Public != "" {
		return refusal.Refuse(msgWhoForPublic)
	}
	return sps.whoForOpen()
}

// JustMeRefused: why zonewiki user add --just-me can't be kept, nil where
// it can: WhoForAsked's conditions but for ZONE_PUBLIC, which a command may
// not know of. Asked again under the lock (keepWhoFor).
func (sps *Spaces) JustMeRefused() error {
	if why := sps.whoForOpen(); why != nil {
		return refusal.Refuse(msgWhoForNotKept, why)
	}
	return nil
}

// NameWikiFor: ChangeSettings for the edit that adds the wiki's first user, at
// /setup, with their answer: the main space's list is on disk before the
// user is. AnswerNotKept where it can't be; then nothing is changed.
func (sps *Spaces) NameWikiFor(user string, answer WhoFor, edit func(f *settingsfile.File) error) error {
	return sps.changeSettings(user, nil, answer, edit)
}

// whoForOpen: nil while who the wiki is for is still open, so that a list
// written now opens and hides nothing: it isn't named, wasn't imported, has
// nothing in its main space but the home page Zonewiki made, and no list of
// the main space but one an answer writes. Else why not; whatever can't be
// looked at is a reason.
func (sps *Spaces) whoForOpen() error {
	notNamed, err := sps.NotNamedYet()
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	if !notNamed {
		return refusal.Refuse(msgWhoForNamed)
	}
	imported, err := sps.ImportNoted()
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	if imported {
		return refusal.Refuse(msgWhoForImported)
	}
	if err := sps.mainSpaceBare(); err != nil {
		return err
	}
	return sps.mainListOpen()
}

// mainSpaceBare: nil where the main space holds nothing but its home page
// as Zonewiki makes it and its .gitignore, or nothing at all: every file
// its store has is looked at, a page, an upload, a task's or any other.
func (sps *Spaces) mainSpaceBare() error {
	home := place.Everyone().Home()
	made := []string{home + ".md", path.Join(place.MainFolder(), place.StoreIgnoreFile)}
	other := ""
	err := sps.FileStore().Entries(context.Background(), storage.Under(place.MainFolder()), func(e storage.Entry) bool {
		if e.Kind == storage.KindLink || !slices.Contains(made, e.Rel) {
			other = e.Rel
		}
		return other == ""
	})
	if other != "" {
		return refusal.Refuse(msgWhoForHolds, other)
	}
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	text, _, err := sps.PageStore().Read(context.Background(), home)
	if err != nil && !errors.Is(err, storage.ErrNotExist) {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	if err == nil && text != sps.HomeText(place.Everyone()) {
		return refusal.Refuse(msgWhoForHolds, made[0])
	}
	return nil
}

// mainListOpen: nil where the main space has no list, or exactly one an
// answer writes: the file's one key is members, and it says the first list
// or nobody. An empty file is neither: a write cut off, or someone's doing.
func (sps *Spaces) mainListOpen() error {
	there, err := sps.SpaceFileThere(place.MainSpaceFile)
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	if !there {
		return nil
	}
	sp, err := sps.SpaceFileNow(place.MainSpaceFile, "", place.MainSpaceFile)
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	text, _, err := sps.ReadSpaceFile(place.MainSpaceFile)
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	f, err := settingsfile.Parse(people.SpaceFileName(place.MainSpaceFile), text, people.SpaceKeys)
	if err != nil {
		return refusal.Refuse(msgWhoForUnseen, err)
	}
	_, members := f.Top["members"]
	first := len(sp.Unread) == 0 && slices.Equal(sp.Entries, people.MainFirstList())
	if !members || len(f.Top) != 1 || !first && !sp.NobodyIn() {
		return refusal.Refuse(msgWhoForHasList, people.SpaceFileName(place.MainSpaceFile))
	}
	return nil
}

// whoForStill: nil where st brings no answer, or one that can be kept: the
// conditions asked again under the settings lock, whatever a form was shown;
// else an answerNotKept. An answer comes with the first user, an admin: one
// that came without would be kept beside nobody, or leave nobody to open the
// main space. Who is at /setup is told one sentence whatever the reason, as
// the reason would tell a stranger what the wiki holds. Asked before the change touches a list: one that
// names the first user alone would be nobody's once their entry is taken
// out, and read as one an answer wrote.
func (sps *Spaces) whoForStill(st *settingsStep) error {
	var why error
	switch {
	case st.whoFor == NotSaid:
	case len(st.before.Users) > 0:
		why = refusal.Refuse(msgWhoForNamed)
	case !st.after.HasAdmin():
		why = refusal.Refuse(msgWhoForNoAdmin)
	case st.by != "": // /setup's; a command may not know of ZONE_PUBLIC
		why = sps.WhoForAsked()
	default:
		why = sps.whoForOpen()
	}
	return st.notKept(why, refusal.RefuseAs(refusal.RefusedConflict, msgWhoForGone))
}

// keepWhoFor: the answer of st written as the main space's list, by the
// holder of the settings lock h, who writes the first user next. An
// answerNotKept where it can't be any more (whoForStill, asked once more, as
// a page may have come while the lists were written) or can't be written, never the answer dropped: a wiki named without it would
// be everyone's.
func (sps *Spaces) keepWhoFor(h *store.SettingsLock, st *settingsStep) error {
	if st.whoFor == NotSaid {
		return nil
	}
	if err := sps.whoForStill(st); err != nil {
		return err
	}
	return st.notKept(sps.writeWhoFor(h, st), refusal.RefuseAs(refusal.RefusedConflict, msgWhoForNotWritten))
}

// notKept: the answerNotKept for why, nil for nil: why itself to the host;
// inBrowser to who is at /setup, not signed in, and why, which names files,
// to the log alone.
func (st *settingsStep) notKept(why, inBrowser error) error {
	switch {
	case why == nil:
		return nil
	case st.by == "":
		return answerNotKept{refusal.Refuse(msgWhoForNotKept, why)}
	}
	oplog.Logf("the answer who the wiki is for isn't kept (/setup): %v", why)
	return answerNotKept{inBrowser}
}

// writeWhoFor: keepWhoFor's write. An emptied file that no line of the
// spaces' log names is taken for a write cut off, and a naming gives it the
// first list (SpaceFileCutOff): so with nobody in it the log names the main
// space whatever a stop or a failed write of the log left before.
func (sps *Spaces) writeWhoFor(h *store.SettingsLock, st *settingsStep) error {
	var list []people.SpaceEntry
	if st.whoFor == MeAndOthers {
		list = people.MainFirstList()
	}
	file, err := sps.HeldSpaceFile(h, place.MainSpaceFile)
	if err != nil {
		return err
	}
	err = sps.EditHeldSpaceFile(file, st.by, place.MainSpaceFile, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) error {
		f.Set("", "members", strings.Join(access.EntryWords(list), ", "))
		line.Diff(was, list)
		return nil
	})
	if err != nil || st.whoFor != JustMe {
		return err
	}
	return sps.LogSpaceNamed(h, st.by, place.MainSpaceFile)
}
