package integration

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/variables"
)

// Vars is the platform's {{vars}} envelope. Variables are grouped by owner;
// projectId and the optional runtime namespaces are supplied by execution.
// Bare references always select Contact, never Project or Integrations.
type Vars struct {
	ProjectID        string                    `json:"projectId,omitempty"`
	Project          map[string]any            `json:"project"`
	Contact          map[string]any            `json:"contact"`
	Integrations     map[string]map[string]any `json:"integrations"`
	Context          map[string]any            `json:"context,omitempty"`
	IntegrationState map[string]any            `json:"integrationState,omitempty"`
}

// ParseVars decodes the platform envelope without rounding JSON numbers through
// float64. Absent/null payloads represent an empty scope. Malformed or flat
// payloads are errors. No partially decoded scope is returned on error.
func ParseVars(raw json.RawMessage) (Vars, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return Vars{}, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	// Read the former top-level owner only at the delivery boundary. Do
	// not recursively rename user keys inside values, events or metadata.
	var result struct {
		Vars
		Current  json.RawMessage `json:"contact"`
		Previous json.RawMessage `json:"subject"`
	}
	if err := decoder.Decode(&result); err != nil {
		return Vars{}, fmt.Errorf("integration: invalid vars envelope: %w", err)
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		return Vars{}, fmt.Errorf("integration: vars envelope must contain one JSON value")
	}
	values := result.Current
	if result.Previous != nil {
		if values != nil {
			return Vars{}, fmt.Errorf("integration: conflicting contact variable namespaces")
		}
		values = result.Previous
	}
	if values != nil {
		fields := json.NewDecoder(bytes.NewReader(values))
		fields.UseNumber()
		if err := fields.Decode(&result.Contact); err != nil {
			return Vars{}, fmt.Errorf("integration: invalid contact variables: %w", err)
		}
	}
	if id, ok := result.Context["subjectId"]; ok {
		if _, mixed := result.Context["contactId"]; mixed {
			return Vars{}, fmt.Errorf("integration: conflicting context contact IDs")
		}
		result.Context["contactId"] = id
		delete(result.Context, "subjectId")
	}
	return result.Vars, nil
}

// Values exposes the shared IO-free scope. Maps are borrowed and must not be
// mutated concurrently with lookups.
func (v Vars) Values() variables.Values {
	return variables.Values{
		Contact: v.Contact, Project: v.Project, Integrations: v.Integrations,
		ProjectID: v.ProjectID, Context: v.Context, IntegrationState: v.IntegrationState,
	}
}

// Lookup resolves one aheronVarsV2 reference without braces. For callers that
// need to distinguish invalid syntax from missing values, parse it using
// variables.ParseReferenceV2 and call Values().Lookup.
func (v Vars) Lookup(key string) (any, bool) {
	ref, err := variables.ParseReferenceV2(key)
	if err != nil {
		return nil, false
	}
	value, found, err := v.Values().Lookup(ref)
	return value, found && err == nil
}

// Substitute renders settings using aheronVarsV2. Missing references become
// empty text; malformed templates must be reported to the operator. Exporters
// must resolve definitions using Template.Parts, not runtime values.
func (v Vars) Substitute(template string) (string, error) {
	return v.SubstituteFunc(template, nil)
}

// SubstituteFunc escapes each substituted value once, leaving literal text
// unchanged. Substituted strings are never reparsed as variable expressions.
func (v Vars) SubstituteFunc(template string, escape func(string) string) (string, error) {
	parsed, err := variables.ParseV2(template)
	if err != nil {
		return "", err
	}
	return parsed.Render(v.Values().Lookup, variables.RenderOptions{Missing: variables.MissingEmpty, Escape: escape})
}

// VarString retains the convenience formatter for already validated values.
// Call variables.Format where encoding failures need to be reported.
func VarString(value any) string {
	text, _ := variables.Format(value)
	return text
}
