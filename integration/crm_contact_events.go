package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/contactevents"
	"github.com/Alexey-zaliznuak/aheron-go-sdk/internal/httpclient"
)

// ContactEvent is an immutable entry in a CRM contact's history.
// OccurredAt is the time of the action; CreatedAt is the time CRM recorded it.
// Source is "integration", "project" (project API key) or "platform".
// Older servers omit source and only return integrationId.
type ContactEvent struct {
	Source        string             `json:"source,omitempty"`
	Icon          contactevents.Icon `json:"icon,omitempty"`
	IconURL       string             `json:"iconUrl,omitempty"`
	Type          string             `json:"type,omitempty"`
	ID            string             `json:"id"`
	ProjectID     string             `json:"projectId"`
	ContactID     string             `json:"contactId"`
	IntegrationID *string            `json:"integrationId"`
	Title         string             `json:"title"`
	Details       string             `json:"details"`
	Payload       json.RawMessage    `json:"payload"`
	OccurredAt    time.Time          `json:"occurredAt"`
	CreatedAt     time.Time          `json:"createdAt"`
}

// AppendContactEventParams identifies one action by a stable IdempotencyKey
// within this project, contact and writer. An omitted OccurredAt uses server
// time on the first write. Optional Payload is a JSON object.
type AppendContactEventParams struct {
	// Choose a built-in icon OR an HTTPS URL. Omit both to use the author's defaults.
	Icon           contactevents.Icon `json:"icon,omitempty"`
	IconURL        string             `json:"iconUrl,omitempty"`
	Type           string             `json:"type,omitempty"`
	IdempotencyKey string             `json:"idempotencyKey"`
	Title          string             `json:"title"`
	Details        string             `json:"details,omitempty"`
	Payload        json.RawMessage    `json:"payload,omitempty"`
	OccurredAt     *time.Time         `json:"occurredAt,omitempty"`
}

// AppendContactEvent uses installation OAuth or a project API key with crm.write.
// Retry an unknown outcome with the same key and content to obtain the original
// record. Reusing the key with different content returns HTTP 409.
func (c *CRMClient) AppendContactEvent(ctx context.Context, projectID, contactID string, p AppendContactEventParams) (ContactEvent, error) {
	if c.user != nil || (c.oauth == nil && c.apiKey == "") {
		return ContactEvent{}, fmt.Errorf("integration: AppendContactEvent requires installation OAuth or a project API key")
	}
	if !integrationOAuthUUID(projectID) || !integrationOAuthUUID(contactID) {
		return ContactEvent{}, fmt.Errorf("integration: AppendContactEvent requires UUID projectID and contactID")
	}
	if strings.TrimSpace(p.IdempotencyKey) == "" || strings.TrimSpace(p.Title) == "" {
		return ContactEvent{}, fmt.Errorf("integration: AppendContactEvent requires idempotencyKey and title")
	}
	if p.Type != "" && !contactevents.ValidType(p.Type) {
		return ContactEvent{}, fmt.Errorf("integration: invalid contact event type")
	}
	if !contactevents.ValidIconChoice(p.Icon, p.IconURL) {
		return ContactEvent{}, fmt.Errorf("integration: specify one known icon or a valid HTTPS iconUrl")
	}
	if len(p.Payload) != 0 && !bytes.HasPrefix(bytes.TrimSpace(p.Payload), []byte("{")) {
		return ContactEvent{}, fmt.Errorf("integration: event payload must be a JSON object")
	}
	body, err := json.Marshal(p)
	if err != nil {
		return ContactEvent{}, fmt.Errorf("integration: marshal contact event: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/contacts/"+contactID+"/events", nil, body, true)
	if err != nil {
		return ContactEvent{}, err
	}
	// Installation OAuth also allows an idempotent retry after token rejection.
	req.Idempotent = true
	resp, err := c.do(ctx, req)
	if err != nil {
		return ContactEvent{}, err
	}
	var event ContactEvent
	if err := json.Unmarshal(resp.Body, &event); err != nil {
		return ContactEvent{}, c.decodeError("contact event", err)
	}
	if event.ID == "" || event.ProjectID != projectID || event.ContactID != contactID ||
		(c.oauth != nil && (event.IntegrationID == nil || (event.Source != "" && event.Source != "integration"))) ||
		(c.oauth == nil && (event.IntegrationID != nil || event.Source != "project")) {
		return ContactEvent{}, errCRMOAuthResponse
	}
	return event, nil
}

// ListContactEventIcons reads the public dictionary without sending credentials.
func (c *CRMClient) ListContactEventIcons(ctx context.Context) (map[contactevents.Icon]string, error) {
	resp, err := c.http.Do(ctx, httpclient.Request{Method: http.MethodGet, Path: "/contact-event-icons", Idempotent: true})
	if err != nil {
		return nil, err
	}
	var result map[contactevents.Icon]string
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return nil, c.decodeError("contact event icons", err)
	}
	for _, name := range contactevents.Icons() {
		if !contactevents.ValidIconURL(result[name]) {
			return nil, fmt.Errorf("integration: missing or invalid event icon %q", name)
		}
	}
	return result, nil
}

// ListContactEventsParams selects the next page of events. A zero Limit uses
// the server default (50). Limit is at most 100. Cursor is opaque.
type ListContactEventsParams struct {
	Limit  int
	Cursor string
}

// ContactEventsPage contains a page from a single contact's history.
type ContactEventsPage struct {
	Events     []ContactEvent `json:"events"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// ListContactEvents reads events newest first by (occurredAt, id), with crm.read.
// Continue with NextCursor until it is empty, including after a short page.
func (c *CRMClient) ListContactEvents(ctx context.Context, projectID, contactID string, p ListContactEventsParams) (ContactEventsPage, error) {
	if !integrationOAuthUUID(projectID) || !integrationOAuthUUID(contactID) {
		return ContactEventsPage{}, fmt.Errorf("integration: ListContactEvents requires UUID projectID and contactID")
	}
	if p.Limit < 0 || p.Limit > 100 {
		return ContactEventsPage{}, fmt.Errorf("integration: contact event limit must be 1..100 or zero")
	}
	query := map[string]string{}
	if p.Limit != 0 {
		query["limit"] = strconv.Itoa(p.Limit)
	}
	if p.Cursor != "" {
		query["cursor"] = p.Cursor
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/contacts/"+contactID+"/events", query, nil, true)
	if err != nil {
		return ContactEventsPage{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return ContactEventsPage{}, err
	}
	var page ContactEventsPage
	if err := json.Unmarshal(resp.Body, &page); err != nil {
		return ContactEventsPage{}, c.decodeError("contact events", err)
	}
	if page.Events == nil {
		return ContactEventsPage{}, fmt.Errorf("integration: CRM returned no events array")
	}
	for _, event := range page.Events {
		if event.ID == "" || event.ProjectID != projectID || event.ContactID != contactID {
			return ContactEventsPage{}, fmt.Errorf("integration: invalid contact event in CRM response")
		}
	}
	return page, nil
}
