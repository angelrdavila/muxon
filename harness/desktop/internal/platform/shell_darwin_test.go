package platform

import (
	"strings"
	"testing"
)

func TestLoginShell(t *testing.T) {
	s := start(t, ShellOptions{Program: "/bin/sh"})
	s.send("echo \"[$0]\"\r")
	s.expect("[-sh]")
}

func TestLanguage(t *testing.T) {
	if got := language([]string{"LANG=zz_ZZ.UTF-8"}); got != nil {
		t.Errorf("a set language becomes %q", got)
	}
	got := language(nil)
	if len(got) != 1 || !strings.HasSuffix(got[0], "UTF-8") {
		t.Errorf("without a language: %q", got)
	}
}
