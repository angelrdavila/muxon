// Package filelock locks files between programs. The system releases a lock when the program
// that holds it ends, however it ends.
package filelock

import (
	"context"
	"errors"
	"os"
	"time"
)

// ErrHeld is returned when someone else holds the lock.
var ErrHeld = errors.New("the file is locked")

// retryEvery is how long [Lock] waits between two tries.
const retryEvery = 5 * time.Millisecond

// Try locks an open file, or returns [ErrHeld]. The lock ends when the file is closed.
// Another open file of the same program counts as someone else. Others can still read the
// file.
func Try(file *os.File) error { return try(file) }

// Lock is [Try], but waits for the lock until ctx ends.
func Lock(ctx context.Context, file *os.File) error {
	for {
		err := try(file)
		if !errors.Is(err, ErrHeld) {
			return err
		}
		select {
		case <-ctx.Done():
			return errors.Join(ctx.Err(), err)
		case <-time.After(retryEvery):
		}
	}
}
