package docker

import (
	"sync"
)

// logRingCapacity is the number of retained log lines per container.
const logRingCapacity = 5000

// LogRing is a bounded log buffer with live subscribers.
type LogRing struct {
	// mu guards lines and subscribers.
	mu sync.Mutex
	// lines holds the newest logRingCapacity lines in a circular buffer.
	lines []string
	// oldest indexes the first retained line, zero until the buffer wraps.
	oldest int
	// subscribers receives live lines; drops for slow readers.
	subscribers map[chan string]struct{}
}

// NewLogRing creates an empty log ring buffer.
func NewLogRing() *LogRing {
	return &LogRing{subscribers: map[chan string]struct{}{}}
}

// Push appends one line, dropping the oldest beyond capacity.
func (l *LogRing) Push(line string) {
	// mu guards the ring and subscriber fan-out.
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.lines) < logRingCapacity {
		l.lines = append(l.lines, line)
	} else {
		l.lines[l.oldest] = line
		l.oldest = (l.oldest + 1) % logRingCapacity
	}
	for ch := range l.subscribers {
		select {
		case ch <- line:
		default:
		}
	}
}

// Lines returns a copy of the buffered lines oldest first.
func (l *LogRing) Lines() []string {
	// mu guards the ring read.
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.linesLocked()
}

// linesLocked copies both parts of the ring in arrival order while the caller holds mu.
func (l *LogRing) linesLocked() []string {
	// out keeps the snapshot independent of later writes.
	out := make([]string, 0, len(l.lines))
	out = append(out, l.lines[l.oldest:]...)
	return append(out, l.lines[:l.oldest]...)
}

// Follow returns the buffered lines oldest first together with a live
// channel and its cancel function. The copy and the registration happen under
// one lock, so every line is either in the backlog or on the channel, never both.
func (l *LogRing) Follow() ([]string, <-chan string, func()) {
	// ch buffers live lines for one subscriber.
	ch := make(chan string, 128)
	// mu guards the ring copy and the subscriber registration.
	l.mu.Lock()
	// backlog holds the copied buffered lines.
	backlog := l.linesLocked()
	l.subscribers[ch] = struct{}{}
	l.mu.Unlock()
	// cancel removes the subscriber and drains its channel.
	return backlog, ch, func() {
		// mu guards the subscriber removal.
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.subscribers, ch)
		close(ch)
	}
}
