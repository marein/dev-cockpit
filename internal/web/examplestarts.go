package web

import "sync"

// exampleStarts keeps what each example started last, by a key its area finds
// it with. A second post, from a double tap or a page that stood open, leads
// there while it stands.
type exampleStarts struct {
	mu   sync.Mutex
	keys map[string]string
}

// once answers the address of what the example started. standing answers the
// address behind a key, "" once it is gone. start makes a new one.
func (e *exampleStarts) once(example string, standing func(key string) string, start func() (at, key string, err error)) (string, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if key := e.keys[example]; key != "" {
		if at := standing(key); at != "" {
			return at, nil
		}
	}
	at, key, err := start()
	if err != nil {
		return "", err
	}
	if e.keys == nil {
		e.keys = map[string]string{}
	}
	e.keys[example] = key
	return at, nil
}
