// What a tag's rename across stores, made in some of them only, tells its
// user (the web's tag view and MCP's rename_task_tag both say it).
package pages

// TagRenamedInPartSaid: what a tag's rename made in part (content's
// tagRename.InPart: "later" or "left") tells its user; "" for any other.
func TagRenamedInPartSaid(kind string) string {
	switch kind {
	case "later":
		return msgTagRenamedInPartLater.With().String()
	case "left":
		return msgTagRenamedInPartLeft.With().String()
	}
	return ""
}
