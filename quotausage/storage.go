package quotausage

import (
	"fmt"
	"math"
	"math/big"

	"github.com/google/uuid"
)

const StorageShards = 64
const StorageMeter = "storage.gb-hours"

// StorageWindow is an immutable UTC hour of actual occupancy on one shard.
// StartedAt is Unix seconds. ByteSeconds is decimal to avoid JSON number loss.
type StorageWindow struct {
	StartedAt   int64  `json:"startedAt"`
	Shard       uint32 `json:"shard"`
	ByteSeconds string `json:"byteSeconds"`
}

func (w StorageWindow) Valid() bool {
	if w.StartedAt <= 0 || w.StartedAt%3600 != 0 || w.StartedAt > 253402297200 || w.Shard >= StorageShards || len(w.ByteSeconds) > 23 {
		return false
	}
	n, ok := new(big.Int).SetString(w.ByteSeconds, 10)
	return ok && n.Sign() > 0 && n.String() == w.ByteSeconds && n.Cmp(new(big.Int).Mul(big.NewInt(math.MaxInt64), big.NewInt(3600))) <= 0
}

// BatchID excludes the amount. Changing a delivered window is a conflict,
// never a second charge. The gateway additionally namespaces IDs by owner.
func (w StorageWindow) BatchID(project string) string {
	return uuid.NewSHA1(uuid.NameSpaceURL, []byte(fmt.Sprintf("aheron/storage/v1/%s/%d/%d", project, w.Shard, w.StartedAt))).String()
}

type StorageReport struct {
	ProjectID string        `json:"projectId"`
	Window    StorageWindow `json:"window"`
}
