package ydb

import (
	"context"
	"errors"
	"github.com/Alexey-zaliznuak/aheron-go-sdk/quotausage"
	"github.com/google/uuid"
	sdk "github.com/ydb-platform/ydb-go-sdk/v3"
	"github.com/ydb-platform/ydb-go-sdk/v3/query"
	"math"
	"os"
	"testing"
	"time"
)

func TestStorageAdvance(t *testing.T) {
	c := occupancy{}
	for _, v := range [][2]int64{{3600, 1}, {4500, 2}, {6300, -1}} {
		if w, err := c.advance(v[0], v[1]); err != nil || len(w) > 0 {
			t.Fatal(err, w)
		}
	}
	w, err := c.advance(10800, 0)
	if err != nil || len(w) != 2 || w[0].ByteSeconds != "8100" || w[1].ByteSeconds != "7200" {
		t.Fatal(w, err)
	}
	if _, err = c.advance(10800, -3); err == nil {
		t.Fatal("negative size")
	}
	c.size = math.MaxInt64
	w, err = c.advance(14400, 0)
	if err != nil || !w[0].Valid() {
		t.Fatal(w, err)
	}
}
func TestStorageSweepLocal(t *testing.T) {
	if os.Getenv("SDK_STORAGE_LOCAL") != "1" {
		t.Skip("requires disposable local storage tables")
	}
	ctx := t.Context()
	db, err := sdk.Open(ctx, "grpc://127.0.0.1:2136/local", sdk.WithAnonymousCredentials())
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	s := NewStorageStore(db, "/local/media")
	project := uuid.New()
	change := func(sec, delta int64) error {
		return db.Query().DoTx(ctx, func(ctx context.Context, tx query.TxActor) error {
			return s.ApplyTx(ctx, tx, project, StorageDeltas{3: delta}, time.Unix(sec, 0))
		})
	}
	if err = change(3600, 3); err != nil {
		t.Fatal(err)
	}
	if err = change(4500, -1); err != nil {
		t.Fatal(err)
	}
	failed := errors.New("offline")
	var attempts int
	send := func(ctx context.Context, p uuid.UUID, w quotausage.StorageWindow) error {
		if p != project || w.ByteSeconds != "8100" || w.StartedAt != 3600 {
			t.Fatal(p, w)
		}
		attempts++
		if attempts == 1 {
			return failed
		}
		return nil
	}
	if err = s.Sweep(ctx, time.Unix(7200, 0), send); !errors.Is(err, failed) {
		t.Fatal(err)
	}
	if err = change(7200, -2); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = s.Sweep(ctx, time.Unix(7200, 0), send); err != nil {
			t.Fatal(err)
		}
	}
	if attempts != 2 {
		t.Fatal(attempts)
	}
}
