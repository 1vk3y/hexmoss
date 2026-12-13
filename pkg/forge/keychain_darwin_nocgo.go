//go:build darwin && !cgo

package forge

import (
	"encoding/hex"
	"fmt"
	"os/exec"
	"strings"
)

type darwinNoCgoKeychainBackend struct{}

func init() {
	setKeychainBackend(darwinNoCgoKeychainBackend{})
}

func (darwinNoCgoKeychainBackend) activeService() string {
	return KeychainServiceName
}

func (darwinNoCgoKeychainBackend) legacyServices() []string {
	return []string{"dev.nyxo.forge.apikey.v2", "dev.nyxo.forge.apikey"}
}

func (darwinNoCgoKeychainBackend) get(service, account string) (string, error) {
	cmd := exec.Command("/usr/bin/security", "find-generic-password", "-s", service, "-a", account, "-w")
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := string(out)
		if strings.Contains(msg, "could not be found") || strings.Contains(msg, "SecKeychainSearchCopyNext") {
			return "", errKeychainItemNotFound
		}
		return "", fmt.Errorf("keychain read failed (service=%s): %w (%s)", service, err, strings.TrimSpace(msg))
	}
	v := strings.TrimSpace(string(out))
	if v == "" {
		return "", errKeychainItemNotFound
	}
	return v, nil
}

func (darwinNoCgoKeychainBackend) upsert(service, account, cleanSecret string) error {
	hexSecret := hex.EncodeToString([]byte(cleanSecret))
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -U -s %s -a %s -X %s\n", service, account, hexSecret))
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("keychain save failed (service=%s): %w (%s)", service, err, strings.TrimSpace(string(out)))
	}
	return nil
}

func (b darwinNoCgoKeychainBackend) addExclusive(service, account, cleanSecret string) error {
	hexSecret := hex.EncodeToString([]byte(cleanSecret))
	cmd := exec.Command("/usr/bin/security", "-i")
	cmd.Stdin = strings.NewReader(fmt.Sprintf("add-generic-password -s %s -a %s -X %s\n", service, account, hexSecret))
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := string(out)
		if strings.Contains(msg, "already exists") {
			return errKeychainDuplicateItem
		}
		return fmt.Errorf("keychain exclusive add failed (service=%s): %w (%s)", service, err, strings.TrimSpace(msg))
	}
	return nil
}

func (darwinNoCgoKeychainBackend) delete(service, account string) error {
	cmd := exec.Command("/usr/bin/security", "delete-generic-password", "-s", service, "-a", account)
	if out, err := cmd.CombinedOutput(); err != nil {
		msg := string(out)
		if strings.Contains(msg, "could not be found") {
			return errKeychainItemNotFound
		}
		return fmt.Errorf("keychain delete failed (service=%s): %w (%s)", service, err, strings.TrimSpace(msg))
	}
	return nil
}
