package app

import (
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/angelrdavila/muxon/harness/internal/assets"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

// maxLogoBytes bounds a logo, which is drawn as large as a letter.
const maxLogoBytes = 1 << 20

// Logo returns the picture that stands for the provider, as the bytes of an SVG, PNG, JPEG or
// GIF file. It is nil for a provider without one.
func (c ProviderChoice) Logo() ([]byte, error) {
	name := c.Def.Logo
	if name == "" {
		return nil, nil
	}
	if data, err := assets.LogosFS.ReadFile("logos/" + name + ".svg"); err == nil {
		return data, nil
	}
	data, err := readLogo(name)
	if err != nil {
		return nil, fmt.Errorf("the logo of %s can't be read: %w", c.Title, err)
	}
	return data, nil
}

func readLogo(path string) ([]byte, error) {
	if !filepath.IsAbs(path) {
		catalog, err := config.CatalogPath()
		if err != nil {
			return nil, err
		}
		path = filepath.Join(filepath.Dir(catalog), path)
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, maxLogoBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxLogoBytes {
		return nil, fmt.Errorf("%s is larger than 1 MB", path)
	}
	return data, nil
}
