//go:build darwin && !cgo

package forge

import (
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
)

// SaveKeychainSecret stores an API key in the macOS login Keychain via
// `/usr/bin/security -i` stdin when built without CGo. Production macOS
// releases are built with CGo enabled to bind ACLs directly via Security.framework.
func SaveKeychainSecret(provider, secret string) error {
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return err
	}
	cleanSecret := strings.TrimSpace(secret)
	if cleanSecret == "" {
		return fmt.Errorf("secret must not be empty")
	}
	hexSecret := hex.EncodeToString([]byte(cleanSecret))
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -X %s\n", KeychainServiceName, account, hexSecret))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain save failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// ReadKeychainSecret retrieves an API key from the macOS login Keychain when
// built without CGo.
func ReadKeychainSecret(provider string) (string, error) {
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return "", err
	}
	cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", KeychainServiceName, "-a", account, "-w")
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// MigrateKeychainSecret migrates a legacy Keychain account to a new origin-bound
// account when built without CGo.
func MigrateKeychainSecret(oldAccount, newAccount string) error {
	oldAcct, err := normalizeKeychainAccount(oldAccount)
	if err != nil {
		return err
	}
	newAcct, err := normalizeKeychainAccount(newAccount)
	if err != nil {
		return err
	}
	if _, rerr := ReadKeychainSecret(newAcct); rerr == nil {
		return fmt.Errorf("target keychain entry %q already exists (refusing to overwrite; use --save-keychain to replace)", newAcct)
	}
	secret, err := ReadKeychainSecret(oldAcct)
	if err != nil {
		return fmt.Errorf("legacy keychain entry %q not found: %w", oldAcct, err)
	}
	if err := SaveKeychainSecret(newAcct, secret); err != nil {
		return err
	}
	if got, verr := ReadKeychainSecret(newAcct); verr != nil || got != secret {
		return fmt.Errorf("post-migration verification failed (old entry preserved)")
	}
	_ = exec.Command("/usr/bin/security", "delete-generic-password", "-s", KeychainServiceName, "-a", oldAcct).Run()
	return nil
}
