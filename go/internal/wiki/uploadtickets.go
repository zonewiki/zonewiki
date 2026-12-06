// Upload tickets: the right to send one file over HTTP, which upload_file
// (mcpfiles.go) hands an assistant, kept by the wiki in memory until the
// upload door spends it (takeUploadTicket, mcpfilesweb.go).

package wiki

import (
	"reflect"
	"slices"
	"time"
)

// UploadTicket: the right to send one file over HTTP, which upload_file
// hands an assistant that has the file on disk and a shell: a tool call
// carries a file only as text in the model's context, and the token routes
// below need the MCP token, which an assistant connected over OAuth never
// holds. It is far less than that token: one POST /api/upload, of the file
// and to the place the call named, within TicketLifetime, as the asker the
// call came from (so with what its connection was given less). Kept in
// memory by its hash, as an authorization code is (oauth.go): a restart
// drops the few that are open.
type UploadTicket struct {
	User    Asker
	Via     string // the connection's name, for the commit (mcpMark)
	Name    string // the file's name in the wiki, whatever it is called on disk
	Page    string // where it goes, as upload_file's page said
	Task    string // or the task whose file it is (its whole id)
	Expires time.Time
}

const (
	// TicketLifetime: how long a ticket may be spent after upload_file handed
	// it out.
	TicketLifetime = 5 * time.Minute
	// TicketPrefix tells a ticket from a token, for the refusal of a spent one.
	TicketPrefix = "upload-"
	// TicketsPerUser: how many a user's assistants hold at once; one more
	// ends the oldest, so asking can't fill the memory.
	TicketsPerUser = 20
)

// NewUploadTicket: a ticket for t, to hand out once: the wiki keeps its hash
// alone. It ends after TicketLifetime, and as the oldest of a user's when
// they would hold more than TicketsPerUser. It takes UploadTickets' lock.
func (wk *Wiki) NewUploadTicket(t UploadTicket) string {
	ticket := TicketPrefix + NewToken()
	t.Expires = wk.Now().Add(TicketLifetime)
	wk.UploadTickets.Lock()
	defer wk.UploadTickets.Unlock()
	held, oldest := 0, ""
	for hash, old := range wk.UploadTickets.ByHash {
		switch {
		case !wk.Now().Before(old.Expires):
			delete(wk.UploadTickets.ByHash, hash)
		case old.User.Name == t.User.Name:
			held++
			if oldest == "" || old.Expires.Before(wk.UploadTickets.ByHash[oldest].Expires) {
				oldest = hash
			}
		}
	}
	if held >= TicketsPerUser {
		delete(wk.UploadTickets.ByHash, oldest)
	}
	wk.UploadTickets.ByHash[HashToken(ticket)] = t
	return ticket
}

// TicketStillGiven: what handed t out gives its asker still: their token
// that has every limit open for an asker that has them all, else a
// connection of their user's given just that (Less.Asker). A ticket
// spends nothing its connection no longer has: one made to only read,
// given fewer places or revoked, or a token taken back, since it was
// handed out. A list of connections that can't be read gives none.
func (wk *Wiki) TicketStillGiven(t UploadTicket) bool {
	s, a := wk.Settings(), t.User
	if a.Name == "" && s.Users == nil && s.MCPToken != "" || s.Users[a.Name] != nil && s.Users[a.Name].MCPToken != "" {
		if reflect.DeepEqual(a, Less{}.Asker(a.Name)) {
			return true
		}
	}
	grants, err := wk.ReadGrants()
	if err != nil {
		Logf("%v", err)
		return false
	}
	return slices.ContainsFunc(grants, func(g Grant) bool { return reflect.DeepEqual(a, g.Asker(g.User)) })
}
