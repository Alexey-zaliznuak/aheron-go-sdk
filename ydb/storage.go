package ydb

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"math"
	"math/big"
	"time"

	"github.com/Alexey-zaliznuak/aheron-go-sdk/quotausage"
	"github.com/google/uuid"
	sdk "github.com/ydb-platform/ydb-go-sdk/v3"
	"github.com/ydb-platform/ydb-go-sdk/v3/query"
	"github.com/ydb-platform/ydb-go-sdk/v3/table/types"
)

// StorageDeltas folds all changes to one project's objects inside one transaction.
type StorageDeltas map[uint32]int64

func (d StorageDeltas) Add(key string, delta int64) {
	h := fnv.New32a()
	_, _ = h.Write([]byte(key))
	d[h.Sum32()%quotausage.StorageShards] += delta
}

type occupancy struct {
	shard      uint32
	size, last int64
	accrued    big.Int
}

func (c *occupancy) advance(end, delta int64) ([]quotausage.StorageWindow, error) {
	if delta < -c.size || delta > math.MaxInt64-c.size {
		return nil, errors.New("invalid storage size change")
	}
	if c.last == 0 {
		c.last = end
	}
	var closed []quotausage.StorageWindow
	for c.last < end {
		if c.size == 0 && c.accrued.Sign() == 0 {
			c.last = end
			break
		}
		start := c.last / 3600 * 3600
		stop := min(start+3600, end)
		c.accrued.Add(&c.accrued, new(big.Int).Mul(big.NewInt(c.size), big.NewInt(stop-c.last)))
		c.last = stop
		if stop == start+3600 && c.accrued.Sign() > 0 {
			closed = append(closed, quotausage.StorageWindow{Shard: c.shard, StartedAt: start, ByteSeconds: c.accrued.String()})
			c.accrued.SetInt64(0)
		}
	}
	c.size += delta
	return closed, nil
}

// StorageStore lives in the same schema as the source objects.
type StorageStore struct {
	db     *sdk.Driver
	prefix string
}

func NewStorageStore(db *sdk.Driver, tablePathPrefix string) *StorageStore {
	return &StorageStore{db: db, prefix: fmt.Sprintf("PRAGMA TablePathPrefix(%q);\n", tablePathPrefix)}
}

// ApplyTx keeps the object's durable contribution and the shard counter atomic.
// Zero deltas close elapsed hours for unchanged objects.
func (s *StorageStore) ApplyTx(ctx context.Context, tx query.TxActor, project uuid.UUID, d StorageDeltas, at time.Time) error {
	if len(d) == 0 {
		return nil
	}
	if project == uuid.Nil || at.Unix() <= 0 {
		return errors.New("invalid storage scope")
	}
	counters := make(map[uint32]*occupancy, len(d))
	keys := make([]types.Value, 0, len(d))
	for shard := range d {
		if shard >= quotausage.StorageShards {
			return errors.New("invalid storage shard")
		}
		counters[shard] = &occupancy{shard: shard}
		keys = append(keys, types.StructValue(types.StructFieldValue("shard", types.Uint32Value(shard)), types.StructFieldValue("project_id", types.UuidValue(project))))
	}
	rs, err := tx.QueryResultSet(ctx, s.prefix+`
DECLARE $keys AS List<Struct<shard:Uint32,project_id:Uuid>>;
SELECT c.shard,c.current_bytes,c.last_at,c.byte_seconds
FROM AS_TABLE($keys) AS k INNER JOIN storage_counters AS c
ON c.shard=k.shard AND c.project_id=k.project_id;`, query.WithParameters(sdk.ParamsBuilder().Param("$keys").BeginList().AddItems(keys...).EndList().Build()))
	if err != nil {
		return err
	}
	for {
		row, e := rs.NextRow(ctx)
		if errors.Is(e, io.EOF) {
			break
		}
		if e != nil {
			return e
		}
		c := new(occupancy)
		var raw string
		if err := row.Scan(&c.shard, &c.size, &c.last, &raw); err != nil {
			return err
		}
		if _, ok := c.accrued.SetString(raw, 10); !ok || c.accrued.Sign() < 0 || c.size < 0 {
			return errors.New("invalid storage counter")
		}
		counters[c.shard] = c
	}
	var rows, windows []types.Value
	for shard, c := range counters {
		closed, e := c.advance(at.Unix(), d[shard])
		if e != nil {
			return e
		}
		rows = append(rows, types.StructValue(
			types.StructFieldValue("project_id", types.UuidValue(project)), types.StructFieldValue("shard", types.Uint32Value(shard)),
			types.StructFieldValue("current_bytes", types.Int64Value(c.size)), types.StructFieldValue("last_at", types.Int64Value(c.last)),
			types.StructFieldValue("byte_seconds", types.UTF8Value(c.accrued.String()))))
		for _, w := range closed {
			windows = append(windows, types.StructValue(
				types.StructFieldValue("project_id", types.UuidValue(project)), types.StructFieldValue("shard", types.Uint32Value(shard)),
				types.StructFieldValue("started_at", types.Int64Value(w.StartedAt)), types.StructFieldValue("byte_seconds", types.UTF8Value(w.ByteSeconds))))
		}
	}
	sql := `DECLARE $rows AS List<Struct<shard:Uint32,project_id:Uuid,current_bytes:Int64,last_at:Int64,byte_seconds:Utf8>>;
UPSERT INTO storage_counters SELECT * FROM AS_TABLE($rows) WHERE current_bytes!=0 OR byte_seconds!="0"u;
DELETE FROM storage_counters ON SELECT shard,project_id FROM AS_TABLE($rows) WHERE current_bytes=0 AND byte_seconds="0"u;`
	b := sdk.ParamsBuilder().Param("$rows").BeginList().AddItems(rows...).EndList()
	if len(windows) > 0 {
		sql = `DECLARE $windows AS List<Struct<shard:Uint32,project_id:Uuid,started_at:Int64,byte_seconds:Utf8>>;
` + sql + `
INSERT INTO storage_windows SELECT * FROM AS_TABLE($windows);`
		b = b.Param("$windows").BeginList().AddItems(windows...).EndList()
	}
	return tx.Exec(ctx, s.prefix+sql, query.WithParameters(b.Build()))
}

// StoragePublisher returns nil only after durable acknowledgement. Concurrent
// sweepers can publish the same immutable window. Receivers deduplicate by ID.
type StoragePublisher func(context.Context, uuid.UUID, quotausage.StorageWindow) error

type storageKey struct {
	project uuid.UUID
	window  quotausage.StorageWindow
}

// Sweep traverses a bounded page at a time. Stale counters are re-read in
// serializable transactions. One unavailable project must not starve others.
func (s *StorageStore) Sweep(ctx context.Context, at time.Time, publish StoragePublisher) error {
	var first error
	for _, sending := range []bool{false, true} {
		var cursor storageKey
		for {
			page, err := s.page(ctx, cursor, sending)
			if err != nil {
				return err
			}
			for _, k := range page {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				cursor = k
				if !sending && k.window.StartedAt >= at.Unix()/3600*3600 {
					continue
				}
				call, cancel := context.WithTimeout(ctx, 10*time.Second)
				if sending {
					err = publish(call, k.project, k.window)
					if err == nil {
						err = s.db.Query().Exec(call, s.prefix+`DECLARE $s AS Uint32; DECLARE $p AS Uuid; DECLARE $t AS Int64;
DELETE FROM storage_windows WHERE shard=$s AND project_id=$p AND started_at=$t;`,
							query.WithParameters(sdk.ParamsBuilder().Param("$s").Uint32(k.window.Shard).Param("$p").Uuid(k.project).Param("$t").Int64(k.window.StartedAt).Build()))
					}
				} else {
					err = s.db.Query().DoTx(call, func(ctx context.Context, tx query.TxActor) error {
						return s.ApplyTx(ctx, tx, k.project, StorageDeltas{k.window.Shard: 0}, at)
					})
				}
				cancel()
				if err != nil && first == nil {
					first = err
				}
			}
			if len(page) < 500 {
				break
			}
		}
	}
	return first
}

func (s *StorageStore) page(ctx context.Context, cursor storageKey, sending bool) ([]storageKey, error) {
	sql := `DECLARE $s AS Uint32; DECLARE $p AS Uuid;
SELECT shard,project_id,last_at,"0"u FROM storage_counters WHERE (shard,project_id)>($s,$p) ORDER BY shard,project_id LIMIT 500;`
	b := sdk.ParamsBuilder().Param("$s").Uint32(cursor.window.Shard).Param("$p").Uuid(cursor.project)
	if sending {
		sql = `DECLARE $s AS Uint32; DECLARE $p AS Uuid; DECLARE $t AS Int64;
SELECT shard,project_id,started_at,byte_seconds FROM storage_windows WHERE (shard,project_id,started_at)>($s,$p,$t) ORDER BY shard,project_id,started_at LIMIT 500;`
		b = b.Param("$t").Int64(cursor.window.StartedAt)
	}
	rs, err := s.db.Query().QueryResultSet(ctx, s.prefix+sql, query.WithParameters(b.Build()))
	if err != nil {
		return nil, err
	}
	var page []storageKey
	for {
		row, err := rs.NextRow(ctx)
		if errors.Is(err, io.EOF) {
			return page, nil
		}
		if err != nil {
			return nil, err
		}
		var k storageKey
		if err = row.Scan(&k.window.Shard, &k.project, &k.window.StartedAt, &k.window.ByteSeconds); err != nil {
			return nil, err
		}
		page = append(page, k)
	}
}

// Run closes on UTC boundaries, retrying failed deliveries after a minute.
// Cancellation leaves unacknowledged hours durable for the next process.
func (s *StorageStore) Run(ctx context.Context, publish StoragePublisher, onError func(error)) {
	for ctx.Err() == nil {
		now := time.Now().UTC()
		next := now.Truncate(time.Hour).Add(time.Hour)
		if err := s.Sweep(ctx, now, publish); err != nil && ctx.Err() == nil {
			onError(err)
			if retry := time.Now().Add(time.Minute); retry.Before(next) {
				next = retry
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Until(next)):
		}
	}
}
