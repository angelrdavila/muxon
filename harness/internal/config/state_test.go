package config

import (
	"errors"
	"testing"
)

func TestSaveLastModelSurvivesProviderSave(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	if err := SaveLastProvider("opencode-go"); err != nil {
		t.Fatal(err)
	}
	if err := SaveLastModel("gpt-6-luna"); err != nil {
		t.Fatal(err)
	}
	if err := SaveLastProvider("opencode-go"); err != nil {
		t.Fatal(err)
	}
	if LastModel() != "gpt-6-luna" || LastProvider() != "opencode-go" {
		t.Fatalf("provider %q model %q", LastProvider(), LastModel())
	}
	if err := SaveLastProvider("deepinfra"); err != nil {
		t.Fatal(err)
	}
	if LastModel() != "" {
		t.Fatalf("LastModel() = %q after provider switch, want empty", LastModel())
	}
}

func TestReadingWhileAnotherGoroutineSaves(t *testing.T) {
	writeCatalog(t, `{"providers":{"zorp":{"base_url":"http://localhost:1/v1"}}}`)
	if err := SaveLastProvider("zorp"); err != nil {
		t.Fatal(err)
	}
	saved := make(chan error, 1)
	go func() {
		var err error
		for i := 0; i < 300 && err == nil; i++ {
			err = errors.Join(RememberProvider("zorp", "http://localhost:1/v1", ""), SaveLastModel("org/one"))
		}
		saved <- err
	}()
	for {
		cat, err := LoadCatalog()
		if err != nil || len(cat.Providers) != 1 || LastProvider() != "zorp" {
			t.Fatalf("while saving: %+v, %v, last provider %q", cat, err, LastProvider())
		}
		select {
		case err := <-saved:
			if err != nil {
				t.Fatal(err)
			}
			return
		default:
		}
	}
}
