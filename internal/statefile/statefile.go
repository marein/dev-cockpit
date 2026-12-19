// Package statefile reads and writes the small JSON state files in the
// dev-cockpit state directory. Reads go through the file on every call and
// writes are atomic via a temp file rename, so several processes sharing a
// state dir stay consistent and a fresh process picks up the latest values.
// A file that exists but does not parse is quarantined as <path>.broken and
// treated as absent, so a later save can never silently overwrite state that
// is still recoverable from the broken file.
package statefile

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"time"
)

// Load unmarshals path into v. A missing or empty file leaves v untouched,
// a corrupt file is quarantined and logged.
func Load(path string, v any) {
	if err := Read(path, v); err != nil {
		log.Printf("statefile: %v", err)
	}
}

// Read is Load for a caller that writes back what it read. It reports a file
// that is there but could not be read, so a read, modify and write never
// replaces state it did not see. A missing or empty file is no error, and a
// corrupt one is quarantined like Load does and reads as absent.
func Read(path string, v any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("read %s: %w", path, err)
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, v); err != nil {
		broken := path + ".broken"
		if renameErr := os.Rename(path, broken); renameErr != nil {
			return fmt.Errorf("%s is corrupt (%v) and could not be quarantined: %w", path, err, renameErr)
		}
		log.Printf("statefile: %s is corrupt (%v), quarantined as %s", path, err, broken)
	}
	return nil
}

// Save writes v to path atomically with the given file mode and logs a
// failure, for a caller that has nothing to do about one.
func Save(path string, mode os.FileMode, v any) {
	if err := Write(path, mode, v); err != nil {
		log.Printf("statefile: %v", err)
	}
}

// Write is Save for a caller that has to know whether the file landed, one
// that announces the write, say: a failure leaves the file as it was.
func Write(path string, mode os.FileMode, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create dir for %s: %w", path, err)
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal %s: %w", path, err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return fmt.Errorf("replace %s: %w", path, err)
	}
	return nil
}

// Remove deletes the file at path, one that is not there is gone already.
func Remove(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

const idBytes = 8

// NewID returns a short random identifier for state entries.
func NewID() string {
	var raw [idBytes]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("150405.000000000")))
	}
	return hex.EncodeToString(raw[:])
}

// DerivedID returns an identifier shaped like NewID for an entry that leaves
// and comes back, the same parts give the same one again. One that taken
// holds moves it to the next derivation, so it never takes another entry's.
func DerivedID(taken map[string]bool, parts ...string) string {
	for n := 0; ; n++ {
		h := sha256.New()
		h.Write([]byte(strconv.Itoa(n)))
		for _, part := range parts {
			h.Write([]byte{0})
			h.Write([]byte(part))
		}
		if id := hex.EncodeToString(h.Sum(nil)[:idBytes]); !taken[id] {
			return id
		}
	}
}
