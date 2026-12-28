package db

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	recallTop = 5

	recallIndexSQL = `
		CREATE VIRTUAL TABLE temp.recall USING fts5(content, tokenize = 'porter unicode61');
		INSERT INTO temp.recall (rowid, content) SELECT id, content FROM main.messages`

	recallQuerySQL = `
		SELECT m.content FROM temp.recall
		JOIN main.messages m ON m.id = recall.rowid
		JOIN main.chats c ON c.id = m.chat_id
		WHERE recall MATCH ? AND c.workspace = ?
		ORDER BY bm25(recall) LIMIT ?`
)

type recallMessage struct {
	ID      string `json:"id"`
	Project string `json:"project"`
	Day     int    `json:"day"`
	Text    string `json:"text"`
}

type recallCorpus struct {
	Messages  []recallMessage `json:"messages"`
	Questions []struct {
		Kind    string `json:"kind"`
		Project string `json:"project"`
		Ask     string `json:"ask"`
		Want    string `json:"want"`
		Stale   string `json:"stale"`
	} `json:"questions"`
}

// TestHistoryRecall measures how often text search over the stored history finds
// the message that answers a question. It calls no model. Run it with -v to see
// the score and the misses. Paragraphs of this repo's docs pad each project's
// history. Only questions that reuse the words of the answer must all be found.
func TestHistoryRecall(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	raw, err := os.ReadFile(filepath.Join("testdata", "recall.json"))
	if err != nil {
		t.Fatal(err)
	}
	var corpus recallCorpus
	if err := json.Unmarshal(raw, &corpus); err != nil {
		t.Fatal(err)
	}
	d, err := Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })

	slices.SortStableFunc(corpus.Messages, func(a, b recallMessage) int {
		return a.Day - b.Day
	})
	padding := docParagraphs(t)
	history := map[string][]Message{}
	texts := map[string]string{}
	for _, m := range corpus.Messages {
		texts[m.ID] = m.Text
		history[m.Project] = append(history[m.Project], Message{Role: "assistant", Content: m.Text})
	}
	workspaces := map[string]string{}
	total := 0
	for project, msgs := range history {
		dir := t.TempDir()
		workspaces[project] = canonicalPath(dir)
		chat, err := d.StartChat(Chat{SessionID: "recall", Workspace: dir})
		if err != nil {
			t.Fatal(err)
		}
		all := append(slices.Clone(padding), msgs...)
		total += len(all)
		if err := d.AppendMessages(chat, all); err != nil {
			t.Fatal(err)
		}
	}
	started := time.Now()
	if _, err := d.sql.Exec(recallIndexSQL); err != nil {
		t.Fatal(err)
	}
	t.Logf("indexed %d messages in %v", total, time.Since(started).Round(time.Millisecond))

	type score struct{ first, top, total int }
	scores := map[string]*score{}
	var kinds []string
	started = time.Now()
	for _, q := range corpus.Questions {
		want, ok := texts[q.Want]
		if !ok {
			t.Fatalf("question %q wants unknown message %q", q.Ask, q.Want)
		}
		hits := recallSearch(t, d, q.Ask, workspaces[q.Project])
		s := scores[q.Kind]
		if s == nil {
			s = &score{}
			scores[q.Kind] = s
			kinds = append(kinds, q.Kind)
		}
		s.total++
		rank := slices.Index(hits, want)
		if rank == 0 {
			s.first++
		}
		if rank >= 0 {
			s.top++
		} else {
			t.Logf("missed  (%s) %s", q.Kind, q.Ask)
			if q.Kind == "same words" {
				t.Errorf("text search missed %q, which shares its words", q.Ask)
			}
		}
		if q.Stale != "" {
			if old := slices.Index(hits, texts[q.Stale]); old >= 0 && (rank < 0 || old < rank) {
				t.Logf("old answer first  (%s) %s", q.Kind, q.Ask)
			}
		}
	}
	elapsed := time.Since(started)
	var all score
	for _, kind := range kinds {
		s := scores[kind]
		t.Logf("%-14s first %2d/%d, top %d %2d/%d", kind, s.first, s.total, recallTop, s.top, s.total)
		all.first += s.first
		all.top += s.top
		all.total += s.total
	}
	t.Logf("%-14s first %2d/%d, top %d %2d/%d, %v per question", "all", all.first, all.total, recallTop, all.top, all.total,
		(elapsed / time.Duration(all.total)).Round(time.Microsecond))
}

var recallWord = regexp.MustCompile(`[\p{L}\p{N}_]+`)

const recallStopWords = " a an and any are at be did do does for from get go going have how i in is it of off on or our out should the this to was we were what when where which who why with "

func recallSearch(t *testing.T, d *DB, question, workspace string) []string {
	t.Helper()
	var terms []string
	for _, word := range recallWord.FindAllString(strings.ToLower(question), -1) {
		if !strings.Contains(recallStopWords, " "+word+" ") {
			terms = append(terms, `"`+word+`"`)
		}
	}
	rows, err := d.sql.Query(recallQuerySQL, strings.Join(terms, " OR "), workspace, recallTop)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var hits []string
	for rows.Next() {
		var text string
		if err := rows.Scan(&text); err != nil {
			t.Fatal(err)
		}
		hits = append(hits, text)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return hits
}

func docParagraphs(t *testing.T) []Message {
	t.Helper()
	root := filepath.Join("..", "..", "..", "docs", "harness-architecture")
	var out []Message
	for _, pattern := range []string{"*.md", filepath.Join("tools", "*.md")} {
		files, err := filepath.Glob(filepath.Join(root, pattern))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			body, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			for _, p := range strings.Split(strings.ReplaceAll(string(body), "\r\n", "\n"), "\n\n") {
				if p = strings.TrimSpace(p); len(p) > 60 {
					out = append(out, Message{Role: "assistant", Content: p})
				}
			}
		}
	}
	if len(out) == 0 {
		t.Fatal("no docs found to pad the history")
	}
	return out
}
