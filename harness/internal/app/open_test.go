package app

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenAndReconnect(t *testing.T) {
	url := serve(t, http.StatusOK, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	setupProviders(t, `{"providers":{"zorp":{"base_url":"`+url+`"}},"models":[{"id":"zorp-1","provider":"zorp","model":"zorp-1"}]}`)
	storeKey(t, "zorp")
	remember(t, "zorp", "zorp-1")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "muxon.toml"), []byte("[security]\npermission = \"read\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, start, err := Open(dir, "test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	if start.Reconnect != "zorp" || s.Permission() != "read" || s.Workspace() != dir || s.Trusted() {
		t.Fatalf("reconnect %q, permission %q, workspace %q, trusted %t", start.Reconnect, s.Permission(), s.Workspace(), s.Trusted())
	}
	if err := s.Reconnect(t.Context(), start.Reconnect); err != nil {
		t.Fatal(err)
	}
	if conn := s.Connection(); conn.Provider == nil || conn.Model != "zorp-1" {
		t.Errorf("connection = %+v", conn)
	}
	if err := s.Reconnect(t.Context(), "gone"); err == nil {
		t.Error("connected to a provider that does not exist")
	}
}
