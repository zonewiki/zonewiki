// Package render is Zonewiki's markdown: a page's text as HTML, on goldmark
// with Zonewiki's rules, and its headings, sections and checkboxes as the
// same parser finds them. It knows no wiki and imports only leaf packages:
// what a render needs of one comes in Env, which the web sets
// (Server.markdown). Start at Markdown and Env (markdown.go), whose opening
// comment lists the rules, then PageSections and FindSection (sections.go)
// and ToggleNthCheckbox (checkboxes.go).
package render
