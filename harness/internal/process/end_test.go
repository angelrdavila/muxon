package process

import (
	"sync"
	"testing"
)

// TestDoneComesWithTheEnd lets many callers wait for the same end, because only some of
// them wake before the set does.
func TestDoneComesWithTheEnd(t *testing.T) {
	for _, tt := range []struct {
		name, role string
		// end makes the process end after its start, when it does not end by itself.
		end func(s *Set, p *Process)
		// wake is what each caller does first when it learns of the end.
		wake func(s *Set, p *Process)
		want State
		code int
	}{
		{name: "by itself", role: "fail", want: Exited, code: 3},
		{name: "after a pause", role: "serve", want: Exited, code: 3, end: func(s *Set, p *Process) {
			s.Pause()
			p.opt.Env = []string{roleKey + "=fail"}
			s.Resume()
		}},
		{name: "stopped", role: "serve", want: Stopped, end: func(_ *Set, p *Process) { go p.Stop() }},
		{name: "stopped too late", role: "fail", want: Exited, code: 3, wake: func(_ *Set, p *Process) { p.Stop() }},
		{name: "paused too late", role: "fail", want: Exited, code: 3, wake: func(s *Set, _ *Process) { s.Pause() }},
		{name: "closed too late", role: "fail", want: Exited, code: 3, wake: func(s *Set, _ *Process) { s.Close() }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for range 5 {
				s := newSet(t)
				p := begin(t, s, "web", tt.role)
				if tt.end != nil {
					tt.end(s, p)
				}
				var callers sync.WaitGroup
				for range 200 {
					callers.Go(func() {
						<-p.Done()
						if tt.wake != nil {
							tt.wake(s, p)
						}
						if info := p.Info(); info.State != tt.want || info.Code != tt.code {
							t.Errorf("Info() = %+v after Done, want state %d and code %d", info, tt.want, tt.code)
						}
						if live := s.Live(); len(live) != 0 || !p.Over() {
							t.Errorf("%d live, over: %t, want an end", len(live), p.Over())
						}
					})
				}
				callers.Wait()
			}
		})
	}
}
