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
func (ac *Access) ManagesGroup(s *people.Settings, user, group string) bool {
	return (s.OwnerOf(user, group) || s.IsAdmin(user)) && !ac.IsViewer(s, user)
}

// IsViewer: name is a viewer (changes nothing): a user of that role, or a
// visitor of a wiki that is public to read only (access.go).
func (ac *Access) IsViewer(s *people.Settings, name string) bool {
	if name == store.Visitor {
		return ac.Cfg.Public != store.PublicEdit
	}
	u := s.Users[name]
	return u != nil && u.Role == people.RoleViewer
}
