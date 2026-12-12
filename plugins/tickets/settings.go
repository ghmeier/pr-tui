package tickets

import (
	"cmp"
	"errors"
	"strings"
)

const defaultURLPrefix = "https://tickets.example.com/browse/"

type settings struct {
	URLPrefix string `toml:"url_prefix"`
}

func loadSettings(decodeSection func(name string, target any) error) (settings, error) {
	var section settings
	if err := decodeSection("tickets", &section); err != nil {
		return settings{}, err
	}
	section.URLPrefix = cmp.Or(section.URLPrefix, defaultURLPrefix)
	if !strings.HasPrefix(section.URLPrefix, "https://") && !strings.HasPrefix(section.URLPrefix, "http://") {
		return settings{}, errors.New(`[tickets] url_prefix must start with "https://" or "http://"`)
	}
	return section, nil
}
