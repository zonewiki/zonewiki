// Upload tickets: the right to send one file over HTTP, which upload_file
// (mcpfiles.go) hands an assistant, kept by the wiki in memory until the
// upload door spends it (takeUploadTicket, mcpfilesweb.go).
package main

import "time"

// uploadTicket: the right to send one file over HTTP, which upload_file
// hands an assistant that has the file on disk and a shell: a tool call
// carries a file only as text in the model's context, and the token routes
// below need the MCP token, which an assistant connected over OAuth never
// holds. It is far less than that token: one POST /api/upload, of the file
// and to the place the call named, within ticketLifetime, as the asker the
// call came from (so with what its connection was given less). Kept in
// memory by its hash, as an authorization code is (oauth.go): a restart
// drops the few that are open.
type uploadTicket struct {
	user    asker
	via     string // the connection's name, for the commit (mcpMark)
	name    string // the file's name in the wiki, whatever it is called on disk
	page    string // where it goes, as upload_file's page said
	task    string // or the task whose file it is (its whole id)
	expires time.Time
}

const (
	ticketLifetime = 5 * time.Minute
	// ticketPrefix tells a ticket from a token, for the refusal of a spent one.
	ticketPrefix = "upload-"
	// ticketsPerUser: how many a user's assistants hold at once; one more
	// ends the oldest, so asking can't fill the memory.
	ticketsPerUser = 20
)

func (wk *Wiki) newUploadTicket(t uploadTicket) string {
	ticket := ticketPrefix + newToken()
	t.expires = wk.now().Add(ticketLifetime)
	wk.uploadTickets.Lock()
	defer wk.uploadTickets.Unlock()
	held, oldest := 0, ""
	for hash, old := range wk.uploadTickets.byHash {
		switch {
		case !wk.now().Before(old.expires):
			delete(wk.uploadTickets.byHash, hash)
		case old.user.Name == t.user.Name:
			held++
			if oldest == "" || old.expires.Before(wk.uploadTickets.byHash[oldest].expires) {
				oldest = hash
			}
		}
	}
	if held >= ticketsPerUser {
		delete(wk.uploadTickets.byHash, oldest)
	}
	wk.uploadTickets.byHash[hashToken(ticket)] = t
	return ticket
}
