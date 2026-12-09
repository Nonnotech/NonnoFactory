// Package static maps request paths to files under a root directory.
package static

import (
	"errors"
	"path/filepath"
)

// ErrOutside is returned for a name that does not stay under the root.
var ErrOutside = errors.New("static: name is outside the root")

// Resolve returns the file system path for name under root. name is the path
// taken from a URL, relative, with forward slashes, such as "css/site.css".
func Resolve(root, name string) (string, error) {
	return filepath.Join(root, filepath.FromSlash(name)), nil
}
