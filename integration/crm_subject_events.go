package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/Alexey-zaliznuak/aheron-go-sdk/subjectevents"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/internal/httpclient"
)

// SubjectEvent is an immutable entry in a CRM subject's history.
// OccurredAt is the time of the action; CreatedAt is the time CRM recorded it.
// IntegrationID is nil for entries written by the platform itself.
type SubjectEvent struct {
	Type          string          `json:"type,omitempty"`
	ID            string          `json:"id"`
	ProjectID     string          `json:"projectId"`
	SubjectID     string          `json:"subjectId"`
	IntegrationID *string         `json:"integrationId"`
	Title         string          `json:"title"`
	Details       string          `json:"details"`
	Payload       json.RawMessage `json:"payload"`
	OccurredAt    time.Time       `json:"occurredAt"`
	CreatedAt     time.Time       `json:"createdAt"`
}

// AppendSubjectEventParams identifies one action by a stable IdempotencyKey
// within this project, subject and writer. An omitted OccurredAt uses server
// time on the first write. Optional Payload is a JSON object.
type AppendSubjectEventParams struct {
	Type           string          `json:"type,omitempty"`
	IdempotencyKey string          `json:"idempotencyKey"`
	Title          string          `json:"title"`
	Details        string          `json:"details,omitempty"`
	Payload        json.RawMessage `json:"payload,omitempty"`
	OccurredAt     *time.Time      `json:"occurredAt,omitempty"`
}

// AppendSubjectEvent writes an installation-authored event with crm.write.
// Retry an unknown outcome with the same key and content to obtain the original
// record. Reusing the key with different content returns HTTP 409.
func (c *CRMClient) AppendSubjectEvent(ctx context.Context, projectID, subjectID string, p AppendSubjectEventParams) (SubjectEvent, error) {
	if c.oauth == nil {
		return SubjectEvent{}, fmt.Errorf("integration: AppendSubjectEvent requires installation OAuth")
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
	if len(p.Payload) != 0 && !bytes.HasPrefix(bytes.TrimSpace(p.Payload), []byte("{")) {
		return SubjectEvent{}, fmt.Errorf("integration: event payload must be a JSON object")
	}
	body, err := json.Marshal(p)
	if err != nil {
		return SubjectEvent{}, fmt.Errorf("integration: marshal subject event: %w", err)
	}
	resp, err := c.oauth.do(ctx, httpclient.Request{
		Method: http.MethodPost, Path: "/projects/" + projectID + "/subjects/" + subjectID + "/events",
		Body: body, Idempotent: true,
	})
	if err != nil {
		return SubjectEvent{}, err
	}
	var event SubjectEvent
	if err := json.Unmarshal(resp.Body, &event); err != nil {
		return SubjectEvent{}, c.decodeError("subject event", err)
	}
	if event.ID == "" || event.ProjectID != projectID || event.SubjectID != subjectID || event.IntegrationID == nil {
		return SubjectEvent{}, errCRMOAuthResponse
	}
	return event, nil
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
