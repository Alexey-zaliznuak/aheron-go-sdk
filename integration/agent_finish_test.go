package integration

import (
	"encoding/json"
	"testing"
)

func TestAgentFieldTypes(t *testing.T) {
	for _, tc := range []struct{ kind, good, bad string }{
		{"number", "-1.25e2", `"12"`},
		{"boolean", "false", "0"},
		{"datetime", `"2026-01-01T10:00:00Z"`, `"2026-01-01"`},
		{"string", `"value"`, `"  "`},
		{"object", `{}`, `[]`},
	} {
		f := AgentExitField{Type: tc.kind, Required: true}
		if !validAgentValue(f, json.RawMessage(tc.good)) || validAgentValue(f, json.RawMessage(tc.bad)) {
			t.Error(tc.kind)
		}
	}
}

func TestAgentOutcome(t *testing.T) {
	exits := []AgentExit{{ID: "help", Name: "Operator", Condition: "asked", Fields: []AgentExitField{{ID: "reason", Name: "Reason", Type: "string", Required: true}, {ID: "data", Name: "Info", Type: "object"}}}}
	if ValidateAgentExits(exits) != nil || ValidateAgentExits(append(exits, exits...)) == nil {
		t.Fatal("exit ids")
	}
	for raw, valid := range map[string]bool{`{"reason":"ok","data":{"n":9007199254740993}}`: true, `{}`: false, `{"reason":"x","extra":false}`: false, `{"reason":null}`: false, `{"reason":true}`: false, `{"reason":"ok","data":[]}`: false} {
		var f AgentFinish
		f.Output = "help"
		if e := json.Unmarshal([]byte(raw), &f.Parameters); e != nil || (f.Validate(exits) == nil) != valid {
			t.Fatalf("validation: %s", raw)
		}
	}
}
