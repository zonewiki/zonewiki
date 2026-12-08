// Who wrote a page's uncommitted text (docs/spec/editor.md, Several
// editors): noted at a save, forgotten at its commit, so a later commit
// names its author. In memory only (the fields drafts, draftsMu).

package store

import "maps"

// NoteDraft: user's save wrote path without committing it.
func (st *Store) NoteDraft(path, user string) {
	if !st.Cfg.GitEnabled {
		return
	}
	if rel, ok := st.WikiRel(path); ok {
		st.draftsMu.Lock()
		st.drafts[rel] = user
		st.draftsMu.Unlock()
	}
}

// keepDrafts: a commit by user of paths failed (*err): the files stay as
// written, uncommitted, so the ones whose writer Zonewiki doesn't know yet
// are user's drafts, and a later commit (commitOthersDraft, keepPending)
// names user, not whoever writes there next.
func (st *Store) keepDrafts(user string, paths []string, err *error) {
	if *err == nil || user == "" {
		return
	}
	for _, path := range paths {
		if st.DraftAuthor(path) == "" {
			st.NoteDraft(path, user)
		}
	}
}

// DraftAuthor: who wrote path's uncommitted text ("": unknown, or Zonewiki).
func (st *Store) DraftAuthor(path string) string {
	rel, _ := st.WikiRel(path)
	st.draftsMu.Lock()
	defer st.draftsMu.Unlock()
	return st.drafts[rel]
}

// ForgetDrafts: the files were committed (GitCommit; as git names them).
func (st *Store) ForgetDrafts(rels ...string) {
	st.draftsMu.Lock()
	for _, rel := range rels {
		delete(st.drafts, rel)
	}
	st.draftsMu.Unlock()
}

// Drafts: a copy of the drafts Zonewiki knows (a file as git names it ->
// who wrote it), for a reader that walks them without holding draftsMu.
func (st *Store) Drafts() map[string]string {
	st.draftsMu.Lock()
	defer st.draftsMu.Unlock()
	return maps.Clone(st.drafts)
}
