package coder

import (
	"bufio"
	"errors"
)

// ReadLine reads one line of a record and drops what the line holds beyond
// the limit, so a line that long no longer parses and its reader skips it.
// The last line of a source comes with the error that ended it.
func ReadLine(r *bufio.Reader, limit int) ([]byte, error) {
	var line []byte
	for {
		part, err := r.ReadSlice('\n')
		if len(line) < limit {
			line = append(line, part...)
		}
		if err == nil {
			return line, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return line, err
		}
	}
}
