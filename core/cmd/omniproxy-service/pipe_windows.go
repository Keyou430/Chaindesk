//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	pipeTimeoutMs  = 5000
	pipeBufferSize = 65536
)

type pipeServer struct {
	pipeName   string
	ownerSID   string
	token      string
	installDir string
	runtimeDir string
	core       *managedCore
	stopEvent  windows.Handle
	runDone    chan struct{}
	wg         sync.WaitGroup
}

func newPipeServer(pipeName, ownerSID, token, installDir, runtimeDir string, core *managedCore) (*pipeServer, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, fmt.Errorf("create stop event: %w", err)
	}
	return &pipeServer{
		pipeName:   pipeName,
		ownerSID:   ownerSID,
		token:      token,
		installDir: installDir,
		runtimeDir: runtimeDir,
		core:       core,
		stopEvent:  ev,
		runDone:    make(chan struct{}),
	}, nil
}

func (s *pipeServer) stop() {
	_ = windows.SetEvent(s.stopEvent)
	<-s.runDone
	s.wg.Wait()
	_ = windows.CloseHandle(s.stopEvent)
}

func (s *pipeServer) run() error {
	defer close(s.runDone)
	sddl := fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;BA)(A;;GRGW;;;%s)", s.ownerSID)
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("parse pipe SDDL: %w", err)
	}
	sa := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: sd,
		InheritHandle:      0,
	}
	namePtr, err := windows.UTF16PtrFromString(s.pipeName)
	if err != nil {
		return fmt.Errorf("encode pipe name: %w", err)
	}

	for {
		pipe, err := windows.CreateNamedPipe(
			namePtr,
			windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED,
			windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT,
			8,
			pipeBufferSize,
			pipeBufferSize,
			0,
			&sa,
		)
		if err != nil {
			if waitRes, _ := windows.WaitForSingleObject(s.stopEvent, 0); waitRes == windows.WAIT_OBJECT_0 {
				return nil
			}
			time.Sleep(100 * time.Millisecond)
			continue
		}

		connected, err := waitForPipeClient(pipe, s.stopEvent)
		if err != nil || !connected {
			_ = windows.CloseHandle(pipe)
			if waitRes, _ := windows.WaitForSingleObject(s.stopEvent, 0); waitRes == windows.WAIT_OBJECT_0 {
				return nil
			}
			continue
		}

		s.wg.Add(1)
		go func(h windows.Handle) {
			defer s.wg.Done()
			defer func() {
				_ = windows.FlushFileBuffers(h)
				_ = windows.DisconnectNamedPipe(h)
				_ = windows.CloseHandle(h)
			}()
			s.handleClient(h)
		}(pipe)
	}
}

func waitForPipeClient(pipe, stopEvent windows.Handle) (bool, error) {
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return false, err
	}
	defer windows.CloseHandle(ev)

	ov := windows.Overlapped{HEvent: ev}
	err = windows.ConnectNamedPipe(pipe, &ov)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, windows.ERROR_PIPE_CONNECTED) {
		return true, nil
	}
	if !errors.Is(err, windows.ERROR_IO_PENDING) {
		return false, err
	}

	handles := []windows.Handle{stopEvent, ev}
	waitRes, err := windows.WaitForMultipleObjects(handles, false, windows.INFINITE)
	if err != nil {
		_ = windows.CancelIoEx(pipe, &ov)
		_, _ = windows.WaitForSingleObject(ev, 500)
		return false, err
	}
	if waitRes == windows.WAIT_OBJECT_0 {
		_ = windows.CancelIoEx(pipe, &ov)
		_, _ = windows.WaitForSingleObject(ev, 500)
		return false, nil
	}
	var transferred uint32
	if err := windows.GetOverlappedResult(pipe, &ov, &transferred, false); err != nil {
		return false, err
	}
	return true, nil
}

func readLineOverlapped(pipe windows.Handle, maxBytes int, timeout time.Duration) ([]byte, error) {
	deadline := time.Now().Add(timeout)
	var out bytes.Buffer
	buf := make([]byte, 16384)

	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(ev)

	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return nil, errors.New("pipe read timeout")
		}
		_ = windows.ResetEvent(ev)
		ov := windows.Overlapped{HEvent: ev}
		var n uint32
		err := windows.ReadFile(pipe, buf, &n, &ov)
		if errors.Is(err, windows.ERROR_IO_PENDING) {
			ms := uint32(remaining.Milliseconds())
			if ms == 0 {
				ms = 1
			}
			res, werr := windows.WaitForSingleObject(ev, ms)
			if werr != nil || res != windows.WAIT_OBJECT_0 {
				_ = windows.CancelIoEx(pipe, &ov)
				_, _ = windows.WaitForSingleObject(ev, 200)
				return nil, errors.New("pipe read timeout")
			}
			err = windows.GetOverlappedResult(pipe, &ov, &n, false)
		}
		if n > 0 {
			chunk := buf[:n]
			if idx := bytes.IndexByte(chunk, '\n'); idx >= 0 {
				out.Write(chunk[:idx])
				return out.Bytes(), nil
			}
			out.Write(chunk)
			if out.Len() > maxBytes {
				return nil, errors.New("pipe request exceeds max size")
			}
		}
		if err != nil {
			if errors.Is(err, windows.ERROR_BROKEN_PIPE) || errors.Is(err, syscall.ERROR_HANDLE_EOF) {
				if out.Len() > 0 {
					return out.Bytes(), nil
				}
			}
			return nil, err
		}
	}
}

func writeAllOverlapped(pipe windows.Handle, data []byte, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	ev, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(ev)

	offset := 0
	for offset < len(data) {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return errors.New("pipe write timeout")
		}
		_ = windows.ResetEvent(ev)
		ov := windows.Overlapped{HEvent: ev}
		var n uint32
		err := windows.WriteFile(pipe, data[offset:], &n, &ov)
		if errors.Is(err, windows.ERROR_IO_PENDING) {
			ms := uint32(remaining.Milliseconds())
			if ms == 0 {
				ms = 1
			}
			res, werr := windows.WaitForSingleObject(ev, ms)
			if werr != nil || res != windows.WAIT_OBJECT_0 {
				_ = windows.CancelIoEx(pipe, &ov)
				_, _ = windows.WaitForSingleObject(ev, 200)
				return errors.New("pipe write timeout")
			}
			err = windows.GetOverlappedResult(pipe, &ov, &n, false)
		}
		if err != nil {
			return err
		}
		offset += int(n)
	}
	return nil
}

func (s *pipeServer) verifyPeerAuthorized(pipe windows.Handle) error {
	var clientPID uint32
	if err := windows.GetNamedPipeClientProcessId(pipe, &clientPID); err != nil {
		return fmt.Errorf("query peer pid: %w", err)
	}
	proc, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, clientPID)
	if err != nil {
		return fmt.Errorf("open peer process %d: %w", clientPID, err)
	}
	defer windows.CloseHandle(proc)

	var tok windows.Token
	if err := windows.OpenProcessToken(proc, windows.TOKEN_QUERY, &tok); err != nil {
		return fmt.Errorf("open peer token: %w", err)
	}
	defer tok.Close()

	tu, err := tok.GetTokenUser()
	if err != nil {
		return fmt.Errorf("get peer token user: %w", err)
	}
	peerSID := tu.User.Sid.String()
	if strings.EqualFold(peerSID, s.ownerSID) {
		return nil
	}
	// Also permit SYSTEM or Builtin Administrators (for local repair/status)
	if sysSID, err := windows.CreateWellKnownSid(windows.WinLocalSystemSid); err == nil && windows.EqualSid(tu.User.Sid, sysSID) {
		return nil
	}
	if adminSID, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid); err == nil {
		if ok, err := tok.IsMember(adminSID); err == nil && ok {
			return nil
		}
	}
	return fmt.Errorf("unauthorized peer SID %s", peerSID)
}

func (s *pipeServer) handleClient(pipe windows.Handle) {
	if err := s.verifyPeerAuthorized(pipe); err != nil {
		s.sendResponse(pipe, IPCResponse{OK: false, ErrorCode: "UNAUTHORIZED_PEER", Error: err.Error()})
		return
	}

	raw, err := readLineOverlapped(pipe, MaxRequestBytes, pipeTimeoutMs*time.Millisecond)
	if err != nil {
		s.sendResponse(pipe, IPCResponse{OK: false, ErrorCode: "BAD_REQUEST", Error: err.Error()})
		return
	}
	var req IPCRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		s.sendResponse(pipe, IPCResponse{OK: false, ErrorCode: "INVALID_JSON", Error: err.Error()})
		return
	}

	resp := s.dispatch(req)
	s.sendResponse(pipe, resp)
}

func (s *pipeServer) sendResponse(pipe windows.Handle, resp IPCResponse) {
	payload, err := json.Marshal(resp)
	if err != nil {
		return
	}
	payload = append(payload, '\n')
	_ = writeAllOverlapped(pipe, payload, pipeTimeoutMs*time.Millisecond)
}

func (s *pipeServer) dispatch(req IPCRequest) IPCResponse {
	switch req.Action {
	case "ping", "status":
		running, pid := s.core.status()
		return IPCResponse{
			OK:              true,
			Version:         ServiceVersion,
			ProtocolVersion: ProtocolVersion,
			CoreRunning:     running,
			CorePID:         pid,
		}
	case "start":
		if !ValidateToken(req.Token, s.token) {
			return IPCResponse{OK: false, ErrorCode: "INVALID_TOKEN", Error: "invalid client token"}
		}
		sanitized, err := SanitizeAndValidateConfig(req.ConfigYAML, req.ControllerPort, req.ControllerSecret)
		if err != nil {
			return IPCResponse{OK: false, ErrorCode: "INVALID_CONFIG", Error: err.Error()}
		}
		cfgPath := filepath.Join(s.runtimeDir, "config.yaml")
		if err := writeFileAtomic(cfgPath, sanitized); err != nil {
			return IPCResponse{OK: false, ErrorCode: "STAGE_FAILED", Error: err.Error()}
		}
		pid, err := s.core.start(s.installDir, s.runtimeDir, cfgPath, req.OwnerPID)
		if err != nil {
			return IPCResponse{OK: false, ErrorCode: "START_FAILED", Error: err.Error()}
		}
		return IPCResponse{
			OK:               true,
			Version:          ServiceVersion,
			ProtocolVersion:  ProtocolVersion,
			CoreRunning:      true,
			CorePID:          pid,
			StagedConfigPath: cfgPath,
		}
	case "stage":
		if !ValidateToken(req.Token, s.token) {
			return IPCResponse{OK: false, ErrorCode: "INVALID_TOKEN", Error: "invalid client token"}
		}
		sanitized, err := SanitizeStageConfig(req.ConfigYAML)
		if err != nil {
			return IPCResponse{OK: false, ErrorCode: "INVALID_CONFIG", Error: err.Error()}
		}
		cfgPath := filepath.Join(s.runtimeDir, "config.yaml")
		if err := writeFileAtomic(cfgPath, sanitized); err != nil {
			return IPCResponse{OK: false, ErrorCode: "STAGE_FAILED", Error: err.Error()}
		}
		running, pid := s.core.status()
		return IPCResponse{
			OK:               true,
			Version:          ServiceVersion,
			ProtocolVersion:  ProtocolVersion,
			CoreRunning:      running,
			CorePID:          pid,
			StagedConfigPath: cfgPath,
		}
	case "stop":
		if !ValidateToken(req.Token, s.token) {
			return IPCResponse{OK: false, ErrorCode: "INVALID_TOKEN", Error: "invalid client token"}
		}
		if err := s.core.stop(); err != nil {
			return IPCResponse{OK: false, ErrorCode: "STOP_FAILED", Error: err.Error()}
		}
		removeRuntimeConfig()
		return IPCResponse{
			OK:              true,
			Version:         ServiceVersion,
			ProtocolVersion: ProtocolVersion,
			CoreRunning:     false,
		}
	case "cleanup_conflicts":
		if !ValidateToken(req.Token, s.token) {
			return IPCResponse{OK: false, ErrorCode: "INVALID_TOKEN", Error: "invalid client token"}
		}
		running, pid := s.core.status()
		stoppedServices, killedProcesses, err := cleanupWhitelistedConflicts(req.ExcludePIDs, pid)
		if err != nil {
			return IPCResponse{
				OK:              false,
				ErrorCode:       "CLEANUP_FAILED",
				Error:           err.Error(),
				Version:         ServiceVersion,
				ProtocolVersion: ProtocolVersion,
				CoreRunning:     running,
				CorePID:         pid,
				StoppedServices: stoppedServices,
				KilledProcesses: killedProcesses,
			}
		}
		return IPCResponse{
			OK:              true,
			Version:         ServiceVersion,
			ProtocolVersion: ProtocolVersion,
			CoreRunning:     running,
			CorePID:         pid,
			StoppedServices: stoppedServices,
			KilledProcesses: killedProcesses,
		}
	default:
		return IPCResponse{OK: false, ErrorCode: "UNKNOWN_ACTION", Error: "unknown action: " + req.Action}
	}
}
