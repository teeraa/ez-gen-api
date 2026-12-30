package facade

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeEventStore struct {
	mu       sync.Mutex
	versions map[string]map[string]string
	calls    int
	users    int
}

func (s *fakeEventStore) Versions(_ context.Context, users []uuid.UUID) (map[string]map[string]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	s.users = len(users)
	out := map[string]map[string]string{}
	for _, u := range users {
		topics := map[string]string{}
		for k, v := range s.versions[u.String()] {
			topics[k] = v
		}
		out[u.String()] = topics
	}
	return out, nil
}

func (s *fakeEventStore) set(user uuid.UUID, topic, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.versions[user.String()] == nil {
		s.versions[user.String()] = map[string]string{}
	}
	s.versions[user.String()][topic] = version
}

type userEventSent struct {
	event, version string
	topics         []string
}

func openUserEvents(t *testing.T, u *UserEvents, user uuid.UUID, seen string) (<-chan userEventSent, func()) {
	t.Helper()
	s, e := u.Watch(context.Background(), user.String())
	if e != nil {
		t.Fatal(e)
	}
	got, left, done := make(chan userEventSent, 20), make(chan struct{}), make(chan struct{})
	var once sync.Once
	go func() {
		defer close(done)
		s.Run(seen, func(event, version string, topics []string) bool {
			select {
			case <-left:
				return false
			case got <- userEventSent{event, version, topics}:
				return true
			}
		})
	}()
	t.Cleanup(func() { once.Do(func() { close(left) }) })
	return got, func() { once.Do(func() { close(left) }); u.Close(); <-done }
}

func nextUserEvent(t *testing.T, got <-chan userEventSent) userEventSent {
	t.Helper()
	select {
	case e := <-got:
		return e
	case <-time.After(2 * time.Second):
		t.Fatal("no event")
		return userEventSent{}
	}
}

func TestUserEventsTellOnlyTheUserWhoseWorkChanged(t *testing.T) {
	store := &fakeEventStore{versions: map[string]map[string]string{}}
	u := NewUserEvents(store)
	u.check, u.delay, u.gap = time.Hour, time.Millisecond, time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go u.Run(ctx)
	a, b := uuid.New(), uuid.New()
	store.set(a, "video", "1")
	gotA, closeAll := openUserEvents(t, u, a, "")
	gotB, _ := openUserEvents(t, u, b, "")
	first := nextUserEvent(t, gotA)
	if first.event != "ready" || first.version == "" || nextUserEvent(t, gotB).event != "ready" {
		t.Fatalf("%+v", first)
	}
	store.set(a, "video", "2")
	store.set(a, "points", "90")
	u.Wake()
	e := nextUserEvent(t, gotA)
	if e.event != "change" || !slices.Equal(e.topics, []string{"points", "video"}) || e.version == first.version {
		t.Fatalf("%+v", e)
	}
	u.Wake() // nothing new
	time.Sleep(30 * time.Millisecond)
	if len(gotA) != 0 || len(gotB) != 0 {
		t.Fatalf("a=%d b=%d", len(gotA), len(gotB))
	}
	store.mu.Lock()
	if store.users != 2 {
		t.Fatalf("one check covers every user, got %d", store.users)
	}
	store.mu.Unlock()
	closeAll()
	if u.mu.Lock(); u.online[a] != nil {
		t.Fatal("a user without an open page is still followed")
	}
	u.mu.Unlock()
}

func TestUserEventsReconnect(t *testing.T) {
	store := &fakeEventStore{versions: map[string]map[string]string{}}
	u, user := NewUserEvents(store), uuid.New()
	store.set(user, "film", "1")
	got, _ := openUserEvents(t, u, user, "")
	version := nextUserEvent(t, got).version
	same, _ := openUserEvents(t, u, user, version)
	nextUserEvent(t, same)
	other, _ := openUserEvents(t, u, user, "older")
	nextUserEvent(t, other)
	if e := nextUserEvent(t, other); e.event != "change" || len(e.topics) != 0 {
		t.Fatalf("%+v", e)
	}
	if len(same) != 0 {
		t.Fatal("nothing was missed")
	}
}

func TestUserEventsIdleAndLimit(t *testing.T) {
	store := &fakeEventStore{versions: map[string]map[string]string{}}
	u := NewUserEvents(store)
	u.look(context.Background())
	if store.calls != 0 {
		t.Fatal("asked the database with nobody online")
	}
	user := uuid.NewString()
	for range userEventsPerUser {
		if _, e := u.Watch(context.Background(), user); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := u.Watch(context.Background(), user); e != ErrUserEventsLimit {
		t.Fatal(e)
	}
}
