package control

import (
	"reflect"
	"testing"
	"time"

	"orbit-console/internal/shared"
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

func TestNormalizeWindowsRoots(t *testing.T) {
	roots, err := normalizeRoots([]string{`D:\data`, `d:/data/`, `E:\srv\backup`, `d:\data\logs\..`})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(roots, []string{`D:\data`, `E:\srv\backup`}) {
		t.Fatalf("unexpected roots: %v", roots)
	}
	for _, invalid := range [][]string{{`C:\`}, {`C:`}, {`C:\..\data`}, {`relative\path`}} {
		if _, err := normalizeRoots(invalid); err == nil {
			t.Fatalf("expected error for %v", invalid)
		}
	}
}

func TestValidateCluster(t *testing.T) {
	cluster := shared.Cluster{Name: " kudu-local ", Type: " KUDU ", Config: map[string]any{"masters": " 127.0.0.1:7051 "}, Enabled: true}
	if err := validateCluster(&cluster); err != nil {
		t.Fatal(err)
	}
	if cluster.Name != "kudu-local" || cluster.Type != "kudu" || cluster.Config["masters"] != "127.0.0.1:7051" {
		t.Fatalf("unexpected normalized cluster: %+v", cluster)
	}
	cluster.Config = map[string]any{}
	if err := validateCluster(&cluster); err == nil {
		t.Fatal("expected missing masters error")
	}
	for _, masters := range []string{"host", "host:0", "host:65536", "host:7051,", ",host:7051", "host:7051,,other:7051"} {
		cluster.Config = map[string]any{"masters": masters}
		if err := validateCluster(&cluster); err == nil {
			t.Fatalf("expected invalid masters error for %q", masters)
		}
	}
	cluster.Type = "unknown"
	if err := validateCluster(&cluster); err == nil {
		t.Fatal("expected unsupported type error")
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
