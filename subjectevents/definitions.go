// Package subjectevents defines public presentation metadata for an author's
// CRM event types. Types are opaque and local to one catalog integration.
package subjectevents

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxAuthors = 50

type Definition struct {
	Type        string `json:"type"`
	IconURL     string `json:"iconUrl"`
	IconBadge   string `json:"iconBadge,omitempty"`
	AccentColor string `json:"accentColor,omitempty"`
	Visibility  string `json:"visibility,omitempty"`
	Label       string `json:"label,omitempty"`
	// Order "action" places an action before its effect at the same instant.
	Order string `json:"order,omitempty"`
}
type Definitions []Definition

var (
	typePattern  = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,127}$`)
	colorPattern = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func ValidType(s string) bool { return typePattern.MatchString(s) }

func (ds Definitions) Validate() error {
	if len(ds) > 256 {
		return fmt.Errorf("too many subject event definitions")
	}
	seen := make(map[string]bool, len(ds))
	for _, d := range ds {
		u, err := url.Parse(d.IconURL)
		if !ValidType(d.Type) || seen[d.Type] || err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Fragment != "" || len(d.IconURL) > 1024 ||
			(d.IconBadge != "" && !ValidType(d.IconBadge)) || (d.AccentColor != "" && !colorPattern.MatchString(d.AccentColor)) ||
			(d.Visibility != "" && d.Visibility != "optional") || (d.Order != "" && d.Order != "action") ||
			utf8.RuneCountInString(d.Label) > 200 || strings.ContainsAny(d.Label, "\r\n") {
			return fmt.Errorf("invalid or duplicate subject event declaration %q", d.Type)
		}
		seen[d.Type] = true
	}
	if b, err := json.Marshal(ds); err != nil || len(b) > 64<<10 {
		return fmt.Errorf("subject event definitions exceed 64 KiB")
	}
	return nil
}
