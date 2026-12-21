package utils

import (
	"context"
	"log"
	"os"
	"time"
)

// EnsureTempDir recreates $TMPDIR when it is missing. In prod TMPDIR points at
// /tmp/ez-gen, which is made at image build time and can be gone at runtime
// (instance wake-up, a mount over /tmp). Without it every os.CreateTemp and
// os.MkdirTemp("", ...) fails with "no such file or directory".
func EnsureTempDir() error {
	return os.MkdirAll(os.TempDir(), 0o755)
}

// KeepTempDir checks $TMPDIR on start and then every interval until ctx ends,
// so call sites that use os.MkdirTemp("", ...) keep working if it disappears.
func KeepTempDir(ctx context.Context, interval time.Duration) {
	if err := EnsureTempDir(); err != nil {
		log.Printf("[tmp] cannot create %s: %v", os.TempDir(), err)
	}
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			if _, err := os.Stat(os.TempDir()); err == nil {
				continue
			}
			if err := EnsureTempDir(); err != nil {
				log.Printf("[tmp] cannot recreate %s: %v", os.TempDir(), err)
			} else {
				log.Printf("[tmp] recreated missing %s", os.TempDir())
			}
		}
	}
}
