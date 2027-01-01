package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

type pictureOpened struct {
	name string
	err  error
}

// picturesTaken are the pictures of the user that go with the goal.
type picturesTaken struct{ app.GoalPictures }

func (m *Model) showTaken(taken app.GoalPictures) {
	for _, image := range taken.Images {
		m.appendLine("[harness] with the picture " + app.DescribeAttached(image))
	}
	for _, problem := range taken.Problems {
		m.appendLine("[error] picture left out: " + problem)
	}
}

// pictureCommand opens the last picture of the chat, or the one with a name.
func (m *Model) pictureCommand(arg string) tea.Cmd {
	all := m.session.Pictures()
	if len(all) == 0 {
		m.appendLine("no screenshot to open yet · ask the model to look at a page")
		return nil
	}
	arg = strings.TrimSpace(arg)
	names := make([]string, len(all))
	for i, picture := range all {
		names[i] = app.PictureName(picture)
		if arg == "" || arg == names[i] {
			return openPicture(m.session, picture)
		}
	}
	m.appendLine("no screenshot named " + arg + "\n" + strings.Join(names, "\n"))
	return nil
}

func openPicture(session *app.Session, picture provider.Image) tea.Cmd {
	return func() tea.Msg {
		return pictureOpened{name: app.PictureName(picture), err: session.OpenPicture(picture)}
	}
}

func (msg pictureOpened) line() string {
	if msg.err != nil {
		return "[error] " + msg.err.Error()
	}
	return "opened " + msg.name
}

// pictureSuggestions completes the names of the pictures after /picture.
func (m Model) pictureSuggestions(raw string) ([]suggestion, bool) {
	slash, ok := ParseSlash(raw)
	if !ok || slash.Name != "picture" || !strings.Contains(raw, " ") {
		return nil, false
	}
	var list []suggestion
	for i, picture := range m.session.Pictures() {
		name, desc := app.PictureName(picture), ""
		if i == 0 {
			desc = "the last one"
		}
		if strings.HasPrefix(name, strings.TrimLeft(slash.Rest, " ")) {
			list = append(list, suggestion{label: name, desc: desc, insert: "/picture " + name})
		}
	}
	return list, true
}
