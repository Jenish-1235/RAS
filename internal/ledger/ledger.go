// Package ledger is the append-only record of everything that happened.
//
// Every event carries the hash of the one before it, so a changed or removed
// line breaks the chain and Verify reports where. RAS rebuilds all of its
// state from this record, which is what makes restarts and time travel safe.
package ledger

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// Event is one fact. Summary is the sentence people and agents read; Data is
// the structured detail the engine replays.
type Event struct {
	Seq     int64           `json:"seq"`
	At      time.Time       `json:"at"`
	Type    string          `json:"type"`
	Actor   string          `json:"actor"`
	Service string          `json:"service,omitempty"`
	Release string          `json:"release,omitempty"`
	Summary string          `json:"summary"`
	Data    json.RawMessage `json:"data,omitempty"`
	Prev    string          `json:"prev"`
	Hash    string          `json:"hash"`
}

// Log is a ledger held in memory and, when opened from a path, on disk.
type Log struct {
	mu     sync.Mutex
	events []Event
	file   *os.File
	size   int64 // bytes of the file that hold whole, synced events
}

// Memory returns a ledger that keeps nothing on disk, starting from events.
func Memory(events ...Event) *Log {
	return &Log{events: append([]Event(nil), events...)}
}

// Open reads the ledger at path, checks its chain and opens it for appending.
// A missing file is an empty ledger.
func Open(path string) (*Log, error) {
	events, err := read(path)
	if err != nil {
		return nil, err
	}
	if err := Verify(events); err != nil {
		return nil, fmt.Errorf("ledger %s: %w", path, err)
	}
	file, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	return &Log{events: events, file: file, size: info.Size()}, nil
}

// Check verifies the ledger at path without opening it for writing, and
// returns how many events it holds and the hash of the last one. A chain
// can't tell that events were cut from its end, so that hash is the thing
// to compare with a copy kept elsewhere.
func Check(path string) (count int, head string, err error) {
	if _, err := os.Stat(path); err != nil {
		return 0, "", err
	}
	events, err := read(path)
	if err != nil {
		return 0, "", err
	}
	if err := Verify(events); err != nil {
		return 0, "", err
	}
	if len(events) > 0 {
		head = events[len(events)-1].Hash
	}
	return len(events), head, nil
}

func read(path string) ([]Event, error) {
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	defer file.Close()

	var events []Event
	lines := bufio.NewScanner(file)
	lines.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for lines.Scan() {
		var e Event
		if err := json.Unmarshal(lines.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("ledger %s, line %d: %w", path, len(events)+1, err)
		}
		events = append(events, e)
	}
	return events, lines.Err()
}

// Append seals e onto the end of the chain and returns it with its sequence
// number and hash. On disk, the event is synced before Append returns.
func (l *Log) Append(e Event) (Event, error) {
	l.mu.Lock()
	defer l.mu.Unlock()

	e.Seq = int64(len(l.events)) + 1
	e.At = e.At.UTC().Round(0)
	e.Prev = ""
	if n := len(l.events); n > 0 {
		e.Prev = l.events[n-1].Hash
		// Replaying up to a moment relies on events being in time order, and a
		// clock can step back.
		if e.At.Before(l.events[n-1].At) {
			e.At = l.events[n-1].At
		}
	}
	hash, err := seal(e)
	if err != nil {
		return Event{}, err
	}
	e.Hash = hash

	if l.file != nil {
		line, err := json.Marshal(e)
		if err != nil {
			return Event{}, err
		}
		line = append(line, '\n')
		_, err = l.file.Write(line)
		if err == nil {
			err = l.file.Sync()
		}
		if err != nil {
			// The line may be on disk, whole or in part, and it is not in
			// memory. Left there, the next event would repeat its number and
			// the file would never open again. So the file is cut back.
			if cut := l.file.Truncate(l.size); cut != nil {
				return Event{}, fmt.Errorf("write the ledger: %w; and the file could not be put back (%v), so stop RAS and check it with `ras ledger verify`", err, cut)
			}
			return Event{}, fmt.Errorf("write the ledger: %w", err)
		}
		l.size += int64(len(line))
	}
	l.events = append(l.events, e)
	return e, nil
}

// Events returns a copy of every event, oldest first.
func (l *Log) Events() []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	return append([]Event(nil), l.events...)
}

// Close releases the file, if there is one.
func (l *Log) Close() error {
	if l.file == nil {
		return nil
	}
	return l.file.Close()
}

// Verify walks the chain and reports the first event that doesn't fit.
func Verify(events []Event) error {
	prev := ""
	for i, e := range events {
		switch {
		case e.Seq != int64(i)+1:
			return fmt.Errorf("event %d is out of order (it says %d)", i+1, e.Seq)
		case e.Prev != prev:
			return fmt.Errorf("event %d doesn't follow the one before it", e.Seq)
		}
		if hash, err := seal(e); err != nil || e.Hash != hash {
			return fmt.Errorf("event %d was changed after it was written", e.Seq)
		}
		prev = e.Hash
	}
	return nil
}

// seal hashes an event together with the hash of the one before it.
func seal(e Event) (string, error) {
	e.Hash = ""
	body, err := json.Marshal(e)
	if err != nil {
		return "", fmt.Errorf("event %d can't be encoded: %w", e.Seq, err)
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:]), nil
}
