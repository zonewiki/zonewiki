// The checks of an adopt's source, before the stage: the folder and where
// it lies, its .git and the branch HEAD names, without git. .git/config isn't read: nothing
// of it reaches a git Zonewiki runs (MakeSkeleton).

package adopt

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"zonewiki/internal/reformat"
	"zonewiki/internal/store"
)

// What Check asks of the system, which a test replaces to see a system
// that can't answer (ErrUnsupported), or a source swapped as it is opened.
var (
	openRoot  = os.OpenRoot
	freeBytes = store.FreeBytes
	sameMount = store.SameMount
)

// unsupported: what a row says where the system can't answer it.
const unsupported = "adopt is not supported on this system"

// shownMax: how many paths a refusal names, as the format's list
// (formatShownMax in go/format.go).
const shownMax = 20

// Found: what Check read of the source: the branch its HEAD names and
// that branch's commit, the bytes of the files in its .git/objects, and that
// .git itself, open: MakeSkeleton reads the folder that was checked, whatever
// the source's path names by then.
type Found struct {
	Branch, Head string
	ObjectBytes  int64
	git          *os.Root
}

// Close: the source closed, where Check passed it; no MakeSkeleton after it.
func (f Found) Close() {
	if f.git != nil {
		f.git.Close()
	}
}

// Check: every check that reads files, of the source folder dir (absolute)
// to be put at the folder place (from the wiki's, in slash form) of the wiki
// whose folder is root, each refusal with its row's word: folder, gitdir,
// head, alternates, replace, grafts, disk. All are collected; none passes
// on a read that failed. Only a dir that isn't a folder stops the rest. Of
// the source only its .git is looked at: the files beside it aren't taken.
// The path dir is opened once, and every row asked of the folder that was
// opened (os.Root), so one swapped for a link meanwhile changes nothing.
func Check(root, place, dir string) (Found, reformat.Refused) {
	c := &checker{dir: dir}
	c.mount(root, place)
	if !c.folder(root) {
		return Found{}, c.refused
	}
	defer c.top.Close()
	var objects int64
	if c.gitDir() {
		objects = c.walkGit()
		c.head()
		c.gitFiles()
	}
	c.disk(root, objects)
	found := Found{Branch: c.branch, Head: c.headID, ObjectBytes: objects, git: c.git}
	if len(c.refused) > 0 {
		found.Close()
		return Found{}, c.refused
	}
	return found, nil
}

// checker: one Check's folder, by its path (for what it says), open (top)
// and its .git open (nil: none that can be), and what it found and refused so
// far.
type checker struct {
	dir            string
	top, git       *os.Root
	branch, headID string
	refused        reformat.Refused
}

func (c *checker) refuse(word, format string, args ...any) {
	c.refused = append(c.refused, reformat.Refusal{Word: word, Text: fmt.Sprintf(format, args...)})
}

// add: err's refusal, a Refusal as it is, else under word.
func (c *checker) add(word string, err error) {
	var r reformat.Refusal
	if errors.As(err, &r) {
		c.refused = append(c.refused, r)
		return
	}
	c.refuse(word, "%v", err)
}

// systemSays: a row's refusal for err from the system's answer about
// what: unsupported, or the error. False for no error.
func (c *checker) systemSays(word, what string, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, errors.ErrUnsupported):
		c.refuse(word, "%s", unsupported)
	default:
		c.refuse(word, "can't read %s: %v", what, err)
	}
	return true
}

// folder: the folder row, and the source opened; false where dir is no
// folder at all or can't be opened, which no other row can be read of.
func (c *checker) folder(root string) bool {
	fi, err := os.Lstat(c.dir)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.refuse("folder", "there is no folder %s", c.dir)
		return false
	case err != nil:
		c.refuse("folder", "can't read %s: %v", c.dir, err)
		return false
	case fi.Mode()&fs.ModeSymlink != 0:
		c.refuse("folder", "%s is a symlink: adopt the folder it names where it lies", c.dir)
		return false
	case !fi.IsDir():
		c.refuse("folder", "%s is not a folder", c.dir)
		return false
	}
	if c.top, err = openRoot(c.dir); err == nil {
		err = sameFolder(c.top, fi)
	}
	if err != nil {
		c.refuse("folder", "can't read %s: %v", c.dir, err)
		return false
	}
	c.outside(root)
	return true
}

// sameFolder: an error where the opened folder r isn't the one fi, taken of
// its path before, says; r is closed then.
func sameFolder(r *os.Root, fi fs.FileInfo) error {
	now, err := r.Stat(".")
	if err == nil && !os.SameFile(fi, now) {
		err = errors.New("it was swapped for another as it was opened")
	}
	if err != nil {
		r.Close()
	}
	return err
}

// outside: the folder row of where the source lies: not in the wiki's
// folder, which an adopt would copy into itself and leave a repository no
// space is of, nor around it, as its history may hold the wiki's own files.
func (c *checker) outside(root string) {
	in, around := false, false
	wiki, err := os.OpenRoot(root)
	if err == nil {
		defer wiki.Close()
		if in, err = within(c.top, wiki); err == nil {
			around, err = within(wiki, c.top)
		}
	}
	switch {
	case err != nil:
		c.refuse("folder", "whether %s lies in the wiki's folder can't be told: %v", c.dir, err)
	case in:
		c.refuse("folder", "%s lies in the wiki's folder: move it out first, then adopt it from there", c.dir)
	case around:
		c.refuse("folder", "the wiki's folder lies in %s, whose history may hold the wiki's own files: adopt a clone of it elsewhere", c.dir)
	}
}

// mount: the folder row of the wiki's side: its temp folders (.zone/tmp,
// or .zone) and the nearest folder there is on the way to place on one
// mount, as the repository made in the one is renamed to the other.
func (c *checker) mount(root, place string) {
	nearest := func(p string) string {
		for p != root {
			if _, err := os.Lstat(p); !errors.Is(err, fs.ErrNotExist) {
				break
			}
			p = filepath.Dir(p)
		}
		return p
	}
	tmp := nearest(filepath.Join(store.StateDirIn(root), "tmp"))
	at := nearest(filepath.Dir(filepath.Join(root, filepath.FromSlash(place))))
	same, err := sameMount(tmp, at)
	if !c.systemSays("folder", "whether "+tmp+" and "+at+" lie on one mount", err) && !same {
		c.refuse("folder", "%s and %s lie on different mounts: adopt makes the space's repository in the one and renames it to the other", tmp, at)
	}
}

// gitDir: the gitdir row: .git a folder of its own, not a linked
// worktree's, with its refs in files; false where .git is no folder.
func (c *checker) gitDir() bool {
	fi, err := c.top.Lstat(".git")
	switch {
	case errors.Is(err, fs.ErrNotExist):
		c.refuse("gitdir", "%s holds no .git: there is no history to adopt (git init and a first commit there begin one, or move the folder away)", c.dir)
		return false
	case err != nil:
		c.refuse("gitdir", "can't read .git: %v", err)
		return false
	case !fi.IsDir():
		c.refuse("gitdir", ".git is a file or a symlink, a repository kept elsewhere (a linked worktree's, a submodule's): adopt that repository's own folder")
		return false
	}
	git, err := c.top.OpenRoot(".git")
	if err == nil {
		err = sameFolder(git, fi)
	}
	if err != nil {
		c.refuse("gitdir", "can't read .git: %v", err)
		return false
	}
	c.git = git
	for _, rel := range []string{"commondir", "reftable"} {
		if c.there("gitdir", rel) {
			c.refuse("gitdir", ".git/%s is there: %s", rel, map[string]string{
				"commondir": "the repository is a linked worktree's",
				"reftable":  "its refs aren't kept in files",
			}[rel])
		}
	}
	if len(c.list("gitdir", "worktrees")) > 0 {
		c.refuse("gitdir", ".git/worktrees/ isn't empty: the repository has linked worktrees (git worktree prune, or remove them)")
	}
	return true
}

// head: the head row: HEAD names a branch, and the branch has a commit.
func (c *checker) head() {
	branch, err := headBranch(c.git)
	if err != nil {
		c.add("head", err)
		return
	}
	id, err := branchHead(c.git, branch)
	if err != nil {
		c.add("head", err)
		return
	}
	c.branch, c.headID = branch, id
}

// gitFiles: the alternates, replace and grafts rows, each a file
// or folder of .git that must not be there or must be empty.
func (c *checker) gitFiles() {
	for _, rel := range []string{"objects/info/alternates", "objects/info/http-alternates"} {
		if b := c.read("alternates", rel); len(bytes.TrimSpace(b)) > 0 {
			c.refuse("alternates", ".git/%s isn't empty: the repository borrows objects from another (git repack -a, then remove it)", rel)
		}
	}
	if len(c.list("replace", "refs/replace")) > 0 {
		c.refuse("replace", ".git/refs/replace/ isn't empty: replace refs change what the history says")
	}
	if packed, err := packedRefs(c.git); err != nil {
		c.refuse("replace", "can't read .git/packed-refs: %v", err)
	} else if bytes.Contains(packed, []byte(" refs/replace/")) {
		c.refuse("replace", ".git/packed-refs holds replace refs, which change what the history says")
	}
	for _, rel := range []string{"info/grafts", "shallow"} {
		if c.there("grafts", rel) {
			c.refuse("grafts", ".git/%s is there: the history is grafted or shallow, not whole", rel)
		}
	}
	for _, e := range c.list("grafts", "objects/pack") {
		if strings.HasSuffix(e.Name(), ".promisor") {
			c.refuse("grafts", ".git/objects/pack/%s is there: a partial clone, whose objects aren't all here", e.Name())
			break
		}
	}
}

// disk: the disk row: the room free in root for the stage: the source's
// objects copied, the history fetched from the copy, and its head's files,
// each taken for as big as the objects.
func (c *checker) disk(root string, objects int64) {
	free, err := freeBytes(root)
	if c.systemSays("disk", "the free room of "+root, err) {
		return
	}
	if need := 3 * objects; free < uint64(need) {
		c.refuse("disk", "%d bytes are free in %s; the stage needs about %d", free, root, need)
	}
}

// there: whether .git/rel is there; a read that fails refuses under word
// and answers false (said already).
func (c *checker) there(word, rel string) bool {
	_, err := c.git.Lstat(rel)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.refuse(word, "can't read .git/%s: %v", rel, err)
	}
	return err == nil
}

// read: the file .git/rel, nil where it isn't there; a read that fails
// refuses under word.
func (c *checker) read(word, rel string) []byte {
	b, err := readPlain(c.git, rel)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.refuse(word, "can't read .git/%s: %v", rel, err)
	}
	return b
}

// list: the entries of the folder .git/rel, none where it isn't there; a
// read that fails refuses under word.
func (c *checker) list(word, rel string) []fs.DirEntry {
	es, err := readFolder(c.git, rel)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.refuse(word, "can't read .git/%s: %v", rel, err)
	}
	return es
}

// headBranch: the branch the HEAD of the open .git names; else
// the head row's refusal (detached, another namespace, unreadable, read
// through a symlink: readPlain).
func headBranch(git *os.Root) (string, error) {
	b, err := readPlain(git, "HEAD")
	if err != nil {
		return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf("can't read .git/HEAD: %v", err)}
	}
	branch, ok := strings.CutPrefix(strings.TrimRight(string(b), "\n"), "ref: refs/heads/")
	if !ok || !branchName(branch) {
		return "", reformat.Refusal{Word: "head", Text: "HEAD names no branch (detached, or a ref outside refs/heads/): check out the branch to adopt"}
	}
	return branch, nil
}

// branchHead: the commit the branch's ref says: its file, else its line
// in packed-refs, both of the open .git and read by readPlain;
// else the head row's refusal, where neither says one or one can't be
// read.
func branchHead(git *os.Root, branch string) (string, error) {
	b, err := readPlain(git, "refs/heads/"+branch)
	switch {
	case err == nil:
		if id := strings.TrimRight(string(b), "\n"); objectID(id) {
			return id, nil
		}
		return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf(".git/refs/heads/%s holds no commit id (a symbolic ref?)", branch)}
	case !errors.Is(err, fs.ErrNotExist):
		return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf("can't read .git/refs/heads/%s: %v", branch, err)}
	}
	packed, err := packedRefs(git)
	if err != nil {
		return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf("can't read .git/packed-refs: %v", err)}
	}
	for line := range strings.Lines(string(packed)) {
		id, name, ok := strings.Cut(strings.TrimRight(line, "\n"), " ")
		if ok && name == "refs/heads/"+branch && objectID(id) {
			return id, nil
		}
	}
	return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf("the branch %s has no commit", branch)}
}

// packedRefs: the packed-refs of the open .git, nil where there
// is none; an error where it can't be read (readPlain).
func packedRefs(git *os.Root) ([]byte, error) {
	b, err := readPlain(git, "packed-refs")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return b, err
}

// objectID: s is a commit id as git writes one: 40 (SHA-1) or 64
// (SHA-256) lower-case hex digits.
func objectID(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

// branchName: whether name, below refs/heads/, is a branch git's
// check-ref-format allows and Zonewiki reads as a path: no space or
// control character, none of ~^:?*[\, no "..", "@{", "//", no part
// starting with "." or ending in ".lock", not ending in "/" or ".".
func branchName(name string) bool {
	if !fs.ValidPath(name) || name == "." || strings.HasSuffix(name, ".") ||
		strings.ContainsAny(name, "~^:?*[\\") || strings.Contains(name, "..") || strings.Contains(name, "@{") {
		return false
	}
	for _, c := range []byte(name) {
		if c <= ' ' || c == 0x7f {
			return false
		}
	}
	for part := range strings.SplitSeq(name, "/") {
		if strings.HasPrefix(part, ".") || strings.HasSuffix(part, ".lock") {
			return false
		}
	}
	return true
}

// readPlain: the file rel (a slash path) of the open .git, read only as a
// file (openPlain) in folders, each on the way Lstat'ed one, so no symlink
// that git doesn't make is followed; none leads out of .git (os.Root). A part
// not there is fs.ErrNotExist.
func readPlain(git *os.Root, rel string) ([]byte, error) {
	for i, c := range rel {
		if c != '/' {
			continue
		}
		if fi, err := git.Lstat(rel[:i]); err != nil {
			return nil, err
		} else if !fi.IsDir() {
			return nil, fmt.Errorf("%s is a symlink or another kind of file than git makes there", rel[:i])
		}
	}
	f, err := openPlain(git, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// readFolder: the entries of the folder rel of the open .git, opened as
// openPlain opens it, in no order.
func readFolder(git *os.Root, rel string) ([]fs.DirEntry, error) {
	f, err := openPlain(git, rel)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}

// openPlain: the file or folder rel of the open .git opened to read without
// waiting (O_NONBLOCK), so a pipe no one writes to, planted or swapped in
// where a file was, is refused at once rather than waited on for ever;
// refused too where what was opened is no regular file or folder, or not what
// lies at rel itself: os.Root follows a symlink that stays in .git.
func openPlain(git *os.Root, rel string) (*os.File, error) {
	f, err := git.OpenFile(rel, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	at, lerr := git.Lstat(rel)
	if err != nil {
		if lerr == nil && at.Mode()&fs.ModeSymlink != 0 { // one that leads out or nowhere: not "not there"
			err = fmt.Errorf("%s is a symlink", rel)
		}
		return nil, err
	}
	fi, err := f.Stat()
	switch {
	case err != nil:
	case !fi.Mode().IsRegular() && !fi.IsDir():
		err = fmt.Errorf("%s is a pipe, socket or device, no file git makes", rel)
	case lerr != nil || !os.SameFile(fi, at):
		err = fmt.Errorf("%s is a symlink, or was swapped for another as it was opened", rel)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}
