package integration

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRedeliveredContactEnvelope(t *testing.T) {
	for _, owner := range []string{"subject", "contact"} {
		raw := []byte(`{"context":{"id":"ec","version":4,"` + owner + `Id":"c","metadata":{"subjectId":"user"}},"vars":{"` + owner + `":{"amount":9007199254740993,"subject":"x"},"context":{"` + owner + `Id":"c","metadata":{"subjectId":"user"}},"project":{"subject":true}}}`)
		original := bytes.Clone(raw)
		var request struct {
			Context ExecutionContext `json:"context"`
			Vars    json.RawMessage  `json:"vars"`
		}
		if err := json.Unmarshal(raw, &request); err != nil {
			t.Fatal(err)
		}
		v, err := ParseVars(request.Vars)
		if err != nil || v.Contact["amount"] != json.Number("9007199254740993") || v.Contact["subject"] != "x" || v.Project["subject"] != true || v.Context["contactId"] != "c" || v.Context["metadata"].(map[string]any)["subjectId"] != "user" {
			t.Fatalf("vars=%+v err=%v", v, err)
		}
		if request.Context.ContactID != "c" || request.Context.Version != 4 || request.Context.ID != "ec" || string(request.Context.Metadata) != `{"subjectId":"user"}` || !bytes.Equal(raw, original) {
			t.Fatalf("context=%+v", request.Context)
		}
		msg, err := json.Marshal(request.Context)
		if err != nil || !bytes.Contains(msg, []byte(`"contactId":"c"`)) || bytes.Contains(msg, []byte(`"subjectId":"c"`)) {
			t.Fatalf("wire=%s err=%v", msg, err)
		}
		if _, ok := v.Context["subjectId"]; ok {
			t.Fatal("old ID exposed")
		}
	}
}

func TestRejectMixedContactEnvelope(t *testing.T) {
	for _, raw := range []string{`{"contact":{},"subject":{}}`, `{"contact":null,"subject":{}}`, `{"context":{"contactId":"c","subjectId":"d"}}`, `{"subject":[]}`, `{"subject":{},"bad":true}`} {
		if _, err := ParseVars(json.RawMessage(raw)); err == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
	for _, raw := range []string{`{"subjectId":"s","contactId":"c"}`, `{"subjectId":"s","contactId":null}`, `{"subjectId":[]}`} {
		if json.Unmarshal([]byte(raw), new(ExecutionContext)) == nil {
			t.Fatalf("accepted %s", raw)
		}
	}
}
