//go:build darwin && cgo

package forge

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static const char *kNyxoNativeDesc = "nyxo-native-v2";

// Atomically updates an existing Keychain entry via SecItemUpdate, or creates a
// new entry via SecItemAdd if none exists yet. NEVER deletes an existing secret
// prior to writing the replacement!
static OSStatus nyxoKeychainUpsert(const char *service, const char *account, const void *secret, size_t secretLen) {
	CFStringRef cfService = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
	CFStringRef cfAccount = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
	CFStringRef cfLabel   = CFStringCreateWithCString(kCFAllocatorDefault, "Nyxo Forge API Key", kCFStringEncodingUTF8);
	CFStringRef cfDesc    = CFStringCreateWithCString(kCFAllocatorDefault, kNyxoNativeDesc, kCFStringEncodingUTF8);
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

static OSStatus nyxoKeychainDelete(const char *service, const char *account) {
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

static OSStatus nyxoKeychainGet(const char *service, const char *account, char **outBuf, size_t *outLen) {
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

static void nyxoSecureZeroAndFree(char *buf, size_t len) {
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
	status := C.nyxoKeychainGet(cSvc, cAcct, &outBuf, &outLen)
	if outBuf != nil {
		defer C.nyxoSecureZeroAndFree(outBuf, outLen)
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

	status := C.nyxoKeychainUpsert(cSvc, cAcct, unsafe.Pointer(&raw[0]), C.size_t(len(raw)))
	if status != C.errSecSuccess {
		return fmt.Errorf("Security.framework keychain save failed (OSStatus %d)", int(status))
	}

	// Read back and verify the newly written native entry BEFORE allowing any
	// legacy item cleanup so an interrupted write can never cause secret loss.
	verified, _, verr := readKeychainFromService(KeychainNativeServiceName, account)
	if verr != nil || subtle.ConstantTimeCompare([]byte(verified), []byte(cleanSecret)) != 1 {
		return fmt.Errorf("Security.framework keychain post-write verification failed: %v", verr)
	}
	return nil
}

func deleteKeychainFromService(service, account string) error {
	cSvc := C.CString(service)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))

	status := C.nyxoKeychainDelete(cSvc, cAcct)
	if status != C.errSecSuccess && status != C.errSecItemNotFound {
		return fmt.Errorf("Security.framework keychain delete failed (service=%s OSStatus=%d)", service, int(status))
	}
	return nil
}

// SaveKeychainSecret atomically updates (SecItemUpdate) or creates (SecItemAdd)
// an API key under KeychainNativeServiceName so the Keychain ACL is bound to
// this signed Nyxo binary. Legacy /usr/bin/security entries under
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
	// Best-effort cleanup of superseded legacy entry only after verified write.
	_ = deleteKeychainFromService(KeychainServiceName, account)
	return nil
}

// ReadKeychainSecret retrieves an API key from KeychainNativeServiceName.
// If only a legacy /usr/bin/security entry exists under KeychainServiceName,
// it performs crash-safe copy-verify-delete migration: write & verify the new
// native entry first, report any failure while preserving the legacy entry,
// and delete the legacy entry only after the native copy is verified.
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

	// Fallback to legacy service name for transparent crash-safe migration.
	legacySecret, _, lerr := readKeychainFromService(KeychainServiceName, account)
	if lerr != nil {
		return "", lerr
	}
	if merr := upsertAndVerifyNativeKeychain(account, legacySecret); merr != nil {
		return "", fmt.Errorf("keychain ACL migration failed (legacy secret preserved): %w", merr)
	}
	if derr := deleteKeychainFromService(KeychainServiceName, account); derr != nil {
		return "", fmt.Errorf("keychain legacy cleanup failed after migration: %w", derr)
	}
	return legacySecret, nil
}
