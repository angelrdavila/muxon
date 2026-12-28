package config

import "testing"

func TestSaveAndRemoveCompany(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	models := []ModelDef{{ID: "acme/auto", Provider: "acme", Model: "auto"}, {ID: "acme/s", Provider: "acme", Model: "s"}}
	if err := SaveCompany("deepinfra", "https://x/v1", models); err == nil {
		t.Error("a built-in provider's name was accepted")
	}
	if err := RememberProvider("mine", "http://localhost/v1", ""); err != nil {
		t.Fatal(err)
	}
	if err := SaveCompany("mine", "https://x/v1", models); err == nil {
		t.Error("another provider in the catalog was replaced")
	}
	for range 2 {
		if err := SaveCompany("acme", "https://x/v1", models); err != nil {
			t.Fatal(err)
		}
	}
	m, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := m.ResolveRole("worker")
	if err != nil || worker.ID != "acme/auto" || !m.Providers["acme"].MuxonServer {
		t.Errorf("worker = %+v, %v; want acme/auto on a muxon-server", worker, err)
	}
	if cat, _ := LoadCatalog(); len(cat.Models) != 2 {
		t.Errorf("catalog models = %+v, want no duplicates", cat.Models)
	}

	if err := RemoveCompany("mine"); err == nil {
		t.Error("an ordinary provider was removed")
	}
	if err := RemoveCompany("acme"); err != nil {
		t.Fatal(err)
	}
	m, _ = LoadMergedManifest()
	if worker, _ := m.ResolveRole("worker"); worker == nil || worker.Provider == "acme" {
		t.Errorf("worker = %+v, want muxon's own default", worker)
	}
	if cat, _ := LoadCatalog(); len(cat.Models) != 0 || len(cat.Providers) != 1 {
		t.Errorf("catalog = %+v, want only the other provider", cat)
	}
}
