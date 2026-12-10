package threads

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"

	"github.com/nednella/orchestrator/internal/atomicfile"
)

// maxPinOrder bounds a pin's order key. The front end makes a key between two others, which grows by one letter only
// when they have no letter between them, so a real key stays far shorter.
const maxPinOrder = 64

// pinStore keeps the threads the owner pinned, one file per project, <dir>/<project>/pins.json: each pinned thread's
// order key, lower case letters that sort the pinned threads, the smallest first.
type pinStore struct {
	dir string

	mu   sync.Mutex
	pins map[string]map[string]string // by project key, then thread id
}

func newPinStore(dir string) *pinStore {
	return &pinStore{dir: dir, pins: map[string]map[string]string{}}
}

func (p *pinStore) path(key string) string { return filepath.Join(p.dir, key, "pins.json") }

// read needs mu. A file it cannot read is an error, so a later write never replaces pins it did not see.
func (p *pinStore) read(key string) (map[string]string, error) {
	if pins, ok := p.pins[key]; ok {
		return pins, nil
	}
	pins := map[string]string{}
	data, err := os.ReadFile(p.path(key))
	switch {
	case errors.Is(err, fs.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("reading the pinned threads: %w", err)
	default:
		if err := json.Unmarshal(data, &pins); err != nil {
			return nil, fmt.Errorf("reading the pinned threads: %w", err)
		}
	}
	p.pins[key] = pins
	return pins, nil
}

// Of is the order key of the thread's pin, "" when it is not pinned.
func (p *pinStore) Of(key, id string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	pins, err := p.read(key)
	if err != nil {
		return ""
	}
	return pins[id]
}

// Set pins the thread at order, or unpins it when order is "".
func (p *pinStore) Set(key, id, order string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	pins, err := p.read(key)
	if err != nil {
		return err
	}
	if pins[id] == order {
		return nil
	}
	next := maps.Clone(pins)
	if order == "" {
		delete(next, id)
	} else {
		next[id] = order
	}
	data, err := json.Marshal(next)
	if err != nil {
		return fmt.Errorf("encoding the pinned threads: %w", err)
	}
	if err := atomicfile.Write(p.path(key), data, 0o600); err != nil {
		return fmt.Errorf("saving the pinned threads: %w", err)
	}
	p.pins[key] = next
	return nil
}

// validPinOrder says whether order is an order key the front end makes: lower case letters, not ending in "a", since
// no key could then sort just before it.
func validPinOrder(order string) bool {
	if order == "" || len(order) > maxPinOrder || order[len(order)-1] == 'a' {
		return false
	}
	for _, c := range order {
		if c < 'a' || c > 'z' {
			return false
		}
	}
	return true
}
