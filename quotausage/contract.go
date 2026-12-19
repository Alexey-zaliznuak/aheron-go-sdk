// Package quotausage defines the installation-scoped usage API shared by the
// integration SDK, authorization gateway and billing service.
package quotausage

import (
	"errors"
	"github.com/google/uuid"
)

const MaxSamples = 256

// QuotaScope must be captured from the active installation, not user input.
type QuotaScope struct {
	ProjectID      string `json:"projectId"`
	InstallationID string `json:"installationId"`
}

func ValidUUID(s string) bool {
	u, e := uuid.Parse(s)
	return e == nil && u != uuid.Nil && u.String() == s
}
func (s QuotaScope) Valid() bool {
	return ValidUUID(s.ProjectID) && ValidUUID(s.InstallationID)
}

// QuotaSample counts whole units, at the first event's Unix timestamp in microseconds.
type QuotaSample struct {
	At      int64  `json:"at"`
	QuotaID string `json:"quotaId"`
	Units   uint64 `json:"units"`
}

// QuotaBatch is immutable across attempts, including after an ambiguous response.
type QuotaBatch struct {
	QuotaScope
	BatchID string         `json:"batchId"`
	Samples []QuotaSample  `json:"samples,omitempty"`
	Storage *StorageWindow `json:"storage,omitempty"`
}

func (b QuotaBatch) Validate() error {
	if b.Storage != nil {
		if !b.Valid() || len(b.Samples) != 0 || !b.Storage.Valid() || b.BatchID != b.Storage.BatchID(b.ProjectID) {
			return errors.New("integration: invalid storage window")
		}
		return nil
	}
	if !b.Valid() || !ValidUUID(b.BatchID) || len(b.Samples) == 0 || len(b.Samples) > MaxSamples {
		return errors.New("integration: invalid quota batch")
	}
	for _, p := range b.Samples {
		if !ValidUUID(p.QuotaID) || p.At <= 0 || p.Units == 0 || p.Units > 9007199254740991 {
			return errors.New("integration: invalid quota sample")
		}
	}
	return nil
}

type QuotaAvailability struct {
	BlockedQuotaIDs []string `json:"blockedQuotaIds"`
}
type QuotaReceipt struct {
	BatchID string `json:"batchId"`
}
