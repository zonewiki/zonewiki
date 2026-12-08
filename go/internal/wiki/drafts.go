// Who wrote a page's uncommitted text (docs/spec/editor.md, Several
// editors): noted at a save, forgotten at its commit, so a later commit
// names its author. In memory only (the fields drafts, draftsMu).

package wiki

// NoteDraft: user's save wrote path without committing it.
func (wk *Wiki) NoteDraft(path, user string) {
	if !wk.Cfg.GitEnabled {
		return
	}
	if rel, ok := wk.WikiRel(path); ok {
		wk.draftsMu.Lock()
		wk.drafts[rel] = user
		wk.draftsMu.Unlock()
	}
}

// keepDrafts: a commit by user of paths failed (*err): the files stay as
// written, uncommitted, so the ones whose writer Zonewiki doesn't know yet
// are user's drafts, and a later commit (commitOthersDraft, keepPending)
// names user, not whoever writes there next.
func (wk *Wiki) keepDrafts(user string, paths []string, err *error) {
	if *err == nil || user == "" {
		return
	}
	for _, path := range paths {
		if wk.DraftAuthor(path) == "" {
			wk.NoteDraft(path, user)
		}
	}
}

// DraftAuthor: who wrote path's uncommitted text ("": unknown, or Zonewiki).
func (wk *Wiki) DraftAuthor(path string) string {
	rel, _ := wk.WikiRel(path)
	wk.draftsMu.Lock()
	defer wk.draftsMu.Unlock()
	return wk.drafts[rel]
}

// ForgetDrafts: the files were committed (GitCommit; as git names them).
func (wk *Wiki) ForgetDrafts(rels ...string) {
	wk.draftsMu.Lock()
	for _, rel := range rels {
		delete(wk.drafts, rel)
	}
	wk.draftsMu.Unlock()
}
