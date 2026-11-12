// Package ledger is the append-only record of everything that happened.
//
// Every event carries the hash of the one before it, so a changed or removed
// line breaks the chain and Verify reports where. RAS rebuilds all of its
// state from this record, which is what makes restarts and time travel safe.
package ledger

import (
	"bufio"
	"bytes"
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
	size   int64  // bytes of the file that hold whole, synced events
	mended string // what Open put right at the end of the file, if anything
}

// Memory returns a ledger that keeps nothing on disk, starting from events.
func Memory(events ...Event) *Log {
	return &Log{events: append([]Event(nil), events...)}
}

// Open reads the ledger at path, checks its chain and opens it for appending.
// A missing file is an empty ledger.
func Open(path string) (*Log, error) {
	mended, err := mend(path)
	if err != nil {
		return nil, fmt.Errorf("ledger %s: %w", path, err)
	}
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
	return &Log{events: events, file: file, size: info.Size(), mended: mended}, nil
}

// Mended says what Open put right at the end of the file, or "" when it
// found it whole. Whoever opened the ledger should tell a person.
func (l *Log) Mended() string { return l.mended }

// maxLine is the longest line a ledger holds.
const maxLine = 4 << 20

// mend puts right the end of a file that a crash or an editor left
// without its last line's end. An event is synced before it is recorded,
// so a last line that isn't a whole event was never recorded, and is cut
// off; one that is whole only lost its line's end, which is put back.
// Either way the next event starts on a line of its own.
func mend(path string) (string, error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.Size() == 0 {
		return "", err
	}
	from := max(0, info.Size()-maxLine-1)
	tail := make([]byte, info.Size()-from)
	if _, err := file.ReadAt(tail, from); err != nil {
		return "", err
	}
	if tail[len(tail)-1] == '\n' {
		return "", nil
	}
	end := bytes.LastIndexByte(tail, '\n')
	if end < 0 && from > 0 {
		return "", fmt.Errorf("its last line is longer than %d MB", maxLine>>20)
	}
	last := tail[end+1:]
	var e Event
	if json.Unmarshal(last, &e) == nil && e.Hash != "" {
		if _, err := file.WriteAt([]byte("\n"), info.Size()); err != nil {
			return "", err
		}
		return "its last event had lost its line's end, which was put back", file.Sync()
	}
	if err := file.Truncate(from + int64(end+1)); err != nil {
		return "", err
	}
	return fmt.Sprintf("its last line, %d bytes, was cut short by a crash before it was recorded, and was taken off", len(last)), file.Sync()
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

// Continues reports why the ledger at copy may not replace the one at
// path, or nil when it may: the copy checks out and holds every event of
// the one at path, the same ones in the same order, and perhaps more. A
// chain can't tell that events were cut from its end, or that it is
// another ledger's, so this is what keeps a backup from going backwards.
func Continues(path, copy string) error {
	older, err := read(path)
	if err != nil {
		return err
	}
	newer, err := read(copy)
	if err != nil {
		return err
	}
	if err := Verify(newer); err != nil {
		return err
	}
	switch had := len(older); {
	case had == 0:
	case len(newer) < had:
		return fmt.Errorf("%s holds %d events and the copy %d; a ledger only grows", path, had, len(newer))
	case newer[had-1].Hash != older[had-1].Hash:
		return fmt.Errorf("event %d of %s is not the copy's: the copy is of another ledger, or of one that was changed", had, path)
	}
	return nil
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
