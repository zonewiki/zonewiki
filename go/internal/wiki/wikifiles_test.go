package wiki

import "strings"

// gitOut: what git says to args in the wiki, trimmed; nothing where it fails.
func gitOut(wk *Wiki, args ...string) string {
	return strings.TrimSpace(wk.Store.RunGit(args...).Stdout)
}
