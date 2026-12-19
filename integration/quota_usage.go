package integration

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/quotausage"
	"github.com/google/uuid"
	"golang.org/x/sync/singleflight"
)

const (
	quotaUsagePath        = "/integrations/self/quotas/usage"
	quotaAvailabilityPath = "/integrations/self/quotas/availability"
	maxBufferedSamples    = 65536
)

type QuotaScope = quotausage.QuotaScope
type QuotaBatch = quotausage.QuotaBatch
type QuotaSample = quotausage.QuotaSample
type QuotaAvailability = quotausage.QuotaAvailability
type QuotaReceipt = quotausage.QuotaReceipt

func (c *CatalogClient) quotaCall(ctx context.Context, path string, in, out any) error {
	if c.oauth == nil {
		return errors.New("integration: application OAuth required for usage")
	}
	raw, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.oauth.call(ctx, http.MethodPost, path, raw, out)
}

// ReportQuotaUsage acknowledges Kafka acceptance. Settlement happens asynchronously.
func (c *CatalogClient) ReportQuotaUsage(ctx context.Context, b QuotaBatch) error {
	if err := b.Validate(); err != nil {
		return err
	}
	var r QuotaReceipt
	if err := c.quotaCall(ctx, quotaUsagePath, b, &r); err != nil {
		return err
	}
	if r.BatchID != b.BatchID {
		return errApplicationOAuthResponse
	}
	return nil
}

func (c *CatalogClient) QuotaAvailability(ctx context.Context, s QuotaScope) (QuotaAvailability, error) {
	var r QuotaAvailability
	if !s.Valid() {
		return r, errors.New("integration: invalid quota scope")
	}
	if err := c.quotaCall(ctx, quotaAvailabilityPath, s, &r); err != nil {
		return r, err
	}
	if r.BlockedQuotaIDs == nil {
		return r, errApplicationOAuthResponse
	}
	for _, id := range r.BlockedQuotaIDs {
		if !quotausage.ValidUUID(id) {
			return QuotaAvailability{}, errApplicationOAuthResponse
		}
	}
	return r, nil
}

type quotaKey struct {
	scope  QuotaScope
	id     string
	second int64
}
type quotaState struct {
	result QuotaAvailability
	err    error
	at     time.Time
}

// QuotaMeter buffers counters in memory. Run one loop and call Flush after
// stopping producers and joining Run. No network calls are made from Add.
type QuotaMeter struct {
	client       *CatalogClient
	mu           sync.Mutex
	active       map[quotaKey]QuotaSample
	states       map[QuotaScope]quotaState
	refresh      singleflight.Group
	flushMu      sync.Mutex
	pending      []QuotaBatch
	pendingCount int
}

func (c *CatalogClient) NewQuotaMeter() *QuotaMeter {
	return &QuotaMeter{client: c, active: make(map[quotaKey]QuotaSample), states: make(map[QuotaScope]quotaState)}
}

func (m *QuotaMeter) Add(s QuotaScope, id string, units uint64) error {
	if !s.Valid() || !quotausage.ValidUUID(id) || units == 0 {
		return errors.New("integration: invalid usage")
	}
	now := time.Now()
	k := quotaKey{s, id, now.Unix()}
	m.mu.Lock()
	defer m.mu.Unlock()
	p, ok := m.active[k]
	if !ok {
		if len(m.active)+m.pendingCount >= maxBufferedSamples {
			return errors.New("integration: usage buffer full")
		}
		p = QuotaSample{At: now.UnixMicro(), QuotaID: id}
	}
	if units > 9007199254740991-p.Units {
		return errors.New("integration: usage counter overflow")
	}
	p.Units += units
	m.active[k] = p
	return nil
}

func (m *QuotaMeter) cached(s QuotaScope) (quotaState, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	v, ok := m.states[s]
	return v, ok && time.Since(v.at) < 5*time.Second
}

// Blocked only checks the requested quota. Callers choose their outage policy.
func (m *QuotaMeter) Blocked(ctx context.Context, s QuotaScope, id string) (bool, error) {
	if !s.Valid() || !quotausage.ValidUUID(id) {
		return false, errors.New("integration: invalid quota lookup")
	}
	state, ok := m.cached(s)
	if !ok {
		ch := m.refresh.DoChan(s.ProjectID+"/"+s.InstallationID, func() (any, error) {
			if v, ok := m.cached(s); ok {
				return v, nil
			}
			attempt, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
			defer cancel()
			r, err := m.client.QuotaAvailability(attempt, s)
			v := quotaState{r, err, time.Now()}
			m.mu.Lock()
			m.states[s] = v
			m.mu.Unlock()
			return v, nil
		})
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case result := <-ch:
			state = result.Val.(quotaState)
		}
	}
	return slices.Contains(state.result.BlockedQuotaIDs, id), state.err
}

func (m *QuotaMeter) Run(ctx context.Context, onError func(error)) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			attempt, cancel := context.WithTimeout(ctx, 9*time.Second)
			err := m.Flush(attempt)
			cancel()
			if err != nil && onError != nil {
				onError(err)
			}
		}
	}
}

func (m *QuotaMeter) drain() {
	m.mu.Lock()
	active := m.active
	m.active = make(map[quotaKey]QuotaSample)
	m.pendingCount += len(active)
	for k, v := range m.states {
		if time.Since(v.at) >= time.Minute {
			delete(m.states, k)
		}
	}
	m.mu.Unlock()
	groups := map[QuotaScope][]QuotaSample{}
	for k, p := range active {
		groups[k.scope] = append(groups[k.scope], p)
	}
	for scope, pts := range groups {
		slices.SortFunc(pts, func(a, b QuotaSample) int {
			if a.At < b.At {
				return -1
			}
			if a.At > b.At {
				return 1
			}
			return 0
		})
		for chunk := range slices.Chunk(pts, quotausage.MaxSamples) {
			m.pending = append(m.pending, QuotaBatch{QuotaScope: scope, BatchID: uuid.NewString(), Samples: chunk})
		}
	}
}

// Flush retries transient failures without changing IDs. Rejected scopes or
// invalid payloads are reported and discarded so they cannot fill the queue.
func (m *QuotaMeter) Flush(ctx context.Context) error {
	m.flushMu.Lock()
	defer m.flushMu.Unlock()
	m.drain()
	var wg sync.WaitGroup
	failed := make([]error, len(m.pending))
	jobs := make(chan int)
	for range min(16, len(m.pending)) {
		wg.Go(func() {
			for i := range jobs {
				attempt, cancel := context.WithTimeout(ctx, 3*time.Second)
				failed[i] = m.client.ReportQuotaUsage(attempt, m.pending[i])
				cancel()
			}
		})
	}
	for i := range m.pending {
		if ctx.Err() != nil {
			failed[i] = ctx.Err()
			continue
		}
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	kept := m.pending[:0]
	var first error
	count, remaining := 0, 0
	for i, b := range m.pending {
		err := failed[i]
		if err == nil {
			continue
		}
		count++
		if first == nil {
			first = err
		}
		var api *APIError
		if errors.As(err, &api) && (api.Status == 400 || api.Status == 403 || api.Status == 404 || api.Status == 409) {
			continue
		}
		kept = append(kept, b)
		remaining += len(b.Samples)
	}
	clear(m.pending[len(kept):])
	m.pending = kept
	m.mu.Lock()
	m.pendingCount = remaining
	m.mu.Unlock()
	if count != 0 {
		return fmt.Errorf("integration: %d quota batches failed, %d pending: %w", count, len(kept), first)
	}
	return nil
}

// ReportStorageUsage reports one closed UTC hour. Requires an explicitly
// trusted installation. Retry exactly the same window on ambiguous failures.
func (c *CatalogClient) ReportStorageUsage(ctx context.Context, scope QuotaScope, window quotausage.StorageWindow) error {
	return c.ReportQuotaUsage(ctx, QuotaBatch{QuotaScope: scope, BatchID: window.BatchID(scope.ProjectID), Storage: &window})
}
