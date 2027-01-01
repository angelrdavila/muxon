package app

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

func TestMain(m *testing.M) {
	if project := os.Getenv(projectEnv); project != "" {
		os.Exit(setUp(project, os.Args[1]))
	}
	testsession.Run(m)
}

// setUp is what this program does as the setup command of a worktree.
func setUp(project, how string) int {
	fmt.Println("setting up " + how)
	switch how {
	case "fail":
		if _, err := os.Stat("repaired"); err != nil {
			return 7
		}
	case "hang":
		time.Sleep(time.Hour)
	}
	if err := os.WriteFile("prepared", []byte(project), 0o600); err != nil {
		fmt.Println(err)
		return 1
	}
	return 0
}
