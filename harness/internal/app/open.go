package app

import (
	"cmp"
	"context"
	"fmt"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
)

// OpenOptions says which session [Open] returns.
type OpenOptions struct {
	Workspace string
	// Version is the muxon version written to the trace.
	Version string
	// ID continues that saved session. Empty starts a new one.
	ID string
	// Connection is one that the interface uses already, if there is one. The session
	// gets the same without a new check, unless the settings say otherwise by now.
	Connection Connection
	// Goals is [SessionOptions.Goals].
	Goals *Goals
}

// Open returns a new or saved session with the settings of the user and the project.
// If [Start.Reconnect] is set, call [Session.Reconnect] with it next. A saved session that is
// open already, here or in another muxon program, is refused with [claims.ErrOpen].
func Open(opt OpenOptions) (opened *Session, start Start, err error) {
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return nil, Start{}, err
	}
	settings, err := config.LoadEffective(opt.Workspace)
	if err != nil {
		return nil, Start{}, err
	}
	next := SessionOptions{
		Workspace: opt.Workspace, ID: cmp.Or(opt.ID, session.NewID()), Version: opt.Version,
		Permission: settings.Permission, MaxPermission: settings.MaxPermission, Goals: opt.Goals,
	}
	if opt.ID != "" {
		next.Claim, err = ClaimSession(opt.Workspace, opt.ID)
		if err != nil {
			return nil, Start{}, err
		}
		defer func() {
			if err != nil {
				next.Claim.Release()
			}
		}()
		_, past, err := LoadPast(opt.Workspace, opt.ID)
		if err != nil {
			return nil, Start{}, err
		}
		next.Past = &past
	}
	start, err = StartConnection(manifest)
	if err != nil {
		return nil, Start{}, err
	}
	if start.Reconnect != "" {
		if conn, ok := opt.Connection.renew(start.Reconnect, ConnectOptions{Manifest: manifest, SessionID: next.ID, Version: opt.Version}); ok {
			start.Connection, start.Reconnect = conn, ""
		}
	}
	next.Connection = start.Connection
	return NewSession(next), start, nil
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
	choice, ok := findChoice(manifest, providerID)
	if !ok {
		return Connection{}, fmt.Errorf("unknown provider %q", providerID)
	}
	if key == "" {
		key = choice.Key()
	}
	return Connect(ctx, choice, key, opt)
}
