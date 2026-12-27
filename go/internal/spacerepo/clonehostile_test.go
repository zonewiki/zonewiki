package spacerepo

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
)

// The hostile clone tests (design-9 sections 4 and 9): what a client
// asks raw, in pkt-lines the real git client refuses to send, and what
// leaves the repository for it.

// cloneHostileWant: a v0 request body of a want of id, with caps on
// its line, then lines (each a pkt), a flush and done.
func cloneHostileWant(id, caps string, lines ...string) string {
	body := pktLine("want " + id + " " + caps + "\n")
	for _, l := range lines {
		body += pktLine(l + "\n")
	}
	return body + "0000" + pktLine("done\n")
}

// cloneHostilePack: ClonePack's answer to body and its error, the byte
// count it gave checked against what it wrote.
func cloneHostilePack(t *testing.T, main cloneSpace, body string) (string, error) {
	t.Helper()
	var out bytes.Buffer
	n, err := main.pack(t, body, &out)
	if n != int64(out.Len()) {
		t.Errorf("ClonePack gave %d bytes, wrote %d", n, out.Len())
	}
	return out.String(), err
}

// cloneHostileRefused: the answer out, err is git's refusal of the want
// of id and nothing else: an error, and one ERR pkt naming id.
func cloneHostileRefused(t *testing.T, out string, err error, id string) {
	t.Helper()
	if want := pktLine("ERR upload-pack: not our ref " + id); err == nil || out != want {
		t.Errorf("want of %s answered %q, %v; want %q and an error", id, out[:min(len(out), 200)], err, want)
	}
}

// cloneHostileObjects: the objects of the pack in an answer (after its
// shallow lines and NAK), indexed by git in a repository of their own,
// sorted; with tips, git must find each one's history whole there.
func cloneHostileObjects(t *testing.T, out string, tips ...string) []string {
	t.Helper()
	_, pack, ok := strings.Cut(out, "0008NAK\n")
	if !ok || !strings.HasPrefix(pack, "PACK") {
		t.Fatalf("answer %q, want NAK and a pack", out[:min(len(out), 200)])
	}
	to := t.TempDir()
	cloneGit(t, to, "init", "-q")
	cloneGitIn(t, to, pack, "index-pack", "--stdin")
	for _, tip := range tips {
		cloneGit(t, to, "rev-list", "--objects", tip)
	}
	ids := strings.Fields(cloneGit(t, to, "cat-file", "--batch-all-objects", "--batch-check=%(objectname)"))
	slices.Sort(ids)
	return ids
}

// cloneHostileExtra: the objects of got not in want, each with its type
// and first line as git in dir shows them (replace refs not followed).
func cloneHostileExtra(t *testing.T, dir string, got, want []string) string {
	t.Helper()
	var extra []string
	for _, id := range got {
		if !slices.Contains(want, id) {
			first, _, _ := strings.Cut(cloneGit(t, dir, "--no-replace-objects", "cat-file", "-p", id), "\n")
			extra = append(extra, cloneGit(t, dir, "cat-file", "-t", id)+" "+id+" "+first)
		}
	}
	return strings.Join(extra, "; ")
}

// cloneHostileCommit: a commit of a file name of its own on parents (none:
// a root), made with plumbing and reached by no ref.
func cloneHostileCommit(t *testing.T, dir, name string, parents ...string) string {
	t.Helper()
	blob := cloneGitIn(t, dir, name+" secret\n", "hash-object", "-w", "--stdin")
	tree := cloneGitIn(t, dir, "100644 blob "+blob+"\t"+name+".md\n", "mktree")
	args := []string{"-c", "user.name=t", "-c", "user.email=t@t", "commit-tree", tree, "-m", name}
	for _, p := range parents {
		args = append(args, "-p", p)
	}
	return cloneGit(t, dir, args...)
}

// Every other ref is hidden: another branch, a lightweight tag, a
// stash, notes, a replace ref of the tip, a remote's ref (include-tag
// asked; an annotated tag: TestCloneHidesAnnotatedTag). None is advertised,
// a want of each one's tip is refused, and the pack of the tip holds
// the branch's objects, the original tip's, nothing more.
func TestCloneHidesOtherRefs(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	want := cloneObjects(t, d, branch)
	git := func(args ...string) {
		cloneGit(t, d, append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	}
	git("update-ref", "refs/heads/other", cloneHostileCommit(t, d, "other"))
	git("update-ref", "refs/tags/light", cloneHostileCommit(t, d, "light"))
	git("update-ref", "refs/stash", cloneHostileCommit(t, d, "stash", tip))
	git("notes", "add", "-m", "a note", tip)
	behind := cloneHostileCommit(t, d, "behind")
	git("replace", tip, cloneHostileCommit(t, d, "replacement", behind))
	git("update-ref", "refs/remotes/origin/main", cloneHostileCommit(t, d, "remote"))
	var adv bytes.Buffer
	if _, err := main.refs(t, &adv); err != nil {
		t.Fatal(err)
	}
	if got := cloneRefNames(t, adv.String()); !slices.Equal(got, []string{"HEAD", branch}) {
		t.Errorf("advertised %q, want HEAD and %s", got, branch)
	}
	out, err := cloneHostilePack(t, main, cloneHostileWant(tip, "ofs-delta include-tag"))
	if err != nil {
		t.Fatal(err)
	}
	if got := cloneHostileObjects(t, out, tip); !slices.Equal(got, want) {
		t.Errorf("the pack holds more than the branch: %s", cloneHostileExtra(t, d, got, want))
	}
	// What the replacement alone reaches is no history of the branch's.
	have := pktLine("want "+tip+" ofs-delta multi_ack_detailed\n") + "0000" + pktLine("have "+behind+"\n") + pktLine("done\n")
	if out, err := cloneHostilePack(t, main, have); err != nil || strings.Contains(out, "ACK "+behind) {
		t.Errorf("have of the replacement's parent %s: %q, %v; want no ACK", behind, out[:min(len(out), 200)], err)
	}
	for _, ref := range []string{"refs/heads/other", "refs/tags/light", "refs/stash", "refs/notes/commits", "refs/replace/" + tip, "refs/remotes/origin/main"} {
		t.Run(ref, func(t *testing.T) {
			id := cloneGit(t, d, "rev-parse", ref)
			out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
			cloneHostileRefused(t, out, err, id)
		})
	}
}

// A hidden annotated tag that points into the branch is sent neither
// along (include-tag) nor to a raw want of its id: its name, message
// and tagger are no part of the branch.
func TestCloneHidesAnnotatedTag(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	want := cloneObjects(t, d, branch)
	cloneGit(t, d, "-c", "user.name=t", "-c", "user.email=t@t", "tag", "-a", "-m", "a secret word", "annotated", tip)
	// git takes include-tag with a value too (include-tag=x), and
	// wherever it stands among the capabilities.
	for _, caps := range []string{"ofs-delta include-tag", "ofs-delta include-tag=1", "include-tag= ofs-delta"} {
		out, err := cloneHostilePack(t, main, cloneHostileWant(tip, caps))
		if err != nil {
			t.Fatal(err)
		}
		if got := cloneHostileObjects(t, out, tip); !slices.Equal(got, want) {
			t.Errorf("%q: the pack holds more than the branch: %s", caps, cloneHostileExtra(t, d, got, want))
		}
	}
	id := cloneGit(t, d, "rev-parse", "refs/tags/annotated")
	out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
	cloneHostileRefused(t, out, err, id)
}

// What no ref reaches is in no pack and no want: a commit undone (the
// branch set back, only its reflog reaches it), a commit in a pack no
// ref and no reflog reaches, and the same once a join made them one
// pack with the branch (--keep-unreachable).
func TestCloneHidesUnreachable(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	want := cloneObjects(t, d, branch)
	undone := cloneHostileCommit(t, d, "undone", tip)
	cloneGit(t, d, "update-ref", branch, undone)
	cloneGit(t, d, "update-ref", branch, tip)
	leftover := cloneHostileCommit(t, d, "leftover", tip)
	// Packed as a cut bulk add leaves its blobs: in a pack no ref reaches.
	cloneGitIn(t, d, leftover+"\n^"+tip+"\n", "pack-objects", "-q", "--revs", ".git/objects/pack/pack")
	for _, when := range []string{"loose", "packed"} {
		if when == "packed" {
			if msg := cloneBesideJoin(main, new(sync.Mutex)); msg != "" {
				t.Fatal(msg)
			}
			if loose := cloneGit(t, d, "count-objects"); !strings.HasPrefix(loose, "0 objects") {
				t.Fatalf("after the join, %s are still loose", loose)
			}
		}
		for _, id := range []string{undone, leftover} {
			cloneGit(t, d, "cat-file", "-e", id)
			out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
			cloneHostileRefused(t, out, err, id)
		}
		out, err := cloneHostilePack(t, main, cloneHostileWant(tip, "ofs-delta"))
		if err != nil {
			t.Fatal(err)
		}
		if got := cloneHostileObjects(t, out, tip); !slices.Equal(got, want) {
			t.Errorf("%s: the pack's objects\n%v\nwant the branch's\n%v", when, got, want)
		}
	}
}

// A want of a hidden tip, of a commit no ref reaches and of an id that
// is nowhere gets the same answer, the id aside: a client learns
// nothing of what the repository holds beside the branch. (A commit
// the branch reaches is served, with what it reaches: the stateless
// upload-pack lets through a want an advertised tip reaches, its
// advertisement maybe older than the branch. That is the branch's.)
func TestCloneRefusedWantsAlike(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	cloneGit(t, d, "update-ref", "refs/heads/other", cloneHostileCommit(t, d, "other"))
	ids := map[string]string{
		"a hidden tip": cloneGit(t, d, "rev-parse", "refs/heads/other"),
		"unreachable":  cloneHostileCommit(t, d, "unreachable", branch),
		"made up":      strings.Repeat("1234567890", 4),
	}
	for name, id := range ids {
		out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
		cloneHostileRefused(t, out, err, id)
		if strings.Contains(err.Error(), "fatal") != (name == "made up") {
			t.Logf("%s: %v", name, err) // git's stderr differs (error, fatal); the answer doesn't
		}
	}
	old := cloneGit(t, d, "rev-parse", branch+"~1")
	out, err := cloneHostilePack(t, main, cloneHostileWant(old, "ofs-delta"))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := cloneHostileObjects(t, out, old), cloneObjects(t, d, old); !slices.Equal(got, want) {
		t.Errorf("the ancestor's pack\n%v\nwant its history\n%v", got, want)
	}
}

// A v2 request is no request, whatever GIT_PROTOCOL the server was
// started with (version=2 here, in a run of this test's binary of its
// own): a v2 fetch of a hidden tip gets nothing, where the same git
// without the clone's settings serves it. And no GIT_NAMESPACE of the
// server's counts (x here): its HEAD and branch, the hidden commit,
// are neither advertised nor served.
func TestClonePinsV0(t *testing.T) {
	t.Parallel()
	if os.Getenv("ZONE_CLONE_HOSTILE_V2") == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestClonePinsV0$", "-test.count=1", "-test.v")
		cmd.Env = append(os.Environ(), "ZONE_CLONE_HOSTILE_V2=1", "GIT_PROTOCOL=version=2", "GIT_NAMESPACE=x")
		out, err := cmd.CombinedOutput()
		if strings.Contains(string(out), "--- SKIP") {
			t.Skip(string(out))
		}
		if err != nil || !strings.Contains(string(out), "--- PASS") {
			t.Fatalf("the run with GIT_PROTOCOL=version=2 and GIT_NAMESPACE=x: %v\n%s", err, out)
		}
		return
	}
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	hidden := cloneHostileCommit(t, d, "hidden")
	cloneGit(t, d, "update-ref", "refs/heads/other", hidden)
	cloneGit(t, d, "update-ref", "refs/namespaces/x/"+branch, hidden)
	cloneGit(t, d, "symbolic-ref", "refs/namespaces/x/HEAD", "refs/namespaces/x/"+branch)
	var adv bytes.Buffer
	if _, err := main.refs(t, &adv); err != nil || strings.Contains(adv.String(), hidden) {
		t.Errorf("with GIT_NAMESPACE=x advertised %q, %v; want main's own branch, not %s", adv.String(), err, hidden)
	}
	out, err := cloneHostilePack(t, main, cloneHostileWant(hidden, "ofs-delta"))
	cloneHostileRefused(t, out, err, hidden)
	v2 := pktLine("command=fetch\n") + pktLine("object-format=sha1\n") + "0001" +
		pktLine("want "+hidden+"\n") + pktLine("done\n") + "0000"
	plain := exec.Command("git", "upload-pack", "--stateless-rpc", ".")
	plain.Dir, plain.Env, plain.Stdin = d, cloneClientEnv(), strings.NewReader(v2)
	if got, err := plain.Output(); err != nil || !strings.Contains(string(got), "PACK") {
		t.Fatalf("git without the clone's settings answered %q, %v; want the hidden tip's pack", got, err)
	}
	for _, body := range []string{v2, pktLine("command=ls-refs\n") + "0001" + pktLine("ref-prefix refs/\n") + "0000"} {
		if out, err := cloneHostilePack(t, main, body); err == nil || out != "" {
			t.Errorf("v2 request %q answered %q, %v; want nothing and an error", body, out, err)
		}
	}
}

// cloneHostileUnfiltered: a want of tip asking each filter gets no
// partial pack: a refusal with nothing written, or the whole branch.
func cloneHostileUnfiltered(t *testing.T, main cloneSpace, branch string) {
	t.Helper()
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	for _, filter := range []string{"blob:none", "blob:limit=1", "tree:0", "object:type=commit", "sparse:oid=" + tip + ":index.md"} {
		out, err := cloneHostilePack(t, main, cloneHostileWant(tip, "ofs-delta filter", "filter "+filter))
		switch {
		case err != nil && out != "":
			t.Errorf("filter %s refused after %q", filter, out[:min(len(out), 200)])
		case err == nil && !slices.Equal(cloneHostileObjects(t, out, tip), cloneObjects(t, d, branch)):
			t.Errorf("filter %s: a pack that isn't the branch whole", filter)
		}
	}
}

// A filter is never honoured, though the repository's own config
// allows any.
func TestCloneIgnoresFilter(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	cloneGit(t, main.Dir, "config", "uploadpack.allowFilter", "true")
	cloneGit(t, main.Dir, "config", "uploadpackfilter.allow", "true")
	cloneHostileUnfiltered(t, main, branch)
}

// The repository's own config loses to the clone's, each setting
// alone: wants of a hidden tip or an unreachable commit stay refused,
// a filter unhonoured, and the advertisement one branch.
func TestCloneRepoConfigLoses(t *testing.T) {
	t.Parallel()
	for _, kv := range [][2]string{
		{"uploadpack.allowAnySHA1InWant", "true"},
		{"uploadpack.allowReachableSHA1InWant", "true"},
		{"uploadpack.allowTipSHA1InWant", "true"},
		{"uploadpack.allowFilter", "true"},
		{"uploadpack.hideRefs", "!refs/heads/other"},
		{"transfer.hideRefs", "!refs/"},
	} {
		t.Run(kv[0]+"="+kv[1], func(t *testing.T) {
			main, _, branch := cloneRepoOf(t)
			d := main.Dir
			other := cloneHostileCommit(t, d, "other")
			cloneGit(t, d, "update-ref", "refs/heads/other", other)
			cloneGit(t, d, "update-ref", "refs/heads/reaching", cloneHostileCommit(t, d, "reaching", cloneHostileCommit(t, d, "reached")))
			unreachable := cloneHostileCommit(t, d, "unreachable", branch)
			cloneGit(t, d, "config", kv[0], kv[1])
			for _, id := range []string{other, unreachable, cloneGit(t, d, "rev-parse", "refs/heads/reaching~1")} {
				out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
				cloneHostileRefused(t, out, err, id)
			}
			cloneHostileUnfiltered(t, main, branch)
			var adv bytes.Buffer
			if _, err := main.refs(t, &adv); err != nil {
				t.Fatal(err)
			}
			if got := cloneRefNames(t, adv.String()); !slices.Equal(got, []string{"HEAD", branch}) {
				t.Errorf("advertised %q, want HEAD and %s", got, branch)
			}
		})
	}
}

// A shallow clone works (deepen 1: the tip's commit alone), and so does
// its unshallow later: the rest of the branch, the two the whole.
func TestCloneShallowAndUnshallow(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	cloneGit(t, d, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "third")
	tip := cloneGit(t, d, "rev-parse", branch)
	out, err := cloneHostilePack(t, main, cloneHostileWant(tip, "ofs-delta shallow", "deepen 1"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, pktLine("shallow "+tip)+"0000") {
		t.Fatalf("deepen 1 answered %q, want the tip shallow", out[:min(len(out), 200)])
	}
	first := cloneHostileObjects(t, out)
	if got, want := first, cloneObjects(t, d, "-n1", tip); !slices.Equal(got, want) {
		t.Errorf("deepen 1: %v, want the tip's commit and tree %v", got, want)
	}
	body := pktLine("want "+tip+" ofs-delta shallow\n") + pktLine("shallow "+tip+"\n") + pktLine("deepen 2147483647\n") + "0000" +
		pktLine("have "+tip+"\n") + pktLine("done\n")
	out, err = cloneHostilePack(t, main, body)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out, pktLine("unshallow "+tip)+"0000") {
		t.Fatalf("unshallow answered %q", out[:min(len(out), 200)])
	}
	all := append(first, cloneHostileObjects(t, strings.Replace(out, "0031ACK "+tip+"\n", "0008NAK\n", 1))...)
	slices.Sort(all)
	if all = slices.Compact(all); !slices.Equal(all, cloneObjects(t, d, branch)) {
		t.Errorf("shallow and unshallow: %v, want the branch %v", all, cloneObjects(t, d, branch))
	}
}

// cloneHostileSame: two answers (out and err of ClonePack) a client
// can't tell apart: both refused with the same bytes, or both served
// with the same objects.
func cloneHostileSame(t *testing.T, what, outA string, errA error, outB string, errB error) {
	t.Helper()
	switch {
	case (errA == nil) != (errB == nil):
		t.Errorf("%s: one answered %q, %v; the other %q, %v", what, outA[:min(len(outA), 200)], errA, outB[:min(len(outB), 200)], errB)
	case errA != nil && outA != outB:
		t.Errorf("%s: refused with %q and with %q", what, outA, outB)
	case errA == nil && !slices.Equal(cloneHostileObjects(t, outA), cloneHostileObjects(t, outB)):
		t.Errorf("%s: served different objects", what)
	}
}

// A want of a tree or a blob is refused as a hidden commit is: one of a
// hidden branch's, of a commit no ref reaches, and of the branch's own
// (the want is of commits only); no pack carries a hidden page.
func TestCloneRefusesObjectWants(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	other := cloneHostileCommit(t, d, "other")
	cloneGit(t, d, "update-ref", "refs/heads/other", other)
	unreachable := cloneHostileCommit(t, d, "unreachable", branch)
	for _, rev := range []string{other + "^{tree}", other + ":other.md", unreachable + "^{tree}", unreachable + ":unreachable.md", branch + "^{tree}", branch + ":index.md"} {
		id := cloneGit(t, d, "rev-parse", rev)
		out, err := cloneHostilePack(t, main, cloneHostileWant(id, "ofs-delta"))
		cloneHostileRefused(t, out, err, id)
	}
}

// A have says nothing of what the repository holds beside the branch:
// no ACK of a hidden tip, of a commit no ref reaches, nor of an id that
// is nowhere; the branch is sent whole, as to a client with nothing.
func TestCloneHidesHaves(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	other := cloneHostileCommit(t, d, "other")
	cloneGit(t, d, "update-ref", "refs/heads/other", other)
	haves := []string{other, cloneHostileCommit(t, d, "unreachable", branch), strings.Repeat("1234567890", 4)}
	body := pktLine("want "+tip+" ofs-delta multi_ack_detailed\n") + "0000"
	for _, id := range haves {
		body += pktLine("have " + id + "\n")
	}
	out, err := cloneHostilePack(t, main, body+pktLine("done\n"))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range haves {
		if strings.Contains(out, "ACK "+id) {
			t.Errorf("have %s acknowledged: %q", id, out[:min(len(out), 300)])
		}
	}
	if got := cloneHostileObjects(t, out, tip); !slices.Equal(got, cloneObjects(t, d, branch)) {
		t.Errorf("the pack isn't the branch whole: %s", cloneHostileExtra(t, d, got, cloneObjects(t, d, branch)))
	}
}

// Where git can't tell whether the branch reaches a commit (here one whose
// parent is missing), the request is refused: none of its haves counts
// as the branch's, a hidden commit's beside it neither.
func TestCloneRefusesUntoldHistory(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	hidden := cloneHostileCommit(t, d, "hidden", tip)
	whole := cloneGit(t, d, "cat-file", "commit", hidden)
	cut := cloneGitIn(t, d, strings.Replace(whole, "parent "+tip, "parent "+strings.Repeat("1234567890", 4), 1)+"\n",
		"hash-object", "-t", "commit", "-w", "--stdin")
	body := pktLine("want "+tip+" ofs-delta multi_ack_detailed\n") + "0000" +
		pktLine("have "+hidden+"\n") + pktLine("have "+cut+"\n") + pktLine("done\n")
	if out, err := cloneHostilePack(t, main, body); !errors.Is(err, ErrCloneRefused) || out != "" {
		t.Errorf("answered %q, %v; want nothing and ErrCloneRefused", out[:min(len(out), 200)], err)
	}
}

// A shallow line naming a hidden blob is answered as one naming an id
// that is nowhere, and a deepen-not of a hidden branch as one of a
// branch that doesn't exist: neither says what the repository holds.
func TestCloneShallowNamesNothing(t *testing.T) {
	t.Parallel()
	main, _, branch := cloneRepoOf(t)
	d := main.Dir
	tip := cloneGit(t, d, "rev-parse", branch)
	cloneGit(t, d, "update-ref", "refs/heads/other", cloneHostileCommit(t, d, "other", tip+"~1"))
	blob := cloneGit(t, d, "rev-parse", "refs/heads/other:other.md")
	ask := func(line string) (string, error) {
		return cloneHostilePack(t, main, cloneHostileWant(tip, "ofs-delta shallow deepen-not", line, "deepen 1"))
	}
	outA, errA := ask("shallow " + blob)
	outB, errB := ask("shallow " + strings.Repeat("1234567890", 4))
	cloneHostileSame(t, "shallow of a hidden blob and of a made-up id", outA, errA, outB, errB)
	deepenNot := func(ref string) (string, error) {
		return cloneHostilePack(t, main, cloneHostileWant(tip, "ofs-delta shallow deepen-not", "deepen-not "+ref))
	}
	outA, errA = deepenNot("refs/heads/other")
	outB, errB = deepenNot("refs/heads/nope")
	cloneHostileSame(t, "deepen-not of a hidden branch and of none", outA, errA, outB, errB)
}
