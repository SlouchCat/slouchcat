package paths

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ErrOutsideRoot is returned for relative paths that could leave their root.
var ErrOutsideRoot = errors.New("path is not inside its root")

var errUnregistered = errors.New("root is not registered")

// Root is a registered directory that relative paths are resolved against.
type Root struct {
	dir string
}

// NewRoot registers dir, which must be an absolute path.
func NewRoot(dir string) (Root, error) {
	if !filepath.IsAbs(dir) {
		return Root{}, fmt.Errorf("root %q must be absolute", dir)
	}
	return Root{dir: filepath.Clean(dir)}, nil
}

// Dir returns the absolute directory of the root.
func (r Root) Dir() string { return r.dir }

// Resolve joins rel to root after rejecting every form that could leave the root.
func Resolve(root Root, rel string) (string, error) {
	if root.dir == "" {
		return "", errUnregistered
	}
	if err := CheckRel(rel); err != nil {
		return "", err
	}
	return filepath.Join(root.dir, rel), nil
}

// CheckRel checks a relative path lexically, without a root and without touching the file system:
// not empty, no NUL byte, not absolute, no ".." segment, local (filepath.IsLocal). It is the check
// Resolve runs before it joins, for a path that is stored before any root opens it.
func CheckRel(rel string) error {
	if rel == "" || strings.ContainsRune(rel, 0) || filepath.IsAbs(rel) || strings.HasPrefix(rel, "/") {
		return fmt.Errorf("%w: %q", ErrOutsideRoot, rel)
	}
	for _, seg := range strings.FieldsFunc(rel, func(r rune) bool { return r == '/' || r == filepath.Separator }) {
		if seg == ".." {
			return fmt.Errorf("%w: %q", ErrOutsideRoot, rel)
		}
	}
	if !filepath.IsLocal(rel) {
		return fmt.Errorf("%w: %q", ErrOutsideRoot, rel)
	}
	return nil
}
