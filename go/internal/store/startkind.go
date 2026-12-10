// What a start finds the wiki to be: named (a user in its settings, format
// 2), to be named now, or not named yet; or why it won't start on it
// (StartKind). It only reads.

package store

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"
	"zonewiki/internal/history"
	"zonewiki/internal/people"
	"zonewiki/internal/place"
)

// StartKind: what a start does with the wiki's users (Store.StartKind).
type StartKind int

const (
	// NotNamed: no user yet (format 0 or 1, none in the settings).
	NotNamed StartKind = iota
	// NameNow: users in the settings of a wiki in format 0 or 1 that had
	// none before (zonewiki user add, or a naming cut off): the start
	// names it (format 2).
	NameNow
	// Named: users, format 2.
	Named
)

// StartKind: what the wiki is to this start, by its format on disk (none:
// 0), the users in the settings taken, its history and the folders of an
// older layout (oldFoldersError); every answer it can't give is an error,
// never "no users". Format 2 means named: without a user it is refused,
// no git asked. Format 0 or 1 with users is refused where it had users
// before (a user's commit, or folders in private/ or groups/), which only
// Zonewiki 0.8 takes on; without users, where a settings file that sets no
// login lost them (a user's commit, or without .git a folder in
// spaces/~/, private/ or groups/).
func (st *Store) StartKind() (StartKind, error) {
	format, err := st.ReadWikiFormat()
	if err != nil {
		return NotNamed, fmt.Errorf("%s can't be read: %v", FormatFileName, err)
	}
	s := st.Settings()
	switch {
	case format >= SpacesFormat && s.Users != nil:
		return Named, nil
	case format >= SpacesFormat:
		return NotNamed, fmt.Errorf("the wiki's files are in format %d (%s), which only a wiki with users is in, and its settings name no user: "+
			"restore %s from a backup, or add a user (zonewiki user add NAME)", format, FormatFileName, people.ConfigName())
	case s.Users != nil:
		return NameNow, st.HadUsersBefore()
	case s.AuthOn() || s.NoLogin: // a wiki password or no-login: its file wasn't lost
		return NotNamed, nil
	}
	return NotNamed, st.lostUsers()
}

// HadUsersBefore: why a wiki in format 0 or 1 whose settings name users
// had users before they were named (a user's commit, folders in private/
// or groups/), which only Zonewiki 0.8 takes on; nil where it had none.
// Asked wherever a wiki is named: at a start (StartKind), at /setup and
// at a reload that brings the first users (nameWiki), so every door
// answers a wiki alike. A history that can't be read is an error.
func (st *Store) HadUsersBefore() error {
	user, err := st.usersInHistory()
	if err != nil {
		return err
	}
	if user != "" {
		return fmt.Errorf("this wiki had users before (%s made changes in its history), and its files are in an older format (%s): "+
			"start it once with Zonewiki 0.8, which takes them on, then this release", user, FormatFileName)
	}
	return st.oldFoldersError()
}

// lostUsers: why a wiki in format 0 or 1 whose settings set no login lost
// its users' file: a user's commit in its history, or without a history
// (a copy without its dot-files) a folder of its spaces, users or groups
// (spaces/, private/, groups/), refused also where a wiki never named is
// run without git; nil where nothing says it had users.
func (st *Store) lostUsers() error {
	user, err := st.usersInHistory()
	if err != nil {
		return err
	}
	if user != "" {
		return fmt.Errorf("this wiki had users (%s made changes in its history), but its settings file %s, "+
			"which holds them, sets no users and no password: it isn't there or holds none (Zonewiki doesn't keep it in git, "+
			"so a clone of the git remote has none). "+
			"Restore %s from a backup, or add the users again with Zonewiki 0.8 (zonewiki user add NAME) and start it once with 0.8, "+
			"which takes them on, then this release. "+
			"To run this wiki without a login on purpose: zonewiki config set no-login yes (no-login = yes in %s).",
			user, people.ConfigName(), people.ConfigName(), people.ConfigName())
	}
	// Any folder in spaces/, not only a user's (spaces/~/): a made space's
	// pages were its members' alone too.
	spaces := path.Dir(path.Dir(place.UserFolder(""))) // spaces
	folder, err := st.oldFolder()
	if err == nil && folder == "" {
		folder, err = firstFolder(os.DirFS(st.Cfg.Data), spaces)
	}
	if err != nil {
		return err
	}
	if there, err := history.HasGitDir(st.Cfg.Data); err != nil || there || folder == "" {
		return err
	}
	return fmt.Errorf("this wiki has no history (.git), no format file (%s), and its settings file %s sets no users and no password, "+
		"but %s holds a folder, as a wiki with users keeps its spaces' and users' pages (%s/) or kept its users' and groups' pages "+
		"before spaces/ (%s/, %s/): if it is a copy of a wiki with users, copy it again with its hidden files (.git, %s/, %s), "+
		"or restore %s from a backup; if it really is a new wiki without users, rename or remove the folders in %s/, %s/ and %s/",
		FormatFileName, people.ConfigName(), folder, spaces, place.FormerUsersFolder(), place.FormerGroupsFolder(),
		people.StateDirName, FormatFileName, people.ConfigName(), spaces, place.FormerUsersFolder(), place.FormerGroupsFolder())
}

// oldFoldersError: why a wiki can't be named while private/ or groups/
// hold a folder, as a user's or a group's pages were kept before spaces/
// (place.FormerUsersFolder), which only Zonewiki 0.8 moves; an error too
// where either can't be listed (HadUsersBefore).
func (st *Store) oldFoldersError() error {
	folder, err := st.oldFolder()
	if err != nil || folder == "" {
		return err
	}
	return fmt.Errorf("%s holds a folder, as a wiki with users kept its users' and groups' pages before spaces/: "+
		"if it had users, start it once with Zonewiki 0.8, which moves them into spaces/, then this release; "+
		"if not, rename %s/ and %s/", folder, place.FormerUsersFolder(), place.FormerGroupsFolder())
}

// oldFolder: the first folder in private/ or groups/ ("private/alice"),
// "" where neither holds one; an error where either can't be listed.
func (st *Store) oldFolder() (string, error) {
	for _, dir := range []string{place.FormerUsersFolder(), place.FormerGroupsFolder()} {
		if folder, err := firstFolder(os.DirFS(st.Cfg.Data), dir); err != nil || folder != "" {
			return folder, err
		}
	}
	return "", nil
}

// firstFolder: the first folder in dir, a folder of the wiki whose folder
// wiki is ("private/alice"), that holds a file (heldFile), "" where it holds none
// or isn't there; an error where it, or anything in its folders, can't be
// listed. A link counts, as it may name a folder.
func firstFolder(wiki fs.FS, dir string) (string, error) {
	entries, err := fs.ReadDir(wiki, dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("%s/ can't be listed, to see whether it holds a user's or a group's pages: %v", dir, err)
	}
	for _, e := range entries {
		folder := dir + "/" + e.Name()
		switch {
		case e.Type()&fs.ModeSymlink != 0:
			return folder, nil
		case !e.IsDir() || hiddenName(e.Name()):
			continue
		}
		held, err := heldFile(wiki, folder)
		if err != nil {
			return "", fmt.Errorf("%s/ can't be listed, to see whether it holds a user's or a group's pages: %v", folder, err)
		}
		if held {
			return folder, nil
		}
	}
	return "", nil
}

// heldFile: whether the folder dir of wiki holds anything but folders, at any
// depth, outside a dot-named file or folder (.git, .DS_Store): an empty
// folder, or one of a tool's, held no one's pages. An error where a
// folder in it can't be listed.
func heldFile(wiki fs.FS, dir string) (bool, error) {
	found := errors.New("found")
	err := fs.WalkDir(wiki, dir, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case p == dir:
			return nil
		case hiddenName(d.Name()) && d.IsDir():
			return fs.SkipDir
		case hiddenName(d.Name()) || d.IsDir():
			return nil
		}
		return found
	})
	if errors.Is(err, found) {
		return true, nil
	}
	return false, err
}

// hiddenName: a dot-named file or folder.
func hiddenName(name string) bool { return strings.HasPrefix(name, ".") }
