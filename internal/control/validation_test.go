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

func TestValidateClusterKerberos(t *testing.T) {
	cluster := shared.Cluster{Name: "kudu-secure", Type: "kudu", Config: map[string]any{
		"masters":                 " 127.0.0.1:7051 ",
		"kerberos_enabled":        true,
		"kerberos_principal":      " orbit@EXAMPLE.COM ",
		"kerberos_keytab_path":    " /etc/security/keytabs/orbit.keytab ",
		"kerberos_krb5_conf_path": " /etc/krb5.conf ",
	}, Enabled: true}
	if err := validateCluster(&cluster); err != nil {
		t.Fatal(err)
	}
	if cluster.Config["kerberos_enabled"] != true ||
		cluster.Config["kerberos_principal"] != "orbit@EXAMPLE.COM" ||
		cluster.Config["kerberos_keytab_path"] != "/etc/security/keytabs/orbit.keytab" ||
		cluster.Config["kerberos_krb5_conf_path"] != "/etc/krb5.conf" {
		t.Fatalf("unexpected normalized kerberos config: %+v", cluster.Config)
	}

	disabled := shared.Cluster{Name: "kudu-plain", Type: "kudu", Config: map[string]any{
		"masters":              "127.0.0.1:7051",
		"kerberos_enabled":     false,
		"kerberos_principal":   " ",
		"kerberos_keytab_path": "",
	}, Enabled: true}
	if err := validateCluster(&disabled); err != nil {
		t.Fatal(err)
	}
	if _, ok := disabled.Config["kerberos_principal"]; ok {
		t.Fatal("expected empty kerberos_principal to be removed")
	}
	if _, ok := disabled.Config["kerberos_keytab_path"]; ok {
		t.Fatal("expected empty kerberos_keytab_path to be removed")
	}

	invalid := []map[string]any{
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true, "kerberos_principal": "orbit@EXAMPLE.COM"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true, "kerberos_principal": "orbit@EXAMPLE.COM", "kerberos_keytab_path": "relative.keytab"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true, "kerberos_principal": "orbit@EXAMPLE.COM", "kerberos_keytab_path": "/etc/orbit.keytab", "kerberos_krb5_conf_path": "krb5.conf"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": "true", "kerberos_principal": "orbit@EXAMPLE.COM", "kerberos_keytab_path": "/etc/orbit.keytab"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true, "kerberos_principal": 123, "kerberos_keytab_path": "/etc/orbit.keytab"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true, "kerberos_principal": "orbit @EXAMPLE.COM", "kerberos_keytab_path": "/etc/orbit.keytab"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": true, "kerberos_principal": "orbit@EXAMPLE.COM", "kerberos_keytab_path": "/etc/orbit\n.keytab"},
		{"masters": "127.0.0.1:7051", "kerberos_enabled": false, "kerberos_keytab_path": "relative.keytab"},
	}
	for _, config := range invalid {
		candidate := shared.Cluster{Name: "kudu-secure", Type: "kudu", Config: config, Enabled: true}
		if err := validateCluster(&candidate); err == nil {
			t.Fatalf("expected invalid kerberos config error for %+v", config)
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
