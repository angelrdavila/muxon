//go:build !windows

package clipboard

import (
	"context"
	"errors"
)

func readWindows(context.Context) (Content, error) { return Content{}, errors.ErrUnsupported }
