package eventbus

import "sync"

// Publish runs subscribers in registration order. Power handoffs must finish before returning.
type Bus struct {
	mu       sync.RWMutex
	handlers map[string][]func(any)
}

func (b *Bus) On(topic string, f func(any)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.handlers == nil {
		b.handlers = make(map[string][]func(any))
	}
	b.handlers[topic] = append(b.handlers[topic], f)
}
func (b *Bus) Publish(topic string, v any) {
	b.mu.RLock()
	hs := b.handlers[topic]
	b.mu.RUnlock()
	for _, h := range hs {
		h(v)
	}
}
