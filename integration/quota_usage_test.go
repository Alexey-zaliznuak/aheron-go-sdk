package integration

import (
	"context"
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestQuotaMeterRetryAndAvailability(t *testing.T) {
	_, priv, _ := ed25519.GenerateKey(nil)
	scope := QuotaScope{ProjectID: uuid.NewString(), InstallationID: uuid.NewString()}
	id := uuid.NewString()
	var reads atomic.Int32
	var mu sync.Mutex
	batches := map[string]QuotaBatch{}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path == "/oauth/token" {
			_, _ = w.Write([]byte(`{"access_token":"aho_app_` + base64.RawURLEncoding.EncodeToString(make([]byte, 32)) + `","token_type":"Bearer","expires_in":300}`))
			return
		}
		if r.Method != "POST" || r.Header.Get("Authorization") == "" {
			t.Error("expected authenticated POST")
		}
		switch r.URL.Path {
		case "/api" + quotaAvailabilityPath:
			reads.Add(1)
			_ = json.NewEncoder(w).Encode(QuotaAvailability{BlockedQuotaIDs: []string{id}})
		case "/api" + quotaUsagePath:
			var b QuotaBatch
			if json.NewDecoder(r.Body).Decode(&b) != nil || b.QuotaScope != scope || b.Validate() != nil {
				t.Error("invalid delivery")
			}
			mu.Lock()
			defer mu.Unlock()
			if _, ok := batches[b.BatchID]; !ok {
				batches[b.BatchID] = b
				w.WriteHeader(503)
				return
			}
			_ = json.NewEncoder(w).Encode(QuotaReceipt{BatchID: b.BatchID})
		default:
			t.Error("wrong endpoint")
		}
	}))
	defer server.Close()
	client := newCatalogTestClient(t, priv, server.URL, server.Client())
	meter := client.Catalog.NewQuotaMeter()
	ctx := context.Background()
	var wg sync.WaitGroup
	for range 100 {
		wg.Go(func() {
			if err := meter.Add(scope, id, 1); err != nil {
				t.Error(err)
			}
			if blocked, err := meter.Blocked(ctx, scope, id); err != nil || !blocked {
				t.Error(blocked, err)
			}
		})
	}
	wg.Wait()
	if blocked, err := meter.Blocked(ctx, scope, uuid.NewString()); err != nil || blocked || reads.Load() != 1 {
		t.Fatal(blocked, err, reads.Load())
	}
	if meter.Flush(ctx) == nil || len(meter.pending) != 1 {
		t.Fatal("failed batch lost")
	}
	if err := meter.Flush(ctx); err != nil || len(meter.pending) != 0 {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	n := uint64(0)
	for _, b := range batches {
		for _, p := range b.Samples {
			n += p.Units
		}
	}
	if n != 100 || len(batches) != 1 {
		t.Fatal(n, len(batches))
	}
	if meter.Add(QuotaScope{}, id, 1) == nil || meter.Add(scope, "", 1) == nil || meter.Add(scope, id, 0) == nil {
		t.Fatal("accepted invalid counters")
	}
}
func TestQuotaMeterPartitions(t *testing.T) {
	m := (&CatalogClient{}).NewQuotaMeter()
	s := QuotaScope{ProjectID: uuid.NewString(), InstallationID: uuid.NewString()}
	for range 257 {
		if err := m.Add(s, uuid.NewString(), 1); err != nil {
			t.Fatal(err)
		}
	}
	m.states[s] = quotaState{at: time.Now().Add(-time.Minute)}
	m.drain()
	if len(m.pending) != 2 || len(m.states) != 0 || len(m.pending[0].Samples) != 256 || m.pendingCount != 257 {
		t.Fatal("bad split or cleanup")
	}
}
