package sync

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestMigrateFileWithBackupAndRollback(t *testing.T) {
	dir := t.TempDir()
	stateFile := filepath.Join(dir, "profile-state.json")

	legacyV1 := `{
  "schemaVersion": 1,
  "selectedFrontId": "front-node-alpha",
  "exitHost": "exit.example.net",
  "exitPort": 1080,
  "expectedIpv4": "203.0.113.9",
  "customUserTag": "keep-me"
}`
	if err := os.WriteFile(stateFile, []byte(legacyV1), 0o600); err != nil {
		t.Fatalf("write legacy fixture: %v", err)
	}

	report, err := MigrateFileWithBackup(stateFile)
	if err != nil {
		t.Fatalf("MigrateFileWithBackup failed: %v", err)
	}
	if report.FromVersion != 1 || report.ToVersion != CurrentSchemaVersion {
		t.Fatalf("unexpected version transition: %+v", report)
	}

	upgradedRaw, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatalf("read upgraded file: %v", err)
	}
	var upgraded map[string]any
	if err := json.Unmarshal(upgradedRaw, &upgraded); err != nil {
		t.Fatalf("parse upgraded json: %v", err)
	}
	if int(upgraded["schemaVersion"].(float64)) != CurrentSchemaVersion {
		t.Fatalf("expected schemaVersion %d, got %v", CurrentSchemaVersion, upgraded["schemaVersion"])
	}
	hops, ok := upgraded["selectedHops"].([]any)
	if !ok || len(hops) != 1 || hops[0] != "front-node-alpha" {
		t.Fatalf("expected selectedFrontId lifted to selectedHops, got %v", upgraded["selectedHops"])
	}
	if upgraded["mode"] != "chain" || upgraded["preset"] != "allProxy" || upgraded["enableUdp"] != false {
		t.Fatalf("unexpected defaults after migration: %+v", upgraded)
	}
	if upgraded["customUserTag"] != "keep-me" {
		t.Fatalf("custom field lost during migration")
	}

	if err := RollbackFromBackup(stateFile, report.BackupPath); err != nil {
		t.Fatalf("RollbackFromBackup failed: %v", err)
	}
	restoredRaw, err := os.ReadFile(stateFile)
	if err != nil {
		t.Fatalf("read restored file: %v", err)
	}
	if string(restoredRaw) != legacyV1 {
		t.Fatalf("restored bytes mismatch:\ngot:  %s\nwant: %s", string(restoredRaw), legacyV1)
	}
}
