package subjectevents

import "testing"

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
