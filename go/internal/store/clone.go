// A space's history for git's clone and fetch, as git's smart HTTP
// protocol (v0, stateless) gives it: the two operations behind the door's
// /git/ routes (Repo.CloneRefs, Repo.ClonePack) and their refusal
// (CloneRefused). Only the branch HEAD names and what it reaches leaves
// the repository (design-9 sections 3, 4 and 6). Who may clone is access's
// (Access.Clone), which repository a key names, and whether it is open,
// the store's; this checks it can be served alone and runs git
// upload-pack. Nothing is written to the repository and no lock is taken:
// a write never waits for a clone.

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
	"slices"
	"strconv"
	"strings"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/spacerepo"
	"zonewiki/internal/storage"
)

// Repo: spacerepo.Repo, until this file is in its package.
type Repo struct{ spacerepo.Repo }

// repoError: an error of the package's that is a constant (ErrCloneNotThere).
type repoError string

func (e repoError) Error() string { return string(e) }

const (
	// ErrCloneNotThere: the key is no repository of the wiki's (not in
	// its key table, the wiki kept whole, or no .git yet). The door
	// answers it as a space that isn't there. Nothing was written.
	//
	//zone:door
	ErrCloneNotThere repoError = "no such store to clone"
	// ErrCloneRefused: the repository is there but can't be served now
	// (its HEAD names no branch with a commit, or it borrows objects or
	// refs from another repository, or what it is can't be read). The
	// error says why, for the log; the door answers CloneRefused.
	// Nothing was written.
	//
	//zone:door
	ErrCloneRefused repoError = "store can't be cloned now"
	// ErrCloneNotServed: the request of a pack asks what a clone doesn't
	// serve (a deepen-not, git's --shallow-exclude; a kind of line or a
	// place of one not served; bytes that are no request). The error
	// says which kind, never more of what the request said; the door
	// answers ClonePackRefused with MsgCloneNotServed. Nothing was
	// written.
	//
	//zone:door
	ErrCloneNotServed repoError = "the request asks what a clone doesn't serve"
)

const (
	cloneRefsTimeout = 30 * time.Second // the advertisement
	clonePackTimeout = 10 * time.Minute // a whole pack, beside the request's own context
	cloneStderrMax   = 1024             // of git's stderr, in an error for the log
	clonePktMax      = 65520            // git's longest pkt-line (LARGE_PACKET_MAX)
)

// CloneRefs writes to out the answer to GET <key>/info/refs?service=
// git-upload-pack: the pkt "# service=git-upload-pack", a flush, then
// git's advertisement of HEAD and its branch only. key is the space's name
// in the errors, base the wiki's folder, which the repository must be in.
// It gives how many bytes were written; none with ErrCloneNotThere or
// ErrCloneRefused, nor when git fails before its first byte (the header
// waits for it).
func (r Repo) CloneRefs(ctx context.Context, key storage.StoreKey, base string, out io.Writer) (int64, error) {
	head := []byte(pktLine("# service=git-upload-pack\n") + "0000")
	return r.cloneRun(ctx, key, base, out, head, gitrepo.Call{Timeout: cloneRefsTimeout}, nil, "--http-backend-info-refs")
}

// ClonePack writes to out git's answer to POST <key>/git-upload-pack,
// whose body, the client's wants and haves, req is (CloneRequest): the
// pack of what the branch reaches, as git streams it. git is given only
// what names the branch (cloneRequest, CloneReq.ofBranch): run as it is,
// it serves a want of any object a hidden ref or none reaches (a blob, a
// tree, an annotated tag), sends tags along to include-tag, and tells by
// its answer to a have, a shallow or a deepen-not whether an object or ref
// is there. key, base, bytes written and errors as CloneRefs.
func (r Repo) ClonePack(ctx context.Context, key storage.StoreKey, base string, req *CloneReq, out io.Writer) (int64, error) {
	return r.cloneRun(ctx, key, base, out, nil, gitrepo.Call{Timeout: clonePackTimeout}, req)
}

// CloneRequest: body (unpacked, at most the web's body limit), a pack's
// request of the space key, read for ClonePack; ErrCloneNotServed where it
// is none or asks what isn't served. It asks nothing of the repository, so
// a caller reads the request before it looks key up: a bad one is answered
// alike whether key is there or not.
func CloneRequest(key storage.StoreKey, body string) (*CloneReq, error) {
	req, err := cloneRequest(body)
	if err != nil {
		return nil, fmt.Errorf("%w: %q: %w", ErrCloneNotServed, key, err)
	}
	return req, nil
}

// CloneReq: a v0 upload-pack request read line by line: each pkt-line's
// text, "" for a flush.
type CloneReq struct{ lines []string }

// cloneRequest: body read as a v0 request, an error where it is anything
// else or asks what isn't served. Before the first flush only want,
// shallow, deepen and deepen-since lines (deepen-not names a ref, and
// git's answer tells whether a hidden one is there); after it only
// have, done and flushes. Of a want's capabilities only those of
// cloneCaps are kept.
func cloneRequest(body string) (*CloneReq, error) {
	req, flushed := &CloneReq{}, false
	for rest := body; rest != ""; {
		line, next, err := clonePkt(rest)
		if err != nil {
			return nil, err
		}
		rest, flushed = next, flushed || line == ""
		if line, err = cloneServed(line, flushed); err != nil {
			return nil, err
		}
		req.lines = append(req.lines, line)
	}
	if !flushed {
		return nil, errors.New("the request ends before its wants' flush")
	}
	return req, nil
}

// cloneServedWords: of each kind of a request's line, whether it may
// come before its first flush (true) or after it (false).
var cloneServedWords = map[string]bool{
	"want": true, "shallow": true, "deepen": true, "deepen-since": true,
	"have": false, "done": false,
}

// cloneRefusedWords: the kinds of a v0 request's line git sends that
// aren't served, which an error may name; any other word is what the
// request said, never quoted (the error goes to the log).
var cloneRefusedWords = map[string]bool{"deepen-not": true, "filter": true}

// cloneCaps: the capabilities of a want line passed on to git, the
// name before a "=" (agent=x). Any other is dropped: git takes
// include-tag with a value too (include-tag=1), and include-tag sends
// along every annotated tag that points into the pack, hidden ones too.
var cloneCaps = map[string]bool{
	"multi_ack": true, "multi_ack_detailed": true, "no-done": true, "thin-pack": true,
	"side-band": true, "side-band-64k": true, "ofs-delta": true, "shallow": true,
	"deepen-since": true, "deepen-relative": true, "no-progress": true,
	"agent": true, "session-id": true, "object-format": true,
}

// cloneServed: line as git is given it (of a want's capabilities only
// cloneCaps; a flush, "", as it is), an error where its kind isn't
// served there (cloneServedWords), flushed telling whether a flush came
// before it.
func cloneServed(line string, flushed bool) (string, error) {
	word, arg, _ := strings.Cut(line, " ")
	before, ok := cloneServedWords[word]
	switch {
	case line == "":
		return line, nil
	case !ok && !cloneRefusedWords[word]:
		return "", errors.New("the request has a line of a kind git doesn't send")
	case !ok || before == flushed || (word == "done" && line != "done"):
		return "", fmt.Errorf("the request asks %q, which isn't served there", word)
	case (word == "deepen" || word == "deepen-since") && !cloneDeepenArg(word, arg):
		return "", fmt.Errorf("the request asks %q with what git doesn't take as its number", word)
	case word == "want":
		f := strings.Fields(line)
		kept := slices.Clone(f[:min(2, len(f))]) // "want" and the id
		for _, c := range f[len(kept):] {
			if name, _, _ := strings.Cut(c, "="); cloneCaps[name] {
				kept = append(kept, c)
			}
		}
		return strings.Join(kept, " "), nil
	}
	return line, nil
}

// cloneDeepenArg: whether arg is what git takes as the number of word, a
// deepen (a depth, a positive int) or a deepen-since (a time, seconds
// since 1970, not 0): decimal digits only, without a leading zero (git
// reads 010 as octal) or a sign. Git dies on any other echoing the
// line, and its stderr goes to the log: what the request said would.
func cloneDeepenArg(word, arg string) bool {
	size := 32 // git's depth is an int
	if word == "deepen-since" {
		size = 64
	}
	n, err := strconv.ParseInt(arg, 10, size)
	return err == nil && n > 0 && arg == strconv.FormatInt(n, 10)
}

// clonePkt: the first pkt-line of rest, its text without the newline
// ("" for a flush), and what follows it; an error where rest doesn't
// start with one, with one longer than git reads (clonePktMax) or one
// that is empty but no flush.
func clonePkt(rest string) (line, next string, err error) {
	n, err := strconv.ParseUint(rest[:min(4, len(rest))], 16, 16)
	if err != nil || len(rest) < 4 || (n > 0 && n < 4) || int(n) > len(rest) || n > clonePktMax {
		return "", "", errors.New("the request has no pkt-line where one should start")
	}
	if n == 0 {
		return "", rest[4:], nil
	}
	if line = strings.TrimSuffix(rest[4:n], "\n"); line == "" {
		return "", "", errors.New("the request has an empty line")
	}
	return line, rest[n:], nil
}

// ofBranch: the request as git is given it, of r's objects only what
// branch reaches (cloneBranchCommits): a shallow or have of anything
// else is dropped, as git drops one of an id it hasn't, and a want of
// anything else gets git's own refusal, "upload-pack: not our ref
// <id>", the same for an id that is nowhere. An error where git can't
// say.
func (req *CloneReq) ofBranch(ctx context.Context, r Repo, branch string) (body, refusal string, err error) {
	var ids []string
	for _, l := range req.lines {
		if f := strings.Fields(l); len(f) > 1 && cloneIsID(f[1]) {
			ids = append(ids, f[1])
		}
	}
	ours, err := cloneBranchCommits(ctx, r, branch, ids)
	if err != nil {
		return "", "", err
	}
	var b strings.Builder
	for _, l := range req.lines {
		f := strings.Fields(l)
		switch {
		case l == "":
			b.WriteString("0000")
			continue
		case f[0] == "want" && (len(f) < 2 || !ours[f[1]]):
			return "", "upload-pack: not our ref " + strings.Join(f[1:min(len(f), 2)], ""), nil
		case (f[0] == "shallow" || f[0] == "have") && (len(f) != 2 || !ours[f[1]]):
			continue
		}
		b.WriteString(pktLine(l + "\n"))
	}
	return b.String(), "", nil
}

// cloneIsID: whether s is an object id (40 or 64 lower-case hex digits).
func cloneIsID(s string) bool {
	return (len(s) == 40 || len(s) == 64) && strings.Trim(s, "0123456789abcdef") == ""
}

// cloneBranchCommits: of ids, those that are commits branch reaches,
// asked of git now: their types (cat-file, which peels nothing), then
// which of the commits a walk from them that stops at the branch's
// history doesn't print (rev-list).
func cloneBranchCommits(ctx context.Context, r Repo, branch string, ids []string) (map[string]bool, error) {
	ours := map[string]bool{}
	if len(ids) == 0 {
		return ours, nil
	}
	env := []string{"GIT_NO_REPLACE_OBJECTS=1"}
	call := gitrepo.Call{Timeout: cloneRefsTimeout, Input: strings.Join(ids, "\n") + "\n", Env: env}
	res := r.Run(ctx, call, "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if res.Code != 0 {
		return nil, fmt.Errorf("git cat-file failed (%d): %s", res.Code, cloneStderr(res.Stderr))
	}
	commits := []string{"^" + branch}
	for _, l := range strings.Split(res.Stdout, "\n") {
		if id, ok := strings.CutSuffix(l, " commit"); ok && cloneIsID(id) {
			commits = append(commits, id)
			ours[id] = true
		}
	}
	if len(commits) == 1 {
		return ours, nil
	}
	call = gitrepo.Call{Timeout: cloneRefsTimeout, Input: strings.Join(commits, "\n") + "\n", Env: env}
	res = r.Run(ctx, call, "rev-list", "--stdin")
	if res.Code != 0 {
		return nil, fmt.Errorf("git rev-list failed (%d): %s", res.Code, cloneStderr(res.Stderr))
	}
	for _, id := range strings.Fields(res.Stdout) {
		delete(ours, id)
	}
	return ours, nil
}

// CloneRefused writes the advertisement that refuses a clone with why,
// which git prints as "remote error: <why>": the service header, a
// flush and one pkt "ERR <why>" (why on one line).
// Open to the doors for the /git/ door, which writes it.
//
//zone:door
func CloneRefused(out io.Writer, why string) error {
	why = strings.Join(strings.Fields(why), " ")
	_, err := io.WriteString(out, pktLine("# service=git-upload-pack\n")+"0000"+pktLine("ERR "+why+"\n"))
	return err
}

// ClonePackRefused writes the answer that refuses a pack's request with
// why, which git prints as "remote error: <why>": one pkt "ERR <why>"
// (why on one line), where git reads its first line of the pack's
// answer. (CloneRefused's service header would be a protocol error
// there, and the words would be lost.)
// Open to the doors for the /git/ door, which writes it.
//
//zone:door
func ClonePackRefused(out io.Writer, why string) error {
	_, err := io.WriteString(out, pktLine("ERR "+strings.Join(strings.Fields(why), " ")+"\n"))
	return err
}

// pktLine: s as one pkt-line of git's protocol (its length in four hex
// digits, the four counted, then s).
func pktLine(s string) string { return fmt.Sprintf("%04x%s", len(s)+4, s) }

// cloneRun: the repository, key's, checked (cloneChecked), then upload-pack
// run in it with call (and extra, the advertisement's flag), its output
// copied to out behind head; with req, git is given what of it names
// the branch, and a want of anything else gets git's refusal without
// git (CloneReq.ofBranch). A write to out
// that fails stops git and is the error; so is git failing, or giving
// nothing.
func (r Repo) cloneRun(ctx context.Context, key storage.StoreKey, base string, out io.Writer, head []byte, call gitrepo.Call, req *CloneReq, extra ...string) (int64, error) {
	gd, branch, err := r.cloneChecked(ctx, key, base)
	if err != nil {
		return 0, err
	}
	if req != nil {
		body, why, err := req.ofBranch(ctx, r, branch)
		if err != nil {
			return 0, fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
		}
		call.Input = body
		if why != "" {
			n, err := io.WriteString(out, pktLine("ERR "+why))
			// The log is told the refusal, not the want: what a
			// request said is never logged.
			return int64(n), errors.Join(fmt.Errorf("clone of %q: a want the branch doesn't reach", key), err)
		}
	}
	// Last of the environment, so the server's own (GIT_PROTOCOL=
	// version=2, a GIT_NAMESPACE) doesn't count: v0 only, and no
	// namespace, whose refs the branch's hiding below wouldn't name.
	call.Env = append(call.Env, "GIT_PROTOCOL=version=0", "GIT_NAMESPACE=", "GIT_NO_REPLACE_OBJECTS=1")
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
// cloneChecked wants it on the branch). No want but an advertised tip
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

// cloneChecked: the repository, key's, found fit to be cloned: its git
// folder (<dir>/.git, absolute: upload-pack enters it from the
// repository's folder) and the branch its HEAD names. ErrCloneNotThere for
// a folder without .git; ErrCloneRefused, with the cause, where it borrows
// (OwnObjects) or HEAD names no branch with a commit (cloneBranch).
func (r Repo) cloneChecked(ctx context.Context, key storage.StoreKey, base string) (gd, branch string, err error) {
	base, err = filepath.Abs(base)
	abs, err2 := filepath.Abs(r.Dir)
	if err = errors.Join(err, err2); err != nil {
		return "", "", fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	if err := OwnObjects(base, abs); err != nil {
		if errors.Is(err, ErrCloneNotThere) {
			return "", "", err
		}
		return "", "", fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	branch, err = cloneBranch(ctx, r)
	if err != nil {
		return "", "", fmt.Errorf("%w: %q: %w", ErrCloneRefused, key, err)
	}
	return gitFolderIn(abs), branch, nil
}

// gitFolderIn: the git folder of the repository in dir.
func gitFolderIn(dir string) string { return filepath.Join(dir, ".git") }

// OwnObjects: nil where the repository in the folder dir, in the wiki's
// (base), holds its own objects and refs (cloneFolders): packed-refs and
// HEAD no link, objects, refs and reftable (a reftable repository's refs)
// and everything in them only folders and regular files (cloneOwnTree), no
// commondir (a linked worktree's), no grafts (git's walks and packs follow
// a graft's parents) and no alternates. Any error of a look but "not
// there" (a folder that can't be read) is refused like a borrowing found,
// never taken as "none"; ErrCloneNotThere where it has no git folder.
func OwnObjects(base, dir string) error {
	gd := gitFolderIn(dir)
	if err := cloneFolders(base, gd); err != nil {
		return err
	}
	for _, rel := range []string{"objects", "refs", "reftable"} {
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
	return cloneBorrows(gd)
}

// cloneBorrows: nil where no file of the git folder gd names another
// repository it borrows from; an empty list of them names none (commondir
// is no list).
func cloneBorrows(gd string) error {
	for _, rel := range []string{"commondir", "info/grafts", "objects/info/alternates", "objects/info/http-alternates"} {
		fi, err := os.Lstat(filepath.Join(gd, filepath.FromSlash(rel)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
		case err != nil:
			return err
		case rel == "commondir" || !fi.Mode().IsRegular() || fi.Size() > 0:
			return fmt.Errorf("it borrows from another repository (%s)", rel)
		}
	}
	return nil
}

// cloneOwnTree: nil where root and all below it are folders and
// regular files, or root isn't there: a link anywhere in it (a branch's
// ref or a pack of another space's) or a file of another kind is
// refused, as is any error of the walk but an entry gone while it runs
// (the upkeep packs and prunes beside a clone, which takes no lock;
// TestCloneBesideUpkeep). Names only, nothing is read but the folders,
// and no link is followed.
func cloneOwnTree(root string) error {
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		switch {
		case errors.Is(err, fs.ErrNotExist) && p != root:
			return nil // gone beside the walk (upkeep's prune or repack): nothing git can read
		case err != nil:
			return err
		case d.Type()&fs.ModeSymlink != 0:
			return fmt.Errorf("it borrows from another repository (%s is a link)", p)
		case !d.IsDir() && !d.Type().IsRegular():
			return fmt.Errorf("%s is a %s, no file of its own", p, d.Type())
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
// branch without a commit, a ref is under the branch's name (only a
// packed-refs written by hand holds one; hideRefs' "!<branch>" would
// advertise it), or git can't say. There is no default.
func cloneBranch(ctx context.Context, r Repo) (string, error) {
	call := gitrepo.Call{Timeout: cloneRefsTimeout}
	res := r.Run(ctx, call, "symbolic-ref", "-q", "HEAD")
	ref := strings.TrimSpace(res.Stdout)
	if res.Code != 0 || !strings.HasPrefix(ref, "refs/heads/") || len(ref) == len("refs/heads/") {
		return "", fmt.Errorf("its HEAD names no branch (%d %q): %s", res.Code, ref, cloneStderr(res.Stderr))
	}
	if res := r.Run(ctx, call, "rev-parse", "--verify", "-q", ref+"^{commit}"); res.Code != 0 || strings.TrimSpace(res.Stdout) == "" {
		return "", fmt.Errorf("its branch %s has no commit (%d): %s", ref, res.Code, cloneStderr(res.Stderr))
	}
	if res := r.Run(ctx, call, "for-each-ref", "--count=1", "--format=%(refname)", ref+"/"); res.Code != 0 || res.Stdout != "" {
		return "", fmt.Errorf("its branch %s has a ref under its name (%d %q): %s", ref, res.Code, strings.TrimSpace(res.Stdout), cloneStderr(res.Stderr))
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
