package db

import (
	"bufio"
	"database/sql"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	writerEnv      = "MUXON_DB_TEST_WRITER"
	writerRecords  = 40
	writerCount    = 6
	sharedSession  = "shared"
	concurrentRuns = 5
)

//go:embed testdata/schema_v2.sql
var schemaV2SQL string

func TestMain(m *testing.M) {
	if workspace := os.Getenv(writerEnv); workspace != "" {
		os.Exit(runWriter(workspace))
	}
	os.Exit(m.Run())
}

// runWriter is a separate muxon process: it reports ready, waits for stdin to
// close, then opens the database and writes.
func runWriter(workspace string) int {
	fmt.Println("ready")
	_, _ = io.Copy(io.Discard, os.Stdin)
	if err := writeSession(workspace); err != nil {
		fmt.Println(err)
		return 1
	}
	return 0
}

func writeSession(workspace string) error {
	database, err := Open()
	if err != nil {
		return err
	}
	defer database.Close()
	id, err := database.StartChat(Chat{SessionID: sharedSession, Workspace: workspace})
	if err != nil {
		return fmt.Errorf("start chat: %w", err)
	}
	for i := range writerRecords {
		if err := database.AppendMessages(id, []Message{{Role: "user", Content: fmt.Sprint(i)}}); err != nil {
			return fmt.Errorf("append message %d: %w", i, err)
		}
		if err := database.RecordEvent(id, Event{Kind: "state"}); err != nil {
			return fmt.Errorf("record event %d: %w", i, err)
		}
	}
	return nil
}

func openTest(t *testing.T) *DB {
	t.Helper()
	database, err := Open()
	if err != nil {
		t.Fatalf("Open(): %v", err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database
}

func startChat(t *testing.T, database *DB, workspace, session string) string {
	t.Helper()
	id, err := database.StartChat(Chat{SessionID: session, Workspace: workspace})
	if err != nil {
		t.Fatalf("StartChat(%q, %q): %v", workspace, session, err)
	}
	return id
}

func scanOne[T any](t *testing.T, database *DB, query string, args ...any) T {
	t.Helper()
	var got T
	if err := database.sql.QueryRow(query, args...).Scan(&got); err != nil {
		t.Fatalf("%s: %v", query, err)
	}
	return got
}

func TestOpenCreatesPrivateFileInHome(t *testing.T) {
	home := filepath.Join(t.TempDir(), "muxon home #1 100%25")
	t.Setenv("MUXON_HOME", home)
	database := openTest(t)
	startChat(t, database, t.TempDir(), "s")

	path, err := File()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, "muxon.sqlite"); path != want {
		t.Errorf("File() = %q, want %q", path, want)
	}
	for _, name := range []string{path, path + "-wal", path + "-shm"} {
		info, err := os.Stat(name)
		if err != nil {
			t.Fatal(err)
		}
		if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
			t.Errorf("mode of %s = %v, want 0600", name, info.Mode().Perm())
		}
	}
	info, err := os.Stat(home)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o700 {
		t.Errorf("mode of home = %v, want 0700", info.Mode().Perm())
	}
}

func TestOpenDefaultsToUserHome(t *testing.T) {
	t.Setenv("MUXON_HOME", "")
	user := t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("USERPROFILE", user)
	path, err := File()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(user, ".muxon", "muxon.sqlite"); path != want {
		t.Errorf("File() = %q, want %q", path, want)
	}
}

func TestOpenFailsWithoutWritableHome(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUXON_HOME", filepath.Join(blocker, "home"))
	database, err := Open()
	if err == nil {
		_ = database.Close()
		t.Fatal("Open() succeeded, want an error")
	}
	if !strings.Contains(err.Error(), blocker) {
		t.Errorf("Open() error = %q, want it to name %q", err, blocker)
	}
}

func TestEveryConnectionGetsSettings(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	database.sql.SetMaxIdleConns(0)
	for range 2 {
		if got := scanOne[string](t, database, "PRAGMA journal_mode"); got != "wal" {
			t.Errorf("journal_mode = %q, want wal", got)
		}
		for pragma, want := range map[string]int{
			"busy_timeout": int(busyTimeout.Milliseconds()),
			"foreign_keys": 1,
			"synchronous":  1,
		} {
			if got := scanOne[int](t, database, "PRAGMA "+pragma); got != want {
				t.Errorf("%s = %d, want %d", pragma, got, want)
			}
		}
	}
}

func TestTransactionsBeginImmediate(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	holder, other := openTest(t), openTest(t)
	if _, err := other.sql.Exec("PRAGMA busy_timeout = 0"); err != nil {
		t.Fatal(err)
	}
	tx, err := holder.sql.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback() }()
	blocked, err := other.sql.Begin()
	if err == nil {
		_ = blocked.Rollback()
	}
	if !isBusy(err) {
		t.Fatalf("second Begin() error = %v, want busy", err)
	}
}

func TestSessionIDsAreScopedToWorkspace(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	first, second := t.TempDir(), t.TempDir()
	database := openTest(t)
	other := openTest(t)

	firstID := startChat(t, database, first, "test-session")
	secondID := startChat(t, other, second, "test-session")
	if firstID == secondID {
		t.Fatalf("two workspaces share chat %q", firstID)
	}
	for id, contents := range map[string][]string{firstID: {"a", "b"}, secondID: {"c"}} {
		for _, content := range contents {
			if err := database.AppendMessages(id, []Message{{Role: "user", Content: content}}); err != nil {
				t.Fatal(err)
			}
		}
	}

	resumed := startChat(t, other, first, "test-session")
	if resumed != firstID {
		t.Fatalf("resumed chat = %q, want %q", resumed, firstID)
	}
	if err := other.AppendMessages(resumed, []Message{{Role: "user", Content: "d"}}); err != nil {
		t.Fatal(err)
	}

	transcript := `SELECT group_concat(seq || content, ' ' ORDER BY seq) FROM messages WHERE chat_id = ?`
	if got := scanOne[string](t, database, transcript, firstID); got != "1a 2b 3d" {
		t.Errorf("first transcript = %q, want %q", got, "1a 2b 3d")
	}
	if got := scanOne[string](t, database, transcript, secondID); got != "1c" {
		t.Errorf("second transcript = %q, want %q", got, "1c")
	}
	if got := scanOne[int](t, database, `SELECT COUNT(*) FROM chats`); got != 2 {
		t.Errorf("chats = %d, want 2", got)
	}
}

func TestLinkedWorkspaceIsSameWorkspace(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(workspace, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	database := openTest(t)
	if direct, linked := startChat(t, database, workspace, "s"), startChat(t, database, link, "s"); direct != linked {
		t.Errorf("chat through link = %q, want %q", linked, direct)
	}
}

func TestConcurrentHandles(t *testing.T) {
	for range concurrentRuns {
		t.Setenv("MUXON_HOME", t.TempDir())
		workspaces := testWorkspaces(t)
		errs := make(chan error, len(workspaces))
		for _, workspace := range workspaces {
			go func() { errs <- writeSession(workspace) }()
		}
		for range workspaces {
			if err := <-errs; err != nil {
				t.Error(err)
			}
		}
		checkWriters(t)
	}
}

// TestConcurrentProcesses also covers concurrent creation: no writer opens the
// database before all of them are running.
func TestConcurrentProcesses(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for range concurrentRuns {
		t.Setenv("MUXON_HOME", filepath.Join(t.TempDir(), "new"))
		runWriters(t, exe, testWorkspaces(t))
		checkWriters(t)
	}
}

func runWriters(t *testing.T, exe string, workspaces []string) {
	t.Helper()
	type writer struct {
		cmd    *exec.Cmd
		start  io.Closer
		output *bufio.Reader
	}
	var writers []writer
	for _, workspace := range workspaces {
		cmd := exec.Command(exe)
		cmd.Env = append(os.Environ(), writerEnv+"="+workspace)
		stdin, err := cmd.StdinPipe()
		if err != nil {
			t.Fatal(err)
		}
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		writers = append(writers, writer{cmd, stdin, bufio.NewReader(stdout)})
	}
	for _, w := range writers {
		if line, err := w.output.ReadString('\n'); err != nil || line != "ready\n" {
			t.Fatalf("writer said %q, %v, want ready", line, err)
		}
	}
	for _, w := range writers {
		if err := w.start.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, w := range writers {
		output, _ := io.ReadAll(w.output)
		if err := w.cmd.Wait(); err != nil {
			t.Errorf("writer: %v: %s", err, output)
		}
	}
}

// testWorkspaces returns one workspace per writer, except that the last two
// writers share one and so append to the same chat.
func testWorkspaces(t *testing.T) []string {
	t.Helper()
	var workspaces []string
	for range writerCount - 1 {
		workspaces = append(workspaces, t.TempDir())
	}
	return append(workspaces, workspaces[len(workspaces)-1])
}

func checkWriters(t *testing.T) {
	t.Helper()
	database := openTest(t)
	if got := scanOne[int](t, database, `SELECT COUNT(*) FROM chats`); got != writerCount-1 {
		t.Errorf("chats = %d, want %d", got, writerCount-1)
	}
	for _, table := range []string{"messages", "events"} {
		if got := scanOne[int](t, database, `SELECT COUNT(*) FROM `+table); got != writerCount*writerRecords {
			t.Errorf("%s = %d, want %d", table, got, writerCount*writerRecords)
		}
		gaps := `SELECT COUNT(*) FROM (SELECT 1 FROM ` + table + ` GROUP BY chat_id HAVING MAX(seq) != COUNT(*))`
		if got := scanOne[int](t, database, gaps); got != 0 {
			t.Errorf("%d chats have gaps in %s", got, table)
		}
	}
	if got := scanOne[string](t, database, `PRAGMA integrity_check`); got != "ok" {
		t.Errorf("integrity_check = %q, want ok", got)
	}
}

func TestOpenUpgradesOldSchema(t *testing.T) {
	for version, extra := range map[int]string{1: "DROP TABLE logs;", 2: ""} {
		t.Run(fmt.Sprint("version ", version), func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			workspace := canonicalPath(t.TempDir())
			path, err := File()
			if err != nil {
				t.Fatal(err)
			}
			old, err := sql.Open("sqlite", path)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := old.Exec(schemaV2SQL + extra + fmt.Sprintf(`
				INSERT INTO chats (id, workspace, started_at) VALUES ('s1', '%s', '2026-01-01T00:00:00Z');
				INSERT INTO messages (chat_id, seq, role, content, created_at) VALUES ('s1', 1, 'user', 'hi', '2026-01-01T00:00:00Z');
				PRAGMA user_version = %d`, workspace, version)); err != nil {
				t.Fatal(err)
			}
			if err := old.Close(); err != nil {
				t.Fatal(err)
			}

			database := openTest(t)
			if got := scanOne[int](t, database, "PRAGMA user_version"); got != schemaVersion {
				t.Errorf("user_version = %d, want %d", got, schemaVersion)
			}
			id := startChat(t, database, workspace, "s1")
			if id != "s1" {
				t.Fatalf("resumed chat = %q, want the old chat s1", id)
			}
			if err := database.RecordLog(id, Log{Message: "tool call failed", Source: "patch", Error: "patch rejected"}); err != nil {
				t.Fatalf("RecordLog() after upgrade: %v", err)
			}
			if got := scanOne[string](t, database, `SELECT level || '|' || message || '|' || source || '|' || error FROM logs WHERE chat_id = ?`, id); got != "info|tool call failed|patch|patch rejected" {
				t.Errorf("log = %q", got)
			}
			if got := scanOne[string](t, database, `SELECT content FROM messages WHERE chat_id = ?`, id); got != "hi" {
				t.Errorf("old message = %q, want hi", got)
			}
		})
	}
}
