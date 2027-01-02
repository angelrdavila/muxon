package ui

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// models is what the settings and the model picker of the chat share: the providers,
// the models that they offer and the connection in use. Its fields belong to the UI
// thread.
type models struct {
	w      *Window
	ctx    context.Context
	cancel context.CancelFunc
	work   sync.WaitGroup

	// loaded is set once found is filled. loads counts the times that the settings were
	// read, and newest is the one that found shows.
	loaded bool
	found  app.Settings
	// logos are the pictures of the providers in found, and badLogos says which can't be shown.
	logos    map[string]logo
	badLogos map[string]error
	loads    atomic.Int64
	newest   int64

	// conn is the connection made while no chat is open.
	conn app.Connection
	// using says which model works.
	using *fluidui.Property[string]

	offers app.Offers
	// order is the [app.ModelOrder] of the model pickers.
	order *fluidui.Property[string]
	// listing is set while the provider in use is asked for its models, and asking has
	// the local providers that are asked without a connection.
	listing bool
	asking  map[string]bool
	// refreshing is set while the other providers are asked for their models, and unanswered
	// says why one did not answer.
	refreshing bool
	unanswered map[string]error
	// wanted is the model to use once the user has connected its provider.
	wanted app.ModelOption
	// modelNote says what the user should know about the models of the provider in use.
	modelNote *fluidui.Property[string]
}

func newModels(w *Window) *models {
	m := &models{
		w: w, using: fluidui.NewProperty(""), modelNote: fluidui.NewProperty(""),
		order: fluidui.NewProperty(string(app.UsualOrder)), offers: app.Offers{}, asking: map[string]bool{},
	}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	return m
}

func (m *models) close() {
	m.cancel()
	m.work.Wait()
}

// load does work away from the UI thread and then reads the settings. done runs on
// the UI thread, with the error of each. work may be nil.
func (m *models) load(work func(context.Context) error, done func(err, loadErr error)) {
	m.work.Go(func() {
		var err error
		if work != nil {
			err = work(m.ctx)
		}
		turn := m.loads.Add(1)
		found, loadErr := app.LoadSettings()
		pictures, bad := logos(found.Providers)
		m.w.ui.Post(func() {
			if turn > m.newest {
				m.found, m.loaded, m.newest = found, true, turn
				m.logos, m.badLogos = pictures, bad
			}
			done(err, loadErr)
		})
	})
}

// connection is what the open chat uses, or what was connected without one.
func (m *models) connection() app.Connection {
	if m.w.chat != nil {
		return m.w.chat.session.Connection()
	}
	return m.conn
}

func (m *models) setConnection(conn app.Connection) {
	if m.w.chat != nil {
		m.w.chat.session.SetConnection(conn)
	} else {
		m.conn = conn
	}
	m.draw()
}

// connected reports whether p is the provider in use.
func (m *models) connected(p app.ProviderInfo) bool {
	conn := m.connection()
	return conn.Provider != nil && conn.ProviderID == p.ID
}

// inUse is the model that every part of the window shows.
func (m *models) inUse() state.ModelInUse {
	if chat := m.w.chat; chat != nil {
		return state.InUse(chat.chat.Status(), chat.session.Connection(), chat.connecting)
	}
	return state.InUse(state.Status{}, m.conn, "")
}

// draw shows the model in use everywhere.
func (m *models) draw() {
	if m.w.chat != nil {
		m.w.chat.status.draw()
		return
	}
	m.using.Set(m.inUse().Sentence())
}

// start says from when the open chat uses a new choice.
func (m *models) start() state.Start {
	switch {
	case m.w.chat == nil:
		return state.NewChats
	case m.w.chat.session.Running():
		return state.NextGoal
	default:
		return state.Now
	}
}

// title is the name of a provider for people.
func (m *models) title(conn app.Connection) string {
	if p, ok := state.FindProvider(m.found, conn.ProviderID); ok {
		return p.Title
	}
	return conn.ProviderTitle()
}

// idle returns an error while the open chat connects a provider, because the end of
// that would undo another choice.
func (m *models) idle() error {
	if chat := m.w.chat; chat != nil && chat.connecting != "" {
		return fmt.Errorf("muxon is still connecting to %s", chat.connecting)
	}
	return nil
}

// use makes name, a model of the provider in use, the model of the next goals and of
// new chats. It returns what to tell the user.
func (m *models) use(name string) (string, error) {
	if err := m.idle(); err != nil {
		return "", err
	}
	conn := m.connection()
	if err := conn.SetModel(name); err != nil {
		return "", err
	}
	m.setConnection(conn)
	conn.Remember()
	return state.PickedText(name, m.start()), nil
}

// connecting starts to connect p, for the open chat too. It uses model, or lets muxon
// choose when that is empty. The caller passes work to [models.load] at once, and may
// show what said returns after success. Until then the old connection stays in use.
func (m *models) connecting(p app.ProviderInfo, key, model string) (work func(context.Context) error, said func() string, err error) {
	if err := m.idle(); err != nil {
		return nil, nil, err
	}
	if model == "" && m.wanted.ProviderID == p.ID {
		model = m.wanted.Name
	}
	opt := app.ConnectOptions{Version: m.w.opt.Version, Model: model, Incognito: m.w.chat != nil && m.w.chat.session.Incognito()}
	var chat *liveSession
	if m.w.chat != nil {
		chat = m.w.chat.liveSession
		chat.connecting, opt.SessionID = p.Title, chat.session.ID()
		m.draw()
	}
	var (
		made  app.Connection
		start state.Start
	)
	work = func(ctx context.Context) error {
		conn, err := app.ConnectProvider(ctx, p.ID, key, opt)
		m.w.ui.Post(func() {
			made = conn
			if chat != nil {
				chat.connecting = ""
			}
			if chat != nil && chat.view() == nil || chat == nil && m.w.chat != nil {
				if chat != nil && err == nil {
					delete(m.offers, p.ID)
					chat.session.SetConnection(conn)
				}
				return
			}
			if err != nil {
				m.draw()
				return
			}
			delete(m.offers, p.ID)
			m.wanted = app.ModelOption{}
			start = m.start()
			m.setConnection(conn)
			m.w.settings.follow()
		})
		if err != nil {
			return fmt.Errorf("could not connect to %s: %w", p.Title, errors.New(security.RedactSecrets(err.Error())))
		}
		return nil
	}
	return work, func() string { return state.ConnectedText(p, made.Model, m.found, start) }, nil
}

// readModels asks the provider in use for its models, unless it has answered before.
func (m *models) readModels() {
	conn := m.connection()
	if _, answered := m.offers[conn.ProviderID]; answered || m.listing || conn.Provider == nil {
		return
	}
	title := m.title(conn)
	if !conn.CanListModels() {
		m.modelNote.Set("muxon can't ask " + title + " for its models, so it shows the ones it knows.")
		return
	}
	m.listing = true
	m.modelNote.Set("Reading the models of " + title + "…")
	m.work.Go(func() {
		list, err := conn.ListModels(m.ctx)
		m.w.ui.Post(func() {
			m.listing = false
			now := m.connection()
			if now.ProviderID != conn.ProviderID {
				m.readModels()
				return
			}
			m.modelNote.Set(m.listed(now, list, err))
			m.offer()
		})
	})
}

// listed keeps what conn's provider answered, and returns what the user should know
// about it.
func (m *models) listed(conn app.Connection, list app.ModelList, err error) string {
	if err == nil {
		err = conn.AddModels(list)
	}
	if err != nil {
		return breakLong("The models of "+m.title(conn)+" could not be read, so these are the ones muxon knows: "+security.RedactSecrets(err.Error()), pageColumns)
	}
	m.setConnection(conn)
	m.offers[conn.ProviderID] = app.Offer{Models: conn.ChatModels(list)}
	if hidden := len(list.NonChat()); hidden > 0 {
		return fmt.Sprintf("Models of %s that can't chat are not shown: %d.", m.title(conn), hidden)
	}
	return ""
}

// askOthers asks the providers that are not in use for their models, which costs nothing.
func (m *models) askOthers() {
	if m.refreshing {
		return
	}
	m.refreshing = true
	using := m.connection().ProviderID
	var others []app.ProviderChoice
	for _, p := range m.found.Providers {
		if p.ID != using {
			others = append(others, p.ProviderChoice)
		}
	}
	var unanswered map[string]error
	m.load(func(ctx context.Context) error {
		unanswered = app.RefreshModels(ctx, others)
		return nil
	}, func(_, loadErr error) {
		m.refreshing, m.unanswered = false, unanswered
		for id, err := range unanswered {
			slog.Warn("the provider did not list its models", "provider", id, "err", err)
		}
		if loadErr != nil {
			slog.Error("read the providers", "err", loadErr)
		}
		m.offer()
	})
}

// askLocal asks the servers on this computer for their models, which costs nothing.
// The provider in use is left to [models.readModels].
func (m *models) askLocal() {
	for _, p := range m.found.Providers {
		if !p.Local || !p.Ready() || m.connected(p) || m.asking[p.ID] {
			continue
		}
		m.asking[p.ID] = true
		m.work.Go(func() {
			names, err := p.LocalModels(m.ctx)
			m.w.ui.Post(func() {
				delete(m.asking, p.ID)
				if !m.connected(p) {
					m.offers[p.ID] = app.Offer{Models: names, Err: err}
				}
				m.offer()
			})
		})
	}
}

// offer shows the present models in the lists that are open.
func (m *models) offer() {
	m.w.settings.offerModels()
	if m.w.chat != nil {
		m.w.chat.picker.offer()
	}
}
