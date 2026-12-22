//go:build sqlitestore

// What an erase leaves of its rows in the database's files cleared
// (ClearErased). A row deleted stays readable where it lay until SQLite
// writes over it, a copy of it on each page a split moved it away from,
// and in the log, which holds every page as it was. So the database is
// written anew from its rows (VACUUM) and the log emptied.

package sqlitestore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"zonewiki/internal/storage"
)

// emptyLogTries: how often emptyLog asks for the log, each time as long as
// a write waits (Options.busy).
const emptyLogTries = 3

// ClearErased: storage.SpaceEraser's: the database written anew, in one
// transaction, then the log written into it and cut to nothing, both
// synced (whatever Options.NoSync says). storage.ErrBusy where another
// process writes, or a reader holds the log, for longer than it waits;
// every error says it isn't done, the rows as they were. SQLite makes a
// copy of all rows meanwhile, a file without a name in its folder for
// temporary files (SQLITE_TMPDIR, TMPDIR, else /var/tmp), and the log
// grows by as much. Every table's rowid, where it has one, is its INTEGER
// PRIMARY KEY, which a VACUUM keeps.
func (s *Store) ClearErased(ctx context.Context) error {
	c, err := s.write.Conn(ctx) // held to the end: no write of this store's comes between
	if err != nil {
		return busyOr(err)
	}
	defer c.Close()
	if _, err := c.ExecContext(ctx, "VACUUM"); err != nil {
		return busyOr(fmt.Errorf("sqlitestore: the database isn't written anew, so it still holds deleted rows: %w", err))
	}
	for try := 1; ; try++ {
		err := busyOr(s.emptyLog(ctx, c))
		if err == nil {
			return nil
		} else if !errors.Is(err, storage.ErrBusy) || try == emptyLogTries {
			return fmt.Errorf("sqlitestore: the database's log still holds deleted rows: %w", err)
		}
	}
}

// emptyLog: the log's pages all written into the database, which SQLite
// syncs, and its file cut to nothing; that cut synced here, as SQLite
// doesn't: after a power cut the old log could be back.
func (s *Store) emptyLog(ctx context.Context, c *sql.Conn) error {
	var busy, logged, written int
	if err := c.QueryRowContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &logged, &written); err != nil {
		return err
	}
	if busy != 0 {
		return fmt.Errorf("%w: a reader or another process holds it (%d of %d pages written)", storage.ErrBusy, written, logged)
	}
	f, err := os.OpenFile(s.path+"-wal", os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(s.syncLog(f), f.Close())
}
