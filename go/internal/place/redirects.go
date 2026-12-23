// The redirect table: where a folder of the old layout went, written by
// the format (reformat.State) and read here, for the store that keeps it
// (Store.MovedTo).

package place

import (
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
)

// RedirectsName: the redirect table's file in .zone, the format writes
// it (reformat's State) and Redirects reads.
const RedirectsName = "redirects"

// Redirects: the table of where a folder of the old layout went: the
// moves the format made, kept for good. One rule a line, the old folder
// and the new, a tab between them ("" the top folder: the main space's;
// a new folder that is empty: no new slug, the folder blocks the rules
// above it, so that what the old layout read as no one's, spaces/<gone>/x,
// is not the main space's). Made by ParseRedirects; the zero value
// holds no rule.
type Redirects struct {
	rules []redirect // longest folder first
}

type redirect struct {
	folder []string // the old folder's names, folded (FoldName)
	to     string   // "" blocks
}

// ParseRedirects: the table of the file's bytes. A line that isn't an
// old folder, a tab and a new one, a folder spelled with a leading,
// trailing or doubled slash, or two rules for one folder is an error
// giving the line's number, never its words, which may name a private
// space: never skipped.
func ParseRedirects(b []byte) (Redirects, error) {
	var r Redirects
	seen := map[string]bool{}
	text := strings.TrimSuffix(string(b), "\n")
	if text == "" {
		return r, nil
	}
	for i, line := range strings.Split(text, "\n") {
		old, to, ok := strings.Cut(line, "\t")
		if !ok || strings.Contains(to, "\t") || !cleanFolder(old) || !cleanFolder(to) {
			return Redirects{}, fmt.Errorf("line %d: want <old folder>, a tab, <new folder>", i+1)
		}
		var names []string
		if old != "" {
			names = strings.Split(FoldName(old), "/")
		}
		if key := strings.Join(names, "/"); seen[key] {
			return Redirects{}, fmt.Errorf("line %d: a second rule for its old folder", i+1)
		} else {
			seen[key] = true
		}
		r.rules = append(r.rules, redirect{names, to})
	}
	slices.SortStableFunc(r.rules, func(a, b redirect) int { return len(b.folder) - len(a.folder) })
	return r, nil
}

// cleanFolder: whether s is a folder as the table spells it: "" or names
// between single slashes.
func cleanFolder(s string) bool {
	return s == "" || !strings.ContainsAny(s, "\r") && path.Clean(s) == s && !strings.HasPrefix(s, "/") && s != "." && s != ".." && !strings.HasPrefix(s, "../")
}

// RedirectsLine: the rule of the old folder to the new (to "" blocks),
// as the file holds it, a newline at its end.
func RedirectsLine(old, to string) string { return old + "\t" + to + "\n" }

// To: where the slug (or any path of the old layout, cleaned as the
// layout does, its folders' names folded) goes: the new folder of the
// longest old folder that holds it with a name left, and the rest as it
// is. False where that folder blocks, and for a path that leaves the
// wiki, is none or has no name under the folder (the folder itself).
func (r Redirects) To(slug string) (string, bool) {
	clean := path.Clean(slug)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", false
	}
	names := strings.Split(clean, "/")
	for _, rule := range r.rules {
		n := len(rule.folder)
		if len(names) < n || FoldName(strings.Join(names[:n], "/")) != strings.Join(rule.folder, "/") {
			continue
		}
		if len(names) == n && n > 0 {
			return "", false // the folder itself
		}
		if rule.to == "" {
			return "", false
		}
		return rule.to + "/" + strings.Join(names[n:], "/"), true
	}
	return "", false
}

// RedirectsSpacesBlock: the rule that blocks the top folder's over the
// spaces folder, where what the old layout read as no one's lies.
func RedirectsSpacesBlock() string { return RedirectsLine(SpacesDir, "") }

// leadsInto: the new folder to is the store's folder key, or in it.
func leadsInto(to, key string) bool { return to == key || strings.HasPrefix(to, key+"/") }

// Blocked: the table with every rule that leads into the store's folder
// key a blocking one, as BlockRedirects makes them in the file.
func (r Redirects) Blocked(key string) Redirects {
	rules := slices.Clone(r.rules)
	for i := range rules {
		if leadsInto(rules[i].to, key) {
			rules[i].to = ""
		}
	}
	return Redirects{rules}
}

// BlockRedirects: the table b with every rule that leads to the store's
// folder key, or into it, made a blocking one, every other line as it is:
// the space there is deleted for good. Never taken out: the shorter rule
// above it would answer then, and lead an old link into another space.
// changed: there was one. An error where b isn't a table, in words that
// give nothing of it.
func BlockRedirects(b []byte, key string) (out []byte, changed bool, err error) {
	if _, err := ParseRedirects(b); err != nil {
		return nil, false, errors.New("a line of it is no rule")
	}
	var text strings.Builder
	for line := range strings.Lines(string(b)) {
		old, to, _ := strings.Cut(strings.TrimSuffix(line, "\n"), "\t")
		if leadsInto(to, key) {
			line, changed = RedirectsLine(old, ""), true
		}
		text.WriteString(line)
	}
	return []byte(text.String()), changed, nil
}
