//go:build !darwin

package forge

// Non-darwin platforms leave keychainImpl nil so SaveKeychainSecret,
// ReadKeychainSecret, and MigrateKeychainSecret return an explicit unsupported error.
