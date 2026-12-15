package sandbox

import (
	"bytes"
	"grid.local/grid/internal/workload/dataset"
	"log/slog"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestOperationDiagnostics(t *testing.T) {
	var b bytes.Buffer
	old := slog.Default()
	defer slog.SetDefault(old)
	slog.SetDefault(slog.New(slog.NewJSONHandler(&b, nil)))
	d := Docker{owner: "profile"}
	for _, op := range []string{dataset.Name, "text.words"} {
		b.Reset()
		args := d.createArgs("local", "data", time.Second, op)
		if !slices.Contains(args, "grid.operation="+op) || !slices.Contains(args, "grid.owner=profile") {
			t.Fatal(args)
		}
		if collect("private\ncompleted", op, "local") != "completed" || !strings.Contains(b.String(), `"operation":"`+op+`"`) || !strings.Contains(b.String(), `"container":"local"`) || strings.Contains(b.String(), "private") {
			t.Fatal(b.String())
		}
	}
}
func TestProfileRecovery(t *testing.T) {
	image := os.Getenv("GRID_TEST_IMAGE_ID")
	if image == "" {
		t.Skip("requires pinned Docker image")
	}
	state := t.TempDir()
	start := func() *Docker {
		d, err := NewProfile(t.Context(), image, 1, 128, 1, state, "profile")
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	d := start()
	if err := CleanupProfile(t.Context(), state, "profile"); err == nil {
		t.Fatal("cleanup acquired an active profile")
	}
	if other, err := NewProfile(t.Context(), image, 1, 128, 1, state, "profile"); err == nil {
		other.Close()
		t.Fatal("second profile lock acquired")
	}
	cfg := t.TempDir()
	orphan := func(owner string) string {
		out, err := d.command(t.Context(), cfg, "create", "--pull=never", "--network=none", "--user=65532:65532", "--label", "grid.owner="+owner, image).Output()
		if err != nil {
			t.Fatal(err)
		}
		id := strings.TrimSpace(string(out))
		t.Cleanup(func() { d.remove(cfg, id) })
		return id
	}
	ours, other := orphan(d.owner), orphan(d.owner+"a")
	file, err := os.CreateTemp(d.root, "grid-partition-*")
	if err != nil {
		t.Fatal(err)
	}
	file.Close()
	dir, err := os.MkdirTemp(d.root, "grid-task-")
	if err != nil {
		t.Fatal(err)
	}
	if err = d.Close(); err != nil {
		t.Fatal(err)
	}
	next := start()
	defer next.Close()
	for _, path := range []string{file.Name(), dir} {
		if _, err = os.Stat(path); !os.IsNotExist(err) {
			t.Fatal("orphaned staging")
		}
	}
	if d.command(t.Context(), cfg, "inspect", ours).Run() == nil || d.command(t.Context(), cfg, "inspect", other).Run() != nil {
		t.Fatal("wrong container cleanup")
	}
	ours = orphan(next.owner)
	if err := next.Close(); err != nil {
		t.Fatal(err)
	}
	if err := CleanupProfile(t.Context(), state, "profile"); err != nil {
		t.Fatal(err)
	}
	if d.command(t.Context(), cfg, "inspect", ours).Run() == nil || d.command(t.Context(), cfg, "inspect", other).Run() != nil {
		t.Fatal("offline cleanup did not respect profile ownership")
	}
}
