package ui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

// chats is what the sidebar shows of the chats without a project, like [testWindow.listed].
func (w *testWindow) chats() string {
	project := w.projects.shown.chats
	var out []string
	if project.Collapsed {
		out = append(out, "▸")
	}
	for _, session := range append(project.Sessions, project.Archive.Sessions...) {
		title := session.Title
		if session.Open {
			title = "*" + title
		}
		if session.Archived {
			title = "[" + title + "]"
		}
		out = append(out, title)
	}
	return strings.Join(out, " ")
}

func (w *testWindow) chatsAre(want string) {
	w.t.Helper()
	w.wait("chats "+want, func() bool { return w.chats() == want })
}

// startChat starts a chat without a project and sends its first goal.
func (w *testWindow) startChat(goal string, replies ...provider.Response) *app.Session {
	w.t.Helper()
	before := w.chat
	w.click("new-chat")
	w.wait("new chat", func() bool { return w.chat != nil && w.chat != before })
	session := w.use(scripted.New(replies))
	w.submit(goal)
	w.wait("end of the goal", func() bool { return session.Title() == goal && !session.Running() && !w.chat.chat.Status().Running })
	return session
}

func file(t *testing.T, name, content string) provider.Response {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": name, "content": content})
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: "1", Name: "write", Arguments: args}}}
}

func TestChatWithoutAProject(t *testing.T) {
	w := openProjects(t, Options{})
	if err := config.SetAlwaysWorktree(true); err != nil {
		t.Fatal(err)
	}
	w.wait("entry for chats", func() bool { _, ok := w.ui.Lookup("no-project"); return ok })
	if w.listed() != "" || w.chats() != "" || w.chat != nil {
		t.Fatalf("at the first start the list has projects %q and chats %q", w.listed(), w.chats())
	}

	w.click("welcome-chat")
	w.chatsAre("*" + state.Untitled)
	session := w.chat.session
	if !session.NoProject() || !session.Trusted() || w.ui.Focused() != "prompt::input" || w.chat.wantsWorktree() || w.chat.place.shown.Get() {
		t.Errorf("the chat has no project: %t, trusted %t, focus on %q, worktree %t", session.NoProject(), session.Trusted(), w.ui.Focused(), w.chat.wantsWorktree())
	}
	if text := w.text(); strings.Contains(text, "Trust this") || !strings.Contains(text, "This chat has no project") {
		t.Errorf("the new chat shows:\n%s", text)
	}
	w.click("new-chat")
	if w.chat.session != session {
		t.Error("an empty chat was replaced by another one")
	}
	w.click("attach")
	if menu := w.menu(); len(menu) != 1 {
		t.Errorf("the menu offers %+v, want only pictures", menu)
	}
	w.keys(fluidui.KeyEscape)
	if menu := w.menu(); len(menu) > 0 {
		t.Errorf("after Escape the menu still offers %+v", menu)
	}
	w.noProblems()
}

func TestWorkWithoutAProject(t *testing.T) {
	w := openProjects(t, Options{})
	w.click("welcome-chat")
	w.chatsAre("*" + state.Untitled)
	session := w.chat.session
	w.use(scripted.New([]provider.Response{file(t, "poem.md", "Roses"), {Text: "Here it is."}}))
	w.submit("Write a poem")
	w.wait("answer", w.shows("Here it is."))
	w.wait("end", func() bool { return !session.Running() && !w.chat.chat.Status().Running })
	w.chatsAre("*Write a poem")
	if text := w.text(); !strings.Contains(text, "Nothing to check") || strings.Contains(text, "Not verified") {
		t.Errorf("after the goal the window shows:\n%s", text)
	}
	w.openChanges(uncommittedView)
	w.wait("reason", w.shows("no git repository"))
	w.openWorktrees()
	w.wait("reason", w.shows("so it has no git repository and no worktrees"))
	w.openFiles()
	w.wait("file", w.shows("poem.md"))

	second := w.startChat("And a song", provider.Response{Text: "La."})
	w.chatsAre("*And a song Write a poem")
	if second.Workspace() == session.Workspace() {
		t.Error("two chats share a folder")
	}
	if projects, err := recent.Projects(); err != nil || len(projects) > 0 {
		t.Errorf("the chats are in the list of projects: %q, %v", projects, err)
	}
	w.click(sessionRowID(noProjectRow, session.ID()))
	w.chatsAre("And a song *Write a poem")
	w.noProblems()
}

func TestChatsWithoutAProjectBesideProjects(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("One")
	w.lists("0: *" + state.Untitled + " One")
	w.startChat("Hello", provider.Response{Text: "Hi."})
	w.lists("0: One")
	w.chatsAre("*Hello")

	w.click("collapse--1")
	w.chatsAre("▸")
	if !w.projects.shown.chats.HidesOpen {
		t.Error("the collapsed chats do not say that they hide the open one")
	}
	again := open(t, Options{})
	again.chatsAre("▸")
	again.click("collapse--1")
	again.chatsAre("Hello")
	w.click("collapse-all")
	w.lists("0: ▸")
	w.chatsAre("▸")
	w.click("collapse-all")
	w.chatsAre("*Hello")

	w.click("project-0")
	w.wait("project", func() bool { return w.chat.session.Workspace() == folder })
	w.click("no-project")
	w.wait("chat", func() bool { return w.chat.session.NoProject() })
	w.noProblems()
}

func TestArchiveAndDeleteAChatWithoutAProject(t *testing.T) {
	w := openProjects(t, Options{})
	w.layout()
	session := w.startChat("Write a poem", file(t, "poem.md", "Roses"), provider.Response{Text: "Done."})
	folder, id := session.Workspace(), session.ID()
	w.chatsAre("*Write a poem")

	w.act(noProjectRow, id, "Archive")
	w.chatsAre("*" + state.Untitled)
	if _, err := os.Stat(filepath.Join(folder, "poem.md")); err != nil {
		t.Error("archiving lost a file:", err)
	}
	w.click("archive--1")
	w.chatsAre("*" + state.Untitled + " [Write a poem]")
	w.act(noProjectRow, id, "Restore")
	w.chatsAre("*" + state.Untitled + " Write a poem")

	text := strings.ReplaceAll(w.asks(noProjectRow, id, "Delete…", "Delete this session?"), "\n", "")
	if !strings.Contains(text, "This also deletes 1 file that is in its folder") || !strings.Contains(text, folder) || strings.Contains(text, "files of the project") {
		t.Errorf("the question says:\n%s", text)
	}
	w.click("ask-0")
	if _, err := os.Stat(folder); err != nil {
		t.Error("the folder is gone although the user kept the chat:", err)
	}
	w.asks(noProjectRow, id, "Delete…", "Delete this session?")
	w.click("ask-1")
	w.chatsAre("*" + state.Untitled)
	if _, err := os.Stat(folder); !os.IsNotExist(err) {
		t.Errorf("the folder is still there: %v", err)
	}

	open := w.startChatHere("Hello")
	w.asks(noProjectRow, open.ID(), "Delete…", "The chat has no files.")
	w.click("ask-1")
	w.chatsAre("*" + state.Untitled)
	w.wait("folder gone", func() bool { _, err := os.Stat(open.Workspace()); return os.IsNotExist(err) })
	w.noProblems()
}

// startChatHere sends a goal in the new chat on the screen.
func (w *testWindow) startChatHere(goal string) *app.Session {
	w.t.Helper()
	session := w.use(scripted.New([]provider.Response{{Text: "Hi."}}))
	w.submit(goal)
	w.chatsAre("*" + goal)
	w.wait("end of the goal", func() bool { return !session.Running() })
	return session
}

func TestDeleteAChatWithATerminal(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	root, err := app.NoProjectFolder()
	if err != nil {
		t.Fatal(err)
	}
	session, _, err := app.Open(app.OpenOptions{Workspace: root})
	if err != nil {
		t.Fatal(err)
	}
	w := openTerminals(t, session)
	w.turnTo("Terminal")
	w.wait("shell", func() bool { return len(w.started()) == 1 })
	if got := w.started()[0].Dir; got != session.Workspace() {
		t.Errorf("the terminal starts in %s, want %s", got, session.Workspace())
	}
	w.startChatHere("Hello")
	w.asks(noProjectRow, session.ID(), "Delete…", "Delete this session?")
	w.click("ask-1")
	w.wait("folder gone", func() bool { _, err := os.Stat(session.Workspace()); return os.IsNotExist(err) })
	w.noProblems()
}
