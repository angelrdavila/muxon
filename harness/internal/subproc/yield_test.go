package subproc_test

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestYieldLowersThePriorityOfTheWholeTree(t *testing.T) {
	t.Setenv(subproc.YieldsEnv, "")
	own, err := testutil.LowPriority()
	if err != nil {
		t.Fatal(err)
	}
	for _, yield := range []bool{false, true} {
		want := "low=false"
		if yield || own {
			want = "low=true"
		}
		mark := subproc.YieldsEnv + `=""`
		if yield {
			mark = subproc.YieldsEnv + `="1"`
		}
		for name, steps := range map[string][]string{
			"program": {"sleep=50ms", "priority", "env=" + subproc.YieldsEnv}, "what it starts": {"sleep=50ms", "child", "child", "priority", "env=" + subproc.YieldsEnv},
		} {
			argv, opt := testutil.Program(t, steps...), subproc.Options{Dir: t.TempDir(), Yield: yield}
			out, code, err := subproc.Output(t.Context(), argv, opt)
			if got := strings.Fields(string(out)); err != nil || code != 0 || len(got) != 2 || got[0] != want || got[1] != mark {
				t.Errorf("yield %t, %s: %q, %d, %v, want %s %s", yield, name, out, code, err, want, mark)
			}

			tail := subproc.NewTail(1 << 10)
			opt.Output = tail
			p, err := subproc.Start(argv, opt)
			if err != nil {
				t.Fatal(err)
			}
			<-p.Done()
			if got := tail.String(); !strings.Contains(got, want) {
				t.Errorf("yield %t, %s in the background: %q, want %s", yield, name, got, want)
			}
		}
	}
}
