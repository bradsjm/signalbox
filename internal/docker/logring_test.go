// Contract: LogRing keeps the newest 5000 lines, copies on read, never
// blocks the producer when a subscriber is slow, and Follow splits every line
// into the backlog or the live channel, never both.
// Defect: an unbounded buffer would grow with container output, and a
// blocking fan-out would stall the attach demux goroutine behind one slow
// SSE reader. No stronger test covers this: integration tests only check
// that lines arrive, never the capacity bound or the drop behavior. A
// backlog read after the subscription repeats a line at the seam; no other
// test covers the backlog and live split.
package docker

import (
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// TestLogRingCapacity checks that overflow keeps the newest 5000 lines.
func TestLogRingCapacity(t *testing.T) {
	// ring holds the buffer under test.
	ring := NewLogRing()
	for i := range 5100 {
		ring.Push(fmt.Sprintf("line-%d", i))
	}
	// lines holds the retained copy.
	lines := ring.Lines()
	if len(lines) != 5000 {
		t.Fatalf("len(Lines()) = %d, want 5000", len(lines))
	}
	if lines[0] != "line-100" || lines[4999] != "line-5099" {
		t.Fatalf("Lines() bounds = %q..%q, want line-100..line-5099", lines[0], lines[4999])
	}
}

// TestLogRingSlowSubscriber checks that a slow subscriber never blocks Push.
func TestLogRingSlowSubscriber(t *testing.T) {
	// ring holds the buffer under test.
	ring := NewLogRing()
	// sub holds a subscribed channel that is never read.
	_, sub, cancel := ring.Follow()
	defer cancel()
	// finished closes when the producer push loop completes.
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		for i := range 500 {
			ring.Push(fmt.Sprintf("line-%d", i))
		}
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatalf("producer blocked by a slow subscriber; sub buffered %d", len(sub))
	}
}

// TestPushLinesCapsLongLines checks that output without newlines never makes a
// ring line or the partial buffer longer than 4096 bytes. Defect: an uncapped
// partial line grows without bound and is copied on every write.
func TestPushLinesCapsLongLines(t *testing.T) {
	// run pushes chunks and a final newline, then returns the ring lines and buffer length.
	run := func(chunks []string) ([]string, int) {
		// ring holds the lines under test.
		ring := NewLogRing()
		// buf holds the partial line.
		var buf strings.Builder
		for _, c := range chunks {
			pushLines(ring, &buf, c)
			if buf.Len() > 4096 {
				t.Fatalf("buf.Len() = %d, want <= 4096", buf.Len())
			}
		}
		pushLines(ring, &buf, "\n")
		return ring.Lines(), buf.Len()
	}

	// total holds the byte count of the ASCII stream.
	const total = 1 << 20
	// chunks holds 1 KiB writes.
	var chunks []string
	for range total / 1024 {
		chunks = append(chunks, strings.Repeat("a", 1024))
	}
	lines, rest := run(chunks)
	// sum holds the bytes across ring lines.
	sum := 0
	for _, l := range lines {
		if len(l) > 4096 {
			t.Fatalf("line length = %d, want <= 4096", len(l))
		}
		sum += len(l)
	}
	if sum != total || rest != 0 {
		t.Fatalf("sum = %d, buf = %d, want %d and 0", sum, rest, total)
	}

	// A 3-byte rune straddles the cut point at byte 4096.
	lines, _ = run([]string{strings.Repeat("a", 4095) + "€€"})
	if len(lines) < 2 {
		t.Fatalf("lines = %d, want the long line split", len(lines))
	}
	for _, l := range lines {
		if len(l) > 4096 || !utf8.ValidString(l) {
			t.Fatalf("line len %d valid=%v, want <= 4096 and valid UTF-8", len(l), utf8.ValidString(l))
		}
	}
}

// TestLogRingFollowSplitsBacklogAndLiveWithoutOverlap checks that a line is
// either in the backlog or on the live channel. Defect: a backlog read after
// the subscription can repeat a line that the channel also carries.
func TestLogRingFollowSplitsBacklogAndLiveWithoutOverlap(t *testing.T) {
	ring := NewLogRing()
	ring.Push("before-1")
	ring.Push("before-2")
	backlog, live, cancel := ring.Follow()
	defer cancel()
	ring.Push("after-1")
	if len(backlog) != 2 || backlog[0] != "before-1" || backlog[1] != "before-2" {
		t.Fatalf("backlog = %v, want [before-1 before-2]", backlog)
	}
	if len(live) != 1 {
		t.Fatalf("live holds %d lines, want only after-1", len(live))
	}
	if got := <-live; got != "after-1" {
		t.Fatalf("live line = %q, want after-1", got)
	}
}
