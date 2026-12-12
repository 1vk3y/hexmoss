import Carbon.HIToolbox
import Foundation

/// Registers a zero-permission macOS global hotkey (Control+Option+H) using Carbon
/// EventHotKey so the user can summon the Hexmoss menu at the cursor from anywhere,
/// even when click-through is enabled or the creature is hidden.
@MainActor
final class GlobalHotKeyManager {
    static let shared = GlobalHotKeyManager()

    private var hotKeyRef: EventHotKeyRef?
    private var handlerRef: EventHandlerRef?
    private var onTrigger: (() -> Void)?

    private init() {}

    func registerControlOptionH(handler: @escaping @MainActor () -> Void) {
        unregister()
        self.onTrigger = handler

        var eventType = EventTypeSpec(
            eventClass: OSType(kEventClassKeyboard),
            eventKind: UInt32(kEventHotKeyPressed)
        )

        let status = InstallEventHandler(
            GetApplicationEventTarget(),
            globalHotKeyEventHandler,
            1,
            &eventType,
            nil,
            &handlerRef
        )
        guard status == noErr else { return }

        // Signature 'HXMS' (0x48584D53), id 1, key 'H' (kVK_ANSI_H = 0x04), Ctrl+Opt
        let hotKeyID = EventHotKeyID(signature: OSType(0x48584D53), id: 1)
        let modifiers = UInt32(controlKey | optionKey)
        RegisterEventHotKey(
            UInt32(kVK_ANSI_H),
            modifiers,
            hotKeyID,
            GetApplicationEventTarget(),
            0,
            &hotKeyRef
        )
    }

    func unregister() {
        if let hk = hotKeyRef {
            UnregisterEventHotKey(hk)
            hotKeyRef = nil
        }
        if let h = handlerRef {
            RemoveEventHandler(h)
            handlerRef = nil
        }
        onTrigger = nil
    }

    fileprivate func fire() {
        onTrigger?()
    }
}

private func globalHotKeyEventHandler(
    _ nextHandler: EventHandlerCallRef?,
    _ event: EventRef?,
    _ userData: UnsafeMutableRawPointer?
) -> OSStatus {
    Task { @MainActor in
        GlobalHotKeyManager.shared.fire()
    }
    return noErr
}
