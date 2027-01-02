package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/internal/httpclient"
)

// CRMClient reads and writes contact data in the platform CRM, authorized
// by CRMOAuth when configured, or an explicit user-created project API key. Paths are
// relative to the configured CRMURL, which already carries the "/api/crm" gateway
// prefix.
type CRMClient struct {
	user   *crmUser
	oauth  *crmOAuth
	http   *httpclient.Client
	apiKey string
}

// WithAPIKey returns a copy of the client that authenticates with apiKey instead
// of the key configured on the parent Client. It shares the underlying HTTP
// transport, so it is cheap to derive per request or per project.
// If CRMOAuth or CRMUser is configured, its identity takes precedence and this
// method does not disable it. Construct a separate client for another identity.
//
// Use it when a single integration process acts on behalf of many projects, each
// with its own project API key (for example one delivered per project on
// install): keep one keyless base client and derive c.WithAPIKey(projectKey) at
// call time, rather than constructing a full Client per project.
func (c *CRMClient) WithAPIKey(apiKey string) *CRMClient {
	clone := *c
	clone.apiKey = apiKey
	return &clone
}

// Field is a single (field, value) pair used in contact upserts. Field is a
// variable key, a built-in field ("displayName", "description") or a variable
// definition UUID. Value is any JSON-encodable value (for built-in text fields
// pass a string).
type Field struct {
	Field string
	Value any
}

// Contact is the CRM representation of a contact.
type Contact struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"projectId"`
	DisplayName *string   `json:"displayName,omitempty"`
	Description *string   `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// ContactVariableValue is a stored (or default-derived) variable value on a
// contact. The row has no id of its own: it is addressed by
// (project, contact, definition).
type ContactVariableValue struct {
	ContactID            string          `json:"contactId"`
	ProjectID            string          `json:"projectId"`
	VariableDefinitionID string          `json:"variableDefinitionId"`
	Value                json.RawMessage `json:"value"`
	IsDefault            bool            `json:"isDefault,omitempty"`
	CreatedAt            time.Time       `json:"createdAt"`
}

// ContactTag is a tag assignment addressed by (project, contact, tag).
type ContactTag struct {
	ProjectID string    `json:"projectId"`
	ContactID string    `json:"contactId"`
	TagID     string    `json:"tagId"`
	CreatedAt time.Time `json:"createdAt"`
}

// UpdateContactTagsParams applies an add/remove delta to a contact's tags.
type UpdateContactTagsParams struct {
	AddTags    []string `json:"addTags"`
	RemoveTags []string `json:"removeTags"`
}

// UpsertContactParams locates a contact by the AND of all Find criteria: when
// none match it is created from Create; when exactly one matches (or
// OnMultiple="first") it is updated from Update. Find must be non-empty.
type UpsertContactParams struct {
	Find   []Field
	Create []Field
	Update []Field
	// OnMultiple controls behavior when Find matches more than one contact:
	// "conflict" (default) fails; "first" updates the oldest match.
	OnMultiple string
	// IntegrationID scopes bare field-key resolution to an integration: a key in
	// Find/Create/Update first matches that integration's own variable before
	// falling back to a project variable. Set it to this integration's platform
	// id to target an integration-owned variable (created via
	// CreateIntegrationVariableDefinition) unambiguously even when a project
	// variable shares the key. Empty keeps the default project-first resolution.
	IntegrationID string
}

// UpsertContactResult reports whether a new contact was created and returns the
// contact with its variable values.
type UpsertContactResult struct {
	Created bool                   `json:"created"`
	Contact Contact                `json:"contact"`
	Values  []ContactVariableValue `json:"values"`
}

type fieldWire struct {
	Field string          `json:"field"`
	Value json.RawMessage `json:"value"`
}

type upsertContactBody struct {
	Find          []fieldWire `json:"find"`
	Create        []fieldWire `json:"create,omitempty"`
	Update        []fieldWire `json:"update,omitempty"`
	OnMultiple    string      `json:"onMultiple,omitempty"`
	IntegrationID string      `json:"integrationId,omitempty"`
}

// UpsertContact creates or updates a contact. It is the primary way an
// integration maps its external identity to a platform contact.
func (c *CRMClient) UpsertContact(ctx context.Context, projectID string, p UpsertContactParams) (UpsertContactResult, error) {
	if projectID == "" {
		return UpsertContactResult{}, fmt.Errorf("integration: UpsertContact requires projectID")
	}
	find, err := fieldsToWire(p.Find)
	if err != nil {
		return UpsertContactResult{}, err
	}
	create, err := fieldsToWire(p.Create)
	if err != nil {
		return UpsertContactResult{}, err
	}
	update, err := fieldsToWire(p.Update)
	if err != nil {
		return UpsertContactResult{}, err
	}

	body, err := json.Marshal(upsertContactBody{Find: find, Create: create, Update: update, OnMultiple: p.OnMultiple, IntegrationID: p.IntegrationID})
	if err != nil {
		return UpsertContactResult{}, fmt.Errorf("integration: marshal upsert: %w", err)
	}

	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/contacts/upsert", nil, body, false)
	if err != nil {
		return UpsertContactResult{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return UpsertContactResult{}, err
	}
	var out UpsertContactResult
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return UpsertContactResult{}, c.decodeError("upsert response", err)
	}
	return out, nil
}

// GetContact fetches a contact by id.
func (c *CRMClient) GetContact(ctx context.Context, projectID, contactID string) (Contact, error) {
	if projectID == "" || contactID == "" {
		return Contact{}, fmt.Errorf("integration: GetContact requires projectID and contactID")
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/contacts/"+contactID, nil, nil, true)
	if err != nil {
		return Contact{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return Contact{}, err
	}
	var out Contact
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return Contact{}, c.decodeError("contact", err)
	}
	return out, nil
}

// ListContactVariables returns a contact's variable values (including synthetic
// defaults).
func (c *CRMClient) ListContactVariables(ctx context.Context, projectID, contactID string) ([]ContactVariableValue, error) {
	if projectID == "" || contactID == "" {
		return nil, fmt.Errorf("integration: ListContactVariables requires projectID and contactID")
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/contacts/"+contactID+"/variable-values", nil, nil, true)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []ContactVariableValue
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, c.decodeError("variable values", err)
	}
	return out, nil
}

// ListContactTags returns the tags assigned to a contact.
func (c *CRMClient) ListContactTags(ctx context.Context, projectID, contactID string) ([]ContactTag, error) {
	if projectID == "" || contactID == "" {
		return nil, fmt.Errorf("integration: ListContactTags requires projectID and contactID")
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/contacts/"+contactID+"/tags", nil, nil, true)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []ContactTag
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, c.decodeError("contact tags", err)
	}
	return out, nil
}

// UpdateContactTags applies an add/remove delta and returns all remaining tag
// assignments. Adding an assigned tag or removing an absent tag is a no-op.
func (c *CRMClient) UpdateContactTags(ctx context.Context, projectID, contactID string, p UpdateContactTagsParams) ([]ContactTag, error) {
	if projectID == "" || contactID == "" {
		return nil, fmt.Errorf("integration: UpdateContactTags requires projectID and contactID")
	}
	body, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("integration: marshal contact tags: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPatch, "/projects/"+projectID+"/contacts/"+contactID+"/tags", nil, body, true)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []ContactTag
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, c.decodeError("contact tags", err)
	}
	return out, nil
}

// VariableValue is one (variable definition, value) pair for a batch update.
type VariableValue struct {
	VariableDefinitionID string
	Value                any
}

type variableValueWire struct {
	VariableDefinitionID string          `json:"variableDefinitionId"`
	Value                json.RawMessage `json:"value"`
}

// SetContactVariables upserts a batch of variable values on a contact (PUT). It
// is idempotent, so it is retried on transient failures.
func (c *CRMClient) SetContactVariables(ctx context.Context, projectID, contactID string, values []VariableValue) ([]ContactVariableValue, error) {
	if projectID == "" || contactID == "" {
		return nil, fmt.Errorf("integration: SetContactVariables requires projectID and contactID")
	}
	wire := make([]variableValueWire, 0, len(values))
	for i, v := range values {
		raw, err := json.Marshal(v.Value)
		if err != nil {
			return nil, fmt.Errorf("integration: marshal variable value[%d]: %w", i, err)
		}
		wire = append(wire, variableValueWire{VariableDefinitionID: v.VariableDefinitionID, Value: raw})
	}
	body, err := json.Marshal(wire)
	if err != nil {
		return nil, fmt.Errorf("integration: marshal variable values: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPut, "/projects/"+projectID+"/contacts/"+contactID+"/variable-values", nil, body, true)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []ContactVariableValue
	if len(resp.Body) > 0 {
		if err := json.Unmarshal(resp.Body, &out); err != nil {
			return nil, c.decodeError("variable values", err)
		}
	}
	return out, nil
}

// VariableDefinition is a contact variable definition in a project: a typed,
// named slot (identified by Key) that contacts can carry values for.
type VariableDefinition struct {
	ID           string          `json:"id"`
	ProjectID    string          `json:"projectId"`
	Name         string          `json:"name"`
	Key          string          `json:"key"`
	Type         string          `json:"type"`
	Description  *string         `json:"description,omitempty"`
	DefaultValue json.RawMessage `json:"defaultValue,omitempty"`
	// OwnerType is "project" or "integration". IntegrationID is set only for
	// integration-owned definitions.
	OwnerType     string    `json:"ownerType"`
	IntegrationID *string   `json:"integrationId,omitempty"`
	CreatedAt     time.Time `json:"createdAt"`
}

// ListVariableDefinitionsParams narrows ListVariableDefinitions. The zero value
// lists every definition of the project.
type ListVariableDefinitionsParams struct {
	// OwnerType filters by ownership: "project" or "integration". Empty lists both.
	OwnerType string
	// IntegrationID keeps only definitions owned by that integration.
	IntegrationID string
}

// ListVariableDefinitions returns the project's contact variable definitions,
// optionally filtered by owner. Integrations use it to offer the author a
// picker of existing variables (e.g. "save the reply into variable X") instead
// of a free-form key that may silently not exist.
func (c *CRMClient) ListVariableDefinitions(ctx context.Context, projectID string, p ListVariableDefinitionsParams) ([]VariableDefinition, error) {
	if projectID == "" {
		return nil, fmt.Errorf("integration: ListVariableDefinitions requires projectID")
	}
	var query map[string]string
	if p.OwnerType != "" || p.IntegrationID != "" {
		query = make(map[string]string, 2)
		if p.OwnerType != "" {
			query["ownerType"] = p.OwnerType
		}
		if p.IntegrationID != "" {
			query["integrationId"] = p.IntegrationID
		}
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/variable-definitions", query, nil, true)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []VariableDefinition
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, c.decodeError("variable definitions", err)
	}
	return out, nil
}

// GetVariableDefinition returns one contact variable definition by id.
func (c *CRMClient) GetVariableDefinition(ctx context.Context, projectID, definitionID string) (VariableDefinition, error) {
	if projectID == "" || definitionID == "" {
		return VariableDefinition{}, fmt.Errorf("integration: GetVariableDefinition requires projectID and definitionID")
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/variable-definitions/"+definitionID, nil, nil, true)
	if err != nil {
		return VariableDefinition{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return VariableDefinition{}, err
	}
	var out VariableDefinition
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return VariableDefinition{}, c.decodeError("variable definition", err)
	}
	return out, nil
}

// CreateVariableDefinitionParams is the payload to create a contact variable
// definition. Name and Key are required. Type defaults to "string" server-side
// when empty. DefaultValue, when non-nil, is JSON-encoded.
type CreateVariableDefinitionParams struct {
	Name         string
	Key          string
	Type         string
	Description  *string
	DefaultValue any
}

type createVariableDefinitionBody struct {
	Name         string          `json:"name"`
	Key          string          `json:"key"`
	Type         string          `json:"type,omitempty"`
	Description  *string         `json:"description,omitempty"`
	DefaultValue json.RawMessage `json:"defaultValue,omitempty"`
}

// UpdateVariableDefinitionParams is a partial update of a project-owned
// contact variable definition. Nil fields are left unchanged.
type UpdateVariableDefinitionParams struct {
	Name         *string
	Key          *string
	Type         *string
	Description  *string
	DefaultValue any
}

type updateVariableDefinitionBody struct {
	Name         *string         `json:"name,omitempty"`
	Key          *string         `json:"key,omitempty"`
	Type         *string         `json:"type,omitempty"`
	Description  *string         `json:"description,omitempty"`
	DefaultValue json.RawMessage `json:"defaultValue,omitempty"`
}

// CreateVariableDefinition creates a contact variable definition in a project. It
// returns *APIError with status 409 when a definition with the same key already
// exists; use EnsureVariableDefinition when you want that treated as success.
func (c *CRMClient) CreateVariableDefinition(ctx context.Context, projectID string, p CreateVariableDefinitionParams) (VariableDefinition, error) {
	if projectID == "" {
		return VariableDefinition{}, fmt.Errorf("integration: CreateVariableDefinition requires projectID")
	}
	if p.Name == "" || p.Key == "" {
		return VariableDefinition{}, fmt.Errorf("integration: CreateVariableDefinition requires name and key")
	}

	var defaultRaw json.RawMessage
	if p.DefaultValue != nil {
		raw, err := json.Marshal(p.DefaultValue)
		if err != nil {
			return VariableDefinition{}, fmt.Errorf("integration: marshal default value: %w", err)
		}
		defaultRaw = raw
	}

	body, err := json.Marshal(createVariableDefinitionBody{
		Name:         p.Name,
		Key:          p.Key,
		Type:         p.Type,
		Description:  p.Description,
		DefaultValue: defaultRaw,
	})
	if err != nil {
		return VariableDefinition{}, fmt.Errorf("integration: marshal variable definition: %w", err)
	}

	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/variable-definitions", nil, body, false)
	if err != nil {
		return VariableDefinition{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return VariableDefinition{}, err
	}
	var out VariableDefinition
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return VariableDefinition{}, c.decodeError("variable definition", err)
	}
	return out, nil
}

// UpdateVariableDefinition partially updates a project-owned contact variable
// definition. Integration-owned definitions are managed by their owner and
// should not be passed to this method.
func (c *CRMClient) UpdateVariableDefinition(ctx context.Context, projectID, definitionID string, p UpdateVariableDefinitionParams) (VariableDefinition, error) {
	if projectID == "" || definitionID == "" {
		return VariableDefinition{}, fmt.Errorf("integration: UpdateVariableDefinition requires projectID and definitionID")
	}

	var defaultRaw json.RawMessage
	if p.DefaultValue != nil {
		raw, err := json.Marshal(p.DefaultValue)
		if err != nil {
			return VariableDefinition{}, fmt.Errorf("integration: marshal default value: %w", err)
		}
		defaultRaw = raw
	}
	body, err := json.Marshal(updateVariableDefinitionBody{
		Name: p.Name, Key: p.Key, Type: p.Type, Description: p.Description, DefaultValue: defaultRaw,
	})
	if err != nil {
		return VariableDefinition{}, fmt.Errorf("integration: marshal variable definition update: %w", err)
	}

	req, err := c.bearerRequest(http.MethodPatch, "/projects/"+projectID+"/variable-definitions/"+definitionID, nil, body, true)
	if err != nil {
		return VariableDefinition{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return VariableDefinition{}, err
	}
	var out VariableDefinition
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return VariableDefinition{}, c.decodeError("variable definition", err)
	}
	return out, nil
}

// DeleteVariableDefinition deletes a project-owned contact variable definition
// and its stored contact values.
func (c *CRMClient) DeleteVariableDefinition(ctx context.Context, projectID, definitionID string) error {
	if projectID == "" || definitionID == "" {
		return fmt.Errorf("integration: DeleteVariableDefinition requires projectID and definitionID")
	}
	req, err := c.bearerRequest(http.MethodDelete, "/projects/"+projectID+"/variable-definitions/"+definitionID, nil, nil, true)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, req)
	return err
}

// EnsureVariableDefinition creates a variable definition, treating an
// already-exists conflict (HTTP 409) as success. It is idempotent, so it is safe
// to call repeatedly (for example on every install or process start) to
// guarantee a definition exists before upserting contacts by its key. It does
// not update an existing definition.
func (c *CRMClient) EnsureVariableDefinition(ctx context.Context, projectID string, p CreateVariableDefinitionParams) error {
	if _, err := c.CreateVariableDefinition(ctx, projectID, p); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
			return nil
		}
		return err
	}
	return nil
}

// CreateIntegrationVariableDefinition creates an integration-owned variable
// definition in a project, owned by integrationID. Unlike
// CreateVariableDefinition (which creates a project-owned definition), the
// resulting definition lives in the integration's own owner namespace: its key
// may coincide with a project variable's key or another integration's key
// without conflicting. integrationID must be this integration's platform id.
//
// It returns *APIError with status 409 when a definition with the same key
// already exists for this integration; use EnsureIntegrationVariableDefinition
// when you want that treated as success.
func (c *CRMClient) CreateIntegrationVariableDefinition(ctx context.Context, projectID, integrationID string, p CreateVariableDefinitionParams) (VariableDefinition, error) {
	if projectID == "" || integrationID == "" {
		return VariableDefinition{}, fmt.Errorf("integration: CreateIntegrationVariableDefinition requires projectID and integrationID")
	}
	if p.Name == "" || p.Key == "" {
		return VariableDefinition{}, fmt.Errorf("integration: CreateIntegrationVariableDefinition requires name and key")
	}

	var defaultRaw json.RawMessage
	if p.DefaultValue != nil {
		raw, err := json.Marshal(p.DefaultValue)
		if err != nil {
			return VariableDefinition{}, fmt.Errorf("integration: marshal default value: %w", err)
		}
		defaultRaw = raw
	}

	body, err := json.Marshal(createVariableDefinitionBody{
		Name:         p.Name,
		Key:          p.Key,
		Type:         p.Type,
		Description:  p.Description,
		DefaultValue: defaultRaw,
	})
	if err != nil {
		return VariableDefinition{}, fmt.Errorf("integration: marshal variable definition: %w", err)
	}

	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/integrations/"+integrationID+"/variable-definitions", nil, body, false)
	if err != nil {
		return VariableDefinition{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return VariableDefinition{}, err
	}
	var out VariableDefinition
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return VariableDefinition{}, c.decodeError("variable definition", err)
	}
	return out, nil
}

// EnsureIntegrationVariableDefinition creates an integration-owned variable
// definition, treating an already-exists conflict (HTTP 409) as success. It is
// idempotent, so it is safe to call repeatedly (for example on every install or
// process start) to guarantee a definition exists before upserting contacts by
// its key. It does not update an existing definition.
func (c *CRMClient) EnsureIntegrationVariableDefinition(ctx context.Context, projectID, integrationID string, p CreateVariableDefinitionParams) error {
	if _, err := c.CreateIntegrationVariableDefinition(ctx, projectID, integrationID, p); err != nil {
		var apiErr *APIError
		if errors.As(err, &apiErr) && apiErr.Status == http.StatusConflict {
			return nil
		}
		return err
	}
	return nil
}

// Tag is a project tag that may be assigned to contacts.
type Tag struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"projectId"`
	Name        string    `json:"name"`
	Description *string   `json:"description,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
}

// CreateTagParams is the payload for creating a project tag.
type CreateTagParams struct {
	Name        string
	Description *string
}

// UpdateTagParams is a partial tag update. Nil fields are left unchanged.
type UpdateTagParams struct {
	Name        *string
	Description *string
}

type createTagBody struct {
	Name        string  `json:"name"`
	Description *string `json:"description,omitempty"`
}

type updateTagBody struct {
	Name        *string `json:"name,omitempty"`
	Description *string `json:"description,omitempty"`
}

// ListTags returns all tags in a project.
func (c *CRMClient) ListTags(ctx context.Context, projectID string) ([]Tag, error) {
	if projectID == "" {
		return nil, fmt.Errorf("integration: ListTags requires projectID")
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/tags", nil, nil, true)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []Tag
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return nil, c.decodeError("tags", err)
	}
	return out, nil
}

// CreateTag creates a project tag.
func (c *CRMClient) CreateTag(ctx context.Context, projectID string, p CreateTagParams) (Tag, error) {
	if projectID == "" {
		return Tag{}, fmt.Errorf("integration: CreateTag requires projectID")
	}
	if p.Name == "" {
		return Tag{}, fmt.Errorf("integration: CreateTag requires name")
	}
	body, err := json.Marshal(createTagBody{Name: p.Name, Description: p.Description})
	if err != nil {
		return Tag{}, fmt.Errorf("integration: marshal tag: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/tags", nil, body, false)
	if err != nil {
		return Tag{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return Tag{}, err
	}
	var out Tag
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return Tag{}, c.decodeError("tag", err)
	}
	return out, nil
}

// UpdateTag partially updates a project tag.
func (c *CRMClient) UpdateTag(ctx context.Context, projectID, tagID string, p UpdateTagParams) (Tag, error) {
	if projectID == "" || tagID == "" {
		return Tag{}, fmt.Errorf("integration: UpdateTag requires projectID and tagID")
	}
	body, err := json.Marshal(updateTagBody{Name: p.Name, Description: p.Description})
	if err != nil {
		return Tag{}, fmt.Errorf("integration: marshal tag update: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPatch, "/projects/"+projectID+"/tags/"+tagID, nil, body, true)
	if err != nil {
		return Tag{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return Tag{}, err
	}
	var out Tag
	if err := json.Unmarshal(resp.Body, &out); err != nil {
		return Tag{}, c.decodeError("tag", err)
	}
	return out, nil
}

// DeleteTag deletes a project tag and all of its contact assignments.
func (c *CRMClient) DeleteTag(ctx context.Context, projectID, tagID string) error {
	if projectID == "" || tagID == "" {
		return fmt.Errorf("integration: DeleteTag requires projectID and tagID")
	}
	req, err := c.bearerRequest(http.MethodDelete, "/projects/"+projectID+"/tags/"+tagID, nil, nil, true)
	if err != nil {
		return err
	}
	_, err = c.do(ctx, req)
	return err
}

func (c *CRMClient) bearerRequest(method, path string, query map[string]string, body []byte, idempotent bool) (httpclient.Request, error) {
	if c.oauth != nil || c.user != nil {
		return httpclient.Request{Method: method, Path: path, Query: query, Body: body}, nil
	}
	if c.apiKey == "" {
		return httpclient.Request{}, errNoAPIKey
	}
	return httpclient.Request{
		Method:     method,
		Path:       path,
		Query:      query,
		Headers:    map[string]string{"Authorization": "Bearer " + c.apiKey},
		Body:       body,
		Idempotent: idempotent,
	}, nil
}

func (c *CRMClient) do(ctx context.Context, req httpclient.Request) (*httpclient.Response, error) {
	if c.user != nil {
		return c.user.do(ctx, req)
	}
	if c.oauth != nil {
		return c.oauth.do(ctx, req)
	}
	return c.http.Do(ctx, req)
}

func (c *CRMClient) decodeError(operation string, err error) error {
	if c.oauth != nil || c.user != nil {
		return errCRMOAuthResponse
	}
	return fmt.Errorf("integration: decode %s: %w", operation, err)
}

func fieldsToWire(fields []Field) ([]fieldWire, error) {
	if len(fields) == 0 {
		return nil, nil
	}
	out := make([]fieldWire, 0, len(fields))
	for i, f := range fields {
		raw, err := json.Marshal(f.Value)
		if err != nil {
			return nil, fmt.Errorf("integration: marshal field[%d] %q: %w", i, f.Field, err)
		}
		out = append(out, fieldWire{Field: f.Field, Value: raw})
	}
	return out, nil
}
