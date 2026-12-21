package adopt

import (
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
// config.worktree) sets a key that makes git run a command is refused
// with the word config, the key named, however the key's or section's
// case or the header's form is written; a config without one passes.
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
	} {
		t.Run(name, func(t *testing.T) {
			f := newAdoptFolder(t)
			f.write(t, ".git/config", text)
			if got := adoptConfigRefusals(t, f); len(got) != 1 || !strings.Contains(got[0].Text, "a command git would run") {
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
			"[branch \"main\"]\n\tremote = origin\n[user]\n\tname = \"editor = vi\" # pager\n")
		if got := adoptConfigRefusals(t, f); len(got) != 0 {
			t.Errorf("Check refused %v, want nothing", got)
		}
	})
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
