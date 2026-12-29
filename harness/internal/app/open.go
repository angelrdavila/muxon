package app

import (
	"context"
	"fmt"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

// Open returns a new session in workspace with the settings of the user and the
// project. If [Start.Reconnect] is set, call [Session.Reconnect] with it next.
func Open(workspace, version string) (*Session, Start, error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return nil, Start{}, err
	}
	start, err := StartConnection(manifest)
	if err != nil {
		return nil, Start{}, err
	}
	settings, err := config.LoadEffective(workspace)
	if err != nil {
		return nil, Start{}, err
	}
	return NewSession(SessionOptions{
		Workspace: workspace, Version: version, Connection: start.Connection,
		Permission: settings.Permission, MaxPermission: settings.MaxPermission,
	}), start, nil
}

// Reconnect connects a provider with the key that the user saved for it.
func (s *Session) Reconnect(ctx context.Context, providerID string) error {
	choice, ok := FindProvider(providerID)
	if !ok {
		return fmt.Errorf("unknown provider %q", providerID)
	}
	conn, err := Connect(ctx, choice, choice.Key(), ConnectOptions{Manifest: s.Connection().Manifest, SessionID: s.ID(), Version: s.opt.Version})
	if err != nil {
		return err
	}
	s.SetConnection(conn)
	return nil
}
