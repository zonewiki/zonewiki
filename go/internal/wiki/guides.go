// What a guide is: the wiki's guide (the page wiki-guide), a folder's
// AGENTS.md or CLAUDE.md, and the files they pull in with a line
// "@other.md". Who may change one is access.go's (guidePage); what the
// assistants read of them, and the check before a write, mcpguides.go's.

package wiki

import (
	"regexp"
	"zonewiki/internal/mdtext"
)

// GuideSlug: the user's guide for keeping this wiki, a page like any other.
// Its text is part of the instructions a client gets when it connects.
const GuideSlug = "wiki-guide"

// GuideFiles: the names of a folder's guide, lowercase (AGENTS.md and
// CLAUDE.md in any case): an admin's to write (adminsOnly), as wiki-guide
// is, and what read_guides hands out.
var GuideFiles = map[string]bool{"agents.md": true, "claude.md": true}

// A line "@other.md" in a guide stands for that file's text (Claude Code's
// import), relative to the guide's folder, nested this deep at most.
var ImportRE = regexp.MustCompile(`^@(` + mdtext.NonSpaceClass + `+\.md)$`)

// ImportDepth: how deep the files a guide imports (ImportRE) may import
// again, so that two that import each other end.
const ImportDepth = 3
