package payload

import (
	"errors"
	"os"
	"path/filepath"
)

const (
	OK        = 0
	Failure   = 10
	Exists    = 11
	Integrity = 12
	Pending   = 20
	Retained  = 21
	Busy      = 22
)

func Status(root string, inspect func() (uint32, error)) int {
	pending := false
	for _, name := range []string{"snapshot.json", "pending-python.json", "relay-state.json"} {
		fi, err := os.Lstat(filepath.Join(root, name))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil || !fi.Mode().IsRegular() {
			return Failure
		}
		pending = true
	}
	count, err := inspect()
	if err != nil {
		return Failure
	}
	if pending || count != 0 {
		return Pending
	}
	return OK
}
