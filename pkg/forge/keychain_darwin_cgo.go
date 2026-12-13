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
	"fmt"
	"strings"
	"unsafe"
)

type darwinCgoKeychainBackend struct{}

func init() {
	setKeychainBackend(darwinCgoKeychainBackend{})
}

func (darwinCgoKeychainBackend) activeService() string {
	return KeychainNativeServiceName
}

func (darwinCgoKeychainBackend) legacyServices() []string {
	return LegacyKeychainServiceNames
}

func (darwinCgoKeychainBackend) get(service, account string) (string, error) {
	secret, status, err := readKeychainFromService(service, account)
	if err != nil {
		if status == C.errSecItemNotFound {
			return "", errKeychainItemNotFound
		}
		return "", err
	}
	return secret, nil
}

func (darwinCgoKeychainBackend) upsert(service, account, cleanSecret string) error {
	cSvc := C.CString(service)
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
		return fmt.Errorf("Security.framework keychain save failed (service=%s OSStatus=%d)", service, int(status))
	}
	return nil
}

func (darwinCgoKeychainBackend) addExclusive(service, account, cleanSecret string) error {
	cSvc := C.CString(service)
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
		return errKeychainDuplicateItem
	}
	if status != C.errSecSuccess {
		return fmt.Errorf("Security.framework keychain exclusive add failed (service=%s OSStatus=%d)", service, int(status))
	}
	return nil
}

func (darwinCgoKeychainBackend) delete(service, account string) error {
	cSvc := C.CString(service)
	defer C.free(unsafe.Pointer(cSvc))
	cAcct := C.CString(account)
	defer C.free(unsafe.Pointer(cAcct))

	status := C.hexmossKeychainDelete(cSvc, cAcct)
	if status == C.errSecItemNotFound {
		return errKeychainItemNotFound
	}
	if status != C.errSecSuccess {
		return fmt.Errorf("Security.framework keychain delete failed (service=%s OSStatus=%d)", service, int(status))
	}
	return nil
}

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
