package facade

import (
	"context"
	"log"
	"time"

	"github.com/ez-gen/ez-gen-api/apps/services/storage"
)

// signOptional signs a stored file for a page. A file missing from storage (removed from the
// bucket by hand) gives no URL instead of failing the whole page, so one lost clip or cover does
// not take down the project list or the studio; other errors still fail.
func signOptional(c context.Context, sign func(context.Context, string, time.Duration) (string, time.Time, error), key string, ttl time.Duration) (*string, *time.Time, error) {
	u, t, e := sign(c, key, ttl)
	if e != nil {
		if storage.IsObjectNotFound(e) {
			log.Printf("storage: %s is missing; shown without it", key)
			return nil, nil, nil
		}
		return nil, nil, e
	}
	return &u, &t, nil
}
