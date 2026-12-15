package hardware

import (
	"strings"
	"testing"
)

func TestInventoryEnvironment(t *testing.T) {
	for _, key := range []string{"GRID_DATABASE_URL", "GRID_TOKEN", "GRID_OBJECT_SECRET", "AWS_SECRET_ACCESS_KEY"} {
		t.Setenv(key, "fixture")
	}
	for _, kv := range inventoryEnvironment() {
		if strings.HasSuffix(kv, "=fixture") {
			t.Fatal("inventory inherited a credential")
		}
	}
}
