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

// KeychainConflictError indicates that multiple Keychain services hold distinct
// secrets for the same account (or a legacy secret differs from the already
// existing target entry). Conflicting entries are NEVER deleted or overwritten
// automatically so no credential can be silently lost.
type KeychainConflictError struct {
	Account  string
	Services []string
	Reason   string
}

func (e *KeychainConflictError) Error() string {
	return fmt.Sprintf("keychain credential conflict for %q across [%s] (%s); preserving all conflicting entries untouched — use --save-keychain to explicitly set the authoritative key",
		e.Account, strings.Join(e.Services, ", "), e.Reason)
}

type keychainBackend interface {
	activeService() string
	legacyServices() []string
	get(service, account string) (string, error)
	upsert(service, account, secret string) error
	addExclusive(service, account, secret string) error
	delete(service, account string) error
}

type keychainEntry struct {
	service string
	account string
	secret  string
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

func collectEntries(b keychainBackend, services []string, account string) ([]keychainEntry, error) {
	seen := make(map[string]bool, len(services))
	var out []keychainEntry
	for _, svc := range services {
		if svc == "" || seen[svc] {
			continue
		}
		seen[svc] = true
		val, err := b.get(svc, account)
		if err == nil {
			out = append(out, keychainEntry{service: svc, account: account, secret: val})
			continue
		}
		if !errors.Is(err, errKeychainItemNotFound) {
			return nil, err
		}
	}
	return out, nil
}

func collectLegacyServices(b keychainBackend) []string {
	active := b.activeService()
	var out []string
	seen := make(map[string]bool)
	for _, svc := range b.legacyServices() {
		if svc == "" || svc == active || seen[svc] {
			continue
		}
		seen[svc] = true
		out = append(out, svc)
	}
	return out
}

func allEntriesSameSecret(entries []keychainEntry) bool {
	if len(entries) <= 1 {
		return true
	}
	ref := []byte(entries[0].secret)
	for _, e := range entries[1:] {
		if subtle.ConstantTimeCompare(ref, []byte(e.secret)) != 1 {
			return false
		}
	}
	return true
}

func serviceNamesOf(entries []keychainEntry) []string {
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.service)
	}
	return out
}

func cleanupLegacyServicesForce(b keychainBackend, services []string, account string) error {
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

// cleanupMatchingEntries verifies ALL entries match verifiedSecret BEFORE
// deleting any entry. If ANY entry holds a distinct secret, ZERO entries are
// deleted and *KeychainConflictError is returned; if deleting any matching
// entry fails, *KeychainPartialCleanupError is returned.
func cleanupMatchingEntries(b keychainBackend, targetAccount, verifiedSecret string, entries []keychainEntry) error {
	var conflicting []string
	for _, e := range entries {
		if subtle.ConstantTimeCompare([]byte(e.secret), []byte(verifiedSecret)) != 1 {
			conflicting = append(conflicting, e.service+"/"+e.account)
		}
	}
	if len(conflicting) > 0 {
		return &KeychainConflictError{
			Account:  targetAccount,
			Services: conflicting,
			Reason:   "legacy keychain entries contain a different secret from the active target entry",
		}
	}
	var failed []string
	var firstErr error
	for _, e := range entries {
		if err := b.delete(e.service, e.account); err != nil && !errors.Is(err, errKeychainItemNotFound) {
			failed = append(failed, e.service)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	if len(failed) > 0 {
		return &KeychainPartialCleanupError{
			Service:        b.activeService(),
			Account:        targetAccount,
			FailedServices: failed,
			Err:            firstErr,
		}
	}
	return nil
}

// SaveKeychainSecret atomically updates or creates an API key under
// ActiveKeychainServiceName(), verifies read-back, and removes legacy service
// entries for the same account (since the user explicitly supplied the new
// authoritative secret). If any legacy cleanup fails, returns a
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
	return cleanupLegacyServicesForce(b, collectLegacyServices(b), account)
}

// ReadKeychainSecret retrieves an API key from ActiveKeychainServiceName().
// If only legacy entries exist under legacy services (including pre-rebrand
// Nyxo Keychain services), it verifies all legacy copies agree before migrating:
// if two legacy services contain DIFFERENT secrets, returns *KeychainConflictError
// without deleting or overwriting anything. Otherwise performs exclusive add +
// read-back verification first, then deletes ONLY matching legacy entries.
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

	legacyEntries, lerr := collectEntries(b, collectLegacyServices(b), account)
	if lerr != nil {
		return "", lerr
	}
	if len(legacyEntries) == 0 {
		return "", errKeychainItemNotFound
	}
	if !allEntriesSameSecret(legacyEntries) {
		return "", &KeychainConflictError{
			Account:  account,
			Services: serviceNamesOf(legacyEntries),
			Reason:   "multiple legacy keychain services contain distinct secrets",
		}
	}

	legacySecret := legacyEntries[0].secret
	dup, merr := addExclusiveAndVerifyKeychain(b, account, legacySecret)
	if merr != nil {
		return "", fmt.Errorf("keychain ACL migration failed (legacy secret preserved): %w", merr)
	}
	if dup {
		// Another process concurrently wrote a newer native entry; return it without deleting legacy entries.
		newer, nerr := b.get(svc, account)
		if nerr != nil {
			return "", fmt.Errorf("concurrent keychain entry detected but unreadable: %w", nerr)
		}
		return newer, nil
	}
	if cerr := cleanupMatchingEntries(b, account, legacySecret, legacyEntries); cerr != nil {
		return "", cerr
	}
	return legacySecret, nil
}

func migrateSameAccountLegacy(b keychainBackend, acct string) error {
	svc := b.activeService()
	legacyServices := collectLegacyServices(b)

	existing, gerr := b.get(svc, acct)
	if gerr != nil && !errors.Is(gerr, errKeychainItemNotFound) {
		return gerr
	}
	legacyEntries, lerr := collectEntries(b, legacyServices, acct)
	if lerr != nil {
		return lerr
	}
	if gerr == nil {
		// Target already exists in active service: clean up ONLY legacy entries matching it;
		// preserve any distinct legacy secret as a conflict!
		return cleanupMatchingEntries(b, acct, existing, legacyEntries)
	}
	if len(legacyEntries) == 0 {
		return fmt.Errorf("legacy keychain entry %q not found: %w", acct, errKeychainItemNotFound)
	}
	if !allEntriesSameSecret(legacyEntries) {
		return &KeychainConflictError{
			Account:  acct,
			Services: serviceNamesOf(legacyEntries),
			Reason:   "multiple legacy keychain services contain distinct secrets",
		}
	}
	secret := legacyEntries[0].secret
	dup, merr := addExclusiveAndVerifyKeychain(b, acct, secret)
	if merr != nil {
		return fmt.Errorf("migrate %q failed (legacy entries preserved): %w", acct, merr)
	}
	if dup {
		newer, nerr := b.get(svc, acct)
		if nerr != nil {
			return fmt.Errorf("target keychain entry %q exists concurrently but unreadable: %w", acct, nerr)
		}
		return cleanupMatchingEntries(b, acct, newer, legacyEntries)
	}
	return cleanupMatchingEntries(b, acct, secret, legacyEntries)
}

// MigrateKeychainSecret explicitly migrates a user-confirmed legacy Keychain
// account (e.g. old hostname-based custom gateway key or same-account legacy
// service cleanup) to newAccount under ActiveKeychainServiceName().
//
// Atomic-on-conflict guarantees:
//   - PHASE 1 (read-only): collects ALL relevant entries across active(newAcct),
//     oldAcct (active + legacy services), and newAcct (legacy services). Any
//     non-NotFound read error is returned immediately (never masked as NotFound).
//   - If ANY two collected entries across all accounts/services hold distinct
//     secrets, returns *KeychainConflictError IMMEDIATELY with ZERO writes and
//     ZERO deletes (preserving the entire Keychain snapshot untouched!).
//   - PHASE 2: writes & verifies active(newAcct) only if absent.
//   - PHASE 3: deletes legacy entries only after all sources are confirmed
//     identical to the verified active target.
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
	if oldAcct == newAcct {
		return migrateSameAccountLegacy(b, newAcct)
	}

	svc := b.activeService()
	legacyServices := collectLegacyServices(b)
	allServices := append([]string{svc}, legacyServices...)

	// PHASE 1: Read-only pre-flight across ALL related accounts & services.
	existingActive, gerr := b.get(svc, newAcct)
	if gerr != nil && !errors.Is(gerr, errKeychainItemNotFound) {
		return gerr
	}
	hasActive := (gerr == nil)

	oldEntries, oerr := collectEntries(b, allServices, oldAcct)
	if oerr != nil {
		return oerr
	}
	newLegacyEntries, nlerr := collectEntries(b, legacyServices, newAcct)
	if nlerr != nil {
		return nlerr
	}

	allLegacy := make([]keychainEntry, 0, len(oldEntries)+len(newLegacyEntries))
	allLegacy = append(allLegacy, oldEntries...)
	allLegacy = append(allLegacy, newLegacyEntries...)

	if !hasActive && len(allLegacy) == 0 {
		return fmt.Errorf("legacy keychain entry %q not found: %w", oldAcct, errKeychainItemNotFound)
	}

	allCheck := make([]keychainEntry, 0, len(allLegacy)+1)
	if hasActive {
		allCheck = append(allCheck, keychainEntry{service: svc, account: newAcct, secret: existingActive})
	}
	allCheck = append(allCheck, allLegacy...)

	if !allEntriesSameSecret(allCheck) {
		descs := make([]string, 0, len(allCheck))
		for _, e := range allCheck {
			descs = append(descs, e.service+"/"+e.account)
		}
		return &KeychainConflictError{
			Account:  newAcct,
			Services: descs,
			Reason:   fmt.Sprintf("conflicting secrets detected across related accounts (%q and %q)", oldAcct, newAcct),
		}
	}

	if len(allLegacy) == 0 {
		return nil
	}

	// PHASE 2: Write & verify active target (only when not already present).
	secret := allLegacy[0].secret
	if !hasActive {
		dup, merr := addExclusiveAndVerifyKeychain(b, newAcct, secret)
		if merr != nil {
			return fmt.Errorf("migrate %q -> %q failed (old entries preserved): %w", oldAcct, newAcct, merr)
		}
		if dup {
			newer, nerr := b.get(svc, newAcct)
			if nerr != nil {
				return fmt.Errorf("target keychain entry %q exists concurrently but unreadable: %w", newAcct, nerr)
			}
			if subtle.ConstantTimeCompare([]byte(newer), []byte(secret)) != 1 {
				return &KeychainConflictError{
					Account:  newAcct,
					Services: append([]string{svc + "/" + newAcct}, serviceNamesOf(allLegacy)...),
					Reason:   "concurrent target keychain entry holds a different secret",
				}
			}
		}
	}

	// PHASE 3: Delete verified-identical legacy entries.
	return cleanupMatchingEntries(b, newAcct, secret, allLegacy)
}
