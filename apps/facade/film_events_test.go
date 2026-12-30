package facade

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	"github.com/google/uuid"
)

type versionStore struct {
	filmStore
	mu      sync.Mutex
	version string
	err     error
}

func (s *versionStore) set(v string, e error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.version, s.err = v, e
}
func (s *versionStore) EpisodeVersion(context.Context, string, string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.version, s.err
}
func (s *versionStore) ProgressEpisode(context.Context, *models.FilmJob, func(*models.FilmEpisode) error) error {
	return nil
}

type watchLog struct {
	mu     sync.Mutex
	events []string
}

func (l *watchLog) send(event, version string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.events = append(l.events, strings.TrimSpace(event+" "+version))
	return true
}
func (l *watchLog) seen() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return strings.Join(l.events, ",")
}
func (l *watchLog) wait(t *testing.T, want string) {
	t.Helper()
	for end := time.Now().Add(2 * time.Second); time.Now().Before(end); time.Sleep(5 * time.Millisecond) {
		if l.seen() == want {
			return
		}
	}
	t.Fatalf("events %q, want %q", l.seen(), want)
}

func TestFilmWatchTellsOnlyAboutChanges(t *testing.T) {
	store, user := &versionStore{version: "v1"}, uuid.New()
	f := NewFilmFacade(store, nil, nil, nil, nil, FilmOptions{})
	start := func(seen string) (*watchLog, chan struct{}) {
		w, e := f.WatchEpisode(context.Background(), uuid.NewString(), user.String())
		if e != nil {
			t.Fatal(e)
		}
		w.check, w.gap = time.Hour, 0 // only writes in this process wake it
		l, done := &watchLog{}, make(chan struct{})
		go func() { w.Run(seen, l.send); close(done) }()
		return l, done
	}
	first, firstDone := start("")
	again, againDone := start("v1") // reconnected with nothing missed
	first.wait(t, "ready,change v1")
	again.wait(t, "ready")

	write := func(owner uuid.UUID) {
		if e := f.store.ProgressEpisode(context.Background(), &models.FilmJob{UserID: owner}, nil); e != nil {
			t.Fatal(e)
		}
	}
	store.set("v2", nil)
	write(uuid.New())
	time.Sleep(50 * time.Millisecond)
	first.wait(t, "ready,change v1") // another user's film
	write(user)
	first.wait(t, "ready,change v1,change v2")
	again.wait(t, "ready,change v2")
	write(user) // something else of this user changed, not this episode
	time.Sleep(50 * time.Millisecond)
	first.wait(t, "ready,change v1,change v2")

	f.CloseEvents()
	f.CloseEvents()
	for _, done := range []chan struct{}{firstDone, againDone} {
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("stream survived shutdown")
		}
	}
	if len(f.events.subs) != 0 {
		t.Fatalf("subscriptions left: %v", f.events.subs)
	}
}

func TestFilmWatchSeesOtherProcessesAndEnds(t *testing.T) {
	store := &versionStore{version: "v1"}
	f := NewFilmFacade(store, nil, nil, nil, nil, FilmOptions{})
	run := func(life time.Duration) (*watchLog, chan struct{}) {
		w, e := f.WatchEpisode(context.Background(), uuid.NewString(), "u")
		if e != nil {
			t.Fatal(e)
		}
		w.check, w.life = 10*time.Millisecond, life
		l, done := &watchLog{}, make(chan struct{})
		go func() { w.Run("v1", l.send); close(done) }()
		return l, done
	}
	ended := func(done chan struct{}) {
		t.Helper()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
			t.Fatal("stream did not end")
		}
	}
	l, done := run(time.Hour)
	l.wait(t, "ready")
	store.set("", errors.New("database busy")) // a failed check is not a change
	time.Sleep(30 * time.Millisecond)
	store.set("v2", nil)
	l.wait(t, "ready,change v2")
	store.set("", ErrFilmNotFound)
	ended(done)
	store.set("v1", nil)
	_, done = run(30 * time.Millisecond)
	ended(done)
}

func TestFilmWatchLimitsAndOwnership(t *testing.T) {
	store := &versionStore{version: "v1"}
	f := NewFilmFacade(store, nil, nil, nil, nil, FilmOptions{})
	c, id := context.Background(), uuid.NewString()
	if _, e := f.WatchEpisode(c, "not-an-id", "u"); !errors.Is(e, ErrFilmNotFound) {
		t.Fatal(e)
	}
	store.set("", ErrFilmNotFound)
	if _, e := f.WatchEpisode(c, id, "u"); !errors.Is(e, ErrFilmNotFound) || len(f.events.subs) != 0 {
		t.Fatalf("refused watch keeps a subscription: %v %v", e, f.events.subs)
	}
	store.set("v1", nil)
	for range filmWatchPerUser {
		if _, e := f.WatchEpisode(c, id, "u"); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := f.WatchEpisode(c, id, "u"); !errors.Is(e, ErrFilmWatchLimit) {
		t.Fatal(e)
	}
	if _, e := f.WatchEpisode(c, id, "other"); e != nil {
		t.Fatal(e)
	}
}
