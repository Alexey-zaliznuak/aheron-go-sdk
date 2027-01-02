package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

// ContactTagCondition tests whether a tag is assigned: Op is has or notHas.
type ContactTagCondition struct {
	TagID string `json:"tagId"`
	Op    string `json:"op"`
}

// ContactTagConditionGroup combines its conditions with AND.
type ContactTagConditionGroup struct {
	Conditions []ContactTagCondition `json:"conditions"`
}

// ContactTagsFilter combines Groups with OR. AnyOf/NoneOf are the legacy
// representation accepted by CRM and must not be mixed with Groups.
type ContactTagsFilter struct {
	Groups []ContactTagConditionGroup `json:"groups,omitempty"`
	AnyOf  []string                   `json:"anyOf,omitempty"`
	NoneOf []string                   `json:"noneOf,omitempty"`
}

// ContactVariableCondition addresses a definition by ID, including integration
// definitions. Op is eq, exists, notExists or contains. Eq and contains require
// Value; contains tests array membership, not a substring of a string.
// RawMessage preserves JSON null, false, zero and structured values.
type ContactVariableCondition struct {
	DefinitionID string          `json:"definitionId"`
	Op           string          `json:"op"`
	Value        json.RawMessage `json:"value,omitempty"`
}

// ContactFilter combines the tag expression and all variable conditions with
// AND. Inclusion is applied with OR after these conditions, then exclusion
// wins: matched = !excluded && (conditionsMatch || included).
type ContactFilter struct {
	ManualOnly        bool                       `json:"manualOnly,omitempty"`
	Tags              *ContactTagsFilter         `json:"tags,omitempty"`
	Variables         []ContactVariableCondition `json:"variables,omitempty"`
	IncludeContactIDs []string                   `json:"includeContactIds,omitempty"`
	ExcludeContactIDs []string                   `json:"excludeContactIds,omitempty"`
}

// SearchContactsRequest selects a page of project contacts. A nil Filter matches
// everyone. Mode is matched (default, return matches only) or all (return every
// contact with its Matched flag). Search is a case-insensitive display-name
// prefix. Cursor is an opaque token from the previous response. Limit defaults
// to 50 and is capped by CRM at 200.
type SearchContactsRequest struct {
	RequiredFilter *ContactFilter `json:"requiredFilter,omitempty"`
	Filter         *ContactFilter `json:"filter"`
	Mode           string         `json:"mode,omitempty"`
	Search         string         `json:"search,omitempty"`
	Cursor         string         `json:"cursor,omitempty"`
	Limit          int            `json:"limit,omitempty"`
}

type CountContactsRequest struct {
	Filter         *ContactFilter `json:"filter"`
	RequiredFilter *ContactFilter `json:"requiredFilter,omitempty"`
	Search         string         `json:"search,omitempty"`
}

func (c *CRMClient) CountContacts(ctx context.Context, projectID string, input CountContactsRequest) (int, error) {
	if !integrationOAuthUUID(projectID) {
		return 0, fmt.Errorf("integration: CountContacts requires a UUID projectID")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return 0, err
	}
	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/contacts/search/count", nil, body, true)
	if err != nil {
		return 0, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return 0, err
	}
	var out struct {
		Count *int `json:"count"`
	}
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return 0, c.decodeError("contact count", err)
	}
	if out.Count == nil || *out.Count < 0 {
		return 0, fmt.Errorf("integration: invalid contact count response")
	}
	return *out.Count, nil
}

// SearchContactItem is a contact paired with the filter result.
type SearchContactItem struct {
	ID          string    `json:"id"`
	DisplayName *string   `json:"displayName,omitempty"`
	Description *string   `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	Matched     bool      `json:"matched"`
}

// SearchContactsResponse is ordered by createdAt DESC, id DESC. A non-nil cursor
// is returned for a full page; the following page may still be empty.
type SearchContactsResponse struct {
	Items      []SearchContactItem `json:"items"`
	NextCursor *string             `json:"nextCursor"`
}

// SearchContacts reads a page from POST /projects/{projectID}/contacts/search.
// OAuth installations require crm.read and remain bound to their project.
// This POST is read-only and safe to replay under the transport's retry policy.
func (c *CRMClient) SearchContacts(ctx context.Context, projectID string, input SearchContactsRequest) (SearchContactsResponse, error) {
	if !integrationOAuthUUID(projectID) {
		return SearchContactsResponse{}, fmt.Errorf("integration: SearchContacts requires a UUID projectID")
	}
	body, err := json.Marshal(input)
	if err != nil {
		return SearchContactsResponse{}, fmt.Errorf("integration: marshal contact search: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/contacts/search", nil, body, true)
	if err != nil {
		return SearchContactsResponse{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return SearchContactsResponse{}, err
	}
	var out SearchContactsResponse
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return SearchContactsResponse{}, c.decodeError("contact search", err)
	}
	return out, nil
}
