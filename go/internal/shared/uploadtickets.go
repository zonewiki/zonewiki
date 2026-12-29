// Upload tickets: the right to send one file over HTTP, which upload_file
// (mcpfiles.go) hands an assistant, kept by the wiki in memory until the
// upload door spends it (takeUploadTicket, mcpfilesweb.go).

package shared

import "zonewiki/internal/access"
import "zonewiki/internal/store"
import "zonewiki/internal/people"

import "time"

// UploadTicket: the right to send one file over HTTP, which upload_file
// hands an assistant that has the file on disk and a shell: a tool call
// carries a file only as text in the model's context, and the token routes
// below need the MCP token, which an assistant connected over OAuth never
// holds. It is far less than that token: one POST /api/upload, of the file
// and to the place the call named, within TicketLifetime, as the asker the
// call came from (so with what its connection was given less), while what
// it was handed out under still lets that asker in (Handed). Kept in
// memory by its hash, as an authorization code is (oauth.go): a restart
// drops the few that are open.
// Open to the doors as a type they are handed.
//
//zone:door
type UploadTicket struct {
	User access.Asker
	Handed
	Via     string // the connection's name, for the commit (mcpMark)
	Name    string // the file's name in the wiki, whatever it is called on disk
	Page    string // where it goes, as upload_file's page said
	Task    string // or the task whose file it is (its id with its space, or alone while no task has it: TaskUploadNamed)
	Expires time.Time
}

// Handed: the way in a ticket was asked for, which must still be there
// when it is spent, and gives the asker it is spent as then: a connection
// (Grant, its ID; changed since, the ticket has what it has now), or else
// the user's MCP token (Token, as the settings keep it: another one put in
// its place ends the ticket).
// Open to the doors as a type they fill.
//
//zone:door
type Handed struct{ Grant, Token string }

const (
	// TicketLifetime: how long a ticket may be spent after upload_file handed
	// it out.
	// Open to the doors as a constant.
	//
	//zone:door
	TicketLifetime = 5 * time.Minute
	// TicketPrefix tells a ticket from a token, for the refusal of a spent one.
	// Open to the doors as a constant.
	//
	//zone:door
	TicketPrefix = "upload-"
	// TicketsPerUser: how many a user's assistants hold at once; one more
	// ends the oldest, so asking can't fill the memory.
	// Open to the doors as a constant.
	//
	//zone:door
	TicketsPerUser = 20
)

// NewUploadTicket: a ticket for t, to hand out once: the wiki keeps its hash
// alone. It ends after TicketLifetime, and as the oldest of a user's when
// they would hold more than TicketsPerUser. It keeps its user without the
// settings their call was let in under (Asker.Since): the upload is let in
// anew (ticketAsker), and old settings aren't held in memory for it. It
// takes UploadTickets' lock.
func (sh *Shared) NewUploadTicket(t UploadTicket) string {
	ticket := TicketPrefix + store.NewToken()
	t.User.Since = nil
	t.Expires = sh.Now().Add(TicketLifetime)
	sh.UploadTickets.Lock()
	defer sh.UploadTickets.Unlock()
	held, oldest := 0, ""
	for hash, old := range sh.UploadTickets.ByHash {
		switch {
		case !sh.Now().Before(old.Expires):
			delete(sh.UploadTickets.ByHash, hash)
		case old.User.Name == t.User.Name:
			held++
			if oldest == "" || old.Expires.Before(sh.UploadTickets.ByHash[oldest].Expires) {
				oldest = hash
			}
		}
	}
	if held >= TicketsPerUser {
		delete(sh.UploadTickets.ByHash, oldest)
	}
	sh.UploadTickets.ByHash[people.HashToken(ticket)] = t
	return ticket
}
