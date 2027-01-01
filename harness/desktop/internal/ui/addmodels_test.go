package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// openFiles shows the settings of llama.cpp, which has no models yet.
func openFiles(t *testing.T) (*testutil.ModelHub, *testWindow) {
	t.Helper()
	useHome(t, "")
	testutil.LlamaServer(t, testutil.LlamaWorks)
	t.Cleanup(app.StopServers)
	hub := testutil.NewModelHub(t, map[string][]byte{
		"ada/zorp/zorp-Q1.gguf": testutil.ModelFile(1, nil), "ada/zorp/zorp-Q2.gguf": append(testutil.ModelFile(1, nil), make([]byte, 5000)...),
	})
	return hub, openSettings(t, "llamacpp")
}

func (w *testWindow) added() {
	w.t.Helper()
	w.wait("end of adding", func() bool { return !w.settings.adding.busy.Get() && w.settings.ready.Get() && !w.settings.listing })
	w.layout()
}

func TestAddAModelInTheSettings(t *testing.T) {
	_, w := openFiles(t)
	if text := w.text(); !strings.Contains(text, "Add a model") || !strings.Contains(text, "Choose a folder…") || strings.Contains(text, "OLLAMA_HOST") || strings.Contains(text, "Stop") {
		t.Fatalf("without models the page shows:\n%s", text)
	}
	if _, ok := w.ui.Lookup("settings-connect"); ok {
		t.Error("the page connects a provider without models")
	}
	w.click("settings-source-add")
	if got := w.said(); got != "Paste a link, a path or an address first" {
		t.Errorf("without a source it says %q", got)
	}
	w.fill("settings-source", "ada/zorp")
	w.click("settings-source-add")
	w.added()
	if text := w.text(); w.said() != "The link has 2 models. Choose one below." || !strings.Contains(text, "zorp-Q1 · ") || !strings.Contains(text, "zorp-Q2 · ") {
		t.Fatalf("for a page with two models it says %q and shows:\n%s", w.said(), text)
	}
	w.click("settings-choice-1")
	w.wait("connection", func() bool { return w.settings.connection().Model == "zorp-Q2" })
	w.added()
	if got := w.said(); !strings.HasPrefix(got, "Added zorp-Q2. Connected to llama.cpp with zorp-Q2.") {
		t.Errorf("after adding it says %q", got)
	}
	if text := w.text(); !strings.Contains(text, "downloaded by muxon") || strings.Contains(text, "zorp-Q1") {
		t.Errorf("after adding, the page shows:\n%s", text)
	}

	folder := t.TempDir()
	for name, content := range map[string][]byte{"mine.gguf": testutil.ModelFile(1, nil), "page.gguf": []byte("<html>")} {
		if err := os.WriteFile(filepath.Join(folder, name), content, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	w.pickModel = func(ofFolder bool) (string, error) {
		if !ofFolder {
			t.Error("it asks for a file")
		}
		return folder, nil
	}
	w.click("settings-source-folder")
	w.wait("models of the folder", func() bool { return len(w.provider("llamacpp").Added) == 2 })
	w.wait("connection", func() bool { return w.settings.connection().Model == "mine" })
	w.added()
	if text := w.text(); !strings.Contains(text, "1 model, ") || !strings.Contains(text, "Not usable: ") {
		t.Errorf("with a folder, the page shows:\n%s", text)
	}

	w.press("settings-added-1")
	if got := w.said(); !strings.Contains(got, "Nothing was deleted there.") || len(w.provider("llamacpp").Added) != 1 {
		t.Errorf("after removing the folder it says %q", got)
	}
	w.layout()
	w.click("settings-added-0")
	w.layout()
	if text := w.text(); !strings.Contains(text, "Delete zorp-Q2?") {
		t.Fatalf("it deletes a download without a question:\n%s", text)
	}
	w.click("ask-1")
	w.wait("end of the download", func() bool { return len(w.provider("llamacpp").Added) == 0 })
	w.ready()
	if problems := w.problems(); len(problems) > 0 {
		t.Errorf("errors: %q", problems)
	}
}

func TestStopAddingAModel(t *testing.T) {
	hub, w := openFiles(t)
	release := hub.Hold()
	defer release()
	w.fill("settings-source", "ada/zorp:q2")
	w.click("settings-source-add")
	w.wait("progress", func() bool { return strings.HasPrefix(w.settings.adding.note.Get(), "Downloading zorp-Q2: ") })
	w.layout()
	if !w.settings.ready.Get() {
		t.Error("the other settings wait for the download")
	}
	w.click("settings-source-stop")
	w.added()
	if got := w.said(); !strings.HasPrefix(got, "Stopped.") || len(w.provider("llamacpp").Added) != 0 {
		t.Errorf("after stopping it says %q", got)
	}
	w.click("settings-source-add")
	release()
	w.wait("connection", func() bool { return w.settings.connection().Model == "zorp-Q2" })
	w.added()
}

func TestAddAModelForTheOpenChat(t *testing.T) {
	_, w := openFiles(t)
	w.show(newSession(t, scripted.New(scripted.FixtureFix())))
	w.click("settings-open")
	w.ready()
	w.settings.turnTo(page{provider: "llamacpp"})
	w.layout()
	w.fill("settings-source", filepath.Join(t.TempDir(), "none.gguf"))
	w.click("settings-source-add")
	w.added()
	if got := w.said(); !strings.HasPrefix(got, "Could not add the model: there is no file or folder") {
		t.Errorf("a file that is not there: %q", got)
	}
	w.settings.addModels(w.provider("llamacpp"), "ada/zorp:q1")
	w.wait("connection", func() bool { return w.chat.session.Connection().Model == "zorp-Q1" })
	w.added()
}
