// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"sync"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// subscriberBuffer is how many changes a subscriber may fall behind before
// new ones are dropped for it.
const subscriberBuffer = 256

// Change says that something in a cluster changed. It carries no data: the
// receiver refetches. Summary changes concern the cluster's summary (health,
// metrics, triage objects); the others name the kind and namespace touched.
type Change struct {
	Cluster   string
	GVR       schema.GroupVersionResource
	Namespace string
	Summary   bool
}

// Bus fans changes out to subscribers. Publishing never blocks: a subscriber
// whose buffer is full misses the change (receivers debounce and refetch, so
// a dropped invalidation is covered by the next one).
type Bus struct {
	mu   sync.RWMutex
	subs map[*subscriber]struct{}
}

type subscriber struct {
	ch   chan Change
	once sync.Once
}

// NewBus returns an empty bus.
func NewBus() *Bus {
	return &Bus{subs: map[*subscriber]struct{}{}}
}

// Subscribe returns a channel of changes and a function that unsubscribes
// and closes the channel. The function may be called more than once.
func (b *Bus) Subscribe() (<-chan Change, func()) {
	s := &subscriber{ch: make(chan Change, subscriberBuffer)}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	return s.ch, func() {
		s.once.Do(func() {
			b.mu.Lock()
			delete(b.subs, s)
			close(s.ch)
			b.mu.Unlock()
		})
	}
}

// Publish delivers c to every subscriber that has room for it.
func (b *Bus) Publish(c Change) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for s := range b.subs {
		select {
		case s.ch <- c:
		default:
		}
	}
}
