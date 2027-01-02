package ui

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// startIncognito clicks the button and waits for a chat that was not there before.
func (w *testWindow) startIncognito() *app.Session {
	w.t.Helper()
	before := w.chat
	w.click("incognito")
	w.wait("incognito chat", func() bool { return w.chat != nil && w.chat != before && w.chat.session.Incognito() })
	return w.chat.session
}

// writesPoem runs a goal that leaves a file in the open chat.
func (w *testWindow) writesPoem() {
	w.t.Helper()
	session := w.use(scripted.New([]provider.Response{file(w.t, "poem.md", "Roses"), {Text: "Here it is."}}))
	w.submit("Write a poem")
	w.wait("end of the goal", func() bool { return session.Title() != "" && !session.Running() && !w.chat.chat.Status().Running })
}

func there(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func TestIncognitoChat(t *testing.T) {
	w := openProjects(t, Options{})
	first := w.startIncognito()
	if w.ui.Focused() != "prompt::input" || !first.Trusted() || w.chat.place.shown.Get() {
		t.Errorf("the focus is on %q, trusted %t, worktrees offered %t", w.ui.Focused(), first.Trusted(), w.chat.place.shown.Get())
	}
	for _, want := range []string{"Incognito", "deletes this chat", "model provider", "The open incognito chat: " + newIncognito} {
		if !strings.Contains(w.text(), want) {
			t.Errorf("the new chat does not show %q:\n%s", want, w.text())
		}
	}
	w.click("incognito")
	if w.chat.session != first {
		t.Error("an empty chat was replaced by another one")
	}
	w.writesPoem()
	w.wait("title in the list", w.shows("The open incognito chat: Write a poem"))
	if text := w.text(); !strings.Contains(text, "deletes this chat") {
		t.Errorf("the chat is not marked any more:\n%s", text)
	}
	w.noProblems()
}

// twoIncognito opens an incognito chat with a file and then an empty one.
func (w *testWindow) twoIncognito() (first, second *app.Session) {
	w.t.Helper()
	first = w.startIncognito()
	w.writesPoem()
	second = w.startIncognito()
	w.wait("the chat in the background", w.shows("Show the incognito chat: Write a poem"))
	return first, second
}

func TestTwoIncognitoChats(t *testing.T) {
	w := openProjects(t, Options{})
	first, second := w.twoIncognito()
	if second == first || first.Workspace() == second.Workspace() {
		t.Fatal("no fresh chat was opened")
	}
	if w.chats() != "" || w.listed() != "" {
		t.Errorf("the lists of saved sessions have %q and %q", w.chats(), w.listed())
	}
	if projects, err := recent.Projects(); err != nil || len(projects) > 0 {
		t.Errorf("the chats are in the list of projects: %q, %v", projects, err)
	}
	w.noProblems()
}

func TestCloseIncognitoChats(t *testing.T) {
	w := openProjects(t, Options{})
	first, second := w.twoIncognito()
	w.click("incognito-close-" + first.ID())
	w.wait("question", w.shows("1 file"))
	if !strings.Contains(w.text(), "Close this incognito chat?") {
		t.Errorf("the question is:\n%s", w.text())
	}
	w.click("ask-0")
	if !there(filepath.Join(first.Workspace(), "poem.md")) || len(w.incognito()) != 2 {
		t.Error("the chat is closed although the user keeps it open")
	}
	w.click("incognito-chat-" + first.ID())
	w.wait("the first chat", func() bool { return w.chat.session == first })
	w.click("incognito-close")
	w.wait("question", w.shows("1 file"))
	w.click("ask-1")
	w.wait("the other chat", func() bool { return w.chat != nil && w.chat.session == second })
	w.wait("the end of the folder", func() bool { return !there(first.Workspace()) })
	w.click("incognito-close")
	w.wait("the start", func() bool { return w.chat == nil })
	w.wait("the end of the other folder", func() bool { return !there(second.Workspace()) })
	w.wait("an empty list", func() bool { return len(w.projects.shown.incognito) == 0 })
	w.noProblems()
}

func TestIncognitoStaysWhileTheUserIsElsewhere(t *testing.T) {
	w := openProjects(t, Options{})
	chat := w.startIncognito()
	w.writesPoem()
	home := os.Getenv("MUXON_HOME")
	if found := testutil.FilesWith(t, home, "poem", "Roses"); len(found) > 0 {
		t.Errorf("muxon's home has something of the open chat in %q", found)
	}
	w.click("new-chat")
	w.wait("chat that is kept", func() bool { return !w.chat.session.Incognito() })
	if strings.Contains(w.text(), "deletes this chat") {
		t.Error("a chat that is kept is marked as incognito")
	}
	w.click("incognito-chat-" + chat.ID())
	w.wait("the incognito chat", func() bool { return w.chat.session == chat && w.shows("Here it is.")() })
	if _, err := chat.Undo(); err != nil || there(filepath.Join(chat.Workspace(), "poem.md")) {
		t.Errorf("Undo() = %v", err)
	}
	w.click("incognito-close")
	w.wait("the end of the folder", func() bool { return !there(chat.Workspace()) })
	// The record of the folder goes last.
	w.wait("the end of all that muxon's home has of the chat", func() bool {
		return len(testutil.FilesWith(t, home, "poem", "Roses", chat.ID())) == 0
	})
	w.noProblems()
}

func TestIncognitoBeforeTheAppCloses(t *testing.T) {
	w := openProjects(t, Options{})
	var quits atomic.Int32
	w.quit = func() { quits.Add(1) }
	if !w.mayClose() {
		t.Error("the app asks without an incognito chat")
	}
	chat := w.startIncognito()
	w.writesPoem()
	if w.mayClose() {
		t.Error("the app closes without a question")
	}
	w.wait("question", w.shows("Close muxon?"))
	if text := w.text(); !strings.Contains(text, "1 file") {
		t.Errorf("the question is:\n%s", text)
	}
	w.click("ask-0")
	if quits.Load() != 0 || !there(chat.Workspace()) {
		t.Error("the app closes although the user keeps it open")
	}
	w.mayClose()
	w.wait("question", w.shows("Close muxon?"))
	w.click("ask-1")
	w.wait("end", func() bool { return quits.Load() == 1 })
	if !w.mayClose() {
		t.Error("the app asks again")
	}
}

func TestIncognitoWithoutFilesNeedsNoQuestion(t *testing.T) {
	w := openProjects(t, Options{})
	var quits atomic.Int32
	w.quit = func() { quits.Add(1) }
	w.startIncognito()
	w.mayClose()
	w.wait("end", func() bool { return quits.Load() == 1 })
	if w.asking != 0 {
		t.Error("there is a question")
	}
}

func TestIncognitoModelIsNotRemembered(t *testing.T) {
	w := openProjects(t, Options{})
	if err := config.SaveLastModel("before"); err != nil {
		t.Fatal(err)
	}
	before := w.models.conn.Model
	session := w.startIncognito()
	session.SetConnection(app.Connection{ProviderID: "other", Model: "other"})
	w.chat.session.Connection().Remember()
	w.click("incognito-close")
	w.wait("the start", func() bool { return w.chat == nil })
	if config.LastModel() != "before" || w.models.conn.Model != before {
		t.Errorf("the next chat starts with %q, and the settings show %q", config.LastModel(), w.models.conn.Model)
	}
}
