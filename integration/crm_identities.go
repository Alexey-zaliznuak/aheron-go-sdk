package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
)

type IdentityItem struct {
	Key         string `json:"key"`
	DisplayName string `json:"displayName"`
}

// IdentityBatch uses two string variables for (namespace,key). Optional
// mutations append a unique string and set a string to prefix + subject UUID.
type IdentityBatch struct {
	IntegrationID  string         `json:"integrationId,omitempty"`
	NamespaceField string         `json:"namespaceField"`
	Namespace      string         `json:"namespace"`
	KeyField       string         `json:"keyField"`
	ArrayField     string         `json:"arrayField,omitempty"`
	AddUnique      string         `json:"addUnique,omitempty"`
	DerivedField   string         `json:"derivedField,omitempty"`
	Prefix         string         `json:"prefix,omitempty"`
	Items          []IdentityItem `json:"items"`
}

type IdentityResult struct {
	Key       string `json:"key"`
	SubjectID string `json:"subjectId"`
	Created   bool   `json:"created"`
}

// EnsureSubjectIdentities atomically ensures 1..128 distinct keys, in input order.
func (c *CRMClient) EnsureSubjectIdentities(ctx context.Context, projectID string, batch IdentityBatch) ([]IdentityResult, error) {
	if projectID == "" || len(batch.Items) == 0 || len(batch.Items) > 128 {
		return nil, fmt.Errorf("integration: expected project and 1..128 identities")
	}
	body, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	req, err := c.bearerRequest(http.MethodPost, "/projects/"+projectID+"/subjects/ensure-identities", nil, body, false)
	if err != nil {
		return nil, err
	}
	resp, err := c.do(ctx, req)
	if err != nil {
		return nil, err
	}
	var out []IdentityResult
	if err = json.Unmarshal(resp.Body, &out); err != nil {
		return nil, c.decodeError("ensure identities", err)
	}
	if len(out) != len(batch.Items) {
		return nil, fmt.Errorf("integration: incomplete identity results")
	}
	for i, row := range out {
		if row.Key != batch.Items[i].Key || row.SubjectID == "" {
			return nil, fmt.Errorf("integration: mismatched identity result")
		}
	}
	return out, nil
}
