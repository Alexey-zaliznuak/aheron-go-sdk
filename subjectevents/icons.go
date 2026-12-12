package subjectevents

import (
	"net/url"
	"strings"
	"unicode/utf8"
)

// Icon is a built-in illustration for an individual CRM history entry.
// The CRM supplies its URL. Clients need not know the asset host.
type Icon string

const (
	IconInfo     Icon = "info"
	IconWarn     Icon = "warn"
	IconError    Icon = "error"
	IconSettings Icon = "settings"
	IconMoney    Icon = "money"
)

func Icons() []Icon {
	return []Icon{IconInfo, IconWarn, IconError, IconSettings, IconMoney}
}

// ValidIconURL performs syntax checks only. The API never fetches the image.
func ValidIconURL(raw string) bool {
	if len(raw) > 1024 || !strings.HasPrefix(raw, "https://") || !utf8.ValidString(raw) ||
		strings.ContainsAny(raw, " \t\r\n\\#") {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(u.Host, "%")
}

// ValidIconChoice accepts one optional override. A response may contain
// both fields because the server also resolves the built-in name to a URL.
func ValidIconChoice(icon Icon, raw string) bool {
	if raw != "" {
		return icon == "" && ValidIconURL(raw)
	}
	if icon == "" {
		return true
	}
	for _, name := range Icons() {
		if name == icon {
			return true
		}
	}
	return false
}
