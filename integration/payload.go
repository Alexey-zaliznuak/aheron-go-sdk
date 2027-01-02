package integration

import (
	"encoding/json"
	"fmt"
)

const (
	// TrafficClassBulk identifies background work such as campaign delivery.
	TrafficClassBulk = "bulk"
	// TrafficClassInteractive identifies work driven by a live interaction.
	TrafficClassInteractive = "interactive"
)

// This file defines the typed values the platform embeds in the requests it
// sends to an integration backend. Unlike earlier versions of the SDK, the
// action request body is NOT a fixed envelope: the integration author designs it
// per version through the platform's action_request_template, referencing the
// placeholders {{context}}, {{actionKey}}, {{blockSettings}}, {{vars}} and
// {{integrationContext}}. The integration therefore decodes the body into its
// own struct with DecodeBody, embedding ExecutionContext wherever it templated
// {{context}}. Trigger and variable requests retain fixed shapes for those
// platform hooks.

// ExecutionContext identifies a parked integrationAction step. The platform
// substitutes it wherever the author's action_request_template references
// {{context}}. The integration passes it straight to StepsClient.Resolve to
// advance the step; correlation is by (ID, Version). InputKey is the input port
// the contact entered the block through (nil when the block has no inputs).
//
// ContactID and ProjectID identify the CRM contact and project the step
// runs for, letting the integration resolve its own per-contact state (e.g. map
// the contact to an external messenger user it already stores). They are omitted
// from the resolve call, which correlates only by (ID, Version).
//
// SchemeID, BranchID and StepID identify where the context was parked. They are not
// needed for a regular Resolve, but integrations may use SchemeID for
// per-scheme configuration, while StepsClient.Reactivate requires StepID to
// re-enter this step's output after the context has moved on.
type ExecutionContext struct {
	ID        string  `json:"id"`
	Version   int64   `json:"version"`
	InputKey  *string `json:"inputKey,omitempty"`
	ContactID string  `json:"contactId,omitempty"`
	ProjectID string  `json:"projectId,omitempty"`
	SchemeID  string  `json:"schemeId,omitempty"`
	BranchID  string  `json:"branchId,omitempty"`
	StepID    string  `json:"stepId,omitempty"`
	// CampaignID is server-authored origin, independent from mutable metadata.
	CampaignID string `json:"campaignId,omitempty"`
	// TrafficClass is the server-assigned class of the action. Older execution
	// versions may omit it. Persist it with automatic follow-ups and retries.
	TrafficClass string `json:"trafficClass,omitempty"`
	// ExecutionRunID identifies the activation that started this work. A
	// reused context ID can carry a different run ID after a new activation.
	ExecutionRunID string          `json:"executionRunId,omitempty"`
	Metadata       json.RawMessage `json:"metadata,omitempty"`
}

// UnmarshalJSON accepts actions signed before the contact rename. The SDK
// verifies the original bytes before decoding. Never rewrite the signed body,
// identifiers in metadata, or the JSON used for a delivery fingerprint.
func (c *ExecutionContext) UnmarshalJSON(data []byte) error {
	type wire ExecutionContext
	var decoded struct {
		wire
		Current  json.RawMessage `json:"contactId"`
		Previous json.RawMessage `json:"subjectId"`
	}
	decoded.wire = wire(*c)
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	id := decoded.Current
	if decoded.Previous != nil {
		if id != nil {
			return fmt.Errorf("integration: conflicting action contact IDs")
		}
		id = decoded.Previous
	}
	if id != nil {
		if err := json.Unmarshal(id, &decoded.ContactID); err != nil {
			return fmt.Errorf("integration: invalid action contact ID: %w", err)
		}
	}
	*c = ExecutionContext(decoded.wire)
	return nil
}

// TriggerSyncRequest is the fixed body the platform POSTs to the integration's
// trigger_sync_url after a project's trigger-block configuration changed. It is a
// ping, not the configuration itself: on receipt the integration re-reads the
// current listing with TriggersClient.ListTriggers.
//
// ConfigVersion is a per-(project, integration) counter the platform increments
// transactionally with each configuration change. It lets the integration ignore
// out-of-order or duplicate deliveries: apply a freshly fetched snapshot only
// when its version is greater than the last one already applied, and guard the
// local snapshot by that version.
type TriggerSyncRequest struct {
	ProjectID     string `json:"projectId"`
	BlockKey      string `json:"blockKey"`
	ConfigVersion int64  `json:"configVersion"`
}

// VariableValuesRequest is the fixed body the platform POSTs to an
// integration-provided variable-values endpoint. Query, Cursor and Limit select
// search mode. Values selects resolve mode, in which the integration returns
// labels for the supplied stored values.
type VariableValuesRequest struct {
	ProjectID   string   `json:"projectId"`
	VariableKey string   `json:"variableKey"`
	Query       *string  `json:"query,omitempty"`
	Cursor      *string  `json:"cursor,omitempty"`
	Limit       *int     `json:"limit,omitempty"`
	Values      []string `json:"values,omitempty"`
}

// VariableValueItem is one selectable value returned by an integration.
type VariableValueItem struct {
	Value string  `json:"value"`
	Title string  `json:"title"`
	Icon  *string `json:"icon,omitempty"`
}

// VariableValuesResponse is the response from a variable-values endpoint.
// NextCursor is used only for search pagination.
type VariableValuesResponse struct {
	Items      []VariableValueItem `json:"items"`
	NextCursor *string             `json:"nextCursor,omitempty"`
}
