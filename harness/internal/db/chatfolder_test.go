package db

import (
	"path/filepath"
	"slices"
	"testing"
)

// chatFolders returns a database with a folder that a chat used, one that none did, and one that
// muxon did not make but that has a session. All are in parent.
func chatFolders(t *testing.T) (database *DB, parent, used, unused, unknown string) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	database = openTest(t)
	parent = canonicalPath(t.TempDir())
	used, unused, unknown = filepath.Join(parent, "used"), filepath.Join(parent, "unused"), filepath.Join(parent, "unknown")
	for _, folder := range []string{used, unused} {
		if err := database.AddChatFolder(t.Context(), folder, parent); err != nil {
			t.Fatal(err)
		}
	}
	say(t, database, used, "a", goal("without a project"))
	say(t, database, unknown, "b", goal("not from muxon"))
	return database, parent, used, unused, unknown
}

func TestSessionsOfChatFolders(t *testing.T) {
	database, parent, used, _, _ := chatFolders(t)
	query := SessionQuery{Workspace: parent}
	if got := listed(t, database, query); !slices.Equal(got, []string{"a=without a project"}) {
		t.Errorf("sessions = %q", got)
	}
	saved, err := database.Sessions(t.Context(), query)
	if err != nil || len(saved) != 1 || saved[0].Project != parent || saved[0].Folder != "" {
		t.Errorf("Sessions() = %+v, %v", saved, err)
	}
	if got, err := database.SessionFolder(t.Context(), parent, "a"); got != used || err != nil {
		t.Errorf("SessionFolder() = %s, %v, want %s", got, err, used)
	}
	if in, err := database.SessionsIn(t.Context(), []string{parent}); err != nil || len(in[parent]) != 1 || in[parent][0].SessionID != "b" {
		t.Errorf("SessionsIn() = %+v, %v, want only the one that muxon made no folder for", in, err)
	}
}

func TestChatFolders(t *testing.T) {
	database, parent, used, unused, unknown := chatFolders(t)
	if got, err := database.UnusedChatFolders(t.Context(), parent); !slices.Equal(got, []string{unused}) || err != nil {
		t.Errorf("UnusedChatFolders() = %q, %v", got, err)
	}
	for folder, want := range map[string]bool{used: true, unknown: false, parent: false} {
		if got, err := database.IsChatFolder(t.Context(), folder); got != want || err != nil {
			t.Errorf("IsChatFolder(%s) = %v, %v", folder, got, err)
		}
	}
}

func TestRemoveChatFolder(t *testing.T) {
	database, _, used, _, unknown := chatFolders(t)
	for _, project := range []string{used, unknown} {
		if _, err := database.KeepDocument(t.Context(), Document{Project: project, Workspace: project, Path: "zorp.md"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := database.RemoveChatFolder(t.Context(), used); err != nil {
		t.Fatal(err)
	}
	if docs, err := database.Documents(t.Context(), ""); err != nil || len(docs) != 1 || docs[0].Project != unknown {
		t.Errorf("after RemoveChatFolder(), Documents() = %+v, %v", docs, err)
	}
	if known, err := database.IsChatFolder(t.Context(), used); known || err != nil {
		t.Errorf("after RemoveChatFolder(), IsChatFolder() = %v, %v", known, err)
	}
}
