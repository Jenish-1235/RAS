package ledger

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAFileLedgerSurvivesReopeningWithItsChainIntact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.jsonl")
	log, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	for _, summary := range []string{"first", "second", "third"} {
		if _, err := log.Append(Event{At: at, Type: "test", Actor: "you", Summary: summary}); err != nil {
			t.Fatal(err)
		}
	}
	log.Close()

	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	events := reopened.Events()
	if len(events) != 3 || events[2].Prev != events[1].Hash || events[0].Prev != "" {
		t.Fatalf("reopened %d events with a broken chain", len(events))
	}
	if next, _ := reopened.Append(Event{At: at, Type: "test", Summary: "fourth"}); next.Seq != 4 || next.Prev != events[2].Hash {
		t.Fatalf("appended seq %d, want 4 chained to the third", next.Seq)
	}
}

func TestAChangedOrRemovedLineIsCaught(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.jsonl")
	log, _ := Open(path)
	for _, summary := range []string{"approved by a person", "second", "third"} {
		if _, err := log.Append(Event{Type: "test", Summary: summary}); err != nil {
			t.Fatal(err)
		}
	}
	log.Close()
	original, _ := os.ReadFile(path)

	cases := map[string]string{
		"an edited event":  strings.Replace(string(original), "approved by a person", "approved by nobody", 1),
		"a removed event":  strings.Join(strings.SplitAfter(string(original), "\n")[1:], ""),
		"a reordered pair": swapFirstTwoLines(string(original)),
	}
	for name, tampered := range cases {
		t.Run(name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tampered), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := Open(path); err == nil {
				t.Fatal("Open accepted a ledger that was tampered with")
			}
		})
	}
}

func swapFirstTwoLines(s string) string {
	lines := strings.SplitAfter(s, "\n")
	lines[0], lines[1] = lines[1], lines[0]
	return strings.Join(lines, "")
}

func TestCheckReadsWithoutCreatingAndReturnsTheLastHash(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ledger.jsonl")
	if _, _, err := Check(path); err == nil {
		t.Fatal("Check accepted a ledger that isn't there")
	}
	if _, err := os.Stat(path); err == nil {
		t.Fatal("Check created the file it was asked to check")
	}

	log, _ := Open(path)
	var last Event
	for _, summary := range []string{"first", "second"} {
		last, _ = log.Append(Event{Type: "test", Summary: summary})
	}
	log.Close()
	count, head, err := Check(path)
	if err != nil || count != 2 || head != last.Hash {
		t.Fatalf("Check = %d events, head %q, err %v; want 2 and the last event's hash", count, head, err)
	}
}

func TestEventsNeverGoBackInTime(t *testing.T) {
	log := Memory()
	noon := time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)
	log.Append(Event{At: noon, Type: "test"})
	late, _ := log.Append(Event{At: noon.Add(-time.Hour), Type: "test"}) // the clock stepped back
	if late.At.Before(noon) {
		t.Fatalf("an event was recorded at %s, before the one in front of it", late.At)
	}
}
