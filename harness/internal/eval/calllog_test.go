package eval

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

type replyProvider struct {
	provider.Provider
	resp provider.Response
	err  error
}

func (p replyProvider) Complete(context.Context, provider.Request) (provider.Response, error) {
	return p.resp, p.err
}

func TestCallLogKeepsWhatWasSentAndAnswered(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	log := newCallLogger(replyProvider{
		resp: provider.Response{
			Reasoning: "think", ToolCalls: []provider.ToolCall{{Name: "read", Arguments: json.RawMessage(`{"path": broken`)}},
		},
		err: errors.New("status 503"),
	}, dir)
	system := provider.Message{Role: "system", Content: "rules"}
	req := provider.Request{ModelID: "m", Messages: []provider.Message{system}, Tools: []provider.ToolDef{{Name: "read"}}}
	_, _ = log.Complete(context.Background(), req)
	req.Messages = []provider.Message{system, {Role: "user", Content: "next"}}
	_, _ = log.Complete(context.Background(), req)
	if err := log.failure(); err != nil {
		t.Fatal(err)
	}
	calls, err := loadCalls(dir)
	if err != nil || len(calls) != 2 {
		t.Fatalf("loadCalls = %d calls, err %v", len(calls), err)
	}
	first, second := calls[0], calls[1]
	if first.Reasoning != "think" || first.Error != "status 503" || first.ToolCalls[0].Arguments != `{"path": broken` || len(first.Tools) != 1 {
		t.Errorf("first call = %+v", first)
	}
	if second.Same != 1 || len(second.Messages) != 1 || second.Messages[0].Text != "next" || second.Tools != nil {
		t.Errorf("second call repeats what did not change: %+v", second)
	}
}

func TestBudgetIsSharedBetweenTrialsAtOnce(t *testing.T) {
	t.Parallel()
	checks, err := LoadChecks(checkGlob)
	if err != nil {
		t.Fatal(err)
	}
	checks, err = FilterTasks(checks, []string{"history/one-fact"})
	if err != nil {
		t.Fatal(err)
	}
	const budget = 0.0005
	model := replyProvider{resp: provider.Response{
		ToolCalls: []provider.ToolCall{{ID: "1", Name: "list", Arguments: json.RawMessage(`{"path":"."}`)}},
		Usage:     provider.Usage{InputTokens: 2000, OutputTokens: 10},
	}}
	_, rows, err := RunBasket(context.Background(), checks, []ModelSpec{{ModelID: "qwen4-35b"}}, BasketOptions{
		Trials: 8, Concurrency: 4, BudgetUSD: budget, OutputDir: t.TempDir(), Dataset: CheckDataset, Trusted: true,
		ProviderFor: func(string) (provider.Provider, error) { return model, nil },
	})
	if err != nil && !strings.Contains(err.Error(), "budget") {
		t.Fatal(err)
	}
	spent, attempted := 0.0, 0
	for _, row := range rows {
		spent += row.CostUSD
		if row.Attempted {
			attempted++
		}
	}
	// One call costs about $0.00012, and each running trial may finish the call it is in.
	if spent == 0 || spent > budget+4*0.00013 {
		t.Errorf("spent $%.5f with a budget of $%.5f", spent, budget)
	}
	if attempted >= 8 {
		t.Errorf("ran all %d trials in spite of the budget", attempted)
	}
}
