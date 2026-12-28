package eval

import (
	"fmt"
	"slices"
	"strings"
)

// Area is a part of muxon that a task puts under load.
type Area string

// Areas a task can be tagged with.
const (
	AreaEdit     Area = "edit"
	AreaSearch   Area = "search"
	AreaPlanning Area = "planning"
	AreaVerify   Area = "verify"
)

// Areas lists every area in display order.
func Areas() []Area {
	return []Area{AreaEdit, AreaSearch, AreaPlanning, AreaVerify}
}

// AreaNames lists every area as one comma-separated string.
func AreaNames() string {
	names := make([]string, 0, len(Areas()))
	for _, area := range Areas() {
		names = append(names, string(area))
	}
	return strings.Join(names, ", ")
}

func checkAreas(areas []Area) error {
	for _, area := range areas {
		if !slices.Contains(Areas(), area) {
			return fmt.Errorf("unknown area %q: use %s", area, AreaNames())
		}
	}
	return nil
}

// FilterAreas keeps the tasks tagged with any of the named areas, or every task
// when names is empty.
func FilterAreas(tasks []PreparedTask, names []string) ([]PreparedTask, error) {
	if len(names) == 0 {
		return tasks, nil
	}
	areas := make([]Area, 0, len(names))
	for _, name := range names {
		areas = append(areas, Area(strings.TrimSpace(name)))
	}
	if err := checkAreas(areas); err != nil {
		return nil, err
	}
	var kept []PreparedTask
	for _, task := range tasks {
		for _, area := range areas {
			if slices.Contains(task.Task.Areas, area) {
				kept = append(kept, task)
				break
			}
		}
	}
	if len(kept) == 0 {
		return nil, fmt.Errorf("no selected task is tagged %s", strings.Join(names, " or "))
	}
	return kept, nil
}
