package core

import (
	"log/slog"
	"strings"
	"sync"
)

// Bus carries messages between the parts of the server.
type Bus interface {
	// Publish sends to every subscriber.
	Publish(topic string, data []byte)
	// Subscribe receives topic, or everything below it when it ends in ".>".
	Subscribe(topic string, f func(topic string, data []byte)) (cancel func())
	Close()
}

type localBus struct {
	mu   sync.RWMutex
	next int
	subs map[int]localSub
}

type localSub struct {
	topic string
	ch    chan localMsg
}

type localMsg struct {
	topic string
	data  []byte
}

// NewLocalBus delivers inside the process.
func NewLocalBus() Bus { return &localBus{subs: map[int]localSub{}} }

func match(pattern, topic string) bool {
	if p, ok := strings.CutSuffix(pattern, ">"); ok {
		return strings.HasPrefix(topic, p)
	}
	return pattern == topic
}

func (b *localBus) Publish(topic string, data []byte) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for _, s := range b.subs {
		if match(s.topic, topic) {
			select {
			case s.ch <- localMsg{topic, data}:
			default:
				slog.Warn("bus subscriber is too slow, message dropped", "topic", topic)
			}
		}
	}
}

func (b *localBus) Subscribe(topic string, f func(string, []byte)) func() {
	s := localSub{topic: topic, ch: make(chan localMsg, 4096)}
	b.mu.Lock()
	b.next++
	id := b.next
	b.subs[id] = s
	b.mu.Unlock()
	go func() {
		for m := range s.ch {
			f(m.topic, m.data)
		}
	}()
	return func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if _, ok := b.subs[id]; ok {
			delete(b.subs, id)
			close(s.ch)
		}
	}
}

func (b *localBus) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for id, s := range b.subs {
		delete(b.subs, id)
		close(s.ch)
	}
}
