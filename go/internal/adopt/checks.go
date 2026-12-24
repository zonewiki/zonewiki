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
	"path"
	"path/filepath"
	"strings"
	"syscall"

	"zonewiki/internal/reformat"
	"zonewiki/internal/store"
)

// The system's answers Check asks, which a test replaces to see a system
// that can't answer (ErrUnsupported) or a file that is another user's.
var (
	freeBytes = store.FreeBytes
	sameMount = store.SameMount
	canWrite  = store.CanWrite
	euid      = os.Geteuid
)

// unsupported: what a row says where the system can't answer it.
const unsupported = "adopt is not supported on this system"

// shownMax: how many paths a refusal names, as the format's list
// (formatShownMax in go/format.go).
const shownMax = 20

// Found: what Check read of the source: the branch its HEAD names and
// that branch's commit, and the bytes of the files in its .git/objects.
type Found struct {
	Branch, Head string
	ObjectBytes  int64
}

// Check: every check that reads files, of the source folder dir (absolute)
// to be put at the folder place (from the wiki's, in slash form) of the wiki
// whose folder is root, each refusal with its row's word: folder, gitdir,
// head, alternates, replace, grafts, disk. All are collected; none passes
// on a read that failed. Only a dir that isn't a folder stops the rest. Of
// the source only its .git is looked at: the files beside it aren't taken.
func Check(root, place, dir string) (Found, reformat.Refused) {
	c := &checker{dir: dir, git: filepath.Join(dir, ".git")}
	c.mount(root, place)
	if !c.folder(root) {
		return Found{}, c.refused
	}
	gitOK := c.gitDir()
	var objects int64
	if gitOK {
		objects = c.walkGit()
		c.head()
		c.gitFiles()
	}
	c.disk(root, objects)
	if len(c.refused) > 0 {
		return Found{}, c.refused
	}
	return Found{Branch: c.branch, Head: c.headID, ObjectBytes: objects}, nil
}

// HeadStill: nil where the folder dir's HEAD still names branch and the
// branch's ref (its file, else its packed-refs line) still says head;
// else the head row's refusal, also when neither can be read (A8).
func HeadStill(dir, branch, head string) error {
	now, err := headBranch(dir)
	if err != nil {
		return err
	}
	if now != branch {
		return reformat.Refusal{Word: "head", Text: fmt.Sprintf(".git/HEAD names the branch %s now, not %s: run the adopt again", now, branch)}
	}
	id, err := branchHead(dir, branch)
	if err != nil {
		return err
	}
	if id != head {
		return reformat.Refusal{Word: "head", Text: fmt.Sprintf("the branch %s moved from %s to %s: run the adopt again", branch, head, id)}
	}
	return nil
}

// checker: one Check's folder and what it found and refused so far.
type checker struct {
	dir, git       string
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

// folder: the folder row; false where dir is no folder at all, which no
// other row can be read of.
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
	c.outside(root)
	return true
}

// outside: the folder row of where the source lies: not in the wiki's
// folder, which an adopt would copy into itself and leave a repository no
// space is of, nor around it, as its history may hold the wiki's own files.
func (c *checker) outside(root string) {
	in, err := within(c.dir, root)
	around := false
	if err == nil {
		around, err = within(root, c.dir)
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

// within: whether the folder p is the folder of, or lies below it, links on
// the way to either followed, each folder up from p held against of as the
// system knows it (os.SameFile), so in any spelling.
func within(p, of string) (bool, error) {
	top, err := os.Stat(of)
	if err != nil {
		return false, err
	}
	if p, err = filepath.EvalSymlinks(p); err != nil {
		return false, err
	}
	for {
		fi, err := os.Stat(p)
		if err != nil {
			return false, err
		}
		if os.SameFile(fi, top) {
			return true, nil
		}
		up := filepath.Dir(p)
		if up == p {
			return false, nil
		}
		p = up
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
	fi, err := os.Lstat(c.git)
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
	branch, err := headBranch(c.dir)
	if err != nil {
		c.add("head", err)
		return
	}
	id, err := branchHead(c.dir, branch)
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
	if packed, err := packedRefs(c.dir); err != nil {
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
	_, err := os.Lstat(filepath.Join(c.git, filepath.FromSlash(rel)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.refuse(word, "can't read .git/%s: %v", rel, err)
	}
	return err == nil
}

// read: the file .git/rel, nil where it isn't there; a read that fails
// refuses under word.
func (c *checker) read(word, rel string) []byte {
	b, err := readPlain(c.dir, ".git/"+rel)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.refuse(word, "can't read .git/%s: %v", rel, err)
	}
	return b
}

// list: the entries of the folder .git/rel, none where it isn't there; a
// read that fails refuses under word.
func (c *checker) list(word, rel string) []fs.DirEntry {
	es, err := os.ReadDir(filepath.Join(c.git, filepath.FromSlash(rel)))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		c.refuse(word, "can't read .git/%s: %v", rel, err)
	}
	return es
}

// headBranch: the branch the HEAD of the folder dir's .git names; else
// the head row's refusal (detached, another namespace, unreadable, read
// through a symlink: readPlain).
func headBranch(dir string) (string, error) {
	b, err := readPlain(dir, ".git/HEAD")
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
// in packed-refs, both of the folder dir's .git and read by readPlain;
// else the head row's refusal, where neither says one or one can't be
// read.
func branchHead(dir, branch string) (string, error) {
	b, err := readPlain(dir, ".git/refs/heads/"+branch)
	switch {
	case err == nil:
		if id := strings.TrimRight(string(b), "\n"); objectID(id) {
			return id, nil
		}
		return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf(".git/refs/heads/%s holds no commit id (a symbolic ref?)", branch)}
	case !errors.Is(err, fs.ErrNotExist):
		return "", reformat.Refusal{Word: "head", Text: fmt.Sprintf("can't read .git/refs/heads/%s: %v", branch, err)}
	}
	packed, err := packedRefs(dir)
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

// packedRefs: the packed-refs of the folder dir's .git, nil where there
// is none; an error where it can't be read (readPlain).
func packedRefs(dir string) ([]byte, error) {
	b, err := readPlain(dir, ".git/packed-refs")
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

// readPlain: the file rel (a slash path) below the folder dir, read only
// as a file in folders: each part on the way Lstat'ed a folder, the last a
// regular file, and the file opened the one Lstat saw (os.SameFile), so
// no symlink is followed, also one swapped in meanwhile. A part not there
// is fs.ErrNotExist.
func readPlain(dir, rel string) ([]byte, error) {
	parts := strings.Split(rel, "/")
	p := dir
	var last fs.FileInfo
	for i, part := range parts {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		if err != nil {
			return nil, err
		}
		if file := i == len(parts)-1; file && !fi.Mode().IsRegular() || !file && !fi.IsDir() {
			return nil, fmt.Errorf("%s is a symlink or another kind of file than git makes there", path.Join(parts[:i+1]...))
		}
		last = fi
	}
	f, err := openPlain(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil || !os.SameFile(fi, last) {
		return nil, fmt.Errorf("%s changed while it was read", rel)
	}
	return io.ReadAll(f)
}

// openPlain: the file or folder p opened to read without waiting
// (O_NONBLOCK), so a pipe no one writes to, planted or swapped in where a
// file was, is refused at once rather than waited on for ever; a
// symlink swapped in is not followed (noFollow); refused too where what
// was opened is no regular file or folder.
func openPlain(p string) (*os.File, error) {
	f, err := os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK|noFollow, 0)
	if err != nil {
		return nil, err
	}
	fi, err := f.Stat()
	if err == nil && !fi.Mode().IsRegular() && !fi.IsDir() {
		err = fmt.Errorf("%s is a pipe, socket or device, no file git makes", p)
	}
	if err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// plainFS: the folder as an fs.FS whose files and folders open as
// openPlain opens them.
type plainFS string

// Open: the slash path name below the folder, opened by openPlain; an
// fs.ErrInvalid where name is no path fs.FS takes.
func (d plainFS) Open(name string) (fs.File, error) {
	if !fs.ValidPath(name) {
		return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrInvalid}
	}
	return openPlain(filepath.Join(string(d), filepath.FromSlash(name)))
}
