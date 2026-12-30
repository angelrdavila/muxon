package subproc

import (
	"context"
	"os"
	"time"
)

// Launch starts a program that may outlive muxon, such as a browser. The program gets no
// input, no terminal and no keys. Launch returns an error if the program does not start, or
// fails before wait is over. It returns nil if the program ends well or still runs then.
func Launch(argv []string, wait time.Duration) error {
	if err := validateArgv(argv); err != nil {
		return err
	}
	cmd := Command(context.Background(), argv[0], argv[1:]...)
	cmd.Env = scrubEnv(os.Environ(), nil)
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		return err
	case <-time.After(wait):
		return nil
	}
}
