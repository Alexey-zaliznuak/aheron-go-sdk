package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/Alexey-zaliznuak/aheron-go-sdk/subjectevents"
	"github.com/google/uuid"
	"math/rand/v2"
	"net/http"
	"net/url"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/internal/logx"
)

// selfSyncPath is relative to the configured CatalogURL, which already carries
// the gateway's "/api" prefix. Application OAuth binds the request to this
// integration, so there is no integration id in the path.
const selfSyncPath = "/integrations/self/sync"

// CatalogClient publishes the integration's own catalog declaration using
// application OAuth.
type CatalogClient struct {
	oauth         *applicationOAuth
	publicBaseURL string
	log           logx.Logger
}

// SyncResult reports what the platform did with the manifest.
//
// Changed is false when the manifest already matched the published version, in
// while independent quota declarations and integration metadata may still update.
//
// Published is false when the platform prepared a draft but could not publish
// it, and Reason says why. The only case today is a subflow block whose
// sub-scheme has not been authored yet: the draft is waiting for a human in the
// platform UI. It is not an error — the integration keeps running and should log
// it as a warning.
type SyncResult struct {
	Changed   bool   `json:"changed"`
	Version   int    `json:"version"`
	Published bool   `json:"published"`
	Reason    string `json:"reason,omitempty"`
}

// Sync declares the integration's blocks and endpoint contract to the platform
// catalog. It is the whole desired state: blocks the manifest does not list are
// removed (subject to Manifest.Retired) and endpoints it does not declare are
// cleared.
//
// The call is idempotent. When the manifest matches the published version the
// platform returns Changed=false for the block version, so calling it on every
// start of every replica is safe and converges: replicas racing to publish the
// same manifest end up with a single new version.
//
// It returns an error for a manifest that cannot be resolved (checked locally,
// before signing) and for a platform rejection — most notably a block that
// disappeared from the manifest without being listed in Manifest.Retired.
func (c *CatalogClient) Sync(ctx context.Context, m Manifest) (SyncResult, error) {
	payload, err := m.resolve(c.publicBaseURL)
	if err != nil {
		return SyncResult{}, err
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return SyncResult{}, fmt.Errorf("integration: marshal manifest: %w", err)
	}

	if c.oauth != nil {
		var out SyncResult
		if err := c.oauth.call(ctx, http.MethodPost, selfSyncPath, body, &out); err != nil {
			return SyncResult{}, err
		}
		if out.Version < 1 {
			return SyncResult{}, errApplicationOAuthResponse
		}
		return out, nil
	}
	return SyncResult{}, fmt.Errorf("integration: application OAuth is required for catalog sync")
}

// Startup sync pacing. The initial jitter spreads the replicas of one
// integration, which all start within a second of each other during a rolling
// update: without it they would race to publish the same manifest and all but one
// would do the extra round trip of losing that race.
const (
	syncStartJitter  = 3 * time.Second
	syncAttempts     = 5
	syncBackoffStart = 2 * time.Second
	syncBackoffMax   = 30 * time.Second
)

// StartSync publishes the manifest in the background and logs the outcome. Call
// it in a goroutine from the service's start-up path:
//
//	go client.Catalog.StartSync(ctx, catalog.Manifest())
//
// It never returns an error and must never gate readiness. A catalog that is
// unreachable is not a reason to stop serving the actions and webhooks the
// integration already has published declarations for — the worst case is that the
// new declarations land on the next restart.
//
// It waits out a short jitter, then retries a handful of times with backoff,
// stopping as soon as the sync succeeds or ctx is cancelled.
func (c *CatalogClient) StartSync(ctx context.Context, m Manifest) {
	c.StartSyncWithObserver(ctx, m, nil)
}

// StartSyncWithObserver keeps StartSync's retry/readiness behavior and reports
// the successful catalog result once. The observer runs synchronously, including
// for an unchanged manifest or an unpublished draft. Consumers must explicitly
// check Published and Version before enabling version-dependent features.
func (c *CatalogClient) StartSyncWithObserver(ctx context.Context, m Manifest, observe func(SyncResult)) {
	if !sleepCtx(ctx, rand.N(syncStartJitter)) {
		return
	}

	backoff := syncBackoffStart
	for attempt := 1; attempt <= syncAttempts; attempt++ {
		result, err := c.Sync(ctx, m)
		if err == nil {
			if observe != nil {
				observe(result)
			}
			switch {
			case !result.Changed:
				c.log.Info("integration catalog already up to date",
					logx.F("version", result.Version))
			case result.Published:
				c.log.Info("integration catalog published a new version",
					logx.F("version", result.Version))
			default:
				// A draft that needs a human (a subflow block with no sub-scheme).
				c.log.Warn("integration catalog version prepared but not published",
					logx.F("version", result.Version),
					logx.F("reason", result.Reason))
			}
			return
		}
		if ctx.Err() != nil {
			return
		}

		if attempt == syncAttempts {
			c.log.Error("integration catalog sync failed, giving up until the next start",
				logx.F("attempts", attempt),
				logx.F("error", err.Error()))
			return
		}
		c.log.Warn("integration catalog sync failed, retrying",
			logx.F("attempt", attempt),
			logx.F("retryIn", backoff.String()),
			logx.F("error", err.Error()))

		if !sleepCtx(ctx, backoff) {
			return
		}
		if backoff *= 2; backoff > syncBackoffMax {
			backoff = syncBackoffMax
		}
	}
}

// sleepCtx waits for d, reporting false when ctx was cancelled first.
func sleepCtx(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return true
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-timer.C:
		return true
	case <-ctx.Done():
		return false
	}
}

// QuotaDefinition is the current declaration with its immutable platform identity.
type QuotaDefinition struct {
	Quota
	OwnerKey string `json:"ownerKey"`
	Kind     string `json:"kind"`
	Revision int64  `json:"revision"`
}

// Quota reads this integration's quota by immutable ID.
func (c *CatalogClient) Quota(ctx context.Context, id string) (QuotaDefinition, error) {
	if _, err := uuid.Parse(id); err != nil {
		return QuotaDefinition{}, fmt.Errorf("integration: invalid quota ID")
	}
	return c.readQuota(ctx, "id", id)
}

// QuotaByName resolves this integration's current name; old names stop resolving after rename.
func (c *CatalogClient) QuotaByName(ctx context.Context, name string) (QuotaDefinition, error) {
	if name == "" {
		return QuotaDefinition{}, fmt.Errorf("integration: quota name required")
	}
	return c.readQuota(ctx, "systemName", name)
}
func (c *CatalogClient) readQuota(ctx context.Context, key, value string) (QuotaDefinition, error) {
	var out QuotaDefinition
	if c.oauth == nil {
		return out, fmt.Errorf("integration: application OAuth is required for quota lookup")
	}
	err := c.oauth.call(ctx, http.MethodGet, "/integrations/self/quotas?"+url.Values{key: {value}}.Encode(), nil, &out)
	return out, err
}

const eventDefinitionsPath = "/integrations/self/subject-event-definitions"

// GetSubjectEventDefinitions fetches only public presentation metadata in one
// call. Missing authors have no declarations. No installation secrets are read.
func (c *CatalogClient) GetSubjectEventDefinitions(ctx context.Context, ids []string) (map[string]subjectevents.Definitions, error) {
	if len(ids) == 0 {
		return map[string]subjectevents.Definitions{}, nil
	}
	if c.oauth == nil || len(ids) > subjectevents.MaxAuthors {
		return nil, fmt.Errorf("integration: catalog OAuth and at most %d authors required", subjectevents.MaxAuthors)
	}
	seen := map[string]bool{}
	for _, id := range ids {
		u, err := uuid.Parse(id)
		if err != nil || u == uuid.Nil || id != u.String() || seen[id] {
			return nil, fmt.Errorf("integration: invalid or duplicate author")
		}
		seen[id] = true
	}
	body, err := json.Marshal(map[string][]string{"integrationIds": ids})
	if err != nil {
		return nil, err
	}
	var out map[string]subjectevents.Definitions
	if err := c.oauth.call(ctx, http.MethodPost, eventDefinitionsPath, body, &out); err != nil {
		return nil, err
	}
	for id, ds := range out {
		if !seen[id] || ds.Validate() != nil {
			return nil, errApplicationOAuthResponse
		}
	}
	return out, nil
}
