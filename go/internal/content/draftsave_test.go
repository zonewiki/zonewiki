package content

import "zonewiki/internal/pages"

// draftSaveRead: the page slug as cn's editor reads it before a save
// (EditorRead); its slug and path alone where it can't be read.
func draftSaveRead(cn *Content, slug string) *pages.EditorSave {
	if s, err := cn.EditorRead(slug); err == nil {
		return s
	}
	return &pages.EditorSave{Slug: slug, Path: cn.SafePath(slug)}
}
