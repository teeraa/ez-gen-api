package facade

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/models"
	repo "github.com/ez-gen/ez-gen-api/apps/repositories"
)

const (
	// The stream ends on its own before the server's 150 s write timeout; the browser reconnects.
	filmWatchLife = 120 * time.Second
	// Changes made by another process (FILM_WORKERS=0 here) are only seen by this check.
	filmWatchCheck = 5 * time.Second
	// Several shots report progress at once; the page reloads at most this often.
	filmWatchGap  = 2 * time.Second
	filmWatchPing = 15 * time.Second
	// Open tabs of one user. Further ones are refused and keep polling.
	filmWatchPerUser = 12
)

var ErrFilmWatchLimit = errors.New("too many open film streams")

// filmEvents wakes a user's open streams when one of their films changes in this process. It
// carries no data: a stream compares the episode's version before it tells the browser.
type filmEvents struct {
	mu     sync.Mutex
	subs   map[string]map[chan struct{}]struct{}
	done   chan struct{}
	closed bool
}

func newFilmEvents() *filmEvents {
	return &filmEvents{subs: map[string]map[chan struct{}]struct{}{}, done: make(chan struct{})}
}

func (e *filmEvents) subscribe(user string) (chan struct{}, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.subs[user]) >= filmWatchPerUser {
		return nil, false
	}
	if e.subs[user] == nil {
		e.subs[user] = map[chan struct{}]struct{}{}
	}
	ch := make(chan struct{}, 1)
	e.subs[user][ch] = struct{}{}
	return ch, true
}

func (e *filmEvents) unsubscribe(user string, ch chan struct{}) {
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.subs[user], ch)
	if len(e.subs[user]) == 0 {
		delete(e.subs, user)
	}
}

func (e *filmEvents) publish(user string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for ch := range e.subs[user] {
		select {
		case ch <- struct{}{}:
		default: // already told, not yet read
		}
	}
}

func (e *filmEvents) close() {
	e.mu.Lock()
	defer e.mu.Unlock()
	if !e.closed {
		e.closed = true
		close(e.done)
	}
}

// filmEventStore publishes after every successful write the studio shows.
type filmEventStore struct {
	filmStore
	events *filmEvents
}

func (s filmEventStore) told(user string, e error) error {
	if e == nil {
		s.events.publish(user)
	}
	return e
}

func (s filmEventStore) CreateElement(c context.Context, el *models.FilmElement, key, hash string, fn func(*models.FilmElement, repo.FilmAssetLoader) error) (*models.FilmElement, error) {
	out, e := s.filmStore.CreateElement(c, el, key, hash, fn)
	return out, s.told(el.UserID.String(), e)
}

func (s filmEventStore) ChangeElement(c context.Context, id, user, key, hash string, fn func(*models.FilmElement, *models.DirectorSeries, repo.FilmAssetLoader) ([]models.FilmJob, error)) (*models.FilmElement, error) {
	out, e := s.filmStore.ChangeElement(c, id, user, key, hash, fn)
	return out, s.told(user, e)
}

func (s filmEventStore) ChangeEpisode(c context.Context, id, user, key, hash string, fn func(*models.FilmEpisode, *models.DirectorProject, *models.DirectorSeries, []models.FilmElement) ([]models.FilmJob, error)) (*models.FilmEpisode, error) {
	out, e := s.filmStore.ChangeEpisode(c, id, user, key, hash, fn)
	return out, s.told(user, e)
}

func (s filmEventStore) CompleteElement(c context.Context, j *models.FilmJob, id, status string, refund bool, fn func(*models.FilmElement) error) error {
	return s.told(j.UserID.String(), s.filmStore.CompleteElement(c, j, id, status, refund, fn))
}

func (s filmEventStore) MarkElementProcessing(c context.Context, j *models.FilmJob, id string) error {
	return s.told(j.UserID.String(), s.filmStore.MarkElementProcessing(c, j, id))
}

func (s filmEventStore) CompleteEpisode(c context.Context, j *models.FilmJob, status string, refund bool, fn func(*models.FilmEpisode) error) error {
	return s.told(j.UserID.String(), s.filmStore.CompleteEpisode(c, j, status, refund, fn))
}

func (s filmEventStore) ProgressEpisode(c context.Context, j *models.FilmJob, fn func(*models.FilmEpisode) error) error {
	return s.told(j.UserID.String(), s.filmStore.ProgressEpisode(c, j, fn))
}

func (s filmEventStore) CompletePlan(c context.Context, j *models.FilmJob, fn func(*models.FilmEpisode, []models.FilmElement, *models.DirectorSeries) ([]models.FilmElement, error)) error {
	return s.told(j.UserID.String(), s.filmStore.CompletePlan(c, j, fn))
}

// FilmWatch follows one episode for one open page.
type FilmWatch struct {
	facade        *FilmFacade
	project, user string
	version       string
	changes       chan struct{}
	life          time.Duration
	check         time.Duration
	gap           time.Duration
}

// WatchEpisode starts following an episode of the user. The caller must Run the watch.
func (f *FilmFacade) WatchEpisode(c context.Context, projectID, user string) (*FilmWatch, error) {
	if !filmUUID(projectID) {
		return nil, ErrFilmNotFound
	}
	// Subscribe first: a change between the two calls is then seen by one of them.
	changes, ok := f.events.subscribe(user)
	if !ok {
		return nil, ErrFilmWatchLimit
	}
	version, e := f.store.EpisodeVersion(c, projectID, user)
	if e != nil {
		f.events.unsubscribe(user, changes)
		return nil, e
	}
	return &FilmWatch{f, projectID, user, version, changes, filmWatchLife, filmWatchCheck, filmWatchGap}, nil
}

// CloseEvents ends every open stream so the server can shut down.
func (f *FilmFacade) CloseEvents() { f.events.close() }

// Run sends "ready", then "change" with the new version whenever the episode differs from what the
// page has (seen is the version it got before reconnecting, "" on the first connection), and
// "ping" while nothing happens. It returns when send fails (the page left), on shutdown, or when
// the stream has lived long enough.
func (w *FilmWatch) Run(seen string, send func(event, version string) bool) {
	defer w.facade.events.unsubscribe(w.user, w.changes)
	if !send("ready", "") {
		return
	}
	sent := time.Now()
	changed := time.Time{}
	tell := func(version string) bool {
		seen, sent, changed = version, time.Now(), time.Now()
		return send("change", version)
	}
	if w.version != seen && !tell(w.version) {
		return
	}
	end := time.NewTimer(w.life)
	defer end.Stop()
	next := time.NewTimer(w.check)
	defer next.Stop()
	for {
		select {
		case <-w.facade.events.done:
			return
		case <-end.C:
			return
		case <-w.changes:
			next.Reset(max(0, time.Until(changed.Add(w.gap))))
		case <-next.C:
			c, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			version, e := w.facade.store.EpisodeVersion(c, w.project, w.user)
			cancel()
			switch {
			case errors.Is(e, ErrFilmNotFound):
				return // deleted; the page finds out on its next load
			case e != nil:
				log.Printf("film: watch: %v", e)
			case version != seen:
				if !tell(version) {
					return
				}
			}
			if time.Since(sent) >= filmWatchPing {
				if !send("ping", "") {
					return
				}
				sent = time.Now()
			}
			next.Reset(w.check)
		}
	}
}
