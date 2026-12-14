package content

// draftSaveRead: the page slug as cn's editor reads it before a save
// (EditorRead); its slug and path alone where it can't be read.
func draftSaveRead(cn *Content, slug string) *EditorSave {
	if s, err := cn.EditorRead(slug); err == nil {
		return s
	}
	return &EditorSave{Slug: slug, path: cn.SafePath(slug)}
}
