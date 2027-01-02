package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

// OpenOptions says which session [Open] returns.
type OpenOptions struct {
	// Workspace is the folder of the project, or [NoProjectFolder] for a chat without one.
	Workspace string
	// Incognito starts a new chat of which nothing is kept. It has no project, so it goes with no
	// other field that says where to work.
	Incognito bool
	// Version is the muxon version written to the trace.
	Version string
	// ID continues that saved session. Empty starts a new one.
	ID string
	// Connection is one that the interface uses already, if there is one. The session
	// gets the same without a new check, unless the settings say otherwise by now.
	Connection Connection
	// Goals is [SessionOptions.Goals].
	Goals *Goals
	// Worktree is a new one from [NewWorktree] for a new session, which then works there
	// instead of in Workspace. After an error, it is gone.
	Worktree *Worktree
	// From is a session that the user has set up and that a new one in a worktree replaces. The
	// new one starts with its connection, also if the settings say otherwise, and with auto mode
	// as it is there.
	From *Session
	// Trusted lets goals run in a new session without a question. It is for a user who has just
	// answered it. In a worktree with other trust-related files than the project, it has no effect.
	Trusted bool
}

// Open returns a new or saved session with the settings of the user and the project.
// If [Start.Reconnect] is set, call [Session.Reconnect] with it next. A saved session that is
// open already, here or in another muxon program, is refused with [claims.ErrOpen].
func Open(opt OpenOptions) (opened *Session, start Start, err error) {
	defer func() {
		if err != nil {
			err = errors.Join(err, opt.Worktree.Discard(context.Background()))
		}
	}()
	next, err := place(opt)
	if err != nil {
		return nil, Start{}, err
	}
	if opt.ID == "" {
		defer func() {
			if err != nil {
				err = errors.Join(err, next.NoProject.Discard(context.Background()))
			}
		}()
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return nil, Start{}, err
	}
	settings, err := next.Settings()
	if err != nil {
		return nil, Start{}, err
	}
	next.Version, next.Goals = opt.Version, opt.Goals
	next.Permission, next.MaxPermission = settings.Permission, settings.MaxPermission
	if opt.ID != "" {
		next.Claim, err = ClaimSession(next.Workspace, opt.ID)
		if err != nil {
			return nil, Start{}, err
		}
		defer func() {
			if err != nil {
				next.Claim.Release()
			}
		}()
		_, past, err := LoadPast(next.Workspace, opt.ID)
		if err != nil {
			return nil, Start{}, err
		}
		next.Past = &past
	}
	client := ConnectOptions{Manifest: manifest, SessionID: next.ID, Version: opt.Version}
	if opt.From != nil && opt.From.Connection().Provider != nil {
		start.Connection = opt.From.Connection().again(client)
	} else if start, err = StartConnection(manifest); err != nil {
		return nil, Start{}, err
	}
	if start.Reconnect != "" {
		if conn, ok := opt.Connection.renew(start.Reconnect, client); ok {
			start.Connection, start.Reconnect = conn, ""
		}
	}
	next.Connection = start.Connection
	opened = NewSession(next)
	if opt.From != nil && opened.Auto() != opt.From.Auto() {
		if err := opened.SetAuto(opt.From.Auto()); err != nil {
			slog.Warn("the session in the worktree asks before it runs commands", "err", err)
		}
	}
	return opened, start, nil
}

// place says where a session works, and whether the user trusts that place already.
func place(opt OpenOptions) (SessionOptions, error) {
	if opt.Incognito {
		if opt.Workspace != "" || opt.ID != "" || opt.Worktree != nil {
			return SessionOptions{}, errors.New("an incognito chat is always new and has no project")
		}
		chat, err := NewIncognitoFolder()
		if err != nil {
			return SessionOptions{}, fmt.Errorf("no incognito chat was started: %w", err)
		}
		return chat.SessionOptions(), nil
	}
	if opt.ID != "" {
		saved, err := FindSession(context.Background(), opt.Workspace, opt.ID)
		return SessionOptions{Workspace: saved.Workspace, ID: opt.ID, Worktree: saved.Worktree, NoProject: saved.NoProject}, err
	}
	if opt.Worktree != nil {
		return opt.Worktree.SessionOptions(opt.Trusted), nil
	}
	if root, err := NoProjectFolder(); err == nil && resolved(opt.Workspace) == root {
		chat, err := NewChatFolder(context.Background())
		if err != nil {
			return SessionOptions{}, fmt.Errorf("no chat without a project was started: %w", err)
		}
		return chat.SessionOptions(), nil
	}
	if err := CheckProject(opt.Workspace); err != nil {
		return SessionOptions{}, err
	}
	at, err := WorktreeOf(context.Background(), opt.Workspace)
	return SessionOptions{Workspace: opt.Workspace, ID: session.NewID(), Worktree: at, Trusted: opt.Trusted}, err
}

// SessionOptions returns the options for the session that a new worktree was made for. The user may
// trust its project only for now. That counts here if both have the same trust-related files.
func (w *Worktree) SessionOptions(trusted bool) SessionOptions {
	return SessionOptions{Workspace: w.Folder, ID: w.id, Worktree: w, Trusted: trusted && w.trusted}
}

// Reconnect connects a provider with the sign-in or key that muxon has for it.
func (s *Session) Reconnect(ctx context.Context, providerID string) error {
	conn, err := ConnectProvider(ctx, providerID, "", ConnectOptions{SessionID: s.ID(), Version: s.opt.Version, Incognito: s.Incognito()})
	if err != nil {
		return err
	}
	s.SetConnection(conn)
	return nil
}

// ConnectProvider is [Connect] for a provider's id and the present settings of the
// user.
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
	return Connect(ctx, choice, key, opt)
}
