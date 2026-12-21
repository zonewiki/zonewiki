// The config row of Check: a folder whose git config names a command git
// would run (a filter driver, gpg, an editor, a hook folder, ...) is
// refused. Nothing of that config survives the stage and no git ever
// runs on the folder, so this guards nothing the stage leaves open: it
// is a second wall, which also says to the admin that such a key is
// dropped. The config is read as text, never handed to git.

package adopt

import (
	"fmt"
	"slices"
	"strings"
)

// configRuns: the keys of a git config that make git run a command, as
// configKeys spells them: "section.key", "section.*.key" for the key in
// any subsection, "section.*" for any key of the section. The includes
// are here too: what they bring in can't be seen.
var configRuns = []string{
	"filter.*.clean", "filter.*.smudge", "filter.*.process",
	"gpg.program", "gpg.*.program", "gpg.*.defaultkeycommand",
	"core.sshcommand", "core.editor", "core.pager", "core.hookspath", "core.fsmonitor",
	"core.askpass", "core.gitproxy", "core.alternaterefscommand",
	"diff.external", "diff.*.textconv", "diff.*.command", "merge.*.driver",
	"difftool.*.cmd", "mergetool.*.cmd", "sequence.editor", "pager.*",
	"credential.helper", "credential.*.helper",
	"remote.*.uploadpack", "remote.*.receivepack", "uploadpack.packobjectshook",
	"include.path", "includeif.*.path",
}

// configFiles: the files of .git git reads its config from.
var configFiles = []string{"config", "config.worktree"}

// config: the config row: each key of configRuns that .git/config or
// .git/config.worktree sets, a refusal each (at most shownMax); a file
// that can't be read, or not as git reads it, refuses.
func (c *checker) config() {
	shown := 0
	for _, rel := range configFiles {
		b := c.read("config", rel)
		keys, err := configKeys(string(b))
		if err != nil {
			c.refuse("config", "can't read .git/%s as git reads it: %v", rel, err)
			continue
		}
		for _, k := range keys {
			if configRunning(k.name) && shown < shownMax {
				shown++
				c.refuse("config", ".git/%s sets %s (line %d), a command git would run: remove it first (the space keeps nothing of the folder's config)", rel, k.name, k.line)
			}
		}
	}
}

// configRunning: whether the key name (configKeys's spelling) is one of
// configRuns.
func configRunning(name string) bool {
	section, _, _ := strings.Cut(name, ".")
	return slices.Contains(configRuns, name) || strings.Count(name, ".") == 1 && slices.Contains(configRuns, section+".*")
}

// configKey: a key a config sets: its name lower-cased, "section.key",
// or "section.*.key" in a subsection (whichever), and its line.
type configKey struct {
	name string
	line int
}

// configKeys: every key the git config text sets, in order. An error
// where text isn't a config as git reads it (a key before any section, a
// header or quote not closed, an escape git doesn't take), so that no
// key can hide in what this reading took for a value.
func configKeys(text string) ([]configKey, error) {
	var keys []configKey
	section, cont, quoted := "", false, false
	for i, line := range strings.Split(strings.TrimPrefix(text, "\uFEFF"), "\n") {
		n, rest := i+1, strings.TrimSuffix(line, "\r")
		var err error
		if cont {
			if cont, quoted, err = configValueEnds(rest, quoted); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			continue
		}
		rest = strings.TrimLeft(rest, " \t")
		if strings.HasPrefix(rest, "[") {
			if section, rest, err = configHeader(rest); err != nil {
				return nil, fmt.Errorf("line %d: %w", n, err)
			}
			rest = strings.TrimLeft(rest, " \t")
		}
		if rest == "" || rest[0] == '#' || rest[0] == ';' {
			continue
		}
		name, value, err := configKeyLine(rest)
		if err == nil && section == "" {
			err = fmt.Errorf("the key %s is in no section", name)
		}
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
		keys = append(keys, configKey{section + "." + name, n})
		if cont, quoted, err = configValueEnds(value, false); err != nil {
			return nil, fmt.Errorf("line %d: %w", n, err)
		}
	}
	if cont {
		return nil, fmt.Errorf("the last value goes on past the end")
	}
	return keys, nil
}

// configHeader: the section a header line s ("[core]", `[filter "x"]`,
// the old "[filter.x]") opens, "name" or "name.*" with a subsection,
// lower-cased, and what follows its "]" on the line.
func configHeader(s string) (section, rest string, err error) {
	end := strings.IndexAny(s, " \t\"]")
	if end < 0 {
		return "", "", fmt.Errorf("a section's header isn't closed")
	}
	name := strings.ToLower(s[1:end])
	base, sub, dotted := strings.Cut(name, ".")
	if !configName(base, "-") || dotted && !configName(sub, "-.") {
		return "", "", fmt.Errorf("%q is no section's name", s[1:end])
	}
	if dotted {
		base += ".*"
	}
	rest = strings.TrimLeft(s[end:], " \t")
	if strings.HasPrefix(rest, "\"") && !dotted {
		closed := false
		for i := 1; i < len(rest) && !closed; i++ {
			switch rest[i] {
			case '\\':
				i++
			case '"':
				closed, rest = true, rest[i+1:]
			}
		}
		if !closed {
			return "", "", fmt.Errorf("a subsection's name isn't closed")
		}
		base += ".*"
	}
	if !strings.HasPrefix(rest, "]") {
		return "", "", fmt.Errorf("a section's header isn't closed")
	}
	return base, rest[1:], nil
}

// configKeyLine: the key a line s sets (lower-cased) and its value as
// written ("" for a key alone, which says true).
func configKeyLine(s string) (name, value string, err error) {
	end := 0
	for end < len(s) && configName(s[end:end+1], "-") {
		end++
	}
	name, rest := strings.ToLower(s[:end]), strings.TrimLeft(s[end:], " \t")
	if name == "" || name[0] < 'a' || name[0] > 'z' {
		return "", "", fmt.Errorf("%q is no key's name", s)
	}
	switch {
	case rest == "" || rest[0] == '#' || rest[0] == ';':
		return name, "", nil
	case rest[0] == '=':
		return name, rest[1:], nil
	}
	return "", "", fmt.Errorf("the key %s is followed by neither = nor the line's end", name)
}

// configName: s is not empty and holds only ASCII letters, digits and
// the bytes of also.
func configName(s, also string) bool {
	return s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"+also) == ""
}

// configValueEnds: whether the value s (begun inside quotes where
// quoted) goes on to the next line (a "\" at its end), and whether it is
// inside quotes there; an error for an escape git doesn't take, or a
// quote the line's end leaves open.
func configValueEnds(s string, quoted bool) (cont, stillQuoted bool, err error) {
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case c == '\\' && i+1 == len(s):
			return true, quoted, nil
		case c == '\\' && !strings.ContainsRune(`"\ntb`, rune(s[i+1])):
			return false, false, fmt.Errorf("the escape \\%c isn't git's", s[i+1])
		case c == '\\':
			i++
		case c == '"':
			quoted = !quoted
		case (c == '#' || c == ';') && !quoted:
			return false, false, nil
		}
	}
	if quoted {
		return false, false, fmt.Errorf("a quote isn't closed")
	}
	return false, false, nil
}
