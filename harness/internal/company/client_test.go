package company

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://muxon.acme.dev":        "https://muxon.acme.dev/v1",
		" http://10.0.0.5:8080/ ":       "http://10.0.0.5:8080/v1",
		"https://acme.dev/muxon/v1/":    "https://acme.dev/muxon/v1",
		"muxon.acme.dev":                "",
		"ftp://acme.dev":                "",
		"https://user:pw@acme.dev":      "",
		"https://acme.dev/?key=secret":  "",
		"https://muxon.acme.dev/#login": "",
	} {
		got, err := BaseURL(in)
		if got != want || (err == nil) != (want != "") {
			t.Errorf("BaseURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestModels(t *testing.T) {
	const list = `{"data":[{"id":"auto","capabilities":{"tool_protocol":"native","context_window":9000}},{"id":"s","price":{"input_per_m":2}}],"muxon_server":{"test_records":true}}`
	tests := []struct {
		name, body, want string
		status           int
	}{
		{"models", list, "", 200},
		{"another kind of server", `{"data":[{"id":"x"}]}`, "not a muxon-server", 200},
		{"a web page", `<html>`, "not a muxon-server", 200},
		{"bad login", `{"error":{"message":"The login is missing or not valid."}}`, "not valid", 401},
		{"redirect", ``, "302", 302},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Header.Get("Authorization") != "Bearer k" || r.URL.Path != "/v1/models" {
					t.Errorf("request = %s with %q", r.URL.Path, r.Header.Get("Authorization"))
				}
				w.Header().Set("Location", "/elsewhere")
				w.WriteHeader(tt.status)
				_, _ = w.Write([]byte(tt.body))
			}))
			defer srv.Close()
			got, err := NewClient(srv.URL+"/v1", "k").Models(t.Context(), "acme")
			if tt.want != "" {
				if err == nil || !strings.Contains(err.Error(), tt.want) {
					t.Errorf("Models() = %v, want an error with %q", err, tt.want)
				}
				return
			}
			if err != nil || len(got) != 2 {
				t.Fatalf("Models() = %+v, %v", got, err)
			}
			if m := got[0]; m.ID != "acme/auto" || m.Model != "auto" || m.Provider != "acme" || m.Capabilities.ToolProtocol != "native" || m.Capabilities.ContextWindow != 9000 {
				t.Errorf("first model = %+v", m)
			}
			if m := got[1]; m.InputPerM != 2 || m.Capabilities.ToolProtocol != "two_step" {
				t.Errorf("second model = %+v, want its price and the default capabilities", m)
			}
		})
	}
}

func TestSendTest(t *testing.T) {
	var got TestRecord
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
	}))
	defer srv.Close()
	want := TestRecord{TestedAt: time.Unix(5, 0).UTC(), Passed: true, Command: []string{"go", "test"}, Tree: "t"}
	if err := NewClient(srv.URL, "k").SendTest(t.Context(), want); err != nil {
		t.Fatal(err)
	}
	if got.Tree != "t" || !got.Passed || !got.TestedAt.Equal(want.TestedAt) || len(got.Command) != 2 {
		t.Errorf("sent %+v, want %+v", got, want)
	}
}

func TestSentInClear(t *testing.T) {
	for base, want := range map[string]bool{
		"https://muxon.acme.dev/v1": false, "http://muxon.acme.dev/v1": true, "http://10.0.0.5/v1": true,
		"http://localhost:8080/v1": false, "http://127.0.0.1:8080/v1": false, "http://[::1]/v1": false,
	} {
		if got := SentInClear(base); got != want {
			t.Errorf("SentInClear(%q) = %t, want %t", base, got, want)
		}
	}
}
