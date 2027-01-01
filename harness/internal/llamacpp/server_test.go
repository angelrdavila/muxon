package llamacpp

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// complete asks a model and returns the status and the body of the answer.
func complete(t *testing.T, e *Engine, model string) (int, string) {
	t.Helper()
	client := http.Client{Transport: e.Transport()}
	resp, err := client.Post(BaseURL+"/chat/completions", "application/json", strings.NewReader(`{"model":"`+model+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatal(err)
	}
	return resp.StatusCode, string(body)
}

func TestServer(t *testing.T) {
	e := testEngine(t, testutil.LlamaWorks)
	mine := t.TempDir()
	model := testutil.ModelFile(1, nil)
	writeFiles(t, mine, map[string][]byte{"zorp.gguf": model, "broken.gguf": model})
	if _, err := e.Add(t.Context(), mine, nil); err != nil {
		t.Fatal(err)
	}
	if err := e.Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	server := e.running
	if code, body := complete(t, e, "zorp"); code != http.StatusOK || !strings.Contains(body, `"zorp"`) {
		t.Errorf("zorp answers %d %s", code, body)
	}
	if resp, err := http.Get(server.base.String() + "/v1/models"); err != nil || resp.StatusCode != http.StatusUnauthorized {
		t.Errorf("another program can use the server: %v, %v", resp, err)
	} else {
		resp.Body.Close()
	}
	if code, body := complete(t, e, "broken"); code != http.StatusBadRequest || !strings.Contains(body, "llama.cpp can't load broken: the file is damaged") {
		t.Errorf("broken answers %d %s", code, body)
	}

	writeFiles(t, mine, map[string][]byte{"later.gguf": model})
	if code, body := complete(t, e, "later"); code != http.StatusOK || e.running != server {
		t.Errorf("a model that was added since answers %d %s, the same server: %t", code, body, e.running == server)
	}

	writeFiles(t, mine, map[string][]byte{"end.gguf": model})
	client := http.Client{Transport: e.Transport()}
	if resp, err := client.Post(BaseURL+"/chat/completions", "application/json", strings.NewReader(`{"model":"end"}`)); err == nil {
		resp.Body.Close()
		t.Error("the server ended, but the request worked")
	}
	<-server.proc.Done()
	if code, body := complete(t, e, "zorp"); code != http.StatusOK || e.running == server {
		t.Errorf("after the server ended, zorp answers %d %s", code, body)
	}

	server = e.running
	e.Stop()
	if _, ended := server.proc.Exited(); !ended {
		t.Error("the server still runs")
	}
	if _, err := os.Stat(server.preset); !os.IsNotExist(err) {
		t.Errorf("the settings of the server are still there: %v", err)
	}
}

func TestServerThatEnds(t *testing.T) {
	e := testEngine(t, testutil.LlamaEnds)
	err := e.Start(t.Context())
	if err == nil || !strings.Contains(err.Error(), "exit code 3: the zorp is missing") {
		t.Errorf("Start = %v", err)
	}
	if code, body := complete(t, e, "zorp"); code != http.StatusBadRequest || !strings.Contains(body, "the zorp is missing") {
		t.Errorf("a request gets %d %s", code, body)
	}
}

func TestAdd(t *testing.T) {
	e := testEngine(t, testutil.LlamaWorks)
	mine := t.TempDir()
	writeFiles(t, mine, map[string][]byte{"zorp.gguf": testutil.ModelFile(1, nil), "empty/notes.txt": nil, "page.gguf": []byte("<html>")})
	for source, want := range map[string]string{
		filepath.Join(mine, "empty"): "no .gguf model files", filepath.Join(mine, "page.gguf"): "it is not a GGUF model file",
	} {
		if _, err := e.Add(t.Context(), source, nil); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Add(%s) = %v, want %q", source, err, want)
		}
	}
	running := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/props" {
			_, _ = io.WriteString(w, `{"default_generation_settings":{"n_ctx":2048},"chat_template_caps":{"supports_tools":true},"modalities":{"vision":true}}`)
			return
		}
		_, _ = io.WriteString(w, `{"data":[{"id":"theirs"},{"id":"vectors","type":"embedding"}]}`)
	}))
	defer running.Close()
	added, err := e.Add(t.Context(), running.URL, nil)
	if err != nil || added.Address != running.URL+"/v1" {
		t.Fatalf("Add = %+v, %v", added, err)
	}
	models, err := Running(t.Context(), added.Address)
	if want := (Model{Name: "theirs", Context: 2048, Tools: true, Vision: true}); err != nil || len(models) != 1 || models[0] != want {
		t.Errorf("Running = %+v, %v; want %+v", models, err, want)
	}
	found, err := e.Inventory()
	if err != nil || len(found.Entries) != 1 || !found.Entries[0].Address || found.Entries[0].Name != added.Address {
		t.Errorf("the address is not in %+v, %v", found, err)
	}
	if added, err = e.Add(t.Context(), filepath.Join(mine, "zorp.gguf"), nil); err != nil || len(added.Models) != 1 {
		t.Fatalf("Add = %+v, %v", added, err)
	}
	if found, err = e.Inventory(); err != nil || len(found.Entries) != 1 || found.Entries[0].Address {
		t.Errorf("a file does not replace the address: %+v, %v", found, err)
	}
	if _, err := e.Add(t.Context(), running.URL, nil); err != nil {
		t.Fatal(err)
	}
	if removed, err := e.Remove(running.URL + "/v1"); err != nil || removed.Deleted {
		t.Errorf("remove the address: %+v, %v", removed, err)
	}
	if found, err = e.Inventory(); err != nil || len(found.Models) != 1 || found.Models[0].Name != "zorp" {
		t.Errorf("without the address: %+v, %v", found, err)
	}
}
