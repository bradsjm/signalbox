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
	// lines holds the newest logRingCapacity lines in arrival order.
	lines []string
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
	if len(l.lines) == logRingCapacity {
		copy(l.lines, l.lines[1:])
		l.lines = l.lines[:len(l.lines)-1]
	}
	l.lines = append(l.lines, line)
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
	// out holds the copied lines for the caller.
	out := make([]string, len(l.lines))
	copy(out, l.lines)
	return out
}

// Subscribe returns live lines and a cancel function.
func (l *LogRing) Subscribe() (<-chan string, func()) {
	// ch buffers live lines for one subscriber.
	ch := make(chan string, 128)
	// mu guards the subscriber registration.
	l.mu.Lock()
	l.subscribers[ch] = struct{}{}
	l.mu.Unlock()
	// cancel removes the subscriber and drains its channel.
	return ch, func() {
		// mu guards the subscriber removal.
		l.mu.Lock()
		defer l.mu.Unlock()
		delete(l.subscribers, ch)
		close(ch)
	}
}
