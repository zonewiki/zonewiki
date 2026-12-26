// The mail folder (docs/spec/deployment.md, The mail folder): with
// ZONE_MAIL_SPOOL Zonewiki sends no mail itself. It writes each one as a
// file into .zone/outbox/, and whoever runs it sends what is there and
// takes the file away: a host whose Zonewiki has no network, or one with a
// relay of its own. A file is whole or not there (written beside the
// folder, then renamed into it), owner-only, and named so that the oldest
// sorts first. Nobody fetching them mustn't fill the wiki: with
// SpoolMax files waiting, a new mail is dropped, and the log says so; a
// problem report, which any user sends and which may have a picture, with
// reportSpoolMax.

package store

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"zonewiki/internal/mdtext"
	"zonewiki/internal/people"
)

// spoolDirName: the mail folder, in .zone/.
const spoolDirName = "outbox"

// SpoolMax: the mails that wait in the folder, at most.
const SpoolMax = 500

// reportSpoolMax: the mails that may wait before a problem report is
// refused: reports fill neither the disk nor the room of the other mail.
const reportSpoolMax = SpoolMax / 10

// SpooledMail: a mail as its file holds it. Who sends it writes the
// headers; the first four fields are all Zonewiki says, but in a problem
// report (web's report.go), which has a reply address and may have a
// picture. Any other mail's file has the four alone.
// Open to the doors as a type they are handed or fill.
//
//zone:door
type SpooledMail struct {
	To      string `json:"to"`      // one address
	Subject string `json:"subject"` // one line
	Body    string `json:"body"`    // plain text
	At      string `json:"at"`      // when it was written, UTC (RFC 3339)

	ReplyTo     string `json:"reply_to,omitempty"`     // one address, typed by the user
	Picture     []byte `json:"picture,omitempty"`      // the picture's bytes, base64
	PictureType string `json:"picture_type,omitempty"` // image/png, image/jpeg or image/webp
}

// spoolName: a mail's file name: the time to the nanosecond, UTC, and
// random characters ("20261125T193248.000000001Z-0123456789abcdef.json").
func spoolName(t time.Time) string {
	id := make([]byte, 8)
	_, _ = rand.Read(id)
	return t.UTC().Format("20060102T150405.000000000Z") + "-" + hex.EncodeToString(id) + ".json"
}

// OneLine: a title as a mail's subject and one line of its text.
func OneLine(s string) string {
	return mdtext.RunePrefix(strings.Join(strings.Fields(s), " "), 120)
}

// SpoolMail writes a mail into the mail folder; one with a ReplyTo is a
// problem report.
func (st *Store) SpoolMail(l Letter) error {
	st.spoolMu.Lock()
	defer st.spoolMu.Unlock()
	dir := st.StatePath(spoolDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	waiting, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	most := SpoolMax
	if l.ReplyTo != "" {
		most = reportSpoolMax
	}
	if len(waiting) >= most {
		return &mailError{"mail folder full", fmt.Errorf("the mail folder %s holds %d mails that nobody fetched: dropped the mail to %s (%s)",
			filepath.Join(people.StateDirName, spoolDirName), len(waiting), l.To, OneLine(l.Subject))}
	}
	t := st.Now()
	b, err := json.Marshal(SpooledMail{To: l.To, Subject: strings.Join(strings.Fields(l.Subject), " "),
		Body: strings.ReplaceAll(l.Body, "\r", ""), At: t.UTC().Format(time.RFC3339),
		ReplyTo: l.ReplyTo, Picture: l.Picture, PictureType: l.PictureType})
	if err != nil {
		return err
	}
	name := spoolName(t)
	// Beside the folder, not in it: whoever empties the folder never sees
	// half a mail, nor a file it doesn't know.
	tmp := st.StatePath(spoolDirName + "-" + name + ".tmp")
	err = os.WriteFile(tmp, append(b, '\n'), 0o600)
	if err == nil {
		err = os.Rename(tmp, filepath.Join(dir, name))
	}
	if err != nil {
		os.Remove(tmp) // on a full disk it holds a part of the mail
	}
	return err
}
