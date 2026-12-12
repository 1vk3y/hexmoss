//go:build !darwin

package forge

import "fmt"

// SaveKeychainSecret is only supported on macOS.
func SaveKeychainSecret(provider, secret string) error {
	return fmt.Errorf("macOS Keychain is only supported on darwin")
}

// ReadKeychainSecret is only supported on macOS.
func ReadKeychainSecret(provider string) (string, error) {
	return "", fmt.Errorf("macOS Keychain is only supported on darwin")
}

// MigrateKeychainSecret is only supported on macOS.
func MigrateKeychainSecret(oldAccount, newAccount string) error {
	return fmt.Errorf("macOS Keychain is only supported on darwin")
}
