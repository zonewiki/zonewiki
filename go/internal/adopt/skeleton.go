// The skeleton of adopt's A3 (design-8 section 3): the history of the
// folder's branch laid out with no config, hooks or info of the folder,
// for the staged repository to fetch from. No git runs here.

package adopt

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// MakeSkeleton: at skel (made here, its parent there) the repository
// git fetches the folder dir's branch from: HEAD written anew on branch,
// the branch's ref written anew as head (the commit Check read from the
// folder's ref or packed-refs line), and every file of dir's
// .git/objects but objects/info copied: a hard link would change the
// source's files, whose link counts it raises. Nothing else of
// the folder's .git is read: no config, hooks, info, index or logs. A
// folder or file that can't be read, or an entry that is neither, is an
// error (F3): never a skeleton with less in it.
func MakeSkeleton(dir, skel, branch, head string) error {
	if !branchName(branch) || !objectID(head) {
		return fmt.Errorf("no branch and commit to lay out (%q, %q)", branch, head)
	}
	ref := filepath.Join(skel, "refs", "heads", filepath.FromSlash(branch))
	for _, d := range []string{skel, filepath.Dir(ref)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	for p, text := range map[string]string{filepath.Join(skel, "HEAD"): "ref: refs/heads/" + branch + "\n", ref: head + "\n"} {
		if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
			return err
		}
	}
	return copyObjects(filepath.Join(dir, ".git", "objects"), filepath.Join(skel, "objects"), true)
}

// copyObjects: the folder from, its files copied into
// the folder to, made here, and its folders so in turn; objects/info
// left out where top.
func copyObjects(from, to string, top bool) error {
	if err := os.Mkdir(to, 0o700); err != nil {
		return err
	}
	f, err := openPlain(from)
	if err != nil {
		return err
	}
	entries, err := f.ReadDir(-1)
	f.Close()
	if err != nil {
		return err
	}
	for _, e := range entries {
		src, dst := filepath.Join(from, e.Name()), filepath.Join(to, e.Name())
		switch {
		case top && e.Name() == "info" && e.IsDir():
		case e.IsDir():
			err = copyObjects(src, dst, false)
		case e.Type().IsRegular():
			err = copyObject(src, dst)
		default:
			err = fmt.Errorf("%s is a symlink or special file, no object git makes", src)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// copyObject: the file src copied to dst (opened as openPlain opens it:
// never a pipe waited on, nor a link followed), read-only as git keeps its
// objects.
func copyObject(src, dst string) error {
	in, err := openPlain(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o444)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
