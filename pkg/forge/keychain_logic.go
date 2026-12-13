package forge

import (
	"crypto/subtle"
	"errors"
	"fmt"
	"strings"
	"sync"
)

var (
	errKeychainItemNotFound  = errors.New("keychain item not found")
	errKeychainDuplicateItem = errors.New("keychain item already exists")
)

// KeychainPartialCleanupError indicates that the new secret was safely written
// and read-back verified in ActiveKeychainServiceName(), but removing one or
// more legacy Keychain entries failed. Callers should inform the user that the
// new credential is active and can re-run `--save-keychain` or `--migrate-keychain`
// to retry cleanup of the leftover legacy entries.
type KeychainPartialCleanupError struct {
	Service        string
	Account        string
	FailedServices []string
	Err            error
}

func (e *KeychainPartialCleanupError) Error() string {
	return fmt.Sprintf("new credential saved to %s (%s), but legacy keychain cleanup failed for [%s] (re-run --save-keychain or --migrate-keychain to retry): %v",
		e.Service, e.Account, strings.Join(e.FailedServices, ", "), e.Err)
}

func (e *KeychainPartialCleanupError) Unwrap() error {
	return e.Err
}

type keychainBackend interface {
	activeService() string
	legacyServices() []string
	get(service, account string) (string, error)
	upsert(service, account, secret string) error
	addExclusive(service, account, secret string) error
	delete(service, account string) error
}

var (
	keychainBackendMu sync.RWMutex
	keychainImpl      keychainBackend
)

func setKeychainBackend(b keychainBackend) {
	keychainBackendMu.Lock()
	defer keychainBackendMu.Unlock()
	keychainImpl = b
}

func getKeychainBackend() keychainBackend {
	keychainBackendMu.RLock()
	defer keychainBackendMu.RUnlock()
	return keychainImpl
}

// ActiveKeychainServiceName returns the macOS Keychain service name currently
// used for storing newly written credentials (v2 native Security.framework on
// darwin+cgo builds).
func ActiveKeychainServiceName() string {
	if b := getKeychainBackend(); b != nil {
		if svc := b.activeService(); svc != "" {
			return svc
		}
	}
	return KeychainNativeServiceName
}

func upsertAndVerifyKeychain(b keychainBackend, account, cleanSecret string) error {
	svc := b.activeService()
	if err := b.upsert(svc, account, cleanSecret); err != nil {
		return err
	}
	verified, verr := b.get(svc, account)
	if verr != nil || subtle.ConstantTimeCompare([]byte(verified), []byte(cleanSecret)) != 1 {
		return fmt.Errorf("keychain post-write verification failed (%s/%s): %v", svc, account, verr)
	}
	return nil
}

func addExclusiveAndVerifyKeychain(b keychainBackend, account, cleanSecret string) (duplicate bool, err error) {
	svc := b.activeService()
	if err := b.addExclusive(svc, account, cleanSecret); err != nil {
		if errors.Is(err, errKeychainDuplicateItem) {
			return true, nil
		}
		return false, err
	}
	verified, verr := b.get(svc, account)
	if verr != nil || subtle.ConstantTimeCompare([]byte(verified), []byte(cleanSecret)) != 1 {
		return false, fmt.Errorf("keychain post-migration verification failed (%s/%s): %v", svc, account, verr)
	}
	return false, nil
}

func cleanupLegacyServices(b keychainBackend, services []string, account string) error {
	var failed []string
	var firstErr error
	for _, svc := range services {
		if svc == "" || svc == b.activeService() {
			continue
		}
		if err := b.delete(svc, account); err != nil && !errors.Is(err, errKeychainItemNotFound) {
			failed = append(failed, svc)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if len(failed) > 0 {
		return &KeychainPartialCleanupError{
			Service:        b.activeService(),
			Account:        account,
			FailedServices: failed,
			Err:            firstErr,
		}
	}
	return nil
}

// SaveKeychainSecret atomically updates or creates an API key under
// ActiveKeychainServiceName(), verifies read-back, and removes legacy service
// entries for the same account. If any legacy cleanup fails, returns a
// *KeychainPartialCleanupError so callers can distinguish saved-vs-cleanup state
// and retry cleanly.
func SaveKeychainSecret(provider, secret string) error {
	b := getKeychainBackend()
	if b == nil {
		return fmt.Errorf("macOS Keychain is only supported on darwin")
	}
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return err
	}
	cleanSecret := strings.TrimSpace(secret)
	if cleanSecret == "" {
		return fmt.Errorf("secret must not be empty")
	}
	if err := upsertAndVerifyKeychain(b, account, cleanSecret); err != nil {
		return err
	}
	return cleanupLegacyServices(b, b.legacyServices(), account)
}

// ReadKeychainSecret retrieves an API key from ActiveKeychainServiceName().
// If only a legacy entry exists under legacy services (including pre-rebrand
// Nyxo Keychain services), it performs crash-safe, non-overwriting migration:
// exclusive add + read-back verification first, then deletes the legacy entry.
// If legacy deletion fails after the new item is written, returns a
// *KeychainPartialCleanupError so callers can retry cleanup without data loss.
func ReadKeychainSecret(provider string) (string, error) {
	b := getKeychainBackend()
	if b == nil {
		return "", fmt.Errorf("macOS Keychain is only supported on darwin")
	}
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return "", err
	}
	svc := b.activeService()
	secret, rerr := b.get(svc, account)
	if rerr == nil {
		return secret, nil
	}
	if !errors.Is(rerr, errKeychainItemNotFound) {
		return "", rerr
	}

	var legacySvc, legacySecret string
	var lerr error
	for _, cand := range b.legacyServices() {
		if cand == "" || cand == svc {
			continue
		}
		legacySecret, lerr = b.get(cand, account)
		if lerr == nil {
			legacySvc = cand
			break
		}
		if !errors.Is(lerr, errKeychainItemNotFound) {
			return "", lerr
		}
	}
	if legacySvc == "" {
		if lerr != nil {
			return "", lerr
		}
		return "", errKeychainItemNotFound
	}

	dup, merr := addExclusiveAndVerifyKeychain(b, account, legacySecret)
	if merr != nil {
		return "", fmt.Errorf("keychain ACL migration failed (legacy secret preserved): %w", merr)
	}
	if dup {
		// Another process concurrently wrote a newer native entry; return it without overwriting!
		newer, nerr := b.get(svc, account)
		if nerr != nil {
			return "", fmt.Errorf("concurrent keychain entry detected but unreadable: %w", nerr)
		}
		return newer, nil
	}
	if cerr := cleanupLegacyServices(b, []string{legacySvc}, account); cerr != nil {
		return "", cerr
	}
	return legacySecret, nil
}

// MigrateKeychainSecret explicitly migrates a user-confirmed legacy Keychain
// account (e.g. old hostname-based custom gateway key or same-account legacy
// service cleanup) to newAccount under ActiveKeychainServiceName() without
// overwriting an existing distinct target entry or deleting the source before
// post-write verification succeeds.
//
// If newAccount already exists with the EXACT same secret as the leftover
// legacy entry (e.g. retrying after a partial cleanup failure), it safely
// finishes deleting the leftover legacy entry!
func MigrateKeychainSecret(oldAccount, newAccount string) error {
	b := getKeychainBackend()
	if b == nil {
		return fmt.Errorf("macOS Keychain is only supported on darwin")
	}
	oldAcct, err := normalizeKeychainAccount(oldAccount)
	if err != nil {
		return err
	}
	newAcct, err := normalizeKeychainAccount(newAccount)
	if err != nil {
		return err
	}
	svc := b.activeService()

	if oldAcct == newAcct {
		// Ensure target exists (migrating from legacy service if needed), AND
		// always retry cleaning up any leftover legacy service entries for this account.
		if _, gerr := b.get(svc, newAcct); gerr != nil {
			if !errors.Is(gerr, errKeychainItemNotFound) {
				return gerr
			}
			if _, rerr := ReadKeychainSecret(newAcct); rerr != nil {
				return rerr
			}
		}
		return cleanupLegacyServices(b, b.legacyServices(), newAcct)
	}

	// Locate legacy source secret across active + legacy services.
	var srcServices []string
	var secret string
	var lastErr error
	allServices := append([]string{svc}, b.legacyServices()...)
	seen := make(map[string]bool, len(allServices))
	for _, cand := range allServices {
		if cand == "" || seen[cand] {
			continue
		}
		seen[cand] = true
		val, gerr := b.get(cand, oldAcct)
		if gerr == nil {
			if secret == "" {
				secret = val
			}
			srcServices = append(srcServices, cand)
			continue
		}
		if !errors.Is(gerr, errKeychainItemNotFound) {
			return gerr
		}
		lastErr = gerr
	}
	if len(srcServices) == 0 {
		return fmt.Errorf("legacy keychain entry %q not found: %w", oldAcct, lastErr)
	}

	dup, merr := addExclusiveAndVerifyKeychain(b, newAcct, secret)
	if merr != nil {
		return fmt.Errorf("migrate %q -> %q failed (old entry preserved): %w", oldAcct, newAcct, merr)
	}
	if dup {
		existing, eerr := b.get(svc, newAcct)
		if eerr != nil {
			return fmt.Errorf("target keychain entry %q already exists but unreadable: %w", newAcct, eerr)
		}
		if subtle.ConstantTimeCompare([]byte(existing), []byte(secret)) != 1 {
			return fmt.Errorf("target keychain entry %q already exists with a different secret (refusing to overwrite; use --save-keychain to replace)", newAcct)
		}
		// Target already has the exact same migrated secret — safe to finish cleaning up oldAccount!
	}

	var failed []string
	var firstErr error
	for _, srcSvc := range srcServices {
		if derr := b.delete(srcSvc, oldAcct); derr != nil && !errors.Is(derr, errKeychainItemNotFound) {
			failed = append(failed, srcSvc)
			if firstErr == nil {
				firstErr = derr
			}
		}
	}
	if len(failed) > 0 {
		return &KeychainPartialCleanupError{
			Service:        svc,
			Account:        newAcct,
			FailedServices: failed,
			Err:            firstErr,
		}
	}
	return nil
}
