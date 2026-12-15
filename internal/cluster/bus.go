// SPDX-License-Identifier: AGPL-3.0-or-later

package cluster

import (
	"sync"
	"sync/atomic"

	"k8s.io/apimachinery/pkg/runtime/schema"
)

// subscriberBuffer is how many changes a subscriber may fall behind before
// new ones are dropped for it.
const subscriberBuffer = 256

// Change says that something in a cluster changed. It carries no data: the
// receiver refetches. Summary changes concern the cluster's summary (health,
// metrics, triage objects); Images changes the registry information of the
// images running (no cluster); the others name the kind and namespace touched.
type Change struct {
	Cluster   string
	GVR       schema.GroupVersionResource
	Namespace string
	Summary   bool
	Images    bool
}

// Bus fans changes out to subscribers. Publishing never blocks: a subscriber
// whose buffer is full misses the change, and is marked as having missed
// some (Subscription.Overflowed). A later change does not cover a dropped
// one, which may concern another kind or namespace, so a receiver that sees
// the mark must treat everything as changed.
type Bus struct {
	mu   sync.RWMutex
	subs map[*Subscription]struct{}
}

// Subscription is one subscriber's view of a Bus.
type Subscription struct {
	// C carries the changes; it is closed by Close.
	C <-chan Change

	ch       chan Change
	bus      *Bus
	once     sync.Once
	overflow atomic.Bool
}

// NewBus returns an empty bus.
func NewBus() *Bus {
	return &Bus{subs: map[*Subscription]struct{}{}}
}

// Subscribe returns a new subscription; the caller closes it.
func (b *Bus) Subscribe() *Subscription {
	ch := make(chan Change, subscriberBuffer)
	s := &Subscription{C: ch, ch: ch, bus: b}
	b.mu.Lock()
	b.subs[s] = struct{}{}
	b.mu.Unlock()
	return s
}

// Close unsubscribes and closes C. It may be called more than once.
func (s *Subscription) Close() {
	s.once.Do(func() {
		s.bus.mu.Lock()
		delete(s.bus.subs, s)
		close(s.ch)
		s.bus.mu.Unlock()
	})
}

// Overflowed reports whether changes were dropped for this subscriber since
// the last call, and clears the mark.
func (s *Subscription) Overflowed() bool { return s.overflow.Swap(false) }

// Publish delivers c to every subscriber that has room for it, and marks
// the others as overflowed.
func (b *Bus) Publish(c Change) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	for s := range b.subs {
		select {
		case s.ch <- c:
		default:
			s.overflow.Store(true)
		}
	}
}
