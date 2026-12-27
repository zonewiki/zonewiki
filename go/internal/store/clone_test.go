package store

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"zonewiki/internal/gitrepo"
	"zonewiki/internal/spacerepo"
)

// cloneSpace: a space's repository in a wiki's folder (base), to clone.
type cloneSpace struct {
	Repo
	base string
}

// refs: CloneRefs of the space.
func (s cloneSpace) refs(t *testing.T, out io.Writer) (int64, error) {
	return s.CloneRefs(t.Context(), "main", s.base, out)
}

// pack: ClonePack of the space for the request body, read first
// (CloneRequest), as the store does.
func (s cloneSpace) pack(t *testing.T, body string, out io.Writer) (int64, error) {
	req, err := CloneRequest("main", body)
	if err != nil {
		return 0, err
	}
	return s.ClonePack(t.Context(), "main", s.base, req, out)
}

// cloneRepoOf: the repositories of two spaces, main and dev, in one wiki's
// folder, each made of a page of its own (MakeSpaceRepo), main's with a
// second commit on its branch, and main's branch.
func cloneRepoOf(t *testing.T) (main, dev cloneSpace, branch string) {
	t.Helper()
	base := t.TempDir()
	made := func(key string) cloneSpace {
		dir := filepath.Join(base, key)
		if err := os.Mkdir(dir, 0o777); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.md"), []byte("# "+key+"\n"), 0o666); err != nil {
			t.Fatal(err)
		}
		if _, err := MakeSpaceRepo(dir, key, 1700000000, makeRepoRun(dir)); err != nil {
			t.Fatal(err)
		}
		return cloneSpace{Repo{spacerepo.Repo{Repo: gitrepo.Repo{Dir: dir}}}, base}
	}
	main, dev = made("main"), made("dev")
	cloneGit(t, main.Dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "second")
	return main, dev, cloneGit(t, main.Dir, "symbolic-ref", "HEAD")
}

// cloneGit: git run in dir with the test's own config left out, its
// output trimmed; the test fails where git does.
func cloneGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env = dir, cloneClientEnv()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %s: %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

// cloneClientEnv: the environment of a git the test runs, without the
// user's config, a namespace or asking for a password, and without git's
// automatic maintenance: git 2.56 starts it detached after a commit, and
// its repack in the store's repository (cloneBesideCommit's commits)
// raced TestCloneBesideUpkeep's own upkeep and clones.
func cloneClientEnv() []string {
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_NAMESPACE=") || strings.HasPrefix(kv, "GIT_CONFIG_")
	})
	return append(env, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=maintenance.auto", "GIT_CONFIG_VALUE_0=false",
		"GIT_CONFIG_KEY_1=gc.auto", "GIT_CONFIG_VALUE_1=0")
}

// cloneObjects: the ids of `git rev-list --objects` args in dir, sorted.
func cloneObjects(t *testing.T, dir string, args ...string) []string {
	t.Helper()
	var ids []string
	for _, line := range strings.Split(cloneGit(t, dir, append([]string{"rev-list", "--objects"}, args...)...), "\n") {
		if id, _, _ := strings.Cut(line, " "); id != "" {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	return ids
}

// cloneDecoys: main given what a clone must not carry: another branch, a
// tag, a note, a stash-like ref and a commit no ref reaches, each with a
// file of its own, and config that would advertise or serve them.
func cloneDecoys(t *testing.T, main cloneSpace) {
	t.Helper()
	d := main.Dir
	mk := func(name string) string {
		blob := cloneGitIn(t, d, name+"\n", "hash-object", "-w", "--stdin")
		tree := cloneGitIn(t, d, "100644 blob "+blob+"\t"+name+".md\n", "mktree")
		return cloneGit(t, d, "-c", "user.name=t", "-c", "user.email=t@t", "commit-tree", tree, "-m", name)
	}
	cloneGit(t, d, "update-ref", "refs/heads/other", mk("other"))
	cloneGit(t, d, "update-ref", "refs/tags/secret", mk("tagged"))
	cloneGit(t, d, "update-ref", "refs/notes/commits", mk("note"))
	cloneGit(t, d, "update-ref", "refs/stash", mk("stash"))
	mk("unreachable")
	for _, kv := range [][2]string{
		{"uploadpack.allowAnySHA1InWant", "true"}, {"uploadpack.allowReachableSHA1InWant", "true"},
		{"uploadpack.allowTipSHA1InWant", "true"}, {"uploadpack.allowFilter", "true"},
		{"uploadpack.hideRefs", "!refs/tags/"}, {"transfer.hideRefs", "!refs/heads/other"},
	} {
		cloneGit(t, d, "config", "--add", kv[0], kv[1])
	}
}

// cloneGitIn: cloneGit with in on git's stdin.
func cloneGitIn(t *testing.T, dir, in string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir, cmd.Env, cmd.Stdin = dir, cloneClientEnv(), strings.NewReader(in)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return strings.TrimSpace(string(out))
}

// cloneFetch: what ClonePack gives for a v0 want of tip with no haves
// (no side-band, so the pack follows git's NAK bare), its objects
// indexed by git in a repository of their own: their ids, sorted. The
// HTTP around it is the door's, whose test clones with git itself.
func cloneFetch(t *testing.T, main cloneSpace, tip string) []string {
	t.Helper()
	var out bytes.Buffer
	body := pktLine("want "+tip+" ofs-delta\n") + "0000" + pktLine("done\n")
	if _, err := main.pack(t, body, &out); err != nil {
		t.Fatal(err)
	}
	pack, ok := strings.CutPrefix(out.String(), "0008NAK\n")
	if !ok {
		t.Fatalf("ClonePack answered %q, want NAK and a pack", out.String()[:min(out.Len(), 200)])
	}
	to := t.TempDir()
	cloneGit(t, to, "init", "-q")
	cloneGitIn(t, to, pack, "index-pack", "--stdin")
	ids := strings.Fields(cloneGit(t, to, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)"))
	slices.Sort(ids)
	return ids
}

// The pack holds exactly the objects main's branch reaches, though main
// holds another branch, a tag, a note, a stash and an unreachable commit
// and its config would serve them; after a new commit, the new tip's.
func TestCloneEqualsBranch(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	cloneDecoys(t, main)
	for range 2 {
		tip := cloneGit(t, main.Dir, "rev-parse", branch)
		if got, want := cloneFetch(t, main, tip), cloneObjects(t, main.Dir, branch); !slices.Equal(got, want) {
			t.Errorf("the pack's objects\n%v\nwant the branch's\n%v", got, want)
		}
		cloneGit(t, main.Dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "next")
	}
}

// cloneRefNames: the refs a v0 advertisement (CloneRefs' answer) names,
// after its service header.
func cloneRefNames(t *testing.T, adv string) []string {
	t.Helper()
	head := "001e# service=git-upload-pack\n0000"
	rest, ok := strings.CutPrefix(adv, head)
	if !ok {
		t.Fatalf("advertisement %q: no service header", adv)
	}
	var names []string
	for _, pkt := range strings.Split(rest, "\n") {
		if len(pkt) < 4+41 {
			continue
		}
		name, _, _ := strings.Cut(pkt[4+41:], "\x00")
		names = append(names, name)
	}
	return names
}

// The advertisement names HEAD and main's branch and nothing else, the
// repository's own hideRefs and allow settings losing to the clone's.
func TestCloneRefsAdvertisesOneBranch(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	cloneDecoys(t, main)
	var out bytes.Buffer
	n, err := main.refs(t, &out)
	if err != nil || n != int64(out.Len()) {
		t.Fatalf("CloneRefs: %d, %v (wrote %d)", n, err, out.Len())
	}
	if got := cloneRefNames(t, out.String()); !slices.Equal(got, []string{"HEAD", branch}) {
		t.Errorf("advertised %q, want HEAD and %s\n%q", got, branch, out.String())
	}
	if !strings.Contains(out.String(), "symref=HEAD:"+branch) || strings.Contains(out.String(), "allow-tip-sha1-in-want") || strings.Contains(out.String(), "filter") {
		t.Errorf("capabilities:\n%q", out.String())
	}
}

// What the server was started with in its environment loses to the
// clone's own (in a run of this test's binary of its own, given
// GIT_PROTOCOL=version=2, GIT_NAMESPACE=elsewhere and
// GIT_NO_LAZY_FETCH=0): the advertisement is v0, names HEAD and the
// branch (not the namespace's, which has none), and a pack of a partial
// clone fetches no missing object from its promisor. The same git
// without the clone's environment speaks v2 and advertises no HEAD, so
// the run shows what it means to.
func TestCloneServerEnvLoses(t *testing.T) {
	t.Parallel()
	if os.Getenv("ZONE_CLONE_SERVER_ENV") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCloneServerEnvLoses$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "ZONE_CLONE_SERVER_ENV=1", "GIT_PROTOCOL=version=2", "GIT_NAMESPACE=elsewhere", "GIT_NO_LAZY_FETCH=0")
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") {
			t.Skip(string(out))
		}
		if err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("the run with the server's environment: %v\n%s", err, out)
		}
		return
	}
	main, _, branch := cloneRepoOf(t)
	if plain := cloneGit(t, main.Dir, "upload-pack", "--stateless-rpc", "--http-backend-info-refs", "."); !strings.Contains(plain, "version 2") {
		t.Fatalf("git without the clone's settings speaks %q, want v2", plain)
	}
	plain := exec.Command("git", "upload-pack", "--stateless-rpc", "--http-backend-info-refs", ".")
	plain.Dir, plain.Env = main.Dir, append(cloneClientEnv(), "GIT_PROTOCOL=version=0", "GIT_NAMESPACE=elsewhere")
	if out, err := plain.Output(); err != nil || strings.Contains(string(out), " HEAD\x00") {
		t.Fatalf("git in the namespace advertises %q (%v), want no HEAD", out, err)
	}
	var out bytes.Buffer
	if _, err := main.refs(t, &out); err != nil {
		t.Fatal(err)
	}
	if got := cloneRefNames(t, out.String()); strings.Contains(out.String(), "version 2") || !slices.Equal(got, []string{"HEAD", branch}) {
		t.Errorf("advertisement %q, want v0 with HEAD and %s", out.String(), branch)
	}
	blob := cloneMakePartial(t, main)
	tip := cloneGit(t, main.Dir, "rev-parse", "HEAD")
	if _, err := main.pack(t, pktLine("want "+tip+" ofs-delta\n")+"0000"+pktLine("done\n"), io.Discard); err == nil {
		t.Error("ClonePack of a commit whose blob is missing succeeded")
	}
	missing := exec.Command("git", "cat-file", "-e", blob)
	missing.Dir, missing.Env = main.Dir, append(cloneClientEnv(), "GIT_NO_LAZY_FETCH=1")
	if missing.Run() == nil {
		t.Errorf("the missing blob %s was fetched from the promisor", blob)
	}
}

// cloneMakePartial: main made a partial clone whose promisor (a copy of
// it) holds the blob of its index.md, which main no longer has; the
// blob's id.
func cloneMakePartial(t *testing.T, main cloneSpace) string {
	t.Helper()
	promisor := filepath.Join(t.TempDir(), "p.git")
	cloneGit(t, t.TempDir(), "clone", "-q", "--bare", main.Dir, promisor)
	cloneGit(t, promisor, "config", "uploadpack.allowFilter", "true")
	cloneGit(t, promisor, "config", "uploadpack.allowAnySHA1InWant", "true")
	blob := cloneGit(t, main.Dir, "rev-parse", "HEAD:index.md")
	if err := os.Remove(filepath.Join(main.Dir, ".git", "objects", blob[:2], blob[2:])); err != nil {
		t.Fatalf("the blob isn't loose: %v", err)
	}
	for _, kv := range [][2]string{{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"},
		{"remote.origin.url", "file://" + promisor}, {"remote.origin.promisor", "true"}} {
		cloneGit(t, main.Dir, "config", kv[0], kv[1])
	}
	return blob
}

// upload-pack serves the git folder it is named, not the one GIT_DIR
// names (every call is given its Dir's): so cloneRun names it, and a
// git that would serve GIT_DIR's would show here.
func TestCloneServesTheNamedFolder(t *testing.T) {
	t.Parallel()
	main, dev, _ := cloneRepoOf(t)
	cmd := exec.Command("git", "upload-pack", "--strict", "--stateless-rpc", "--http-backend-info-refs", filepath.Join(main.Dir, ".git"))
	cmd.Dir = dev.Dir
	cmd.Env = append(cloneClientEnv(), "GIT_PROTOCOL=version=0", "GIT_DIR="+filepath.Join(dev.Dir, ".git"), "GIT_WORK_TREE="+dev.Dir)
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if mainHead, devHead := cloneGit(t, main.Dir, "rev-parse", "HEAD"), cloneGit(t, dev.Dir, "rev-parse", "HEAD"); !strings.Contains(string(out), mainHead) || strings.Contains(string(out), devHead) {
		t.Errorf("advertised %q, want main's HEAD %s, not dev's %s", out, mainHead, devHead)
	}
}

// cloneSpaceRefused: both operations of the space refused with want,
// nothing written by either.
func cloneSpaceRefused(t *testing.T, s cloneSpace, want error) {
	t.Helper()
	var out bytes.Buffer
	if n, err := s.refs(t, &out); !errors.Is(err, want) || n != 0 || out.Len() != 0 {
		t.Errorf("CloneRefs: %d, %v, wrote %q; want %v and nothing", n, err, out.String(), want)
	}
	if n, err := s.pack(t, "0000", &out); !errors.Is(err, want) || n != 0 || out.Len() != 0 {
		t.Errorf("ClonePack: %d, %v, wrote %q; want %v and nothing", n, err, out.String(), want)
	}
}

// A HEAD that names no branch with a commit is refused, never read as
// a default branch: detached, a ref outside refs/heads/, an unborn
// branch, one git can't read.
func TestCloneRefusesHeadNotABranch(t *testing.T) {
	t.Parallel()
	for name, head := range map[string]func(main cloneSpace) string{
		"detached":    func(m cloneSpace) string { return cloneGit(t, m.Dir, "rev-parse", "HEAD") + "\n" },
		"a tag":       func(cloneSpace) string { return "ref: refs/tags/v1\n" },
		"refs/heads/": func(cloneSpace) string { return "ref: refs/heads/\n" },
		"unborn":      func(cloneSpace) string { return "ref: refs/heads/none\n" },
		"unreadable":  func(cloneSpace) string { return "garbage\n" },
		"a loop":      func(cloneSpace) string { return "ref: HEAD\n" },
	} {
		t.Run(name, func(t *testing.T) {
			main, _, _ := cloneRepoOf(t)
			if name == "a tag" {
				cloneGit(t, main.Dir, "tag", "v1")
			}
			if err := os.WriteFile(filepath.Join(main.Dir, ".git", "HEAD"), []byte(head(main)), 0o666); err != nil {
				t.Fatal(err)
			}
			cloneSpaceRefused(t, main, ErrCloneRefused)
		})
	}
}

// A ref under the branch's name (refs/heads/<branch>/x, which only a
// packed-refs written by hand can hold beside the branch) is refused:
// hideRefs' "!<branch>" would advertise it, and its commit with it.
func TestCloneRefusesRefUnderBranch(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	hidden := cloneHostileCommit(t, d, "hidden")
	cloneGit(t, d, "pack-refs", "--all")
	f, err := os.OpenFile(filepath.Join(d, ".git/packed-refs"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString(hidden + " " + branch + "/x\n")
	if err = errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	if got := cloneGit(t, d, "for-each-ref", "--format=%(refname)", branch+"/"); got != branch+"/x" {
		t.Fatalf("git reads the refs under %s as %q", branch, got)
	}
	cloneSpaceRefused(t, main, ErrCloneRefused)
}

// A repository that takes objects or refs from another one is refused:
// alternates, http-alternates, a commondir, a .git that is a gitfile or
// a link, and one whose objects/info can't be looked in.
func TestCloneRefusesBorrowedObjects(t *testing.T) {
	t.Parallel()
	put := func(t *testing.T, p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o666); err != nil {
			t.Fatal(err)
		}
	}
	for name, borrow := range map[string]func(t *testing.T, gd, devGD string){
		"alternates": func(t *testing.T, gd, devGD string) {
			put(t, filepath.Join(gd, "objects/info/alternates"), devGD+"/objects\n")
		},
		"http-alternates": func(t *testing.T, gd, _ string) {
			put(t, filepath.Join(gd, "objects/info/http-alternates"), "http://x/\n")
		},
		"commondir": func(t *testing.T, gd, devGD string) { put(t, filepath.Join(gd, "commondir"), devGD+"\n") },
		"grafts": func(t *testing.T, gd, devGD string) {
			// A graft gives the branch's tip another space's commit as a
			// parent; git's walks and its pack follow it.
			if err := os.MkdirAll(filepath.Join(gd, "info"), 0o777); err != nil {
				t.Fatal(err)
			}
			tip := cloneGit(t, filepath.Dir(gd), "rev-parse", "HEAD")
			put(t, filepath.Join(gd, "info/grafts"), tip+" "+cloneGit(t, filepath.Dir(devGD), "rev-parse", "HEAD")+"\n")
		},
		"a gitfile": func(t *testing.T, gd, devGD string) {
			if err := os.RemoveAll(gd); err != nil {
				t.Fatal(err)
			}
			put(t, gd, "gitdir: "+devGD+"\n")
		},
		"a link": func(t *testing.T, gd, devGD string) {
			if err := os.RemoveAll(gd); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(devGD, gd); err != nil {
				t.Fatal(err)
			}
		},
		"unreadable alternates": func(t *testing.T, gd, devGD string) {
			put(t, filepath.Join(gd, "objects/info/alternates"), devGD+"/objects\n")
			if err := os.Chmod(filepath.Join(gd, "objects/info/alternates"), 0); err != nil {
				t.Fatal(err)
			}
		},
		"objects a link":      func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "objects") },
		"objects/pack a link": func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "objects/pack") },
		"objects/info a link": func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "objects/info") },
		"refs a link":         func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "refs") },
		"reftable a link":     func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "reftable") },
		"packed-refs a link":  func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "packed-refs") },
		"HEAD a link":         func(t *testing.T, gd, devGD string) { cloneLinkTo(t, gd, devGD, "HEAD") },
		"a branch's ref a link": func(t *testing.T, gd, devGD string) {
			// The linked file holds a commit main has, so only the walk
			// can find the borrowing, not cloneBranch.
			ref := cloneGit(t, filepath.Dir(gd), "symbolic-ref", "HEAD")
			to := filepath.Join(devGD, filepath.FromSlash(ref))
			if err := os.MkdirAll(filepath.Dir(to), 0o777); err != nil {
				t.Fatal(err)
			}
			put(t, to, cloneGit(t, filepath.Dir(gd), "rev-parse", "HEAD")+"\n")
			cloneLinkTo(t, gd, devGD, ref)
		},
		"a pack a link": func(t *testing.T, gd, devGD string) {
			cloneGit(t, filepath.Dir(devGD), "repack", "-a", "-d", "-q")
			packs, err := filepath.Glob(filepath.Join(devGD, "objects/pack/pack-*"))
			if err != nil || len(packs) == 0 {
				t.Fatalf("no pack in %s: %v", devGD, err)
			}
			for _, p := range packs {
				cloneLinkTo(t, gd, devGD, "objects/pack/"+filepath.Base(p))
			}
		},
		"the space's folder a link": func(t *testing.T, gd, devGD string) {
			cloneLinkTo(t, filepath.Dir(gd), filepath.Dir(devGD), "")
		},
		"objects/info unreadable": func(t *testing.T, gd, _ string) {
			info := filepath.Join(gd, "objects/info")
			if err := os.Chmod(info, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(info, 0o755) })
			if _, err := os.Lstat(filepath.Join(info, "alternates")); errors.Is(err, os.ErrNotExist) {
				// root looks into a folder without permissions: a look
				// that fails otherwise (objects/info no folder, so
				// alternates' Lstat says ENOTDIR) is refused the same.
				if err := os.RemoveAll(info); err != nil {
					t.Fatal(err)
				}
				put(t, info, "no folder\n")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			main, dev, _ := cloneRepoOf(t)
			if err := os.MkdirAll(filepath.Join(main.Dir, ".git/objects/info"), 0o777); err != nil {
				t.Fatal(err)
			}
			borrow(t, filepath.Join(main.Dir, ".git"), filepath.Join(dev.Dir, ".git"))
			cloneSpaceRefused(t, main, ErrCloneRefused)
		})
	}
}

// An empty objects/info/alternates borrows nothing; one with a line does,
// and so does an empty link to one.
func TestAnEmptyAlternatesBorrowsNothing(t *testing.T) {
	t.Parallel()
	_, dev, _ := cloneRepoOf(t)
	gd := filepath.Join(dev.Dir, ".git")
	at := filepath.Join(gd, "objects", "info", "alternates")
	if err := os.MkdirAll(filepath.Dir(at), 0o700); err != nil {
		t.Fatal(err)
	}
	for text, want := range map[string]bool{"": true, "/elsewhere\n": false} {
		if err := os.WriteFile(at, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := OwnObjects(dev.base, dev.Dir); (err == nil) != want {
			t.Errorf("%q: %v", text, err)
		}
	}
	if err := os.WriteFile(at, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	http := filepath.Join(filepath.Dir(at), "http-alternates")
	if err := os.WriteFile(http, []byte("https://elsewhere/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := OwnObjects(dev.base, dev.Dir); err == nil {
		t.Error("beside an empty one, http-alternates isn't looked at")
	}
	if err := os.Remove(http); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(at); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(os.DevNull, at); err != nil {
		t.Fatal(err)
	}
	if err := OwnObjects(dev.base, dev.Dir); err == nil {
		t.Error("a link passes")
	}
}

// A folder without a git folder is not there to clone; one that isn't in
// the wiki's folder, or is that folder, is refused.
func TestCloneRefusesFolderNotASpaces(t *testing.T) {
	t.Parallel()
	main, dev, _ := cloneRepoOf(t)
	outside := main
	outside.base = dev.Dir
	cloneSpaceRefused(t, outside, ErrCloneRefused)
	top := main
	top.base = main.Dir
	cloneSpaceRefused(t, top, ErrCloneRefused)
	if err := os.RemoveAll(filepath.Join(main.Dir, ".git")); err != nil {
		t.Fatal(err)
	}
	cloneSpaceRefused(t, main, ErrCloneNotThere)
}

// cloneLinkTo: rel in gd replaced by a link to rel in other's (made
// there where it isn't, as packed-refs may not be).
func cloneLinkTo(t *testing.T, gd, other, rel string) {
	t.Helper()
	from, to := filepath.Join(gd, filepath.FromSlash(rel)), filepath.Join(other, filepath.FromSlash(rel))
	if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(to, nil, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.RemoveAll(from); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, from); err != nil {
		t.Fatal(err)
	}
}

// The refusal is the service header, a flush and one ERR pkt, byte for
// byte, why on one line. (That git prints it as its remote error is the
// door's test, which clones with git over HTTP.)
func TestCloneRefusedPkt(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := CloneRefused(&out, "this space's\nhistory can't be cloned now"); err != nil {
		t.Fatal(err)
	}
	if want := "001e# service=git-upload-pack\n0000" + "0031ERR this space's history can't be cloned now\n"; out.String() != want {
		t.Errorf("CloneRefused wrote %q, want %q", out.String(), want)
	}
}

// The refusal of a pack's request is one ERR pkt alone, as the answer's
// first line, which git prints as its remote error; why on one line.
func TestClonePackRefusedPkt(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	if err := ClonePackRefused(&out, "this space is\nended"); err != nil {
		t.Fatal(err)
	}
	if want := "001cERR this space is ended\n"; out.String() != want {
		t.Errorf("ClonePackRefused wrote %q, want %q", out.String(), want)
	}
}

// A request asking what isn't served (deepen-not, any other kind, no
// pkt-line) is ErrCloneNotServed, not a repository that can't be served,
// with nothing written; and none of its errors, which go to the log,
// quotes what the request said beside the kinds git's protocol knows:
// a made-up kind, a want of a made-up id, bytes that are no pkt-line.
func TestCloneNotServedQuotesNoRequest(t *testing.T) {
	t.Parallel()
	main, _, _ := cloneRepoOf(t)
	tip := cloneGit(t, main.Dir, "rev-parse", "HEAD")
	var out bytes.Buffer
	n, err := main.pack(t, pktLine("want "+tip+"\n")+pktLine("deepen-not refs/heads/x\n")+"0000", &out)
	if !errors.Is(err, ErrCloneNotServed) || errors.Is(err, ErrCloneRefused) || n != 0 || out.Len() != 0 || !strings.Contains(err.Error(), `"deepen-not"`) {
		t.Errorf("deepen-not: %d %q %v", n, out.String(), err)
	}
	for _, body := range []string{
		pktLine("want "+tip+"\n") + pktLine("secret-word x\n") + "0000",
		pktLine("want secret-word\n") + "0000" + pktLine("done\n"),
		"secret-word",
	} {
		out.Reset()
		_, err := main.pack(t, body, &out)
		if err == nil || strings.Contains(err.Error(), "secr") || strings.Contains(err.Error(), "word") {
			t.Errorf("%q: %v", body, err)
		}
	}
}

// A deepen or deepen-since whose argument isn't a number as git takes
// it is refused before git runs (git would echo it in its stderr, and
// that goes to the log), naming the kind, never the argument; one git
// takes is passed on.
func TestCloneDeepenArgs(t *testing.T) {
	t.Parallel()
	id := strings.Repeat("a", 40)
	for _, l := range []string{"deepen 1", "deepen 2147483647", "deepen-since 1", "deepen-since 1700000000"} {
		if _, err := cloneRequest(pktLine("want "+id+"\n") + pktLine(l+"\n") + "0000"); err != nil {
			t.Errorf("%q: %v", l, err)
		}
	}
	for _, l := range []string{"deepen", "deepen ", "deepen 0", "deepen -1", "deepen +1", "deepen 01", "deepen 0x10",
		"deepen 2147483648", "deepen 1 secret-word", "deepen secret-word", "deepen-since 0", "deepen-since -5",
		"deepen-since 99999999999999999999", "deepen-since 1 secret-word", "deepen-since secret-word"} {
		_, err := cloneRequest(pktLine("want "+id+"\n") + pktLine(l+"\n") + "0000")
		if err == nil || strings.Contains(err.Error(), "secr") || strings.Contains(err.Error(), "word") ||
			!strings.Contains(err.Error(), `"deepen`) {
			t.Errorf("%q: %v", l, err)
		}
	}
	main, _, _ := cloneRepoOf(t)
	tip := cloneGit(t, main.Dir, "rev-parse", "HEAD")
	var out bytes.Buffer
	n, err := main.pack(t, pktLine("want "+tip+"\n")+pktLine("deepen 1 clone of \"x\", done\n")+"0000", &out)
	if !errors.Is(err, ErrCloneNotServed) || n != 0 || out.Len() != 0 || strings.Contains(err.Error(), "clone of") {
		t.Errorf("crafted deepen: %d %q %v", n, out.String(), err)
	}
}

// cloneFailingWriter: a writer that takes ok bytes, then fails.
type cloneFailingWriter struct{ ok int }

var errCloneGone = errors.New("the client is gone")

func (w *cloneFailingWriter) Write(p []byte) (int, error) {
	if len(p) > w.ok {
		n := w.ok
		w.ok = 0
		return n, errCloneGone
	}
	w.ok -= len(p)
	return len(p), nil
}

// A write that fails (the client gone) is the error, with the bytes
// that went out, and stops git: a pack of 64 blobs of a MiB whose first
// write fails ends in a fraction of the time the pack takes whole,
// where git left to drain into nothing would take as long.
func TestCloneStopsOnWriteError(t *testing.T) {
	main, _, _ := cloneRepoOf(t)
	for _, ok := range []int{0, 10, 40} {
		n, err := main.refs(t, &cloneFailingWriter{ok: ok})
		if !errors.Is(err, errCloneGone) || n != int64(ok) {
			t.Errorf("after %d bytes: %d, %v; want the write's error", ok, n, err)
		}
	}
	for f := range 64 {
		blob := make([]byte, 1<<20)
		for i := range blob {
			blob[i] = byte((i+f)*2654435761>>13 ^ i>>7)
		}
		if err := os.WriteFile(filepath.Join(main.Dir, fmt.Sprintf("big%d.bin", f)), blob, 0o666); err != nil {
			t.Fatal(err)
		}
	}
	cloneGit(t, main.Dir, "add", ".")
	cloneGit(t, main.Dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "big")
	cloneGit(t, main.Dir, "config", "pack.window", "0") // no delta search before the first byte
	want := pktLine("want "+cloneGit(t, main.Dir, "rev-parse", "HEAD")+" ofs-delta\n") + "0000" + pktLine("done\n")
	start := time.Now()
	if _, err := main.pack(t, want, io.Discard); err != nil {
		t.Fatal(err)
	}
	whole := time.Since(start)
	if whole < 300*time.Millisecond {
		t.Skipf("the whole pack took %v: too fast to tell a stopped git from a drained one", whole)
	}
	start = time.Now()
	if _, err := main.pack(t, want, &cloneFailingWriter{ok: 8}); !errors.Is(err, errCloneGone) {
		t.Fatalf("ClonePack: %v, want the write's error", err)
	}
	stopped := time.Since(start)
	t.Logf("whole pack %v, stopped after a failed write %v", whole, stopped)
	if stopped > whole/3 {
		t.Errorf("a pack whose write failed took %v, the whole pack %v: git wasn't stopped", stopped, whole)
	}
}

// A request's include-tag is dropped wherever it stands among the
// capabilities, and a body that is no v0 request up to its flush, or
// asks what isn't served (a deepen-not, a filter, a line out of its
// place), is an error, never passed on as it is.
func TestCloneRequest(t *testing.T) {
	t.Parallel()
	id := strings.Repeat("a", 40)
	for body, want := range map[string][]string{
		pktLine("want "+id+" include-tag\n") + "0000":                                          {"want " + id, ""},
		pktLine("want "+id+" ofs-delta include-tag agent=x\n") + "0000":                        {"want " + id + " ofs-delta agent=x", ""},
		pktLine("want "+id+"\n") + pktLine("deepen 1") + "0000" + pktLine("done\n"):            {"want " + id, "deepen 1", "", "done"},
		pktLine("want "+id+" include-tag=1 thin-pack x=include-tag allow-any-sha1\n") + "0000": {"want " + id + " thin-pack", ""},
	} {
		req, err := cloneRequest(body)
		if err != nil || !slices.Equal(req.lines, want) {
			t.Errorf("cloneRequest(%q) = %v, %v; want %q", body, req, err, want)
		}
	}
	for _, body := range []string{"", "00", "0005\n0000", pktLine("want " + id + "\n"), "zzzz", "0003", "0010want",
		pktLine("want "+id+"\n") + pktLine("deepen-not refs/heads/x\n") + "0000",
		pktLine("want "+id+"\n") + pktLine("filter blob:none\n") + "0000",
		pktLine("want "+id+"\n") + "0000" + pktLine("want "+id+"\n"),
		pktLine("have "+id+"\n") + "0000",
		// Longer than git reads (65520 bytes): written again with its
		// newline, one of 65535 would take a length of five digits.
		pktLine("want "+id+" "+strings.Repeat("x", 65535-50)) + "0000",
		pktLine("want "+id+" "+strings.Repeat("x", 65521-50)+"\n") + "0000",
	} {
		if req, err := cloneRequest(body); err == nil {
			t.Errorf("cloneRequest(%q) = %v and no error", body, req)
		}
	}
}

// Of all the repository holds beside the branch nothing leaves, nor
// whether it is there: a want of a hidden or unreachable commit's tree
// or blob (or of the branch's own blob) is refused as one not ours; a
// have, a shallow of a hidden object and a deepen-not of a hidden
// branch are answered as those of one that is nowhere.
func TestCloneServesOnlyTheBranch(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	hidden := cloneHostileCommit(t, d, "hidden")
	cloneGit(t, d, "update-ref", "refs/heads/hidden", hidden)
	unreachable := cloneHostileCommit(t, d, "unreachable", branch)
	tip := cloneGit(t, d, "rev-parse", branch)
	for _, id := range []string{
		cloneGit(t, d, "rev-parse", hidden+"^{tree}"), cloneGit(t, d, "rev-parse", hidden+":hidden.md"),
		cloneGit(t, d, "rev-parse", unreachable+"^{tree}"), cloneGit(t, d, "rev-parse", unreachable+":unreachable.md"),
		cloneGit(t, d, "rev-parse", tip+"^{tree}"),
	} {
		out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
		cloneHostileRefused(t, out, err, id)
	}
	nowhere := strings.Repeat("1234567890", 4)
	answer := func(body string) string {
		out, err := cloneHostilePack(t, main, body)
		return fmt.Sprintf("%q %v", out, err != nil)
	}
	for name, body := range map[string]func(id string) string{
		"have": func(id string) string {
			return pktLine("want "+tip+" multi_ack_detailed no-done\n") + "0000" + pktLine("have "+id+"\n") + "0000"
		},
		"shallow": func(id string) string { return cloneHostileWant(tip, "ofs-delta shallow", "shallow "+id) },
		"deepen-not": func(id string) string {
			ref := "refs/heads/hidden"
			if id == nowhere {
				ref = "refs/heads/none"
			}
			return cloneHostileWant(tip, "ofs-delta shallow deepen-not", "deepen-not "+ref)
		},
	} {
		want := answer(body(nowhere))
		for _, id := range []string{hidden, cloneGit(t, d, "rev-parse", hidden+":hidden.md"), unreachable} {
			if got := answer(body(id)); got != want {
				t.Errorf("%s %s: answered %.300s\nwhere one that is nowhere gets %.300s", name, id, got, want)
			}
		}
	}
}
