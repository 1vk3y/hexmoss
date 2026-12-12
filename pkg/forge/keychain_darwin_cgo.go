//go:build darwin && cgo

package forge

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static const char *kHexmossNativeDesc = "hexmoss-native-v2";

// Exclusive insert via SecItemAdd ONLY (returns errSecDuplicateItem if an item
// already exists so concurrent migration NEVER overwrites a freshly saved key).
static OSStatus hexmossKeychainAddExclusive(const char *service, const char *account, const void *secret, size_t secretLen) {
	CFStringRef cfService = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
	CFStringRef cfAccount = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
	CFStringRef cfLabel   = CFStringCreateWithCString(kCFAllocatorDefault, "Hexmoss Forge API Key", kCFStringEncodingUTF8);
	CFStringRef cfDesc    = CFStringCreateWithCString(kCFAllocatorDefault, kHexmossNativeDesc, kCFStringEncodingUTF8);
	CFDataRef   cfSecret  = CFDataCreate(kCFAllocatorDefault, (const UInt8 *)secret, (CFIndex)secretLen);

	if (!cfService || !cfAccount || !cfLabel || !cfDesc || !cfSecret) {
		if (cfService) CFRelease(cfService);
		if (cfAccount) CFRelease(cfAccount);
		if (cfLabel)   CFRelease(cfLabel);
		if (cfDesc)    CFRelease(cfDesc);
		if (cfSecret)  CFRelease(cfSecret);
		return errSecAllocate;
	}

	const void *addKeys[6] = {
		kSecClass, kSecAttrService, kSecAttrAccount,
		kSecAttrLabel, kSecAttrDescription, kSecValueData
	};
	const void *addVals[6] = {
		kSecClassGenericPassword, cfService, cfAccount,
		cfLabel, cfDesc, cfSecret
	};
	CFDictionaryRef addQuery = CFDictionaryCreate(
		kCFAllocatorDefault, addKeys, addVals, 6,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	OSStatus status = errSecAllocate;
	if (addQuery) {
		status = SecItemAdd(addQuery, NULL);
		CFRelease(addQuery);
	}

	CFRelease(cfService);
	CFRelease(cfAccount);
	CFRelease(cfLabel);
	CFRelease(cfDesc);
	CFRelease(cfSecret);
	return status;
}

// Atomically updates an existing Keychain entry via SecItemUpdate, or creates a
// new entry via SecItemAdd if none exists yet. NEVER deletes an existing secret
// prior to writing the replacement!
static OSStatus hexmossKeychainUpsert(const char *service, const char *account, const void *secret, size_t secretLen) {
	CFStringRef cfService = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
	CFStringRef cfAccount = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
	CFStringRef cfLabel   = CFStringCreateWithCString(kCFAllocatorDefault, "Hexmoss Forge API Key", kCFStringEncodingUTF8);
	CFStringRef cfDesc    = CFStringCreateWithCString(kCFAllocatorDefault, kHexmossNativeDesc, kCFStringEncodingUTF8);
	CFDataRef   cfSecret  = CFDataCreate(kCFAllocatorDefault, (const UInt8 *)secret, (CFIndex)secretLen);

	if (!cfService || !cfAccount || !cfLabel || !cfDesc || !cfSecret) {
		if (cfService) CFRelease(cfService);
		if (cfAccount) CFRelease(cfAccount);
		if (cfLabel)   CFRelease(cfLabel);
		if (cfDesc)    CFRelease(cfDesc);
		if (cfSecret)  CFRelease(cfSecret);
		return errSecAllocate;
	}

	const void *matchKeys[3] = { kSecClass, kSecAttrService, kSecAttrAccount };
	const void *matchVals[3] = { kSecClassGenericPassword, cfService, cfAccount };
	CFDictionaryRef matchQuery = CFDictionaryCreate(
		kCFAllocatorDefault, matchKeys, matchVals, 3,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);

	const void *updKeys[3] = { kSecAttrLabel, kSecAttrDescription, kSecValueData };
	const void *updVals[3] = { cfLabel, cfDesc, cfSecret };
	CFDictionaryRef updAttrs = CFDictionaryCreate(
		kCFAllocatorDefault, updKeys, updVals, 3,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);

	OSStatus status = errSecAllocate;
	if (matchQuery && updAttrs) {
		status = SecItemUpdate(matchQuery, updAttrs);
		if (status == errSecItemNotFound) {
			const void *addKeys[6] = {
				kSecClass, kSecAttrService, kSecAttrAccount,
				kSecAttrLabel, kSecAttrDescription, kSecValueData
			};
			const void *addVals[6] = {
				kSecClassGenericPassword, cfService, cfAccount,
				cfLabel, cfDesc, cfSecret
			};
			CFDictionaryRef addQuery = CFDictionaryCreate(
				kCFAllocatorDefault, addKeys, addVals, 6,
				&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
			);
			if (addQuery) {
				status = SecItemAdd(addQuery, NULL);
				CFRelease(addQuery);
			}
		}
	}

	if (matchQuery) CFRelease(matchQuery);
	if (updAttrs)   CFRelease(updAttrs);
	CFRelease(cfService);
	CFRelease(cfAccount);
	CFRelease(cfLabel);
	CFRelease(cfDesc);
	CFRelease(cfSecret);
	return status;
}

static OSStatus hexmossKeychainDelete(const char *service, const char *account) {
	CFStringRef cfService = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
	CFStringRef cfAccount = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
	if (!cfService || !cfAccount) {
		if (cfService) CFRelease(cfService);
		if (cfAccount) CFRelease(cfAccount);
		return errSecAllocate;
	}
	const void *delKeys[3] = { kSecClass, kSecAttrService, kSecAttrAccount };
	const void *delVals[3] = { kSecClassGenericPassword, cfService, cfAccount };
	CFDictionaryRef delQuery = CFDictionaryCreate(
		kCFAllocatorDefault, delKeys, delVals, 3,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	OSStatus status = errSecAllocate;
	if (delQuery) {
		status = SecItemDelete(delQuery);
		CFRelease(delQuery);
	}
	CFRelease(cfService);
	CFRelease(cfAccount);
	return status;
}

static OSStatus hexmossKeychainGet(const char *service, const char *account, char **outBuf, size_t *outLen) {
	*outBuf = NULL;
	*outLen = 0;

	CFStringRef cfService = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
	CFStringRef cfAccount = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
	if (!cfService || !cfAccount) {
		if (cfService) CFRelease(cfService);
		if (cfAccount) CFRelease(cfAccount);
		return errSecAllocate;
	}

	const void *keys[5] = {
		kSecClass, kSecAttrService, kSecAttrAccount,
		kSecReturnData, kSecMatchLimit
	};
	const void *vals[5] = {
		kSecClassGenericPassword, cfService, cfAccount,
		kCFBooleanTrue, kSecMatchLimitOne
	};
	CFDictionaryRef query = CFDictionaryCreate(
		kCFAllocatorDefault, keys, vals, 5,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	CFTypeRef result = NULL;
	OSStatus status = errSecAllocate;
	if (query) {
		status = SecItemCopyMatching(query, &result);
		CFRelease(query);
	}

	if (status == errSecSuccess && result != NULL && CFGetTypeID(result) == CFDataGetTypeID()) {
		CFDataRef dataRef = (CFDataRef)result;
		CFIndex len = CFDataGetLength(dataRef);
		if (len > 0) {
			char *buf = (char *)malloc((size_t)len);
			if (buf) {
				memcpy(buf, CFDataGetBytePtr(dataRef), (size_t)len);
				*outBuf = buf;
				*outLen = (size_t)len;
			} else {
				status = errSecAllocate;
			}
		} else {
			status = errSecItemNotFound;
		}
	}

	if (result) CFRelease(result);
	CFRelease(cfService);
	CFRelease(cfAccount);
	return status;
}

static void hexmossSecureZeroAndFree(char *buf, size_t len) {
	if (!buf) return;
	volatile char *p = (volatile char *)buf;
	for (size_t i = 0; i < len; i++) {
		p[i] = 0;
	}
	free(buf);
}
*/
import "C"

import (
	"crypto/subtle"
	"fmt"
	"strings"
	"unsafe"
)

func readKeychainFromService(service, account string) (string, C.OSStatus, error) {
	cSvc := C.CString(service)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))

	var outBuf *C.char
	var outLen C.size_t
	status := C.hexmossKeychainGet(cSvc, cAcct, &outBuf, &outLen)
	if outBuf != nil {
		defer C.hexmossSecureZeroAndFree(outBuf, outLen)
	}
	if status != C.errSecSuccess {
		return "", status, fmt.Errorf("Security.framework keychain read failed (service=%s OSStatus=%d)", service, int(status))
	}
	secret := strings.TrimSpace(C.GoStringN(outBuf, C.int(outLen)))
	if secret == "" {
		return "", C.errSecItemNotFound, fmt.Errorf("keychain entry is empty")
	}
	return secret, C.errSecSuccess, nil
}

func upsertAndVerifyNativeKeychain(account, cleanSecret string) error {
	cSvc := C.CString(KeychainNativeServiceName)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))
	raw := []byte(cleanSecret)
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()

	status := C.hexmossKeychainUpsert(cSvc, cAcct, unsafe.Pointer(&raw[0]), C.size_t(len(raw)))
	if status != C.errSecSuccess {
		return fmt.Errorf("Security.framework keychain save failed (OSStatus %d)", int(status))
	}

	verified, _, verr := readKeychainFromService(KeychainNativeServiceName, account)
	if verr != nil || subtle.ConstantTimeCompare([]byte(verified), []byte(cleanSecret)) != 1 {
		return fmt.Errorf("Security.framework keychain post-write verification failed: %v", verr)
	}
	return nil
}

// addExclusiveAndVerifyNativeKeychain creates a brand-new native entry via
// SecItemAdd ONLY. If a concurrent writer already created target account, it
// returns (duplicate=true, nil) without overwriting the newer secret!
func addExclusiveAndVerifyNativeKeychain(account, cleanSecret string) (duplicate bool, err error) {
	cSvc := C.CString(KeychainNativeServiceName)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))
	raw := []byte(cleanSecret)
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()

	status := C.hexmossKeychainAddExclusive(cSvc, cAcct, unsafe.Pointer(&raw[0]), C.size_t(len(raw)))
	if status == C.errSecDuplicateItem {
		return true, nil
	}
	if status != C.errSecSuccess {
		return false, fmt.Errorf("Security.framework keychain exclusive add failed (OSStatus %d)", int(status))
	}
	verified, _, verr := readKeychainFromService(KeychainNativeServiceName, account)
	if verr != nil || subtle.ConstantTimeCompare([]byte(verified), []byte(cleanSecret)) != 1 {
		return false, fmt.Errorf("Security.framework keychain post-migration verification failed: %v", verr)
	}
	return false, nil
}

func deleteKeychainFromService(service, account string) error {
	cSvc := C.CString(service)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))

	status := C.hexmossKeychainDelete(cSvc, cAcct)
	if status != C.errSecSuccess && status != C.errSecItemNotFound {
		return fmt.Errorf("Security.framework keychain delete failed (service=%s OSStatus=%d)", service, int(status))
	}
	return nil
}

// SaveKeychainSecret atomically updates (SecItemUpdate) or creates (SecItemAdd)
// an API key under KeychainNativeServiceName so the Keychain ACL is bound to
// this signed Hexmoss binary. Legacy /usr/bin/security entries under
// KeychainServiceName are removed ONLY after the native entry is verified.
func SaveKeychainSecret(provider, secret string) error {
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return err
	}
	cleanSecret := strings.TrimSpace(secret)
	if cleanSecret == "" {
		return fmt.Errorf("secret must not be empty")
	}
	if err := upsertAndVerifyNativeKeychain(account, cleanSecret); err != nil {
		return err
	}
	for _, legacySvc := range LegacyKeychainServiceNames {
		_ = deleteKeychainFromService(legacySvc, account)
	}
	return nil
}

// ReadKeychainSecret retrieves an API key from KeychainNativeServiceName.
// If only a legacy entry exists under LegacyKeychainServiceNames (including
// pre-rebrand Nyxo Keychain services), it performs crash-safe, non-overwriting
// migration: exclusive SecItemAdd + read-back verification first (if a
// concurrent writer already created the native entry, returns that newer secret
// untouched!), and deletes the legacy entry ONLY after the native copy is verified.
func ReadKeychainSecret(provider string) (string, error) {
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return "", err
	}
	secret, status, rerr := readKeychainFromService(KeychainNativeServiceName, account)
	if rerr == nil {
		return secret, nil
	}
	if status != C.errSecItemNotFound {
		return "", rerr
	}

	var legacySvc, legacySecret string
	var lerr error
	for _, svc := range LegacyKeychainServiceNames {
		var lstatus C.OSStatus
		legacySecret, lstatus, lerr = readKeychainFromService(svc, account)
		if lerr == nil {
			legacySvc = svc
			break
		}
		if lstatus != C.errSecItemNotFound {
			return "", lerr
		}
	}
	if legacySvc == "" {
		return "", lerr
	}
	dup, merr := addExclusiveAndVerifyNativeKeychain(account, legacySecret)
	if merr != nil {
		return "", fmt.Errorf("keychain ACL migration failed (legacy secret preserved): %w", merr)
	}
	if dup {
		// Another process concurrently wrote a newer native entry; return it without overwriting!
		newer, _, nerr := readKeychainFromService(KeychainNativeServiceName, account)
		if nerr != nil {
			return "", fmt.Errorf("concurrent keychain entry detected but unreadable: %w", nerr)
		}
		return newer, nil
	}
	if derr := deleteKeychainFromService(legacySvc, account); derr != nil {
		return "", fmt.Errorf("keychain legacy cleanup failed after migration: %w", derr)
	}
	return legacySecret, nil
}

// MigrateKeychainSecret explicitly migrates a user-confirmed legacy Keychain
// account (e.g. old hostname-based custom gateway key from pre-RFC-6454 builds)
// to newAccount under KeychainNativeServiceName without overwriting an existing
// target entry or deleting the source before post-write verification succeeds.
func MigrateKeychainSecret(oldAccount, newAccount string) error {
	oldAcct, err := normalizeKeychainAccount(oldAccount)
	if err != nil {
		return err
	}
	newAcct, err := normalizeKeychainAccount(newAccount)
	if err != nil {
		return err
	}
	if oldAcct == newAcct {
		_, rerr := ReadKeychainSecret(newAcct)
		return rerr
	}

	srcService := KeychainNativeServiceName
	secret, status, rerr := readKeychainFromService(KeychainNativeServiceName, oldAcct)
	if rerr != nil {
		if status != C.errSecItemNotFound {
			return rerr
		}
		found := false
		for _, svc := range LegacyKeychainServiceNames {
			var lstatus C.OSStatus
			secret, lstatus, rerr = readKeychainFromService(svc, oldAcct)
			if rerr == nil {
				srcService = svc
				found = true
				break
			}
			if lstatus != C.errSecItemNotFound {
				return rerr
			}
		}
		if !found {
			return fmt.Errorf("legacy keychain entry %q not found: %w", oldAcct, rerr)
		}
	}

	dup, merr := addExclusiveAndVerifyNativeKeychain(newAcct, secret)
	if merr != nil {
		return fmt.Errorf("migrate %q -> %q failed (old entry preserved): %w", oldAcct, newAcct, merr)
	}
	if dup {
		return fmt.Errorf("target keychain entry %q already exists (refusing to overwrite; use --save-keychain to replace)", newAcct)
	}
	if derr := deleteKeychainFromService(srcService, oldAcct); derr != nil {
		return fmt.Errorf("migrated %q -> %q, but failed to delete legacy entry: %w", oldAcct, newAcct, derr)
	}
	return nil
}
