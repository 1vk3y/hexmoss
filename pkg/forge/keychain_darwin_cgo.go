//go:build darwin && cgo

package forge

/*
#cgo LDFLAGS: -framework Security -framework CoreFoundation
#include <CoreFoundation/CoreFoundation.h>
#include <Security/Security.h>
#include <stdlib.h>
#include <string.h>

static const char *kNyxoNativeDesc = "nyxo-native-v1";

static OSStatus nyxoKeychainSet(const char *service, const char *account, const void *secret, size_t secretLen) {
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

	// Delete any existing entry (including legacy /usr/bin/security-created items
	// with broader default ACLs) before adding a fresh Security.framework item
	// whose ACL is bound to this signed Nyxo binary.
	const void *delKeys[3] = { kSecClass, kSecAttrService, kSecAttrAccount };
	const void *delVals[3] = { kSecClassGenericPassword, cfService, cfAccount };
	CFDictionaryRef delQuery = CFDictionaryCreate(
		kCFAllocatorDefault, delKeys, delVals, 3,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	if (delQuery) {
		SecItemDelete(delQuery);
		CFRelease(delQuery);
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

static OSStatus nyxoKeychainGet(const char *service, const char *account, char **outBuf, size_t *outLen, int *outNeedsMigration) {
	*outBuf = NULL;
	*outLen = 0;
	*outNeedsMigration = 0;

	CFStringRef cfService = CFStringCreateWithCString(kCFAllocatorDefault, service, kCFStringEncodingUTF8);
	CFStringRef cfAccount = CFStringCreateWithCString(kCFAllocatorDefault, account, kCFStringEncodingUTF8);
	if (!cfService || !cfAccount) {
		if (cfService) CFRelease(cfService);
		if (cfAccount) CFRelease(cfAccount);
		return errSecAllocate;
	}

	const void *keys[6] = {
		kSecClass, kSecAttrService, kSecAttrAccount,
		kSecReturnData, kSecReturnAttributes, kSecMatchLimit
	};
	const void *vals[6] = {
		kSecClassGenericPassword, cfService, cfAccount,
		kCFBooleanTrue, kCFBooleanTrue, kSecMatchLimitOne
	};
	CFDictionaryRef query = CFDictionaryCreate(
		kCFAllocatorDefault, keys, vals, 6,
		&kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks
	);
	CFTypeRef result = NULL;
	OSStatus status = errSecAllocate;
	if (query) {
		status = SecItemCopyMatching(query, &result);
		CFRelease(query);
	}

	if (status == errSecSuccess && result != NULL && CFGetTypeID(result) == CFDictionaryGetTypeID()) {
		CFDictionaryRef dict = (CFDictionaryRef)result;
		CFDataRef dataRef = (CFDataRef)CFDictionaryGetValue(dict, kSecValueData);
		if (dataRef != NULL && CFGetTypeID(dataRef) == CFDataGetTypeID()) {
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
			}
		} else {
			status = errSecItemNotFound;
		}

		// Detect legacy /usr/bin/security-created entries so we can transparently
		// migrate them to a signed Nyxo Security.framework ACL on first read.
		CFStringRef descRef = (CFStringRef)CFDictionaryGetValue(dict, kSecAttrDescription);
		CFStringRef expectedDesc = CFStringCreateWithCString(kCFAllocatorDefault, kNyxoNativeDesc, kCFStringEncodingUTF8);
		if (expectedDesc) {
			if (descRef == NULL || CFGetTypeID(descRef) != CFStringGetTypeID() || !CFEqual(descRef, expectedDesc)) {
				*outNeedsMigration = 1;
			}
			CFRelease(expectedDesc);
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
	"fmt"
	"strings"
	"unsafe"
)

// SaveKeychainSecret stores an API key directly via Apple's Security.framework
// so the login Keychain ACL is bound to this signed Nyxo process (never to
// generic /usr/bin/security), and secrets never appear in argv or subprocesses.
func SaveKeychainSecret(provider, secret string) error {
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return err
	}
	cleanSecret := strings.TrimSpace(secret)
	if cleanSecret == "" {
		return fmt.Errorf("secret must not be empty")
	}
	cSvc := C.CString(KeychainServiceName)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))
	raw := []byte(cleanSecret)
	defer func() {
		for i := range raw {
			raw[i] = 0
		}
	}()

	status := C.nyxoKeychainSet(cSvc, cAcct, unsafe.Pointer(&raw[0]), C.size_t(len(raw)))
	if status != C.errSecSuccess {
		return fmt.Errorf("Security.framework keychain save failed (OSStatus %d)", int(status))
	}
	return nil
}

// ReadKeychainSecret retrieves an API key directly via Apple's Security.framework
// and transparently migrates legacy /usr/bin/security-created entries so their
// ACL is narrowed to the signed Nyxo executable.
func ReadKeychainSecret(provider string) (string, error) {
	account, err := normalizeKeychainAccount(provider)
	if err != nil {
		return "", err
	}
	cSvc := C.CString(KeychainServiceName)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))

	var outBuf *C.char
	var outLen C.size_t
	var needsMigration C.int
	status := C.nyxoKeychainGet(cSvc, cAcct, &outBuf, &outLen, &needsMigration)
	if outBuf != nil {
		defer C.nyxoSecureZeroAndFree(outBuf, outLen)
	}
	if status != C.errSecSuccess {
		return "", fmt.Errorf("Security.framework keychain read failed (OSStatus %d)", int(status))
	}
	secret := strings.TrimSpace(C.GoStringN(outBuf, C.int(outLen)))
	if secret == "" {
		return "", fmt.Errorf("keychain entry is empty")
	}
	if needsMigration != 0 {
		_ = SaveKeychainSecret(account, secret)
	}
	return secret, nil
}
