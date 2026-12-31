package config

import (
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
)

// stateFile keeps two changes in this process from losing each other, and keeps a
// reader from seeing a file that is half written.
var stateFile sync.RWMutex

type uiState struct {
	LastProvider string `json:"last_provider,omitempty"`
	LastModel    string `json:"last_model,omitempty"`
	InstallID    string `json:"install_id,omitempty"`
}

func statePath() (string, error) {
	home, err := MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "state.json"), nil
}

func loadUIState() (uiState, error) {
	path, err := statePath()
	if err != nil {
		return uiState{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return uiState{}, nil
		}
		return uiState{}, err
	}
	var s uiState
	if err := json.Unmarshal(b, &s); err != nil {
		return uiState{}, err
	}
	return s, nil
}

func saveUIState(s uiState) error {
	path, err := statePath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(b, '\n'), 0o644)
}

// LastProvider returns the provider id the interactive session last connected.
func LastProvider() string {
	stateFile.RLock()
	defer stateFile.RUnlock()
	s, err := loadUIState()
	if err != nil {
		return ""
	}
	return s.LastProvider
}

// LastModel returns the worker model last selected for LastProvider.
func LastModel() string {
	stateFile.RLock()
	defer stateFile.RUnlock()
	s, err := loadUIState()
	if err != nil {
		return ""
	}
	return s.LastModel
}

// SaveLastProvider records the connected provider id. It never stores a key.
// Switching to a different provider clears the saved model.
func SaveLastProvider(id string) error {
	stateFile.Lock()
	defer stateFile.Unlock()
	s, err := loadUIState()
	if err != nil {
		return err
	}
	if s.LastProvider != id {
		s.LastModel = ""
	}
	s.LastProvider = id
	return saveUIState(s)
}

// SaveLastModel records the worker model for the current provider.
func SaveLastModel(model string) error {
	stateFile.Lock()
	defer stateFile.Unlock()
	s, err := loadUIState()
	if err != nil {
		return err
	}
	s.LastModel = model
	return saveUIState(s)
}

// InstallID returns the random id of this installation of muxon, a UUID. It says nothing
// about the user or the computer. The first call makes it.
func InstallID() (string, error) {
	stateFile.Lock()
	defer stateFile.Unlock()
	s, err := loadUIState()
	if err != nil {
		return "", err
	}
	if s.InstallID != "" {
		return s.InstallID, nil
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	s.InstallID = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	return s.InstallID, saveUIState(s)
}
