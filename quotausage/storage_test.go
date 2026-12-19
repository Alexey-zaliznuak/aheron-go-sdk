package quotausage

import (
	"github.com/google/uuid"
	"testing"
)

func TestStorageWindow(t *testing.T) {
	s := QuotaScope{ProjectID: uuid.NewString(), InstallationID: uuid.NewString()}
	w := StorageWindow{StartedAt: 3600, Shard: 63, ByteSeconds: "3865470566400"}
	b := QuotaBatch{QuotaScope: s, Storage: &w, BatchID: w.BatchID(s.ProjectID)}
	if b.Validate() != nil {
		t.Fatal(b)
	}
	for _, bad := range []string{"", "0", "01", "-1", "1.1", "33204139332677192905201"} {
		w.ByteSeconds = bad
		if b.Validate() == nil {
			t.Fatal(bad)
		}
	}
	w.ByteSeconds = "1"
	w.StartedAt++
	if w.Valid() {
		t.Fatal("unaligned")
	}
	w.StartedAt--
	w.Shard++
	if w.Valid() {
		t.Fatal("invalid shard")
	}
	w.Shard--
	b.Samples = []QuotaSample{{QuotaID: uuid.NewString(), At: 1, Units: 1}}
	if b.Validate() == nil {
		t.Fatal("mixed")
	}
}
