package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/angelrdavila/muxon/harness/internal/chatdir"
	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/incognito"
	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

// NoProject is what the user calls the place of the chats that have no project.
const NoProject = "No project"

var (
	// ErrNoProject is returned for something that only a project can have.
	ErrNoProject = errors.New("this chat has no project")
	// ErrChatFolder means that a folder belongs to a chat without a project, so it can't be
	// opened as a project.
	ErrChatFolder = errors.New("this folder belongs to a chat without a project")
)

// ChatFolder is the folder of a chat without a project. muxon makes one for each, so that chats
// do not overwrite or undo each other's files. Only this package makes one.
//
// The chat runs without a question about trust, because the folder starts empty. What is written
// there later must not change that, so nothing in it ever counts as settings, instructions or
// skills. See [director.Config.NoProject].
type ChatFolder struct {
	// Folder is the workspace of the session.
	Folder string

	id string
	// incognito is set for a chat of which nothing is kept. Folder is a part of it then.
	incognito *incognito.Folder
	// claim keeps other programs from removing the folder before its first goal.
	claim *claims.Held
}

// NoProjectFolder is the folder that stands for [NoProject] where a project is named by its
// folder, as in [Sessions] and [Open]. Each chat works in a folder inside of it.
func NoProjectFolder() (string, error) { return chatdir.Root() }

// IsNoProject reports whether folder is [NoProjectFolder], the folder of a chat in it or a part of
// an incognito chat.
func IsNoProject(folder string) bool { return noProjectAt(resolved(folder)) }

// KnownNoProject is [IsNoProject] with what muxon remembers of the folder. It does not touch it, so
// it is for where the user waits. Nothing may be deleted because of its answer.
func KnownNoProject(folder string) bool { return noProjectAt(reach.Resolved(folder)) }

// noProjectAt is [IsNoProject] for a path without links.
func noProjectAt(at string) bool {
	root, err := chatdir.Root()
	return incognito.Of(at) != "" || err == nil && (at == root || filepath.Dir(at) == root)
}

func resolved(path string) string {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		return real
	}
	return path
}

// CheckProject returns [ErrChatFolder] if a folder can't be a project, because muxon made it for
// a chat that has none.
func CheckProject(folder string) error {
	if IsNoProject(folder) {
		return fmt.Errorf("%w: %s", ErrChatFolder, folder)
	}
	return nil
}

// NewChatFolder makes the folder of a new chat without a project, which starts with [NewSession].
// It also removes those that were left empty by a program that did not end well.
func NewChatFolder(ctx context.Context) (made *ChatFolder, err error) {
	root, err := chatdir.Root()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(root, 0o700); err != nil {
		return nil, err
	}
	database, err := db.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = database.Close() }()
	sweepChatFolders(ctx, database, root)

	c := &ChatFolder{id: session.NewID()}
	c.Folder = filepath.Join(root, c.id)
	if c.claim, err = ClaimSession(c.Folder, c.id); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			c.claim.Release()
		}
	}()
	if err := os.Mkdir(c.Folder, 0o700); err != nil {
		return nil, err
	}
	if err := database.AddChatFolder(ctx, c.Folder, root); err != nil {
		return nil, errors.Join(err, os.Remove(c.Folder))
	}
	return c, nil
}

// sweepChatFolders removes the folders that no chat used and that have no files. The open chats
// claim theirs.
func sweepChatFolders(ctx context.Context, database *db.DB, root string) {
	unused, err := database.UnusedChatFolders(ctx, root)
	if err != nil {
		slog.Warn("could not look for unused folders of chats", "err", err)
		return
	}
	for _, folder := range unused {
		claim, err := ClaimSession(folder, filepath.Base(folder))
		if err != nil {
			continue
		}
		c := &ChatFolder{Folder: folder, id: filepath.Base(folder)}
		if err := c.discard(ctx, database); err != nil {
			slog.Warn("an unused folder of a chat is left", "err", err)
		}
		claim.Release()
	}
}

// chatFolderAt returns the folder of a chat without a project, or nil if muxon made none at that
// path. A folder that is gone is made again, because the conversation is still there. A link is
// an error: the folder that it leads to is not one of these.
func chatFolderAt(ctx context.Context, database *db.DB, folder string) (*ChatFolder, error) {
	root, err := chatdir.Root()
	if err != nil {
		return nil, nil
	}
	if resolved(filepath.Dir(folder)) != root {
		return nil, nil
	}
	folder = filepath.Join(root, filepath.Base(folder))
	known, err := database.IsChatFolder(ctx, folder)
	if err != nil || !known {
		return nil, err
	}
	c := &ChatFolder{Folder: folder, id: filepath.Base(folder)}
	if _, err := os.Lstat(folder); errors.Is(err, fs.ErrNotExist) {
		if err := os.MkdirAll(folder, 0o700); err != nil {
			return nil, err
		}
	}
	return c, c.check()
}

// check makes sure that the folder is where muxon made it, and not a link to somewhere else.
func (c *ChatFolder) check() error {
	if c == nil {
		return nil
	}
	if c.incognito != nil {
		if err := c.incognito.Check(); err != nil {
			return fmt.Errorf("%w: %w", ErrUntrusted, err)
		}
		return nil
	}
	root, err := chatdir.Root()
	if err != nil {
		return err
	}
	if session.CheckID(c.id) != nil || c.Folder != filepath.Join(root, c.id) {
		return fmt.Errorf("%w: %s is not where muxon keeps the folders of chats", ErrUntrusted, c.Folder)
	}
	info, err := os.Lstat(c.Folder)
	if err != nil {
		return fmt.Errorf("the folder of the chat can't be opened: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%w: %s is a link or a file, not the folder that muxon made", ErrUntrusted, c.Folder)
	}
	return nil
}

// SessionOptions returns the options for the session that the folder was made for.
func (c *ChatFolder) SessionOptions() SessionOptions {
	return SessionOptions{Workspace: c.Folder, ID: c.id, NoProject: c, Claim: c.claim}
}

// Discard removes the folder of a new chat that has no conversation and no files, and ends its
// claim. That of an incognito chat goes with all that is in it. It does nothing on nil.
func (c *ChatFolder) Discard(ctx context.Context) error {
	if c == nil {
		return nil
	}
	defer c.claim.Release()
	if c.incognito != nil {
		return c.incognito.Delete()
	}
	return withDocuments(c.Folder, func(database *db.DB) error {
		unused, err := database.UnusedChatFolders(ctx, filepath.Dir(c.Folder))
		if err != nil {
			return err
		}
		for _, folder := range unused {
			if folder == c.Folder {
				return c.discard(ctx, database)
			}
		}
		return nil
	})
}

func (c *ChatFolder) discard(ctx context.Context, database *db.DB) error {
	if files, err := c.files(ctx); err != nil && !errors.Is(err, fs.ErrNotExist) || files > 0 {
		return err
	}
	return c.remove(ctx, database)
}

// remove deletes the folder with everything in it, and what muxon knows about it.
func (c *ChatFolder) remove(ctx context.Context, database *db.DB) error {
	if err := c.removeFiles(ctx, database); err != nil {
		return err
	}
	return database.RemoveChatFolder(ctx, c.Folder)
}

// removeFiles deletes the folder, and the mock-ups that muxon keeps for it. It follows no links.
func (c *ChatFolder) removeFiles(ctx context.Context, database *db.DB) error {
	known, err := database.IsChatFolder(ctx, c.Folder)
	if err != nil {
		return err
	}
	if !known {
		return fmt.Errorf("muxon did not make the folder %s, so it stays", c.Folder)
	}
	if _, err := os.Lstat(c.Folder); err == nil {
		if err := c.check(); err != nil {
			return err
		}
		if err := removeIn(filepath.Dir(c.Folder), c.id); err != nil {
			return err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	l, err := libraryOf(c.Folder)
	if err != nil {
		return err
	}
	if _, err := os.Lstat(l.root); errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return removeIn(filepath.Dir(l.root), filepath.Base(l.root))
}

// removeIn deletes a folder of parent. [os.Root] keeps a link from leading elsewhere.
func removeIn(parent, name string) error {
	root, err := os.OpenRoot(parent)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	if err := root.RemoveAll(name); err != nil {
		return fmt.Errorf("%s can't be removed: %w", filepath.Join(parent, name), err)
	}
	return nil
}

// manyFiles is where [ChatFiles] stops to count.
const manyFiles = 1000

// files counts the files in the folder that are not muxon's own, up to manyFiles.
func (c *ChatFolder) files(ctx context.Context) (int, error) {
	count, own := 0, filepath.Join(c.Folder, ".muxon")
	err := filepath.WalkDir(c.Folder, func(path string, entry fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case ctx.Err() != nil:
			return ctx.Err()
		case path == own:
			if entry.IsDir() {
				return filepath.SkipDir
			}
		case !entry.IsDir():
			if count++; count >= manyFiles {
				return filepath.SkipAll
			}
		}
		return nil
	})
	return count, err
}

// ChatFiles says for a question before [Delete] what is deleted together with a chat that has no
// project, such as "3 files that are in its folder". It is empty if that is nothing but the
// conversation, and always for a session of a project, which keeps its files.
func ChatFiles(ctx context.Context, project, id string) (string, error) {
	if !IsNoProject(project) {
		return "", nil
	}
	var text string
	err := withDocuments(project, func(database *db.DB) error {
		folder, err := database.SessionFolder(ctx, project, id)
		if err != nil {
			return err
		}
		if known, err := database.IsChatFolder(ctx, folder); err != nil || !known {
			return err
		}
		count, err := (&ChatFolder{Folder: folder, id: id}).files(ctx)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		text = describeFiles(count)
		return err
	})
	return text, err
}

// describeFiles is empty for none.
func describeFiles(count int) string {
	switch {
	case count == 0:
		return ""
	case count == 1:
		return "1 file that is in its folder"
	case count >= manyFiles:
		return fmt.Sprintf("more than %d files that are in its folder", manyFiles-1)
	default:
		return fmt.Sprintf("%d files that are in its folder", count)
	}
}

// NoProject reports whether the session is a chat without a project.
func (s *Session) NoProject() bool { return s.opt.NoProject != nil }

// DescribeNoProject says where the files of a chat without a project go.
func (s *Session) DescribeNoProject() string {
	if s.Incognito() {
		return s.describeIncognito()
	}
	return "This chat has no project. It works in a folder of its own, " + s.opt.Workspace + ", which is deleted together with the chat."
}

// Settings returns the settings that count where the session works. A chat without a project has
// those of the user.
func (o SessionOptions) Settings() (config.EffectiveConfig, error) {
	if o.NoProject != nil {
		return config.LoadUserEffective(), nil
	}
	return config.LoadEffective(o.Workspace)
}

// DocumentsFolder is the project that the documents of the session belong to. Chats without a
// project do not share theirs.
func (s *Session) DocumentsFolder() string {
	if s.opt.NoProject != nil {
		return s.opt.Workspace
	}
	return s.Project()
}

// Documents lists the documents of the session's project, or of the chat if it has none.
func (s *Session) Documents(ctx context.Context) (DocumentList, error) {
	return Documents(ctx, s.DocumentsFolder())
}

// ProjectName is what the user calls a project: the name of its folder, [NoProject] or [Incognito].
// It does not touch the folder.
func ProjectName(folder string) string {
	if incognito.Of(reach.Resolved(folder)) != "" {
		return Incognito
	}
	if KnownNoProject(folder) {
		return NoProject
	}
	return filepath.Base(folder)
}

// chatTitles returns the titles of the chats without a project among these folders.
func chatTitles(ctx context.Context, database *db.DB, folders map[string]bool) (map[string]string, error) {
	titles := map[string]string{}
	for folder := range folders {
		if !KnownNoProject(folder) {
			continue
		}
		saved, err := database.Sessions(ctx, db.SessionQuery{Workspace: folder, Limit: 1})
		if err == nil && len(saved) == 0 {
			saved, err = database.Sessions(ctx, db.SessionQuery{Workspace: folder, Archived: true, Limit: 1})
		}
		if err != nil {
			return nil, err
		}
		if len(saved) > 0 {
			titles[folder] = title(saved[0].Goal)
		}
	}
	return titles, nil
}
