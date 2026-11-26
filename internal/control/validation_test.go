package control

import (
	"reflect"
	"testing"
	"time"
)

func TestNormalizeRoots(t *testing.T) {
	roots, err := normalizeRoots([]string{"/data/test", "/data/test/", "/srv/backup-test"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(roots, []string{"/data/test", "/srv/backup-test"}) {
		t.Fatalf("unexpected roots: %v", roots)
	}
	for _, invalid := range [][]string{{"relative/path"}, {"/"}, nil} {
		if _, err := normalizeRoots(invalid); err == nil {
			t.Fatalf("expected error for %v", invalid)
		}
	}
}

func TestNextTaskRun(t *testing.T) {
	after := mustTime(t, "2026-11-26T01:58:30Z")
	next := nextTaskRun("*/5 * * * *", "UTC", after)
	if next == nil || next.Format("15:04") != "02:00" {
		t.Fatalf("unexpected next run: %v", next)
	}
}

func mustTime(t *testing.T, value string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
