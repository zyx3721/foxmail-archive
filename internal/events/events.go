// Package events is a tiny in-process pub/sub bus used by SSE endpoints.
package events

import "sync"

type Bus struct {
	mu   sync.Mutex
	subs map[chan string]struct{}
}

func New() *Bus {
	return &Bus{subs: map[chan string]struct{}{}}
}

// Publish delivers an event name to every subscriber without blocking. Slow subscribers
// drop the oldest pending event so the UI can catch up on its next poll.
func (b *Bus) Publish(event string) {
	if b == nil || event == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	for ch := range b.subs {
		select {
		case ch <- event:
		default:
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- event:
			default:
			}
		}
	}
}

func (b *Bus) Subscribe() (chan string, func()) {
	ch := make(chan string, 64)
	b.mu.Lock()
	b.subs[ch] = struct{}{}
	b.mu.Unlock()
	cancel := func() {
		b.mu.Lock()
		delete(b.subs, ch)
		b.mu.Unlock()
	}
	return ch, cancel
}
