// The spaces' files of a space's rename (Share… of a private space into
// a made one, Make private the reverse): written by the holder of the
// settings lock, as the rename's step 3c writes them, judged from disk so
// a run after a stop writes only what is left.

package access

import (
	"errors"
	"os"
	"strings"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
	"zonewiki/internal/refusal"
	"zonewiki/internal/settingsfile"
	"zonewiki/internal/store"
)

// ShareHeldSpaceFiles: Share…'s files, by the holder of the settings lock
// (h): the made space name's file with title (its name: none written)
// and entries, its line in .zone/spaces.log by user, then user's private
// file of that name taken away with no line, as a private file's writes
// are logged nowhere. A made file that says this already is left without
// a line, and a private file gone already is none to remove; a made file
// that says anything else refuses (MsgSpaceNameTaken), the private file
// kept. Takes no space file's lock and takes nothing up: the caller's
// swap of the settings does. A made file that says this already is
// taken for this Share… having run, which holds only because the caller
// (spaces' shareSpaceStore) checked the name free under this same hold
// before its intent, and a start finishes the intent before any user's
// write: a caller must never skip that check, or a same-text file
// someone else made would be taken over.
func (ac *Access) ShareHeldSpaceFiles(h *store.SettingsLock, user, name, title string, entries []people.SpaceEntry) error {
	words, err := MemberWords(entries)
	if err != nil {
		return err
	}
	made, err := ac.HeldSpaceFile(h, name)
	if err != nil {
		return err
	}
	write := func(f *settingsfile.File) {
		f.Set("", "members", strings.Join(words, ", "))
		if title != "" && title != name {
			f.Set("", "title", title)
		}
	}
	want := settingsfile.Empty()
	write(want)
	taken := false
	err = ac.EditHeldSpaceFile(made, user, name, func(f *settingsfile.File, was people.Space, line *people.SpaceLogLine) {
		switch {
		case strings.TrimSpace(f.Text()) == "":
			write(f)
			if title != "" && title != name {
				line.Title = &title
			}
			line.Diff(was, entries)
		case f.Text() != want.Text():
			taken = true
		}
	})
	if _, broken := refusal.RefusalOf(err); broken || taken {
		return refusal.RefuseAs(refusal.RefusedExists, MsgSpaceNameTaken, name)
	} else if err != nil {
		return err
	}
	private, err := ac.HeldSpaceFile(h, privateFile(user, name))
	if err != nil {
		return err
	}
	if err := os.Remove(private); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// MakePrivateHeldSpaceFiles: Make private's files, by the holder of the
// settings lock (h): user's private file of the made space name written
// with title (its name where empty) where it is missing or empty, with
// no line, as a private file's writes are logged nowhere (one there is
// kept as it is); then the made file kept, ended = private (its name
// taken for good: EndedPrivate), with its line in .zone/spaces.log by
// user where that changed it. Takes no space file's lock and takes
// nothing up, as ShareHeldSpaceFiles. A made file missing is written
// holding ended = private alone (closed: the name stays taken), and any
// other ended value is overwritten: both rest on the caller (spaces'
// makePrivateStore) having found the space live, its file there and its
// list user alone, under this same hold before its intent.
func (ac *Access) MakePrivateHeldSpaceFiles(h *store.SettingsLock, user, name, title string) error {
	if title = strings.TrimSpace(title); title == "" {
		title = name
	}
	file := privateFile(user, name)
	private, err := ac.HeldSpaceFile(h, file)
	if err != nil {
		return err
	}
	read := func(path string) people.Space { return people.ReadPrivateSpace(path, user, name) }
	if err := writeHeldSpaceFile(private, file, read, func(f *settingsfile.File, _ people.Space) {
		if strings.TrimSpace(f.Text()) == "" {
			f.Set("", "title", title)
		}
	}, nil); err != nil {
		return err
	}
	made, err := ac.HeldSpaceFile(h, name)
	if err != nil {
		return err
	}
	return ac.EditHeldSpaceFile(made, user, name, func(f *settingsfile.File, _ people.Space, line *people.SpaceLogLine) {
		f.Set("", "ended", people.EndedPrivate)
		line.Ended = true
	})
}

// privateFile: the file of user's private space name, as the spaces'
// files name it (~<user>/<name>).
func privateFile(user, name string) string { return place.UserMark + user + "/" + name }
