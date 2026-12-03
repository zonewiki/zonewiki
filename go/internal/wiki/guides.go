// What a guide is: the wiki's guide (the page wiki-guide), a folder's
// AGENTS.md or CLAUDE.md, and the files they pull in with a line
// "@other.md". Who may change one is access.go's (guidePage); what the
// assistants read of them, and the check before a write, mcpguides.go's.

package wiki

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
)

// GuideSlug: the user's guide for keeping this wiki, a page like any other.
// Its text is part of the instructions a client gets when it connects.
const GuideSlug = "wiki-guide"

// GuideFiles: the names of a folder's guide, lowercase (AGENTS.md and
// CLAUDE.md in any case): written by who writes a guide where it is
// (guideRefused), and what read_guides hands out.
var GuideFiles = map[string]bool{"agents.md": true, "claude.md": true}

// A line "@other.md" in a guide stands for that file's text (Claude Code's
// import), relative to the guide's folder, nested this deep at most.
var ImportRE = regexp.MustCompile(`^@(` + mdtext.NonSpaceClass + `+\.md)$`)

// ImportDepth: how deep the files a guide imports (ImportRE) may import
// again, so that two that import each other end.
const ImportDepth = 3

// wikiGuidePulls: the pages the wiki's guide pulls in (a line "@other.md"
// in wiki-guide, the AGENTS.md or CLAUDE.md at the top, or a page they
// pull in, ImportDepth deep), by their paths from the wiki without .md, as
// spelled once links are followed: those in the main space's folder alone
// (inMainFolder), as a guide pulls in only pages of its own place, and a
// page it pulls in is the guide's place then (PlaceOf). Looked up at most
// once a second.
func (wk *Wiki) wikiGuidePulls() map[string]bool {
	wk.guidePulls.Lock()
	defer wk.guidePulls.Unlock()
	if wk.guidePulls.slugs != nil && time.Since(wk.guidePulls.at) < time.Second {
		return wk.guidePulls.slugs
	}
	root := ResolvePath(wk.Cfg.Data)
	slugs := map[string]bool{}
	var follow func(file string, depth int)
	follow = func(file string, depth int) {
		text, err := ReadText(file)
		if err != nil || depth >= ImportDepth {
			return
		}
		for _, line := range mdtext.SplitLines(text) {
			m := ImportRE.FindStringSubmatch(strings.TrimSpace(mdtext.LineBody(line)))
			if m == nil {
				continue
			}
			target := ResolvePath(filepath.Join(filepath.Dir(file), m[1]))
			rel, ok := RelInside(root, target)
			slug := strings.TrimSuffix(filepath.ToSlash(rel), ".md")
			if ok && inMainFolder(filepath.ToSlash(rel)) && !slugs[slug] {
				slugs[slug] = true
				follow(target, depth+1)
			}
		}
	}
	top, _ := os.ReadDir(root)
	for _, e := range top {
		if e.Type().IsRegular() && (e.Name() == GuideSlug+".md" || GuideFiles[strings.ToLower(e.Name())]) {
			follow(filepath.Join(root, e.Name()), 0)
		}
	}
	wk.guidePulls.slugs, wk.guidePulls.at = slugs, time.Now()
	return slugs
}
