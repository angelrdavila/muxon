package claims

import (
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/reach"
)

func TestComparisonWithAFolderThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		own, back := t.TempDir(), make(chan struct{})
		c := newComparison(own, func(string, string) bool {
			<-back
			return true
		})
		for other, want := range map[string]bool{own: true, filepath.Join(own, "part"): true, filepath.Dir(own): true, own + "-2": false} {
			began := time.Now()
			_, err := c.with(other)
			if asks := c.learn(err); asks == (other == own) {
				t.Errorf("%s: asks for a comparison: %t, %v", other, asks, err)
			}
			if got, err := c.with(other); err != nil || got != want {
				t.Errorf("%s: with() = %t, %v, want %t", other, got, err, want)
			}
			if took := time.Since(began); took > reach.Patience {
				t.Errorf("%s: waited for %s", other, took)
			}
		}
		if c.learn(errors.New("another problem")) || c.learn(nil) {
			t.Error("only an unknown folder can be learned")
		}
		close(back)
	})
}

func TestAClaimWaitsWithoutTheOthers(t *testing.T) {
	home(t)
	here, away := t.TempDir(), t.TempDir()
	work(t, away, "Away")
	asked, back := make(chan struct{}), make(chan struct{})
	first := sync.OnceFunc(func() { close(asked) })
	slow := newComparison(here, func(string, string) bool {
		first()
		<-back
		return false
	})
	done := make(chan error)
	go func() {
		held, err := take(Claim{Folder: here, Session: "slow", Works: true}, slow, func(other Claim, _ bool) error {
			_, err := slow.with(other.Folder)
			return err
		})
		held.Release()
		done <- err
	}()
	<-asked
	work(t, t.TempDir(), "Another")
	select {
	case err := <-done:
		t.Errorf("the slow claim did not wait: %v", err)
	default:
	}
	close(back)
	if err := <-done; err != nil {
		t.Error(err)
	}
}
