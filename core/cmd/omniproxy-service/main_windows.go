//go:build windows

package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

func defaultInstallDir() string {
	pd := os.Getenv("ProgramData")
	if strings.TrimSpace(pd) == "" {
		pd = `C:\ProgramData`
	}
	return filepath.Join(pd, "OmniProxy", "service")
}

func defaultRuntimeDir() string {
	return filepath.Join(defaultInstallDir(), "runtime")
}

type omniService struct{}

func (s *omniService) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	changes <- svc.Status{State: svc.StartPending}

	installDir := defaultInstallDir()
	runtimeDir := defaultRuntimeDir()
	ownerBytes, err := os.ReadFile(filepath.Join(installDir, "owner.json"))
	if err != nil {
		return true, 1
	}
	var meta OwnerMetadata
	if err := json.Unmarshal(ownerBytes, &meta); err != nil || !IsValidWindowsSID(meta.OwnerSID) {
		return true, 2
	}
	tokenBytes, err := os.ReadFile(filepath.Join(installDir, "client-token.txt"))
	if err != nil {
		return true, 3
	}
	token := strings.TrimSpace(string(tokenBytes))
	if len(token) < 32 {
		return true, 4
	}

	server, err := newPipeServer(PipeName, meta.OwnerSID, token, installDir, runtimeDir, globalCore)
	if err != nil {
		return true, 5
	}

	pipeDone := make(chan struct{})
	go func() {
		defer close(pipeDone)
		_ = server.run()
	}()

	changes <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}

	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			changes <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			changes <- svc.Status{State: svc.StopPending}
			server.stop()
			<-pipeDone
			_ = globalCore.stop()
			removeRuntimeConfig()
			return false, 0
		}
	}
	return false, 0
}

func applyProtectedSDDL(path, sddl string) error {
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse SDDL %s: %w", sddl, err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("extract DACL: %w", err)
	}
	return windows.SetNamedSecurityInfo(
		path,
		windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil,
		nil,
		dacl,
		nil,
	)
}

func copyVerifiedFile(src, dst, expectedSHA256 string) error {
	if expectedSHA256 != "" {
		if err := VerifyFileSHA256(src, expectedSHA256); err != nil {
			return err
		}
	}
	in, err := os.Open(src)
	if err != nil {
		return fmt.Errorf("open source %s: %w", src, err)
	}
	defer in.Close()

	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		return err
	}
	tmp := dst + ".tmp"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("create temp %s: %w", tmp, err)
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if expectedSHA256 != "" {
		if err := VerifyFileSHA256(tmp, expectedSHA256); err != nil {
			_ = os.Remove(tmp)
			return err
		}
	}
	var lastErr error
	for attempt := 0; attempt < 6; attempt++ {
		if err := os.Rename(tmp, dst); err == nil {
			return nil
		} else {
			lastErr = err
		}
		_ = os.Remove(dst)
		if err := os.Rename(tmp, dst); err == nil {
			return nil
		} else {
			lastErr = errors.Join(lastErr, err)
		}
		time.Sleep(250 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return lastErr
}

func stopAndWaitService(m *mgr.Mgr, name string, timeout time.Duration) error {
	s, err := m.OpenService(name)
	if err != nil {
		return nil
	}
	defer s.Close()

	status, err := s.Query()
	if err != nil || status.State == svc.Stopped {
		return nil
	}
	if status.State != svc.StopPending {
		_, _ = s.Control(svc.Stop)
	}
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
		st, err := s.Query()
		if err != nil || st.State == svc.Stopped {
			return nil
		}
	}
	return fmt.Errorf("service %s did not stop within %v", name, timeout)
}

func writeErrorLog(path string, err error) {
	if strings.TrimSpace(path) == "" || err == nil {
		return
	}
	_ = os.WriteFile(path, []byte(err.Error()), 0o600)
}

func cmdInstall(args []string) error {
	fs := flag.NewFlagSet("install", flag.ContinueOnError)
	sourceDir := fs.String("source-dir", "", "OmniProxy portable root directory")
	ownerSID := fs.String("owner-sid", "", "Installing Windows user SID")
	errorLog := fs.String("error-log", "", "Optional path to write installation error details")
	if err := fs.Parse(args); err != nil {
		return err
	}
	err := cmdInstallInner(strings.TrimSpace(*sourceDir), strings.TrimSpace(*ownerSID))
	writeErrorLog(*errorLog, err)
	return err
}

func cmdInstallInner(srcRoot, sid string) error {
	if srcRoot == "" {
		return errors.New("--source-dir is required")
	}
	if !IsValidWindowsSID(sid) || !strings.HasPrefix(sid, "S-1-5-") {
		return fmt.Errorf("invalid --owner-sid: %s", sid)
	}

	mihomoSrc := filepath.Join(srcRoot, "core", "mihomo.exe")
	wintunSrc := filepath.Join(srcRoot, "resources", "wintun.dll")
	geoipSrc := filepath.Join(srcRoot, "resources", "rules", "geoip.dat")
	geositeSrc := filepath.Join(srcRoot, "resources", "rules", "geosite.dat")

	for _, check := range []struct {
		path string
		hash string
	}{
		{mihomoSrc, MihomoSHA256},
		{wintunSrc, WintunSHA256},
		{geoipSrc, GeoIPSHA256},
		{geositeSrc, GeoSiteSHA256},
	} {
		if err := VerifyFileSHA256(check.path, check.hash); err != nil {
			return fmt.Errorf("source asset verification failed: %w", err)
		}
	}

	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM (run elevated): %w", err)
	}
	defer m.Disconnect()

	if err := stopAndWaitService(m, ServiceName, 10*time.Second); err != nil {
		return err
	}
	time.Sleep(250 * time.Millisecond)

	installDir := defaultInstallDir()
	runtimeDir := defaultRuntimeDir()
	if err := os.MkdirAll(runtimeDir, 0o700); err != nil {
		return err
	}
	_ = os.MkdirAll(filepath.Join(runtimeDir, "temp"), 0o700)

	selfExe, err := os.Executable()
	if err != nil {
		return err
	}
	installedExe := filepath.Join(installDir, "omniproxy-service.exe")
	if !strings.EqualFold(filepath.Clean(selfExe), filepath.Clean(installedExe)) {
		if err := copyVerifiedFile(selfExe, installedExe, ""); err != nil {
			return fmt.Errorf("copy service binary: %w", err)
		}
	}
	if err := copyVerifiedFile(mihomoSrc, filepath.Join(installDir, "mihomo.exe"), MihomoSHA256); err != nil {
		return fmt.Errorf("copy mihomo.exe: %w", err)
	}
	if err := copyVerifiedFile(wintunSrc, filepath.Join(runtimeDir, "wintun.dll"), WintunSHA256); err != nil {
		return fmt.Errorf("copy wintun.dll: %w", err)
	}
	if err := copyVerifiedFile(geoipSrc, filepath.Join(runtimeDir, "geoip.dat"), GeoIPSHA256); err != nil {
		return fmt.Errorf("copy geoip.dat: %w", err)
	}
	if err := copyVerifiedFile(geositeSrc, filepath.Join(runtimeDir, "geosite.dat"), GeoSiteSHA256); err != nil {
		return fmt.Errorf("copy geosite.dat: %w", err)
	}

	tokenRaw := make([]byte, 32)
	if _, err := rand.Read(tokenRaw); err != nil {
		return fmt.Errorf("generate client token: %w", err)
	}
	tokenPath := filepath.Join(installDir, "client-token.txt")
	if err := writeFileAtomic(tokenPath, []byte(hex.EncodeToString(tokenRaw))); err != nil {
		return fmt.Errorf("write client token: %w", err)
	}

	ownerPath := filepath.Join(installDir, "owner.json")
	ownerBytes, err := json.Marshal(OwnerMetadata{
		OwnerSID:       sid,
		ServiceVersion: ServiceVersion,
	})
	if err != nil {
		return err
	}
	if err := writeFileAtomic(ownerPath, ownerBytes); err != nil {
		return fmt.Errorf("write owner metadata: %w", err)
	}

	// Hardened NTFS DACLs
	if err := applyProtectedSDDL(installDir, "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)(A;OICI;GXGR;;;AU)"); err != nil {
		return fmt.Errorf("secure install dir: %w", err)
	}
	if err := applyProtectedSDDL(runtimeDir, "D:P(A;OICI;GA;;;SY)(A;OICI;GA;;;BA)"); err != nil {
		return fmt.Errorf("secure runtime dir: %w", err)
	}
	fileSDDL := fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GR;;;%s)", sid)
	if err := applyProtectedSDDL(tokenPath, fileSDDL); err != nil {
		return fmt.Errorf("secure client token: %w", err)
	}
	if err := applyProtectedSDDL(ownerPath, fileSDDL); err != nil {
		return fmt.Errorf("secure owner metadata: %w", err)
	}

	cfg := mgr.Config{
		ServiceType:      windows.SERVICE_WIN32_OWN_PROCESS,
		StartType:        mgr.StartAutomatic,
		ErrorControl:     mgr.ErrorNormal,
		DisplayName:      ServiceDisplayName,
		Description:      ServiceDescription,
		ServiceStartName: "LocalSystem",
		BinaryPathName:   installedExe,
	}

	s, err := m.OpenService(ServiceName)
	if err != nil {
		s, err = m.CreateService(ServiceName, installedExe, cfg)
		if err != nil {
			return fmt.Errorf("create service: %w", err)
		}
	} else {
		if err := s.UpdateConfig(cfg); err != nil {
			s.Close()
			return fmt.Errorf("update service config: %w", err)
		}
	}
	defer s.Close()

	_ = s.SetRecoveryActions([]mgr.RecoveryAction{
		{Type: mgr.ServiceRestart, Delay: 5 * time.Second},
		{Type: mgr.ServiceRestart, Delay: 10 * time.Second},
		{Type: mgr.NoAction, Delay: 0},
	}, 60)

	if err := s.Start(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return fmt.Errorf("start service: %w", err)
	}
	fmt.Printf("Installed and started %s (version %s)\n", ServiceName, ServiceVersion)
	return nil
}

func cmdUninstall(args []string) error {
	fs := flag.NewFlagSet("uninstall", flag.ContinueOnError)
	errorLog := fs.String("error-log", "", "Optional path to write uninstall error details")
	if err := fs.Parse(args); err != nil {
		return err
	}
	err := cmdUninstallInner()
	writeErrorLog(*errorLog, err)
	return err
}

func cmdUninstallInner() error {
	m, err := mgr.Connect()
	if err != nil {
		return fmt.Errorf("connect SCM (run elevated): %w", err)
	}
	defer m.Disconnect()

	if err := stopAndWaitService(m, ServiceName, 10*time.Second); err != nil {
		return err
	}
	time.Sleep(250 * time.Millisecond)
	if s, err := m.OpenService(ServiceName); err == nil {
		delErr := s.Delete()
		_ = s.Close()
		if delErr != nil {
			return fmt.Errorf("delete service: %w", delErr)
		}
	}

	installDir := defaultInstallDir()
	for i := 0; i < 6; i++ {
		if err := os.RemoveAll(installDir); err == nil || os.IsNotExist(err) {
			break
		}
		time.Sleep(300 * time.Millisecond)
	}
	fmt.Printf("Uninstalled %s\n", ServiceName)
	return nil
}

func main() {
	if len(os.Args) <= 1 || os.Args[1] == "run" {
		isSvc, err := svc.IsWindowsService()
		if err == nil && isSvc {
			if err := svc.Run(ServiceName, &omniService{}); err != nil {
				os.Exit(1)
			}
			return
		}
		fmt.Println("Usage: omniproxy-service [install --source-dir <dir> --owner-sid <sid> | uninstall | run]")
		return
	}

	switch os.Args[1] {
	case "install":
		if err := cmdInstall(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "install failed: %v\n", err)
			os.Exit(1)
		}
	case "uninstall":
		if err := cmdUninstall(os.Args[2:]); err != nil {
			fmt.Fprintf(os.Stderr, "uninstall failed: %v\n", err)
			os.Exit(1)
		}
	default:
		fmt.Fprintf(os.Stderr, "unknown command: %s\n", os.Args[1])
		os.Exit(2)
	}
}
