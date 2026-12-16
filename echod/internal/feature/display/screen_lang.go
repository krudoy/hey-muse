//go:build !dot

package display

import (
	"strings"

	"github.com/HuskerMinion/techo5/echod/internal/config"
	"github.com/HuskerMinion/techo5/echod/internal/lib/locale"
)

// screenLang is the screen's Language setting, which the clock's day and date, the forecast and the
// weather's words are written in (lib/locale): empty, for every language, is English.
func screenLang() string { return config.Get().Screen.Language }

// homeName is the World clock's own place: the name of the place the setup page saved, when it has
// one — the town the weather is for — and "Here" when it has not.
func homeName() string {
	if n := strings.TrimSpace(config.Get().Home.Place.Name); n != "" {
		return n
	}
	return locale.Here(screenLang())
}
