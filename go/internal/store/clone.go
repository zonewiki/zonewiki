// A space's history for git's clone and fetch, as git's smart HTTP
// protocol (v0, stateless) gives it: the store's two operations behind
// the door's /git/ routes (CloneRefs, ClonePack) and their refusal
// (CloneRefused). Only the branch HEAD names and what it reaches leaves
// the repository (design-9 sections 3, 4 and 6). Who may clone is
// access's (ClonesStore); this finds the repository, checks it can be
// served alone and runs git upload-pack. Nothing is written to the
// repository and no lock is taken: a write never waits for a clone.

package store

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/storage"
)

const (
	// ErrCloneNotThere: the key is no repository of the wiki's (not in
	// its key table, the wiki kept whole, or no .git yet). The door
	// answers it as a space that isn't there. Nothing was written.
	ErrCloneNotThere storeError = "no such store to clone"
	// ErrCloneRefused: the repository is there but can't be served now
	// (its HEAD names no branch with a commit, or it borrows objects or
	// refs from another repository, or what it is can't be read). The
	// error says why, for the log; the door answers CloneRefused.
	// Nothing was written.
	ErrCloneRefused storeError = "store can't be cloned now"
)

const (
	cloneRefsTimeout = 30 * time.Second // the advertisement
	clonePackTimeout = 10 * time.Minute // a whole pack, beside the request's own context
	cloneStderrMax   = 1024             // of git's stderr, in an error for the log
)

// CloneRefs writes to out the answer to GET <key>/info/refs?service=
// git-upload-pack: the pkt "# service=git-upload-pack", a flush, then
// git's advertisement of HEAD and its branch only. It gives how many
// bytes were written; none with ErrCloneNotThere or ErrCloneRefused, nor
// when git fails before its first byte (the header waits for it).
func (st *Store) CloneRefs(ctx context.Context, key storage.StoreKey, out io.Writer) (int64, error) {
	head := []byte(pktLine("# service=git-upload-pack\n") + "0000")
	return st.cloneRun(ctx, key, out, head, gitrepo.Call{Timeout: cloneRefsTimeout}, "--http-backend-info-refs")
}

// ClonePack writes to out git's answer to POST <key>/git-upload-pack,
// whose body (unpacked, at most the web's body limit) is the client's
// wants and haves: the pack of what the branch reaches, as git streams
// it. Bytes written and errors as CloneRefs.
func (st *Store) ClonePack(ctx context.Context, key storage.StoreKey, body string, out io.Writer) (int64, error) {
	return st.cloneRun(ctx, key, out, nil, gitrepo.Call{Timeout: clonePackTimeout, Input: body})
}

// CloneRefused writes the advertisement that refuses a clone with why,
// which git prints as "remote error: <why>": the service header, a
// flush and one pkt "ERR <why>" (why on one line).
func CloneRefused(out io.Writer, why string) error {
	why = strings.Join(strings.Fields(why), " ")
	_, err := io.WriteString(out, pktLine("# service=git-upload-pack\n")+"0000"+pktLine("ERR "+why+"\n"))
	return err
}

// pktLine: s as one pkt-line of git's protocol (its length in four hex
// digits, the four counted, then s).
func pktLine(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// cloneRun: the repository of key checked (cloneRepo), then upload-pack
// run in it with call (and extra, the advertisement's flag), its output
// copied to out behind head. A write to out that fails stops git and is
// the error; so is git failing, or giving nothing.
func (st *Store) cloneRun(ctx context.Context, key storage.StoreKey, out io.Writer, head []byte, call gitrepo.Call, extra ...string) (int64, error) {
	r, gd, branch, err := st.cloneRepo(ctx, key)
	if err != nil {
		return 0, err
	}
	// Last of the environment, so the server's own (GIT_PROTOCOL=
	// version=2, a GIT_NAMESPACE) doesn't count: v0 only, and no
	// namespace, whose refs the branch's hiding below wouldn't name.
	// No lazy fetch either: a partial clone's upload-pack fetched what it
	// lacked from the promisor its config names (git before 2.43.4, or
	// any git whose server environment says GIT_NO_LAZY_FETCH=0).
	call.Env = append(call.Env, "GIT_PROTOCOL=version=0", "GIT_NAMESPACE=", "GIT_NO_REPLACE_OBJECTS=1", "GIT_NO_LAZY_FETCH=1")
	args := append(cloneSettings(branch), "upload-pack", "--strict", "--stateless-rpc")
	// The git folder by its path, which upload-pack enters itself in
	// place of the GIT_DIR every call is given (TestCloneServesTheNamedFolder).
	args = append(append(args, extra...), gd)
	w := &cloneWriter{out: out, head: head}
	res := r.Stream(ctx, call, func(rd io.Reader) bool {
		_, _ = io.Copy(w, rd)
		return w.err != nil // git stopped: the client is gone
	}, args...)
	switch {
	case w.err != nil:
		return w.n, fmt.Errorf("clone of %q: writing the answer: %w", key, w.err)
	case res.Code != 0:
		return w.n, fmt.Errorf("clone of %q: git upload-pack failed (%d): %s", key, res.Code, cloneStderr(res.Stderr))
	case w.n == 0:
		return 0, fmt.Errorf("clone of %q: git upload-pack answered nothing: %s", key, cloneStderr(res.Stderr))
	}
	return w.n, nil
}

// cloneSettings: the -c settings of every clone run, command-line
// config that comes after the repository's own, so its own lose; of
// hideRefs the last entry that matches decides, and ours come last: all
// of refs/ hidden but the branch (HEAD is never hidden, which is why
// cloneRepo wants it on the branch). No want but an advertised tip
// (design-9 section 3: allowReachableSHA1InWant counts hidden refs as
// ours), no partial clone.
func cloneSettings(branch string) []string {
	var args []string
	for _, kv := range []string{
		"uploadpack.allowTipSHA1InWant=false",
		"uploadpack.allowReachableSHA1InWant=false",
		"uploadpack.allowAnySHA1InWant=false",
		"uploadpack.allowFilter=false",
		"uploadpack.allowRefInWant=false",
		"uploadpack.keepAlive=5",
		"pack.threads=" + strconv.Itoa(max(1, runtime.NumCPU()/2)),
		"uploadpack.hideRefs=refs/",
		"uploadpack.hideRefs=!" + branch,
	} {
		args = append(args, "-c", kv)
	}
	return args
}

// cloneRepo: the repository of key as git runs in it, its git folder
// (<dir>/.git, absolute: upload-pack enters it from the repository's
// folder) and the branch its HEAD names. ErrCloneNotThere for a key not
// among the wiki's repositories (Repositories: an empty table too), the wiki's
// folder itself, or a folder without .git; ErrCloneRefused, with the
// cause, where it borrows (cloneOwnObjects) or HEAD names no branch
// with a commit (cloneBranch).
func (st *Store) cloneRepo(ctx context.Context, key storage.StoreKey) (gitrepo.Repo, string, string, error) {
	dir := ""
	for _, r := range st.Repositories() {
		if r.Key == key && key != "" {
			dir = r.Dir
		}
	}
	if dir == "" {
		return gitrepo.Repo{}, "", "", ErrCloneNotThere
	}
	base, err := filepath.Abs(st.Cfg.Data)
	abs, err2 := filepath.Abs(dir)
	if err = errors.Join(err, err2); err != nil {
		return gitrepo.Repo{}, "", "", fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	gd := filepath.Join(abs, ".git")
	if err := cloneOwnObjects(base, gd); err != nil {
		if errors.Is(err, ErrCloneNotThere) {
			return gitrepo.Repo{}, "", "", err
		}
		return gitrepo.Repo{}, "", "", fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	r := st.repoOf(key).gitRepo()
	branch, err := cloneBranch(ctx, r)
	if err != nil {
		return gitrepo.Repo{}, "", "", fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	return r, gd, branch, nil
}

// cloneOwnObjects: nil where the repository of the git folder gd, in a
// folder in the wiki's (base), holds its own objects and refs
// (cloneFolders): packed-refs and HEAD no link, objects and refs and
// everything in them only folders and regular files (cloneOwnTree), no
// commondir (a linked worktree's) and no alternates. Any error of a
// look but "not there" (a folder that can't be read) is refused like a
// borrowing found, never taken as "none".
func cloneOwnObjects(base, gd string) error {
	if err := cloneFolders(base, gd); err != nil {
		return err
	}
	for _, rel := range []string{"objects", "refs"} {
		if err := cloneOwnTree(filepath.Join(gd, rel)); err != nil {
			return err
		}
	}
	for _, rel := range []string{"packed-refs", "HEAD"} {
		fi, err := os.Lstat(filepath.Join(gd, filepath.FromSlash(rel)))
		switch {
		case err == nil && fi.Mode()&fs.ModeSymlink != 0:
			return fmt.Errorf("it borrows from another repository (%s is a link)", rel)
		case err != nil && !errors.Is(err, fs.ErrNotExist):
			return err
		}
	}
	for _, rel := range []string{"commondir", "objects/info/alternates", "objects/info/http-alternates"} {
		_, err := os.Lstat(filepath.Join(gd, filepath.FromSlash(rel)))
		if err == nil {
			return fmt.Errorf("it borrows from another repository (%s)", rel)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}

// cloneOwnTree: nil where root and all below it are folders and
// regular files, or root isn't there: a link anywhere in it (a branch's
// ref or a pack of another space's) or a file of another kind is
// refused, as is any error of the walk. Names only, nothing is read
// but the folders, and no link is followed.
func cloneOwnTree(root string) error {
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case !d.IsDir() && !d.Type().IsRegular():
			return fmt.Errorf("it borrows from another repository (%s is a %s)", p, d.Type())
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		if _, lerr := os.Lstat(root); errors.Is(lerr, fs.ErrNotExist) {
			return nil
		}
	}
	return err
}

// cloneFolders: nil where gd and each folder between it and base (the
// space's folder too) is a folder, no link and no gitfile.
// ErrCloneNotThere where one isn't there.
func cloneFolders(base, gd string) error {
	rel, err := filepath.Rel(base, gd)
	parts := strings.Split(rel, string(filepath.Separator))
	if err != nil || len(parts) < 2 || !filepath.IsLocal(rel) {
		return fmt.Errorf("its git folder %q is not in a folder of the wiki's (%v)", gd, err)
	}
	p := base
	for _, part := range parts {
		p = filepath.Join(p, part)
		fi, err := os.Lstat(p)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			return ErrCloneNotThere
		case err != nil:
			return err
		case !fi.IsDir():
			return fmt.Errorf("%s is a %s, no folder of its own", p, fi.Mode().Type())
		}
	}
	return nil
}

// cloneBranch: the branch HEAD names (refs/heads/…), asked of git now;
// an error where HEAD is detached, names a ref outside refs/heads/ or a
// branch without a commit, or git can't say. There is no default.
func cloneBranch(ctx context.Context, r gitrepo.Repo) (string, error) {
	call := gitrepo.Call{Timeout: cloneRefsTimeout}
	res := r.Run(ctx, call, "symbolic-ref", "-q", "HEAD")
	ref := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || !strings.HasPrefix(ref, "refs/heads/") || len(ref) == len("refs/heads/") {
		return "", fmt.Errorf("its HEAD names no branch (%d %q): %s", res.Code, ref, cloneStderr(res.Stderr))
	}
	if res := r.Run(ctx, call, "rev-parse", "--verify", "-q", ref+"^{commit}"); res.Code != 0 || strings.TrimSpace(res.Stdout) == "" {
		return "", fmt.Errorf("its branch %s has no commit (%d): %s", ref, res.Code, cloneStderr(res.Stderr))
	}
	return ref, nil
}

// cloneStderr: git's stderr on one line, at most cloneStderrMax bytes.
func cloneStderr(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > cloneStderrMax {
		s = s[:cloneStderrMax] + "…"
	}
	return s
}

// cloneWriter: out, with head written before the first byte, counted;
// the first write error kept, and every write after it refused.
type cloneWriter struct {
	out  io.Writer
	head []byte
	n    int64
	err  error
}

func (w *cloneWriter) Write(p []byte) (int, error) {
	if w.err != nil {
		return 0, w.err
	}
	if len(w.head) > 0 {
		m, err := w.out.Write(w.head)
		w.n += int64(m)
		w.head = nil
		if err != nil {
			w.err = err
			return 0, err
		}
	}
	m, err := w.out.Write(p)
	w.n += int64(m)
	if err != nil {
		w.err = err
	}
	return m, err
}
