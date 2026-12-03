package sync

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

const CurrentSchemaVersion = 4

type MigrationReport struct {
	FilePath       string `json:"filePath"`
	BackupPath     string `json:"backupPath"`
	FromVersion    int    `json:"fromVersion"`
	ToVersion      int    `json:"toVersion"`
	OriginalSHA256 string `json:"originalSha256"`
	MigratedSHA256 string `json:"migratedSha256"`
}

// MigrateStateJSON upgrades V1/V2/V3 OmniProxy / ChainDesk profile JSON payloads losslessly to V4.
// Unknown custom fields are preserved verbatim while canonical V4 fields are normalized.
func MigrateStateJSON(raw []byte) ([]byte, int, int, error) {
	if len(raw) == 0 || len(raw) > maxBundleBytes {
		return nil, 0, 0, errors.New("MIGRATE_INPUT_INVALID")
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil || doc == nil {
		return nil, 0, 0, errors.New("MIGRATE_JSON_CORRUPT")
	}

	fromVer := 1
	if v, ok := doc["schemaVersion"].(float64); ok && int(v) > 0 {
		fromVer = int(v)
	}
	if fromVer > CurrentSchemaVersion {
		return nil, fromVer, CurrentSchemaVersion, errors.New("MIGRATE_UNSUPPORTED_FUTURE_VERSION")
	}

	// V1 -> V2: lift legacy selectedFrontId into selectedHops when selectedHops is absent.
	if frontID, ok := doc["selectedFrontId"].(string); ok && strings.TrimSpace(frontID) != "" {
		existingHops, hasHops := doc["selectedHops"].([]any)
		if !hasHops || len(existingHops) == 0 {
			doc["selectedHops"] = []string{strings.TrimSpace(frontID)}
		}
	}

	// V2 -> V3: normalize topology mode, routing preset, and per-app mode defaults.
	if mode, _ := doc["mode"].(string); strings.TrimSpace(mode) == "" {
		if exitHost, _ := doc["exitHost"].(string); strings.TrimSpace(exitHost) != "" {
			doc["mode"] = "chain"
		} else {
			doc["mode"] = "single"
		}
	}
	if preset, _ := doc["preset"].(string); strings.TrimSpace(preset) == "" {
		doc["preset"] = "allProxy"
	}
	if perApp, _ := doc["perAppMode"].(string); strings.TrimSpace(perApp) == "" {
		doc["perAppMode"] = "off"
	}

	// V3 -> V4: explicitly populate controlled UDP toggle (safe default: false) and migration timestamp.
	if _, hasUDP := doc["enableUdp"]; !hasUDP {
		doc["enableUdp"] = false
	}
	if exportedAt, _ := doc["exportedAt"].(string); strings.TrimSpace(exportedAt) == "" {
		doc["exportedAt"] = time.Now().UTC().Format(time.RFC3339)
	}
	doc["schemaVersion"] = CurrentSchemaVersion

	out, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return nil, fromVer, CurrentSchemaVersion, errors.New("MIGRATE_ENCODE_FAILED")
	}
	return out, fromVer, CurrentSchemaVersion, nil
}

// MigrateFileWithBackup creates a hash-verified backup snapshot before atomically upgrading a state file to V4.
func MigrateFileWithBackup(filePath string) (MigrationReport, error) {
	raw, err := os.ReadFile(filePath)
	if err != nil {
		return MigrationReport{}, errors.New("MIGRATE_READ_FAILED")
	}
	origSum := sha256Hex(raw)

	migrated, fromVer, toVer, err := MigrateStateJSON(raw)
	if err != nil {
		return MigrationReport{}, err
	}

	backupPath := fmt.Sprintf("%s.v%d.bak", filePath, fromVer)
	if err := writeAtomic(backupPath, raw); err != nil {
		return MigrationReport{}, errors.New("MIGRATE_BACKUP_FAILED")
	}
	verifyBak, err := os.ReadFile(backupPath)
	if err != nil || sha256Hex(verifyBak) != origSum {
		return MigrationReport{}, errors.New("MIGRATE_BACKUP_VERIFY_FAILED")
	}

	if err := writeAtomic(filePath, migrated); err != nil {
		return MigrationReport{}, errors.New("MIGRATE_WRITE_FAILED")
	}

	return MigrationReport{
		FilePath:       filePath,
		BackupPath:     backupPath,
		FromVersion:    fromVer,
		ToVersion:      toVer,
		OriginalSHA256: origSum,
		MigratedSHA256: sha256Hex(migrated),
	}, nil
}

// RollbackFromBackup verifies a backup snapshot is valid JSON and atomically restores it over filePath.
func RollbackFromBackup(filePath, backupPath string) error {
	bakBytes, err := os.ReadFile(backupPath)
	if err != nil || len(bakBytes) == 0 {
		return errors.New("ROLLBACK_BACKUP_MISSING")
	}
	var sanity map[string]any
	if err := json.Unmarshal(bakBytes, &sanity); err != nil || sanity == nil {
		return errors.New("ROLLBACK_BACKUP_CORRUPT")
	}
	expected := sha256Hex(bakBytes)
	if err := writeAtomic(filePath, bakBytes); err != nil {
		return errors.New("ROLLBACK_WRITE_FAILED")
	}
	restored, err := os.ReadFile(filePath)
	if err != nil || sha256Hex(restored) != expected {
		return errors.New("ROLLBACK_VERIFY_FAILED")
	}
	return nil
}

func writeAtomic(target string, data []byte) error {
	tmp := target + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, target)
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
