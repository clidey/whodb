// Package filelock coordinates processes that update shared settings.
package filelock

import (
	"context"
	"os"
	"time"
)

// With holds an exclusive lock on path while change runs. Its parent directory must exist.
func With(ctx context.Context, path string, change func() error) error {
	file, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600) // #nosec G304 -- callers derive lock paths from the application config path or a hashed account ID.
	if err != nil {
		return err
	}
	defer func() { _ = file.Close() }()
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		locked, err := tryLock(file)
		if err != nil {
			return err
		}
		if locked {
			defer unlock(file)
			return change()
		}
		timer := time.NewTimer(25 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
