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

	"github.com/Alexey-zaliznuak/aheron-go-sdk/internal/httpclient"
	"github.com/Alexey-zaliznuak/aheron-go-sdk/subjectevents"
)

// SubjectEvent is an immutable entry in a CRM subject's history.
// OccurredAt is the time of the action; CreatedAt is the time CRM recorded it.
// Source is "integration", "project" (project API key) or "platform".
// Older servers omit source and only return integrationId.
type SubjectEvent struct {
	Source        string             `json:"source,omitempty"`
	Icon          subjectevents.Icon `json:"icon,omitempty"`
	IconURL       string             `json:"iconUrl,omitempty"`
	Type          string             `json:"type,omitempty"`
	ID            string             `json:"id"`
	ProjectID     string             `json:"projectId"`
	SubjectID     string             `json:"subjectId"`
	IntegrationID *string            `json:"integrationId"`
	Title         string             `json:"title"`
	Details       string             `json:"details"`
	Payload       json.RawMessage    `json:"payload"`
	OccurredAt    time.Time          `json:"occurredAt"`
	CreatedAt     time.Time          `json:"createdAt"`
}

// AppendSubjectEventParams identifies one action by a stable IdempotencyKey
// within this project, subject and writer. An omitted OccurredAt uses server
// time on the first write. Optional Payload is a JSON object.
type AppendSubjectEventParams struct {
	// Choose a built-in icon OR an HTTPS URL. Omit both to use the author's defaults.
	Icon           subjectevents.Icon `json:"icon,omitempty"`
	IconURL        string             `json:"iconUrl,omitempty"`
	Type           string             `json:"type,omitempty"`
	IdempotencyKey string             `json:"idempotencyKey"`
	Title          string             `json:"title"`
	Details        string             `json:"details,omitempty"`
	Payload        json.RawMessage    `json:"payload,omitempty"`
	OccurredAt     *time.Time         `json:"occurredAt,omitempty"`
}

// AppendSubjectEvent uses installation OAuth or a project API key with crm.write.
// Retry an unknown outcome with the same key and content to obtain the original
// record. Reusing the key with different content returns HTTP 409.
func (c *CRMClient) AppendSubjectEvent(ctx context.Context, projectID, subjectID string, p AppendSubjectEventParams) (SubjectEvent, error) {
	if c.user != nil || (c.oauth == nil && c.apiKey == "") {
		return SubjectEvent{}, fmt.Errorf("integration: AppendSubjectEvent requires installation OAuth or a project API key")
	}
	if !integrationOAuthUUID(projectID) || !integrationOAuthUUID(subjectID) {
		return SubjectEvent{}, fmt.Errorf("integration: AppendSubjectEvent requires UUID projectID and subjectID")
	}
	if strings.TrimSpace(p.IdempotencyKey) == "" || strings.TrimSpace(p.Title) == "" {
		return SubjectEvent{}, fmt.Errorf("integration: AppendSubjectEvent requires idempotencyKey and title")
	}
	if p.Type != "" && !subjectevents.ValidType(p.Type) {
		return SubjectEvent{}, fmt.Errorf("integration: invalid subject event type")
	}
	if !subjectevents.ValidIconChoice(p.Icon, p.IconURL) {
		return SubjectEvent{}, fmt.Errorf("integration: specify one known icon or a valid HTTPS iconUrl")
	}
	if len(p.Payload) != 0 && !bytes.HasPrefix(bytes.TrimSpace(p.Payload), []byte("{")) {
		return SubjectEvent{}, fmt.Errorf("integration: event payload must be a JSON object")
	}
	body, err := json.Marshal(p)
	if err != nil {
		return SubjectEvent{}, fmt.Errorf("integration: marshal subject event: %w", err)
	}
	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/subjects/"+subjectID+"/events", nil, body, true)
	if err != nil {
		return SubjectEvent{}, err
	}
	// Installation OAuth also allows an idempotent retry after token rejection.
	req.Idempotent = true
	resp, err := c.do(ctx, req)
	if err != nil {
		return SubjectEvent{}, err
	}
	var event SubjectEvent
	if err := json.Unmarshal(resp.Body, &event); err != nil {
		return SubjectEvent{}, c.decodeError("subject event", err)
	}
	if event.ID == "" || event.ProjectID != projectID || event.SubjectID != subjectID ||
		(c.oauth != nil && (event.IntegrationID == nil || (event.Source != "" && event.Source != "integration"))) ||
		(c.oauth == nil && (event.IntegrationID != nil || event.Source != "project")) {
		return SubjectEvent{}, errCRMOAuthResponse
	}
	return event, nil
}

// ListSubjectEventIcons reads the public dictionary without sending credentials.
func (c *CRMClient) ListSubjectEventIcons(ctx context.Context) (map[subjectevents.Icon]string, error) {
	resp, err := c.http.Do(ctx, httpclient.Request{Method: http.MethodGet, Path: "/subject-event-icons", Idempotent: true})
	if err != nil {
		return nil, err
	}
	var result map[subjectevents.Icon]string
	if err := json.Unmarshal(resp.Body, &result); err != nil {
		return nil, c.decodeError("subject event icons", err)
	}
	for _, name := range subjectevents.Icons() {
		if !subjectevents.ValidIconURL(result[name]) {
			return nil, fmt.Errorf("integration: missing or invalid event icon %q", name)
		}
	}
	return result, nil
}

// ListSubjectEventsParams selects the next page of events. A zero Limit uses
// the server default (50). Limit is at most 100. Cursor is opaque.
type ListSubjectEventsParams struct {
	Limit  int
	Cursor string
}

// SubjectEventsPage contains a page from a single subject's history.
type SubjectEventsPage struct {
	Events     []SubjectEvent `json:"events"`
	NextCursor string         `json:"nextCursor,omitempty"`
}

// ListSubjectEvents reads events newest first by (occurredAt, id), with crm.read.
// Continue with NextCursor until it is empty, including after a short page.
func (c *CRMClient) ListSubjectEvents(ctx context.Context, projectID, subjectID string, p ListSubjectEventsParams) (SubjectEventsPage, error) {
	if !integrationOAuthUUID(projectID) || !integrationOAuthUUID(subjectID) {
		return SubjectEventsPage{}, fmt.Errorf("integration: ListSubjectEvents requires UUID projectID and subjectID")
	}
	if p.Limit < 0 || p.Limit > 100 {
		return SubjectEventsPage{}, fmt.Errorf("integration: subject event limit must be 1..100 or zero")
	}
	query := map[string]string{}
	if p.Limit != 0 {
		query["limit"] = strconv.Itoa(p.Limit)
	}
	if p.Cursor != "" {
		query["cursor"] = p.Cursor
	}
	req, err := c.bearerRequest(http.MethodGet, "/projects/"+projectID+"/subjects/"+subjectID+"/events", query, nil, true)
	if err != nil {
		return SubjectEventsPage{}, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return SubjectEventsPage{}, err
	}
	var page SubjectEventsPage
	if err := json.Unmarshal(resp.Body, &page); err != nil {
		return SubjectEventsPage{}, c.decodeError("subject events", err)
	}
	if page.Events == nil {
		return SubjectEventsPage{}, fmt.Errorf("integration: CRM returned no events array")
	}
	for _, event := range page.Events {
		if event.ID == "" || event.ProjectID != projectID || event.SubjectID != subjectID {
			return SubjectEventsPage{}, fmt.Errorf("integration: invalid subject event in CRM response")
		}
	}
	return page, nil
}
