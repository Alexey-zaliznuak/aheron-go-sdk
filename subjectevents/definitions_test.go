package subjectevents

import (
	"strings"
	"testing"
)

func TestEventIcons(t *testing.T) {
	for _, icon := range []Icon{"", "warn", "info", "error", "settings", "money"} {
		if !ValidIconChoice(icon, "") {
			t.Errorf("rejected %q", icon)
		}
	}
	if !ValidIconChoice("", "https://cdn.example.org/path/to/image.png?v=2") {
		t.Fatal("valid URL rejected")
	}
	for _, raw := range []string{"http://example.org/i", "https:///logo", "https://user:pass@example.org/i", "https://host/#part", "data:image/svg+xml,...", "https://host\\bad", "https://host/" + strings.Repeat("x", 1024)} {
		if ValidIconChoice("", raw) {
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestValidate(t *testing.T) {
	good := Definition{Type: "topic.action", IconURL: "https://cdn.example.org/test.svg", AccentColor: "#123456", Order: "action", Visibility: "optional"}
	if err := (Definitions{good}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Definitions{{good, good}, {{Type: "bad type", IconURL: good.IconURL}}, {{Type: "ok", IconURL: "javascript:x"}}, {{Type: "ok", IconURL: good.IconURL, AccentColor: "url(x)"}}} {
		if bad.Validate() == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
