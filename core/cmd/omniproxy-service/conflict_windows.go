//go:build windows

package main

import (
	"fmt"
	"os"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var whitelistedGUIProcessSet = map[string]bool{
	"clash-verge.exe":       true,
	"clash for windows.exe": true,
	"clash-nyanpasu.exe":    true,
	"mihomo-party.exe":      true,
	"flclash.exe":           true,
	"v2rayn.exe":            true,
	"nekoray.exe":           true,
}

func cleanupWhitelistedConflicts(excludePIDs []uint32, ownCorePID uint32) ([]string, []string, error) {
	// Intentionally preserve external Windows proxy services (e.g. clash_verge_service)
	// in an idle running state so reopening Clash Verge never triggers "需要修复服务".
	stoppedServices := make([]string, 0)
	killedProcesses := make([]string, 0)

	excluded := map[uint32]bool{
		uint32(os.Getpid()): true,
	}
	if ownCorePID > 0 {
		excluded[ownCorePID] = true
	}
	for _, pid := range excludePIDs {
		if pid > 0 {
			excluded[pid] = true
		}
	}

	terminateBatch := func(matchGUI bool) error {
		snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
		if err != nil {
			return fmt.Errorf("create process snapshot: %w", err)
		}
		defer windows.CloseHandle(snap)

		var entry windows.ProcessEntry32
		entry.Size = uint32(unsafe.Sizeof(entry))
		if err := windows.Process32First(snap, &entry); err != nil {
			return fmt.Errorf("enumerate first process: %w", err)
		}

		for {
			pid := entry.ProcessID
			exeName := windows.UTF16ToString(entry.ExeFile[:])
			lower := strings.ToLower(strings.TrimSpace(exeName))
			isGUI := whitelistedGUIProcessSet[lower]
			if !excluded[pid] && IsWhitelistedConflictProcess(exeName) && isGUI == matchGUI {
				if h, oErr := windows.OpenProcess(windows.PROCESS_TERMINATE|windows.SYNCHRONIZE, false, pid); oErr == nil {
					if tErr := windows.TerminateProcess(h, 0); tErr == nil {
						_, _ = windows.WaitForSingleObject(h, 2000)
						killedProcesses = append(killedProcesses, fmt.Sprintf("%s (PID %d)", exeName, pid))
					}
					_ = windows.CloseHandle(h)
				}
			}
			if err := windows.Process32Next(snap, &entry); err != nil {
				break
			}
		}
		return nil
	}

	// 1. Terminate whitelisted GUI clients first so they do not respawn their cores.
	if err := terminateBatch(true); err != nil {
		return stoppedServices, killedProcesses, err
	}
	time.Sleep(150 * time.Millisecond)

	// 2. Terminate whitelisted core processes (e.g. verge-mihomo.exe, sing-box.exe).
	if err := terminateBatch(false); err != nil {
		return stoppedServices, killedProcesses, err
	}

	return stoppedServices, killedProcesses, nil
}
