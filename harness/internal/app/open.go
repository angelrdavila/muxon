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

// Reconnect connects a provider with the key that muxon has for it.
func (s *Session) Reconnect(ctx context.Context, providerID string) error {
	conn, err := ConnectProvider(ctx, providerID, "", ConnectOptions{SessionID: s.ID(), Version: s.opt.Version})
	if err != nil {
		return err
	}
	s.SetConnection(conn)
	return nil
}

// ConnectProvider is [Connect] for a provider's id and the present settings of the
// user. An empty key means the one that muxon already has.
func ConnectProvider(ctx context.Context, providerID, key string, opt ConnectOptions) (Connection, error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return Connection{}, err
	}
	opt.Manifest = manifest
	for _, choice := range providerChoices(manifest) {
		if choice.ID == providerID {
			if key == "" {
				key = choice.Key()
			}
			return Connect(ctx, choice, key, opt)
		}
	}
	return Connection{}, fmt.Errorf("unknown provider %q", providerID)
}
