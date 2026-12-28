package money_test

import (
	"encoding/json"
	"testing"

	"example.com/shop/money"
)

func TestHiddenParseAndString(t *testing.T) {
	for text, want := range map[string]money.Cents{
		"12": 1200, "12.5": 1250, "12.50": 1250, "-0.05": -5, "0.07": 7, "19.99": 1999, "1.15": 115, "90071992547409.93": 9007199254740993,
	} {
		got, err := money.Parse(text)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %d, %v, want %d", text, got, err, want)
		}
	}
	for _, text := range []string{"", ".", "-", "1.234", "1,50", "abc", "1.-5", "1e2", "1.2.3", "$5", "NaN"} {
		if got, err := money.Parse(text); err == nil {
			t.Errorf("Parse(%q) = %d, want an error", text, got)
		}
	}
	for cents, want := range map[money.Cents]string{0: "0.00", 5: "0.05", -5: "-0.05", -1250: "-12.50", 9007199254740993: "90071992547409.93"} {
		if got := cents.String(); got != want {
			t.Errorf("String(%d) = %q, want %q", int64(cents), got, want)
		}
		b, err := json.Marshal(cents)
		if err != nil || string(b) != want {
			t.Errorf("Marshal(%d) = %s, %v, want %s", int64(cents), b, err, want)
		}
	}
}

func TestHiddenUnmarshalRounds(t *testing.T) {
	for text, want := range map[string]money.Cents{
		"19.99": 1999, "1.15": 115, "59.96999999999999": 5997, "59.970000000000006": 5997, "1e+02": 10000, "12": 1200,
		"1.005": 101, "-1.005": -101, "1.0049999": 100, "2.675": 268, "0": 0, "1.5E1": 1500,
	} {
		var got money.Cents
		if err := json.Unmarshal([]byte(text), &got); err != nil || got != want {
			t.Errorf("Unmarshal(%s) = %d, %v, want %d", text, got, err, want)
		}
	}
	for _, text := range []string{`"12.50"`, `null`, `true`, `{}`} {
		var got struct{ Price money.Cents }
		if err := json.Unmarshal([]byte(`{"Price":`+text+`}`), &got); err == nil {
			t.Errorf("Unmarshal(%s) = %d, want an error", text, got.Price)
		}
	}
}
