package security

import (
	"testing"
	"testing/synctest"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/reach"
)

func TestTrustWhileAFolderDoesNotAnswer(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		back := make(chan struct{})
		resolve := func(folder string) string {
			if folder == "away" {
				<-back
			}
			return "real-" + folder
		}
		roots := []string{"away", "here", "there"}
		began := time.Now()
		if !anyResolved(roots, resolve, func(folder string) bool { return folder == "real-there" }) || time.Since(began) > 0 {
			t.Errorf("the folder that is trusted was found after %s", time.Since(began))
		}
		if anyResolved(roots, resolve, func(folder string) bool { return folder == "real-away" }) || time.Since(began) != reach.Patience {
			t.Errorf("the search went on for %s", time.Since(began))
		}
		close(back)
	})
}
