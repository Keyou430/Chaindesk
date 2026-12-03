package engine

import (
	"errors"
	"sync"
)

type PerAppMode string

const (
	PerAppOff      PerAppMode = "off"
	PerAppAllow    PerAppMode = "allow"
	PerAppDisallow PerAppMode = "disallow"
)

// PerAppPolicy stores Android UID-level per-app proxy routing rules (ported & hardened from v2rayNG ProcessFinder).
type PerAppPolicy struct {
	Mode PerAppMode `json:"mode"`
	UIDs []int      `json:"uids"`
}

var (
	perAppMu     sync.RWMutex
	perAppMode   = PerAppOff
	perAppUIDSet = make(map[int]bool)
)

func SetPerAppPolicy(policy PerAppPolicy) error {
	switch policy.Mode {
	case "", PerAppOff:
		perAppMu.Lock()
		perAppMode = PerAppOff
		perAppUIDSet = make(map[int]bool)
		perAppMu.Unlock()
		return nil
	case PerAppAllow, PerAppDisallow:
		if len(policy.UIDs) > 4096 {
			return errors.New("PER_APP_TOO_MANY_UIDS")
		}
		set := make(map[int]bool, len(policy.UIDs))
		for _, uid := range policy.UIDs {
			if uid < 0 {
				return errors.New("PER_APP_UID_INVALID")
			}
			set[uid] = true
		}
		perAppMu.Lock()
		perAppMode = policy.Mode
		perAppUIDSet = set
		perAppMu.Unlock()
		return nil
	default:
		return errors.New("PER_APP_MODE_INVALID")
	}
}

// ShouldProxyUID evaluates whether traffic owned by the given Android UID should traverse the proxy chain.
func ShouldProxyUID(uid int) bool {
	perAppMu.RLock()
	defer perAppMu.RUnlock()
	if uid < 0 {
		// Unknown connection owner: fail-closed onto proxy rather than leaking direct.
		return true
	}
	switch perAppMode {
	case PerAppAllow:
		return perAppUIDSet[uid]
	case PerAppDisallow:
		return !perAppUIDSet[uid]
	default:
		return true
	}
}
