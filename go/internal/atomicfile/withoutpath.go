package atomicfile

import (
	"errors"
	"io/fs"
	"os"
)

// WithoutPath: err without the server's path to the file, which a file's or
// a link's error names: the cause alone (errors.Is finds it still), for an
// answer to a user, which names the file as it lies in the wiki's folder.
// The whole error is the log's.
func WithoutPath(err error) error {
	var path *fs.PathError
	var link *os.LinkError
	switch {
	case errors.As(err, &path):
		return path.Err
	case errors.As(err, &link):
		return link.Err
	}
	return err
}
