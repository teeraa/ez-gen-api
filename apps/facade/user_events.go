package facade

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"log"
	"maps"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	// The stream ends on its own before the server's 150 s write timeout; the browser reconnects.
	userEventsLife = 120 * time.Second
	userEventsPing = 15 * time.Second
	// Changes made by another process, or inside a long transaction, are only seen by this check.
	userEventsCheck = 5 * time.Second
	// After a write here: long enough for its transaction to be committed.
	userEventsDelay = 250 * time.Millisecond
	// At most one check a second, however much is written.
	userEventsGap = time.Second
	// Open tabs of one user. Further ones are refused and keep polling.
	userEventsPerUser = 12
)

var ErrUserEventsLimit = errors.New("too many open event streams")

type userEventStore interface {
	Versions(ctx context.Context, users []uuid.UUID) (map[string]map[string]string, error)
}

// UserEvents tells a user's open pages which part of their work changed, so they need not ask every
// few seconds. One loop checks all users with an open page in one query; nobody online, no query.
type UserEvents struct {
	store  userEventStore
	wake   chan struct{}
	done   chan struct{}
	once   sync.Once
	mu     sync.Mutex
	online map[uuid.UUID]*userEventsOnline
	check  time.Duration
	delay  time.Duration
	gap    time.Duration
	life   time.Duration
}

type userEventsOnline struct {
	versions map[string]string
	streams  map[*UserEventStream]struct{}
}

// UserEventStream is one open page. The caller must Run it.
type UserEventStream struct {
	events  *UserEvents
	user    uuid.UUID
	signal  chan struct{}
	pending map[string]struct{} // guarded by events.mu
}

func NewUserEvents(store userEventStore) *UserEvents {
	return &UserEvents{store: store, wake: make(chan struct{}, 1), done: make(chan struct{}), online: map[uuid.UUID]*userEventsOnline{}, check: userEventsCheck, delay: userEventsDelay, gap: userEventsGap, life: userEventsLife}
}

// Wake asks for a check soon. It never blocks.
func (u *UserEvents) Wake() {
	select {
	case u.wake <- struct{}{}:
	default: // already asked
	}
}

// Close ends every stream, so that shutdown does not wait for them.
func (u *UserEvents) Close() { u.once.Do(func() { close(u.done) }) }

// Run checks for changes until ctx ends.
func (u *UserEvents) Run(ctx context.Context) {
	next := time.NewTimer(u.check)
	defer next.Stop()
	var last time.Time
	soon := false
	for {
		select {
		case <-ctx.Done():
			return
		case <-u.done:
			return
		case <-u.wake:
			if !soon {
				soon = true
				next.Reset(max(u.delay, time.Until(last.Add(u.gap))))
			}
		case <-next.C:
			soon, last = false, time.Now()
			u.look(ctx)
			next.Reset(u.check)
		}
	}
}

func (u *UserEvents) look(ctx context.Context) {
	u.mu.Lock()
	users := slices.Collect(maps.Keys(u.online))
	u.mu.Unlock()
	if len(users) == 0 {
		return
	}
	c, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	found, e := u.store.Versions(c, users)
	if e != nil {
		if ctx.Err() == nil {
			log.Printf("[events] %v", e)
		}
		return
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	for _, user := range users {
		on, now := u.online[user], found[user.String()]
		if on == nil || now == nil {
			continue
		}
		changed := changedTopics(on.versions, now)
		on.versions = now
		if len(changed) == 0 {
			continue
		}
		for s := range on.streams {
			for _, topic := range changed {
				s.pending[topic] = struct{}{}
			}
			select {
			case s.signal <- struct{}{}:
			default: // told, not yet read
			}
		}
	}
}

func changedTopics(was, now map[string]string) []string {
	var out []string
	for topic, version := range now {
		if was[topic] != version {
			out = append(out, topic)
		}
	}
	for topic := range was {
		if _, ok := now[topic]; !ok {
			out = append(out, topic)
		}
	}
	slices.Sort(out)
	return out
}

// Watch starts following a user's work.
func (u *UserEvents) Watch(c context.Context, userID string) (*UserEventStream, error) {
	user, e := uuid.Parse(userID)
	if e != nil {
		return nil, ErrValidation
	}
	found, e := u.store.Versions(c, []uuid.UUID{user})
	if e != nil {
		return nil, e
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	on := u.online[user]
	if on == nil {
		on = &userEventsOnline{versions: found[user.String()], streams: map[*UserEventStream]struct{}{}}
		u.online[user] = on
	}
	if len(on.streams) >= userEventsPerUser {
		return nil, ErrUserEventsLimit
	}
	s := &UserEventStream{events: u, user: user, signal: make(chan struct{}, 1), pending: map[string]struct{}{}}
	on.streams[s] = struct{}{}
	return s, nil
}

func (s *UserEventStream) leave() {
	u := s.events
	u.mu.Lock()
	defer u.mu.Unlock()
	if on := u.online[s.user]; on != nil {
		delete(on.streams, s)
		if len(on.streams) == 0 {
			delete(u.online, s.user)
		}
	}
}

// take returns the topics that changed since the last call and the version they lead to.
func (s *UserEventStream) take() ([]string, string) {
	u := s.events
	u.mu.Lock()
	defer u.mu.Unlock()
	topics := slices.Sorted(maps.Keys(s.pending))
	clear(s.pending)
	h := sha256.New()
	versions := u.online[s.user].versions
	for _, topic := range slices.Sorted(maps.Keys(versions)) {
		h.Write([]byte(topic + ":" + versions[topic] + "\n"))
	}
	return topics, hex.EncodeToString(h.Sum(nil)[:12])
}

// Run sends "ready" once, "change" with the topics that changed, and "ping" while nothing happens.
// seen is the version the page had before it reconnected, "" on its first connection; when it is
// not the current one, "change" comes without topics: anything may have changed. Run returns when
// send fails (the page left), on Close, or when the stream has lived long enough.
func (s *UserEventStream) Run(seen string, send func(event, version string, topics []string) bool) {
	defer s.leave()
	u := s.events
	_, version := s.take()
	if !send("ready", version, nil) {
		return
	}
	if seen != "" && seen != version && !send("change", version, nil) {
		return
	}
	end := time.NewTimer(u.life)
	defer end.Stop()
	ping := time.NewTicker(userEventsPing)
	defer ping.Stop()
	for {
		select {
		case <-u.done:
			return
		case <-end.C:
			return
		case <-s.signal:
			topics, version := s.take()
			if len(topics) > 0 && !send("change", version, topics) {
				return
			}
		case <-ping.C:
			if !send("ping", "", nil) {
				return
			}
		}
	}
}
