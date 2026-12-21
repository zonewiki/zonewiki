// The one walk of the folder behind Check's owner, nested, special,
// submodules and tree rows and the disk row's sum: every entry, .git's
// too, Lstat'ed once, none followed.

package adopt

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"zonewiki/internal/storage"
	"zonewiki/internal/store"
	"zonewiki/internal/taskfiles"
)

// walk: the owner, nested, special, submodules and tree rows of every
// entry of the folder, each row's paths named in one refusal; and the
// bytes of the regular files in .git and in the tree. An entry that
// can't be read refuses under owner (whose it is is unknown), its folder
// unwalked.
func (c *checker) walk() (gitBytes, treeBytes int64) {
	w := walker{c: c, me: euid(), found: map[string][]string{}}
	_ = filepath.WalkDir(c.dir, w.entry)
	for _, word := range []string{"owner", "gitdir", "nested", "special", "submodules", "tree"} {
		if paths := w.found[word]; len(paths) > 0 {
			c.refuse(word, "%s %s", treeSays[word], shown(paths))
		}
	}
	return w.gitBytes, w.treeBytes
}

// walker: one walk's state: the uid that runs, whether the system said
// an owner so far, the paths each row refuses and the bytes summed.
type walker struct {
	c                   *checker
	me                  int
	noOwner             bool
	found               map[string][]string
	gitBytes, treeBytes int64
}

// entry: the walk's step for the entry p, as filepath.WalkDir hands it.
func (w *walker) entry(p string, d fs.DirEntry, err error) error {
	rel, _ := filepath.Rel(w.c.dir, p)
	rel = filepath.ToSlash(rel)
	var info fs.FileInfo
	if err == nil {
		info, err = d.Info()
	}
	if err != nil {
		w.c.refuse("owner", "can't read %s, so whose it is can't be checked: %v", rel, err)
		return nil
	}
	w.owner(rel, info)
	inGit := rel == ".git" || strings.HasPrefix(rel, ".git/")
	switch {
	case d.Type().IsRegular() && inGit:
		w.gitBytes += info.Size()
	case d.Type().IsRegular():
		w.treeBytes += info.Size()
	}
	if inGit && !d.Type().IsRegular() && !d.IsDir() {
		w.found["gitdir"] = append(w.found["gitdir"], rel)
	}
	if inGit || rel == "." {
		return nil
	}
	word := treeWord(rel, d)
	if word != "" {
		w.found[word] = append(w.found[word], rel)
	}
	if word == "nested" && d.IsDir() {
		return filepath.SkipDir
	}
	return nil
}

// owner: the owner row for rel; where the system doesn't say an owner,
// one refusal for the walk.
func (w *walker) owner(rel string, info fs.FileInfo) {
	uid, ok := ownerOf(info)
	switch {
	case !ok && !w.noOwner:
		w.noOwner = true
		w.c.refuse("owner", "%s", unsupported)
	case ok && uid != w.me:
		w.found["owner"] = append(w.found["owner"], rel)
	}
}

// treeSays: what each of walk's rows says before the paths it names.
var treeSays = map[string]string{
	"owner":      "these belong to another user than the one Zonewiki runs as (chown -R them to it):",
	"gitdir":     "a symlink or special file in .git, whose content git would read from elsewhere:",
	"nested":     "a repository below the top (its files aren't the history's):",
	"special":    "a symlink, pipe, socket or device, which a space doesn't hold:",
	"submodules": "the history has submodules, whose files aren't in it:",
	"tree":       "a name at the top that Zonewiki keeps for itself:",
}

// treeWord: the row an entry of the tree (rel, not .git's) refuses
// under, "" none: a .git below the top; a symlink, pipe, socket or
// device; .gitmodules at the top; and at the top, in any case, the
// tasks' folder, the format's file, or a name the store keeps for itself
// (.zone as any file system reads it: storage's CleanRel).
func treeWord(rel string, d fs.DirEntry) string {
	name, top := d.Name(), !strings.Contains(rel, "/")
	switch {
	case !top && strings.EqualFold(name, ".git"):
		return "nested"
	case !d.Type().IsRegular() && !d.IsDir():
		return "special"
	case top && strings.EqualFold(name, ".gitmodules"):
		return "submodules"
	case top && keptAtTop(name):
		return "tree"
	}
	return ""
}

// keptAtTop: whether name, at the tree's top, is one Zonewiki keeps for
// itself, in any case: the tasks' folder, the format's file, or a name
// the store keeps (.zone as any file system reads it: storage's
// CleanRel).
func keptAtTop(name string) bool {
	return strings.EqualFold(name, taskfiles.DirName) || strings.EqualFold(name, store.OldFormatFileName) ||
		!storage.NameRules{BelowTop: true}.CleanRel(name)
}

// shown: paths as a refusal names them: at most shownMax, then how many
// more.
func shown(paths []string) string {
	if len(paths) <= shownMax {
		return strings.Join(paths, ", ")
	}
	return fmt.Sprintf("%s and %d more", strings.Join(paths[:shownMax], ", "), len(paths)-shownMax)
}
