// The git store's Changes (storage.History, B6.4b1c): many versions read
// as Change reads one, from one git log of them all, so a page's history
// asks git twice, not once a version.

package gitstore

import (
	"context"
	"fmt"
	"strings"
	"zonewiki/internal/storage"
)

// Changes: storage.History's Changes: the commits ids name (commitsOf),
// then one git log of them (logOf).
func (s *Store) Changes(ctx context.Context, ids []storage.Version, ask storage.ChangesAsk, see func(storage.Change) bool) error {
	shas, err := s.commitsOf(ctx, ids)
	if err != nil {
		return err
	}
	return s.logOf(ctx, shas, ask.Moves, see)
}

// logOf: the commits shas (whole ids, each once) handed to see, from one
// git log of them (--no-walk=unsorted: in the order asked, none walked),
// read as Change reads one, moves found or not; an error where the log
// gave other commits than those, or fewer. No git where there are none: a
// log given no commit is HEAD's.
func (s *Store) logOf(ctx context.Context, shas []string, findMoves bool, see func(storage.Change) bool) error {
	if len(shas) == 0 {
		return ctx.Err()
	}
	args := append(append([]string{}, logConfig...), "log", "-z", "--no-walk=unsorted", "--stdin", logFormat,
		"--name-status", "--diff-merges=separate", moves(findMoves))
	asked := map[string]bool{}
	for _, sha := range shas {
		asked[sha] = true
	}
	stopped, handed := false, 0
	var other error
	err := s.logStreamIn(ctx, strings.Join(shas, "\n")+"\n", nil, func(c storage.Change) bool {
		if !asked[string(c.ID)] {
			other = fmt.Errorf("gitstore: git log gave %s, not asked", c.ID)
			return false
		}
		delete(asked, string(c.ID))
		handed++
		stopped = !see(c)
		return !stopped
	}, args...)
	switch {
	case err != nil:
		return err
	case other != nil:
		return other
	case !stopped && handed != len(shas):
		// As Change fails on a short answer: a commit git found before is
		// never "not known" because git's log left it out.
		return fmt.Errorf("gitstore: git log gave %d of %d commits", handed, len(shas))
	}
	return nil
}

// commitsOf: the commits ids name, whole, each once, in their order, from
// one git cat-file --batch-check (each id peeled to its commit, as resolve
// does: a line of its id alone; one that names no commit, or not one
// alone, "<id>^{commit} missing" or "ambiguous"), those left out (nil
// with none, where ctx hasn't ended). An error where git failed, or
// answered other than one line an id.
func (s *Store) commitsOf(ctx context.Context, ids []storage.Version) ([]string, error) {
	var in strings.Builder
	asked := 0
	for _, id := range ids {
		if versionRE.MatchString(string(id)) {
			in.WriteString(string(id) + "^{commit}\n")
			asked++
		}
	}
	if asked == 0 {
		return nil, ctx.Err()
	}
	r, err := s.historyGit(ctx, in.String(), nil, "cat-file", "--batch-check=%(objectname)")
	if err != nil {
		return nil, err
	} else if r.Code != 0 {
		return nil, gitFailed("cat-file --batch-check", r)
	}
	lines := strings.SplitAfter(r.Stdout, "\n")
	if last := lines[len(lines)-1]; last == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) != asked {
		return nil, fmt.Errorf("gitstore: git cat-file --batch-check answered %d lines for %d versions", len(lines), asked)
	}
	var shas []string
	seen := map[string]bool{}
	for _, line := range lines {
		if f := strings.Fields(line); len(f) == 1 && versionRE.MatchString(f[0]) && !seen[f[0]] {
			seen[f[0]] = true
			shas = append(shas, f[0])
		}
	}
	return shas, nil
}
