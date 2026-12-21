package adopt

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"zonewiki/internal/reformat"
)

// adoptConfigRefusals: the config refusals of Check on the folder f.
func adoptConfigRefusals(t *testing.T, f adoptFolder) reformat.Refused {
	t.Helper()
	_, refused := Check(f.root, f.dir)
	var config reformat.Refused
	for _, r := range refused {
		if r.Word == "config" {
			config = append(config, r)
		} else {
			t.Errorf("Check refused besides the config: %v", r)
		}
	}
	return config
}

// TestAdoptConfigRunsRefused: a folder whose .git/config (or
// config.worktree) sets a key outside configHarmless (a key that makes
// git run a command, an include, a key no one knows) is refused with the
// word config, the key named and the way out said, however the key's or
// section's case or the header's form is written; a config without one
// passes.
func TestAdoptConfigRunsRefused(t *testing.T) {
	for name, text := range map[string]string{
		"filter clean":       "[filter \"lfs\"]\n\tclean = git-lfs clean -- %f\n",
		"filter smudge":      "[filter \"x\"]\n\tsmudge = run\n",
		"filter process":     "[filter \"x\"]\n\tprocess = run\n",
		"filter old header":  "[filter.x]\n\tclean = run\n",
		"gpg program":        "[gpg]\n\tprogram = /tmp/gpg\n",
		"gpg ssh program":    "[gpg \"ssh\"]\n\tprogram = /tmp/ssh-keygen\n",
		"sshCommand":         "[core]\n\tsshCommand = ssh -i key\n",
		"editor":             "[core]\n\teditor = vi\n",
		"pager":              "[core]\n\tpager = less\n",
		"hooksPath":          "[core]\n\thooksPath = /tmp/hooks\n",
		"fsmonitor":          "[core]\n\tfsmonitor = /tmp/watch\n",
		"textconv":           "[diff \"pdf\"]\n\ttextconv = pdftotext\n",
		"diff command":       "[diff \"x\"]\n\tcommand = run\n",
		"merge driver":       "[merge \"ours\"]\n\tdriver = true\n",
		"credential helper":  "[credential]\n\thelper = store\n",
		"credential for url": "[credential \"https://example.com\"]\n\thelper = store\n",
		"include":            "[include]\n\tpath = other.config\n",
		"includeIf":          "[includeIf \"gitdir:/x/\"]\n\tpath = other.config\n",
		"sequence editor":    "[sequence]\n\teditor = vi\n",
		"pager of a command": "[pager]\n\tlog = less\n",
		"upload pack":        "[remote \"origin\"]\n\tuploadpack = run\n",
		"upper case":         "[CORE]\n\tHOOKSPATH = /tmp/hooks\n",
		"key on the header":  "[core] editor = vi\n",
		"key alone":          "[core]\n\tfsmonitor\n",
		"after a comment":    "# [core]\n[core]\n\tbare = false ; editor = no\n\teditor = vi\n",
		"after a long value": "[user]\n\tname = \"a \\\n b\"\n[core]\n\teditor = vi\n",
		"after a CRLF":       "[core]\r\n\teditor = vi\r\n",
		"hook command":       "[hook \"x\"]\n\tcommand = /tmp/evil\n",
		"submodule update":   "[submodule \"x\"]\n\tupdate = !/tmp/evil\n",
		"alias":              "[alias]\n\tx = !/tmp/evil\n",
		"diffFilter":         "[interactive]\n\tdiffFilter = /tmp/evil\n",
		"trailer cmd":        "[trailer \"x\"]\n\tcmd = /tmp/evil\n",
		"sendemail toCmd":    "[sendemail]\n\ttoCmd = /tmp/evil\n",
		"browser cmd":        "[browser \"x\"]\n\tcmd = /tmp/evil\n",
		"man cmd":            "[man \"x\"]\n\tcmd = /tmp/evil\n",
		"remote vcs":         "[remote \"x\"]\n\tvcs = evil\n",
		"made-up key":        "[core]\n\tbare = false\n[zzmadeup]\n\tthing = 1\n",
		"made-up core key":   "[core]\n\tmadeupkey = 1\n",
		"extension unknown":  "[extensions]\n\tpartialclone = origin\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.write(t, ".git/config", text)
			if got := adoptConfigRefusals(t, f); len(got) != 1 || !strings.Contains(got[0].Text, "remove it and run adopt again") {
				t.Errorf("Check refused %v, want one config refusal naming the key", got)
			}
		})
	}
	t.Run("config.worktree", func(t *testing.T) {
		f := newAdoptFolder(t)
		f.write(t, ".git/config.worktree", "[core]\n\thooksPath = /tmp/hooks\n")
		if got := adoptConfigRefusals(t, f); len(got) != 1 || !strings.Contains(got[0].Text, "core.hookspath") {
			t.Errorf("Check refused %v, want config.worktree's hooksPath", got)
		}
	})
	t.Run("harmless", func(t *testing.T) {
		f := newAdoptFolder(t)
		f.write(t, ".git/config", "\uFEFF[core]\n\trepositoryformatversion = 0\n\tbare = false\n\tlogallrefupdates\n"+
			"[remote \"origin\"]\n\turl = https://example.com/x.git\n\tfetch = +refs/heads/*:refs/remotes/origin/*\n"+
			"[branch \"main\"]\n\tremote = origin\n\tmerge = refs/heads/main\n\trebase = true\n"+
			"[user]\n\tname = \"editor = vi\" # pager\n\temail = a@example.com\n[init]\n\tdefaultBranch = main\n"+
			"[pull]\n\trebase = false\n[fetch]\n\tprune = true\n[extensions]\n\tobjectFormat = sha256\n\trefStorage = reftable\n")
		if got := adoptConfigRefusals(t, f); len(got) != 0 {
			t.Errorf("Check refused %v, want nothing", got)
		}
	})
}

// TestAdoptConfigOfGitPasses: the config a plain git init and git clone
// of this machine's git writes passes the config row (the host's own
// config kept out, so only what git writes by itself is seen).
func TestAdoptConfigOfGitPasses(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("no git here")
	}
	tmp := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-c", "user.name=a", "-c", "user.email=a@example.com"}, args...)...)
		cmd.Dir, cmd.Env = tmp, append(os.Environ(), "HOME="+tmp, "XDG_CONFIG_HOME="+tmp, "GIT_CONFIG_NOSYSTEM=1")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "-q", "made")
	git("-C", "made", "commit", "-q", "--allow-empty", "-m", "first")
	git("clone", "-q", "made", "cloned")
	git("init", "-q", "--object-format=sha256", "sha256")
	for _, repo := range []string{"made", "cloned", "sha256"} {
		t.Run(repo, func(t *testing.T) {
			b, err := os.ReadFile(filepath.Join(tmp, repo, ".git", "config"))
			if err != nil {
				t.Fatal(err)
			}
			f := newAdoptFolder(t)
			f.write(t, ".git/config", string(b))
			if got := adoptConfigRefusals(t, f); len(got) != 0 {
				t.Errorf("Check refused git's own config %v:\n%s", got, b)
			}
		})
	}
}

// TestAdoptConfigUnreadRefuses: a config this reading can't follow as
// git would (where a key could hide in what it took for a value or a
// header) refuses, never reads as "no key there".
func TestAdoptConfigUnreadRefuses(t *testing.T) {
	for name, text := range map[string]string{
		"key in no section":  "editor = vi\n",
		"header not closed":  "[core\n\teditor = vi\n",
		"subsection open":    "[filter \"x]\n\tclean = run\n",
		"quote open":         "[user]\n\tname = \"a\n[core]\n\teditor = vi\n",
		"odd escape":         "[user]\n\tname = a\\q\n",
		"value past the end": "[user]\n\tname = a\\",
		"no equals":          "[core]\n\teditor vi\n",
		"bad section name":   "[co_re]\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.write(t, ".git/config", text)
			if got := adoptConfigRefusals(t, f); len(got) != 1 || !strings.Contains(got[0].Text, "as git reads it") {
				t.Errorf("Check refused %v, want the config unread", got)
			}
		})
	}
	t.Run("a folder in its place", func(t *testing.T) {
		f := newAdoptFolder(t)
		f.remove(t, ".git/config")
		f.mkdir(t, ".git/config")
		if got := adoptConfigRefusals(t, f); len(got) != 1 || !strings.Contains(got[0].Text, "can't read .git/config") {
			t.Errorf("Check refused %v, want .git/config unread", got)
		}
	})
}

// TestAdoptConfigUnreadNamesNoValue: a line that doesn't parse whole is
// named by its number alone, never quoted, in the refusal (stderr and
// --json): it may hold a credential in a URL (8d's review, L1).
func TestAdoptConfigUnreadNamesNoValue(t *testing.T) {
	for name, text := range map[string]string{
		"no key's name":     "[remote \"o\"]\n\t=https://user:s3cret@host/x.git\n",
		"a digit first":     "[remote \"o\"]\n\t1url = https://user:s3cret@host/x.git\n",
		"no section's name": "[https://user:s3cret@host]\n",
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.write(t, ".git/config", text)
			got := adoptConfigRefusals(t, f)
			if len(got) != 1 || !strings.Contains(got[0].Text, "line ") || strings.Contains(got[0].Text, "s3cret") {
				t.Errorf("Check refused %v, want the line's number and nothing of its text", got)
			}
		})
	}
}
