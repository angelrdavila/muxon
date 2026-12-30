package ui

import (
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

// gapText stands for the unchanged lines between two parts of a patch.
const gapText = "⋯\n"

// parsePatch turns the unified diff of one file into the rows that FluidUI draws. Its
// own comparison gives up on large files.
func parsePatch(patch string) fluidui.TextDiff {
	var diff fluidui.TextDiff
	before, after, inPart := 0, 0, false
	for line := range strings.Lines(strings.ToValidUTF8(patch, "\uFFFD")) {
		if from, to, ok := partStart(line); ok {
			if inPart || from > 1 || to > 1 {
				diff.Lines = append(diff.Lines, fluidui.DiffLine{Text: gapText})
			}
			before, after, inPart = from, to, true
			continue
		}
		if !inPart || line[0] == '\\' {
			continue
		}
		row := fluidui.DiffLine{Text: line[1:]}
		switch line[0] {
		case '+':
			row.Kind, row.After = fluidui.DiffInsert, after
			after++
			diff.Insertions++
		case '-':
			row.Kind, row.Before = fluidui.DiffDelete, before
			before++
			diff.Deletions++
		default:
			row.Before, row.After = before, after
			before++
			after++
		}
		diff.Lines = append(diff.Lines, row)
	}
	return diff
}

// partStart reads a line such as "@@ -9,3 +9,4 @@".
func partStart(line string) (before, after int, ok bool) {
	fields := strings.Fields(line)
	if len(fields) < 4 || fields[0] != "@@" || fields[3] != "@@" {
		return 0, 0, false
	}
	number := func(field string) int {
		text, _, _ := strings.Cut(field[1:], ",")
		n, _ := strconv.Atoi(text)
		return n
	}
	return number(fields[1]), number(fields[2]), true
}
