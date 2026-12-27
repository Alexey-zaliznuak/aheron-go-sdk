package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"time"
)

// AgentExit describes an optional terminal outcome of a conversation.
// IDs stay stable when a label changes. Bindings to the caller's variables
// are private to the caller and must never be supplied to the model.
type AgentExit struct {
	ID        string           `json:"id"`
	Name      string           `json:"name"`
	Condition string           `json:"condition"`
	Fields    []AgentExitField `json:"fields,omitempty"`
}
type AgentExitField struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Type        string `json:"type"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}
type AgentFinish struct {
	Output     string                     `json:"output"`
	Parameters map[string]json.RawMessage `json:"parameters" swaggertype:"object"`
}

var agentIdentifier = regexp.MustCompile("^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$")

func ValidateAgentExits(exits []AgentExit) error {
	ids, names := map[string]bool{}, map[string]bool{}
	for _, x := range exits {
		name := strings.ToLower(strings.TrimSpace(x.Name))
		if !agentIdentifier.MatchString(x.ID) || ids[x.ID] || name == "" || names[name] || strings.TrimSpace(x.Condition) == "" {
			return fmt.Errorf("invalid or duplicate agent exit")
		}
		ids[x.ID], names[name] = true, true
		seen, labels := map[string]bool{}, map[string]bool{}
		for _, f := range x.Fields {
			n := strings.ToLower(strings.TrimSpace(f.Name))
			if !agentIdentifier.MatchString(f.ID) || seen[f.ID] || n == "" || labels[n] {
				return fmt.Errorf("invalid or duplicate agent field")
			}
			seen[f.ID], labels[n] = true, true
			switch f.Type {
			case "number", "boolean", "datetime", "string", "object":
			default:
				return fmt.Errorf("invalid agent field type")
			}
		}
	}
	return nil
}

// Validate checks an outcome against the exact declaration of the original run.
// It never coerces model values. Raw JSON preserves numbers inside objects.
func (f AgentFinish) Validate(exits []AgentExit) error {
	for _, x := range exits {
		if x.ID != f.Output || f.Parameters == nil {
			continue
		}
		matched := 0
		for _, field := range x.Fields {
			raw, ok := f.Parameters[field.ID]
			if !ok {
				if field.Required {
					return fmt.Errorf("required parameter %s missing", field.ID)
				}
				continue
			}
			matched++
			if !validAgentValue(field, raw) {
				return fmt.Errorf("invalid %s parameter %s", field.Type, field.ID)
			}
		}
		if matched != len(f.Parameters) {
			return fmt.Errorf("unknown finish parameter")
		}
		return nil
	}
	return fmt.Errorf("unknown output or missing parameters object")
}
func validAgentValue(field AgentExitField, raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if !json.Valid(raw) || bytes.Equal(raw, []byte("null")) {
		return false
	}
	switch field.Type {
	case "object":
		return raw[0] == '{'
	case "boolean":
		return raw[0] == 't' || raw[0] == 'f'
	case "number":
		return raw[0] == '-' || raw[0] >= '0' && raw[0] <= '9'
	case "string", "datetime":
		var s string
		if json.Unmarshal(raw, &s) != nil || (field.Required && strings.TrimSpace(s) == "") {
			return false
		}
		if field.Type == "datetime" {
			_, e := time.Parse(time.RFC3339, s)
			return e == nil
		}
		return true
	}
	return false
}
