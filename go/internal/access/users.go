// Users (docs/spec/users.md), as the wiki asks of them: who is a viewer,
// a public wiki's visitors too, and who manages a group. The users
// themselves are package people's (internal/people/users.go).

package access

import (
	"zonewiki/internal/people"
	"zonewiki/internal/store"
)

// ManagesGroup: user says who is in group, and what it is called: its
// owners, and every admin (who sets any user's groups anyway). Not a
// viewer, who changes nothing.
// Open to the doors: the question itself of who manages a group.
//
//zone:door
func (ac *Access) ManagesGroup(s *people.Settings, user, group string) bool {
	return (s.OwnerOf(user, group) || s.IsAdmin(user)) && !ac.IsViewer(s, user)
}

// IsViewer: name is a viewer (changes nothing): a user of that role, or a
// visitor of a wiki that is public to read only (access.go).
// Open to the doors: read off the settings: a viewer is offered no change.
//
//zone:door
func (ac *Access) IsViewer(s *people.Settings, name string) bool {
	if name == store.Visitor {
		return ac.Cfg.Public != store.PublicEdit
	}
	u := s.Users[name]
	return u != nil && u.Role == people.RoleViewer
}

// HasMyTasks: name has My tasks (their own view of what is theirs to do,
// its settings and tabs): a user of s who is an admin or an editor, so
// no viewer (IsViewer). Fails closed: the visitor, Zonewiki itself (""),
// a name s doesn't know and a role it doesn't know have none.
// Open to the doors: it decides whether My tasks is drawn, with its links.
//
//zone:door
func (ac *Access) HasMyTasks(s *people.Settings, name string) bool {
	u := s.Users[name]
	if name == "" || name == store.Visitor || u == nil || ac.IsViewer(s, name) {
		return false
	}
	return u.Role == people.RoleAdmin || u.Role == people.RoleEditor
}
