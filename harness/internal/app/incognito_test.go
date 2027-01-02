package app

import (
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/clipboard"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/incognito"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

// marker is in everything that the incognito chats of these tests do.
const marker = "zorpsecret"

// quietHome sets a muxon home and a folder for temporary files that are new, and a log as the
// desktop app has one.
func quietHome(t *testing.T) (home string) {
	t.Helper()
	home, temp := t.TempDir(), t.TempDir()
	t.Setenv("MUXON_HOME", home)
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temp)
	}
	file, err := os.Create(filepath.Join(home, "desktop.log"))
	if err != nil {
		t.Fatal(err)
	}
	before := slog.Default()
	slog.SetDefault(slog.New(incognito.LogHandler(slog.NewTextHandler(file, nil))))
	t.Cleanup(func() {
		slog.SetDefault(before)
		_ = file.Close()
	})
	return home
}

func incognitoChat(t *testing.T) *Session {
	t.Helper()
	return openIn(t, OpenOptions{Incognito: true, Version: "test"})
}

// busyChat does all kinds of work with the marker and a picture in an incognito chat, and leaves it
// open.
func busyChat(t *testing.T, picture []byte) *Session {
	t.Helper()
	read, _ := copied(clipboard.Content{Image: picture}, nil)
	made, err := NewIncognitoFolder()
	if err != nil {
		t.Fatal(err)
	}
	opt := made.SessionOptions()
	opt.Clipboard = read
	s := NewSession(opt)
	t.Cleanup(s.Close)
	if !s.Trusted() || !s.NoProject() || !s.Incognito() || s.Project() != s.Workspace() {
		t.Errorf("the chat works in %s for %s, trusted %t", s.Workspace(), s.Project(), s.Trusted())
	}
	if err := s.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	workWithPicture(t, s)
	slog.Error("something failed", "err", marker)
	keepDocuments(t, s)
	undoneGoal(t, s)
	return s
}

// workWithPicture runs a goal with a pasted picture that writes, reads, runs a command and makes a
// mock-up.
func workWithPicture(t *testing.T, s *Session) {
	t.Helper()
	_, pasted, err := s.Paste(t.Context(), "")
	if err != nil || len(pasted) != 1 {
		t.Fatalf("Paste() = %v, %v", pasted, err)
	}
	page := toolCall(t, "write", map[string]string{"path": ".muxon/mockups/" + marker + "/index.html", "content": "<title>" + marker + "</title>"})
	model := scripted.New([]provider.Response{
		writes(t, marker+".md", "# "+marker),
		toolCall(t, "read", map[string]any{"path": marker + ".md", "start_line": 1, "end_line": 1}),
		toolCall(t, "shell", map[string]any{"argv": []string{"git", "hash-object", marker + ".md"}}),
		page,
		{Text: "I did " + marker},
		{Text: "No browser here"},
		{Text: "No browser here"},
		{Text: "No browser here"},
	})
	connect(t, s, model)
	events := watch(t, s)
	if err := s.SendPictures("Write about "+marker, pasted); err != nil {
		t.Fatal(err)
	}
	if done := finished(t, events); done.Outcome.State != director.StateDone || done.Error != "" {
		t.Fatalf("the goal ends with %+v, %s", done.Outcome, done.Error)
	}
}

func keepDocuments(t *testing.T, s *Session) {
	t.Helper()
	if _, err := AddDocument(t.Context(), s.DocumentsFolder(), marker+".md"); err != nil {
		t.Fatal(err)
	}
	if docs, err := s.Documents(t.Context()); err != nil || len(docs.Documents) != 2 {
		t.Errorf("Documents() = %+v, %v", docs, err)
	}
}

// undoneGoal runs a goal and takes it back.
func undoneGoal(t *testing.T, s *Session) {
	t.Helper()
	connect(t, s, scripted.New([]provider.Response{writes(t, "more.txt", marker), {Text: "Done."}}))
	again := watch(t, s)
	if err := s.Send("More " + marker); err != nil {
		t.Fatal(err)
	}
	if done := finished(t, again); done.Outcome.State != director.StateDone || done.Error != "" {
		t.Fatalf("the second goal ends with %+v, %s", done.Outcome, done.Error)
	}
	if undone, err := s.Undo(); err != nil || exists(t, filepath.Join(s.Workspace(), "more.txt")) {
		t.Errorf("Undo() = %+v, %v", undone, err)
	}
}

// TestIncognitoKeepsNothing looks at every byte in muxon's home folder while a chat is open in which
// all kinds of work was done, and after its end.
func TestIncognitoKeepsNothing(t *testing.T) {
	testsession.WithSnapshots(t)
	home := quietHome(t)
	picture := pngOf(t, 31, 17)
	s := busyChat(t, picture)
	secrets := []string{marker, string(picture)}
	if found := testutil.FilesWith(t, home, secrets...); len(found) > 0 {
		t.Errorf("while the chat is open, muxon's home has it in %q", found)
	}
	if exists(t, filepath.Join(home, "muxon.sqlite")) {
		t.Error("the chat used the database of muxon")
	}
	if found := testutil.FilesWith(t, filepath.Dir(s.Workspace()), marker); len(found) < 4 {
		t.Errorf("the chat itself has it only in %q, so this test looks for the wrong thing", found)
	}
	checkUnlisted(t, s)

	s.Close()
	if err := s.Left(); err != nil {
		t.Errorf("Left() = %v", err)
	}
	if found := testutil.FilesWith(t, home, append(secrets, s.ID())...); len(found) > 0 {
		t.Errorf("after the end, muxon's home has it in %q", found)
	}
	if found := testutil.FilesWith(t, os.TempDir(), append(secrets, s.ID())...); len(found) > 0 {
		t.Errorf("after the end, the folder for temporary files has it in %q", found)
	}
	checkOver(t, s)
}

func checkUnlisted(t *testing.T, s *Session) {
	t.Helper()
	for _, folder := range []string{noProjectFolder(t), s.Workspace()} {
		list, err := Sessions(t.Context(), SessionFilter{Workspace: folder})
		if err != nil || len(list.Sessions) > 0 {
			t.Errorf("Sessions(%s) = %+v, %v", folder, list, err)
		}
		if opened, _, err := Open(OpenOptions{Workspace: folder, ID: s.ID()}); err == nil {
			opened.Close()
			t.Errorf("the chat was opened again from %s", folder)
		}
	}
	if docs, err := Documents(t.Context(), ""); err != nil || len(docs.Documents) > 0 {
		t.Errorf("the documents of all projects are %+v, %v", docs, err)
	}
	if _, _, err := Open(OpenOptions{Workspace: s.Workspace()}); !errors.Is(err, ErrChatFolder) {
		t.Errorf("Open() of the folder as a project = %v, want ErrChatFolder", err)
	}
}

// checkOver tries what an interface may still do by mistake with a chat that is closed.
func checkOver(t *testing.T, s *Session) {
	t.Helper()
	if _, err := s.Documents(t.Context()); !errors.Is(err, incognito.ErrOver) {
		t.Errorf("Documents() = %v, want ErrOver", err)
	}
	if _, _, err := s.Paste(t.Context(), ""); err != nil {
		t.Logf("Paste() = %v", err)
	}
	if _, err := s.Undo(); err == nil {
		t.Error("Undo() works")
	}
	if _, err := s.NextUndo(); err == nil {
		t.Error("NextUndo() works")
	}
	if err := s.Clear(); err == nil {
		t.Error("Clear() works")
	}
	if _, err := db.OpenFor(s.Workspace()); !errors.Is(err, incognito.ErrOver) {
		t.Errorf("OpenFor() = %v, want ErrOver", err)
	}
	if exists(t, filepath.Dir(s.Workspace())) {
		t.Error("the folder is there again")
	}
}

func TestIncognitoClosing(t *testing.T) {
	quietHome(t)
	s := incognitoChat(t)
	if got := s.Closing(t.Context()); got != "" {
		t.Errorf("Closing() of an empty chat = %q", got)
	}
	put(t, s.Workspace(), "one.txt", "1")
	put(t, s.Workspace(), "in/two.txt", "2")
	if got := s.Closing(t.Context()); !strings.Contains(got, "2 files") || !strings.Contains(got, s.Workspace()) {
		t.Errorf("Closing() = %q", got)
	}
	s.KeepFolder()
	s.Close()
	if exists(t, s.Workspace()) {
		t.Error("the folder is still there")
	}
	if got := chat(t).Closing(t.Context()); got != "" {
		t.Errorf("Closing() of a chat that is kept = %q", got)
	}
}

func TestIncognitoGoesWithNothingElse(t *testing.T) {
	quietHome(t)
	for _, opt := range []OpenOptions{{Workspace: t.TempDir()}, {ID: "x"}, {Worktree: &Worktree{}}} {
		opt.Incognito = true
		if s, _, err := Open(opt); err == nil {
			s.Close()
			t.Errorf("Open(%+v) works", opt)
		}
	}
}

func TestIncognitoRemembersNoModel(t *testing.T) {
	quietHome(t)
	if err := errors.Join(config.SaveLastProvider("before"), config.SaveLastModel("before")); err != nil {
		t.Fatal(err)
	}
	s := incognitoChat(t)
	s.SetConnection(Connection{ProviderID: "other", Model: "other"})
	s.Connection().Remember()
	if got := config.LastModel(); got != "before" {
		t.Errorf("the next session starts with the model %s", got)
	}
	next := chat(t)
	next.SetConnection(s.Connection())
	next.Connection().Remember()
	if got := config.LastModel(); got != "other" {
		t.Errorf("a normal chat does not remember its model, but %s", got)
	}
}

// homeUsers are the files that may ask for muxon's home folder, and why none of them writes
// something about a session there. Everything else has to use [incognito.Home] or [db.OpenFor],
// which know about incognito chats.
var homeUsers = map[string]string{
	"cmd/muxdev/report.go":                   "reads the home folder for the developers of muxon",
	"desktop/main.go":                        "the log, which leaves out details: see incognito.LogHandler",
	"desktop/internal/recent/recent.go":      "the list of projects, which has no folder of a chat",
	"desktop/internal/ui/window.go":          "reports of a window that hangs, which have no data of a session",
	"internal/app/worktree.go":               "only compares paths",
	"internal/chatdir/chatdir.go":            "only says where chats are that are kept",
	"internal/claims/claims.go":              "has the folder and the id while the chat is open, and no title for incognito chats",
	"internal/config/catalog.go":             "settings of the user",
	"internal/config/config.go":              "settings of the user",
	"internal/config/listing.go":             "the models of a provider",
	"internal/config/slowcheck.go":           "the check of a project, which a chat without one does not have",
	"internal/config/state.go":               "the last model: see Connection.Remember",
	"internal/config/userconfig.go":          "settings of the user",
	"internal/contextengine/instructions.go": "only reads",
	"internal/db/db.go":                      "db.Open: see databaseUsers",
	"internal/incognito/incognito.go":        "decides it",
	"internal/llamacpp/llamacpp.go":          "programs and models for this computer",
	"internal/security/trust.go":             "what the user trusts, which is no folder of a chat",
	"internal/signin/source.go":              "sign-ins",
	"internal/skills/skills.go":              "only reads",
	"internal/turns/turns.go":                "empty files that are locked",
	"internal/worktree/worktree.go":          "worktrees of a project",
}

// databaseUsers are the files that may open the database of muxon without saying for which folder.
var databaseUsers = map[string]string{
	"internal/app/noproject.go": "the folders of chats that are kept",
	"internal/app/sessions.go":  "saved sessions, which an incognito chat never is",
	"internal/app/worktree.go":  "worktrees and saved sessions",
	"internal/app/worktrees.go": "worktrees",
}

// sourceFiles returns the code of muxon by its path, without tests and what only they use.
func sourceFiles(t *testing.T) map[string][]byte {
	t.Helper()
	files := os.DirFS(filepath.Join("..", ".."))
	source := map[string][]byte{}
	err := fs.WalkDir(files, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() || path.Ext(name) != ".go" {
			return err
		}
		if strings.HasSuffix(name, "_test.go") || strings.HasPrefix(name, "internal/testutil/") || name == "internal/config/paths.go" {
			return nil
		}
		source[name], err = fs.ReadFile(files, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return source
}

// TestIncognitoWriters fails when code that is new keeps something in muxon's home folder without
// asking where it belongs. Use [incognito.Home] or [db.OpenFor] there, or say in the lists why it
// has nothing of a session.
func TestIncognitoWriters(t *testing.T) {
	t.Parallel()
	source := sourceFiles(t)
	for _, check := range []struct {
		call  *regexp.Regexp
		known map[string]string
	}{
		{regexp.MustCompile(`\bMuxonHome\(\)`), homeUsers},
		{regexp.MustCompile(`\bdb\.Open\(\)`), databaseUsers},
	} {
		for name, text := range source {
			if check.call.Match(text) && check.known[name] == "" {
				t.Errorf("%s uses %s: an incognito chat must not leave anything there", name, check.call)
			}
		}
		for name := range check.known {
			if !check.call.Match(source[name]) {
				t.Errorf("%s is listed here, but does not use %s", name, check.call)
			}
		}
	}
}
