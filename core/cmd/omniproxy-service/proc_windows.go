//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	createNoWindow                          = 0x08000000
	aboveNormalPriorityClass                = 0x00008000
	processInformationPowerThrottling       = 4
	processPowerThrottlingCurrentVersion    = 1
	processPowerThrottlingExecutionSpeed    = 0x1
	processPowerThrottlingIgnoreTimerRes    = 0x4
)

var (
	modKernel32               = windows.NewLazySystemDLL("kernel32.dll")
	procSetProcessInformation = modKernel32.NewProc("SetProcessInformation")
)

type processPowerThrottlingState struct {
	Version     uint32
	ControlMask uint32
	StateMask   uint32
}

type managedCore struct {
	mu       sync.Mutex
	cmd      *exec.Cmd
	pid      uint32
	job      windows.Handle
	done     chan struct{}
	ownerPID uint32
}

var globalCore = &managedCore{}

func (m *managedCore) status() (bool, uint32) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.cmd == nil || m.pid == 0 {
		return false, 0
	}
	select {
	case <-m.done:
		return false, 0
	default:
		return true, m.pid
	}
}

func (m *managedCore) stop() error {
	m.mu.Lock()
	cmd := m.cmd
	job := m.job
	done := m.done
	m.cmd = nil
	m.pid = 0
	m.job = 0
	m.done = nil
	m.ownerPID = 0
	m.mu.Unlock()

	if job != 0 {
		_ = windows.TerminateJobObject(job, 0)
		_ = windows.CloseHandle(job)
	}
	if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(4 * time.Second):
		}
	}
	return nil
}

func (m *managedCore) start(installDir, runtimeDir, configPath string, ownerPID uint32) (uint32, error) {
	mihomoPath := filepath.Join(installDir, "mihomo.exe")
	wintunPath := filepath.Join(runtimeDir, "wintun.dll")
	geoipPath := filepath.Join(runtimeDir, "geoip.dat")
	geositePath := filepath.Join(runtimeDir, "geosite.dat")

	if err := VerifyFileSHA256(mihomoPath, MihomoSHA256); err != nil {
		return 0, fmt.Errorf("mihomo integrity check failed: %w", err)
	}
	if err := VerifyFileSHA256(wintunPath, WintunSHA256); err != nil {
		return 0, fmt.Errorf("wintun integrity check failed: %w", err)
	}
	if err := VerifyFileSHA256(geoipPath, GeoIPSHA256); err != nil {
		return 0, fmt.Errorf("geoip integrity check failed: %w", err)
	}
	if err := VerifyFileSHA256(geositePath, GeoSiteSHA256); err != nil {
		return 0, fmt.Errorf("geosite integrity check failed: %w", err)
	}

	_ = m.stop()

	cmd := exec.Command(mihomoPath, "-d", runtimeDir, "-f", configPath)
	cmd.Dir = runtimeDir
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	cmd.Env = buildCleanEnvironment(runtimeDir)

	if err := cmd.Start(); err != nil {
		return 0, fmt.Errorf("spawn mihomo.exe: %w", err)
	}
	pid := uint32(cmd.Process.Pid)

	job, err := createAndAssignKillOnCloseJob(pid)
	if err != nil {
		_ = cmd.Process.Kill()
		_, _ = cmd.Process.Wait()
		return 0, fmt.Errorf("assign kill-on-close job object: %w", err)
	}

	boostDataplaneProcess(pid)

	done := make(chan struct{})
	m.mu.Lock()
	m.cmd = cmd
	m.pid = pid
	m.job = job
	m.done = done
	m.ownerPID = ownerPID
	m.mu.Unlock()

	go func() {
		_ = cmd.Wait()
		m.mu.Lock()
		if m.pid == pid {
			if m.job != 0 {
				_ = windows.CloseHandle(m.job)
				m.job = 0
			}
			m.cmd = nil
			m.pid = 0
			m.ownerPID = 0
		}
		m.mu.Unlock()
		close(done)
	}()

	if ownerPID > 0 {
		go watchOwnerProcess(m, pid, ownerPID, done)
	}

	return pid, nil
}

func watchOwnerProcess(m *managedCore, corePID, ownerPID uint32, coreDone <-chan struct{}) {
	handle, err := windows.OpenProcess(windows.SYNCHRONIZE, false, ownerPID)
	if err != nil {
		return
	}
	defer windows.CloseHandle(handle)

	ownerExited := make(chan struct{})
	go func() {
		_, _ = windows.WaitForSingleObject(handle, windows.INFINITE)
		close(ownerExited)
	}()

	select {
	case <-coreDone:
		return
	case <-ownerExited:
		m.mu.Lock()
		stillOwned := m.pid == corePID && m.ownerPID == ownerPID
		m.mu.Unlock()
		if stillOwned {
			_ = m.stop()
			removeRuntimeConfig()
		}
	}
}

func createAndAssignKillOnCloseJob(pid uint32) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}

	proc, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	defer windows.CloseHandle(proc)

	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return 0, err
	}
	return job, nil
}

func boostDataplaneProcess(pid uint32) {
	proc, err := windows.OpenProcess(windows.PROCESS_SET_INFORMATION|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return
	}
	defer windows.CloseHandle(proc)

	_ = windows.SetPriorityClass(proc, aboveNormalPriorityClass)

	state := processPowerThrottlingState{
		Version:     processPowerThrottlingCurrentVersion,
		ControlMask: processPowerThrottlingExecutionSpeed | processPowerThrottlingIgnoreTimerRes,
		StateMask:   0,
	}
	_, _, _ = procSetProcessInformation.Call(
		uintptr(proc),
		uintptr(processInformationPowerThrottling),
		uintptr(unsafe.Pointer(&state)),
		uintptr(unsafe.Sizeof(state)),
	)
}

func buildCleanEnvironment(runtimeDir string) []string {
	env := make([]string, 0, 10)
	for _, key := range []string{"SystemRoot", "WINDIR", "SystemDrive", "COMSPEC"} {
		if val := os.Getenv(key); val != "" {
			env = append(env, key+"="+val)
		}
	}
	if sysRoot := os.Getenv("SystemRoot"); sysRoot != "" {
		env = append(env, "PATH="+filepath.Join(sysRoot, "System32"))
	}
	tempDir := filepath.Join(runtimeDir, "temp")
	_ = os.MkdirAll(tempDir, 0o700)
	for _, key := range []string{"TEMP", "TMP", "APPDATA", "LOCALAPPDATA"} {
		env = append(env, key+"="+tempDir)
	}
	return env
}

func writeFileAtomic(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(path)
		if err2 := os.Rename(tmp, path); err2 != nil {
			_ = os.Remove(tmp)
			return errors.Join(err, err2)
		}
	}
	return nil
}

func removeRuntimeConfig() {
	dir := defaultRuntimeDir()
	_ = os.Remove(filepath.Join(dir, "config.yaml"))
	_ = os.Remove(filepath.Join(dir, "config.yaml.tmp"))
}
