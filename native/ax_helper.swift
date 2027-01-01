import AppKit
import ApplicationServices
import CoreGraphics
import Darwin
import Foundation

// Internal monotonically increasing version for gemini-ax-helper.
// Increment ONLY when native/ax_helper.swift behavior or protocol changes so Config UI
// and gemini-desktop-acp can reuse the authorized stable copy across app updates
// without invalidating macOS Accessibility TCC grants.
let AX_HELPER_INTERNAL_VERSION = 1

// MARK: - Private SkyLight / CGS Space Bridge (Dynamic dlopen + Version Probe + Safe Fallback)

final class SkyLightBridge {
    static let shared = SkyLightBridge()

    private typealias MainConnFn = @convention(c) () -> Int32
    private typealias ActiveSpaceFn = @convention(c) (Int32) -> UInt64
    private typealias CopyManagedSpacesFn = @convention(c) (Int32) -> Unmanaged<CFArray>?
    private typealias CopySpacesForWindowsFn = @convention(c) (Int32, Int32, CFArray) -> Unmanaged<CFArray>?
    private typealias SpaceCreateFn = @convention(c) (Int32, Int32, CFDictionary?) -> UInt64
    private typealias SpaceDestroyFn = @convention(c) (Int32, UInt64) -> Int32
    private typealias MoveWindowsToSpaceFn = @convention(c) (Int32, CFArray, UInt64) -> Int32
    private typealias AddWindowsToSpacesFn = @convention(c) (Int32, CFArray, CFArray) -> Int32

    private let handle: UnsafeMutableRawPointer?
    private let mainConnFn: MainConnFn?
    private let activeSpaceFn: ActiveSpaceFn?
    private let copyManagedSpacesFn: CopyManagedSpacesFn?
    private let copySpacesForWindowsFn: CopySpacesForWindowsFn?
    private let spaceCreateFn: SpaceCreateFn?
    private let spaceDestroyFn: SpaceDestroyFn?
    private let moveWindowsToSpaceFn: MoveWindowsToSpaceFn?
    private let addWindowsToSpacesFn: AddWindowsToSpacesFn?

    private init() {
        let h = dlopen("/System/Library/PrivateFrameworks/SkyLight.framework/SkyLight", RTLD_LAZY)
            ?? dlopen("/System/Library/Frameworks/CoreGraphics.framework/CoreGraphics", RTLD_LAZY)
        self.handle = h
        func resolve<T>(_ primary: String, _ fallback: String) -> T? {
            guard let h = h else { return nil }
            if let p = dlsym(h, primary) { return unsafeBitCast(p, to: T.self) }
            if let p = dlsym(h, fallback) { return unsafeBitCast(p, to: T.self) }
            return nil
        }
        self.mainConnFn = resolve("SLSMainConnectionID", "CGSMainConnectionID")
        self.activeSpaceFn = resolve("SLSGetActiveSpace", "CGSGetActiveSpace")
        self.copyManagedSpacesFn = resolve("SLSCopyManagedDisplaySpaces", "CGSCopyManagedDisplaySpaces")
        self.copySpacesForWindowsFn = resolve("SLSCopySpacesForWindows", "CGSCopySpacesForWindows")
        self.spaceCreateFn = resolve("SLSSpaceCreate", "CGSSpaceCreate")
        self.spaceDestroyFn = resolve("SLSSpaceDestroy", "CGSSpaceDestroy")
        self.moveWindowsToSpaceFn = resolve("SLSMoveWindowsToManagedSpace", "CGSMoveWindowsToManagedSpace")
        self.addWindowsToSpacesFn = resolve("SLSAddWindowsToSpaces", "CGSAddWindowsToSpaces")
    }

    func macOSVersion() -> String {
        let v = ProcessInfo.processInfo.operatingSystemVersion
        return "\(v.majorVersion).\(v.minorVersion).\(v.patchVersion)"
    }

    func connectionID() -> Int32 {
        return mainConnFn?() ?? 0
    }

    func windowInfos(forPID pid: Int32) -> [[String: Any]] {
        guard let list = CGWindowListCopyWindowInfo([.optionAll, .excludeDesktopElements], kCGNullWindowID) as? [[String: Any]] else {
            return []
        }
        return list.filter { info in
            let owner = (info[kCGWindowOwnerPID as String] as? Int32) ?? Int32((info[kCGWindowOwnerPID as String] as? Int) ?? 0)
            let layer = (info[kCGWindowLayer as String] as? Int) ?? -1
            return owner == pid && layer == 0
        }
    }

    func windowIDs(forPID pid: Int32) -> [UInt32] {
        return windowInfos(forPID: pid).compactMap { info in
            if let n = info[kCGWindowNumber as String] as? UInt32 { return n }
            if let n = info[kCGWindowNumber as String] as? Int { return UInt32(n) }
            return nil
        }
    }

    func mainWindowBounds(forPID pid: Int32) -> [String: Any]? {
        var best: [String: Any]? = nil
        var bestArea: Double = -1
        for info in windowInfos(forPID: pid) {
            guard let b = info[kCGWindowBounds as String] as? [String: Any] else { continue }
            let x = (b["X"] as? Double) ?? 0
            let y = (b["Y"] as? Double) ?? 0
            let w = (b["Width"] as? Double) ?? 0
            let h = (b["Height"] as? Double) ?? 0
            if w < 100 || h < 80 { continue }
            let area = w * h
            if area > bestArea {
                bestArea = area
                let wid = (info[kCGWindowNumber as String] as? Int) ?? 0
                best = [
                    "window_id": wid,
                    "x": Int(x),
                    "y": Int(y),
                    "width": Int(w),
                    "height": Int(h)
                ]
            }
        }
        return best
    }

    func probe() -> [String: Any] {
        let ver = macOSVersion()
        let symbols: [String: Bool] = [
            "SLSMainConnectionID": mainConnFn != nil,
            "SLSGetActiveSpace": activeSpaceFn != nil,
            "SLSCopyManagedDisplaySpaces": copyManagedSpacesFn != nil,
            "SLSCopySpacesForWindows": copySpacesForWindowsFn != nil,
            "SLSSpaceCreate": spaceCreateFn != nil,
            "SLSSpaceDestroy": spaceDestroyFn != nil,
            "SLSMoveWindowsToManagedSpace": moveWindowsToSpaceFn != nil,
            "SLSAddWindowsToSpaces": addWindowsToSpacesFn != nil
        ]
        guard handle != nil else {
            return [
                "macos_version": ver,
                "framework_loaded": false,
                "symbols": symbols,
                "connection_id": 0,
                "active_space_id": 0,
                "can_detect_same_space": false,
                "can_create_space": false,
                "can_move_window": false,
                "degraded": true,
                "degrade_reason": "SkyLight.framework unavailable"
            ]
        }

        let cid = connectionID()
        let activeSpace = (cid != 0) ? (activeSpaceFn?(cid) ?? 0) : 0
        let canDetectSameSpace = (cid != 0 && activeSpace != 0 && copySpacesForWindowsFn != nil)

        var canCreateSpace = false
        var degradeReason = ""
        if cid == 0 {
            degradeReason = "WindowServer connection unavailable (SLSMainConnectionID=0)"
        } else if let createFn = spaceCreateFn {
            let sid = createFn(cid, 1, nil)
            if sid != 0 {
                canCreateSpace = true
                _ = spaceDestroyFn?(cid, sid)
            } else {
                degradeReason = "SLSSpaceCreate returned 0 (SIP / missing Dock private entitlement on macOS \(ver))"
            }
        } else {
            degradeReason = "SLSSpaceCreate symbol missing on macOS \(ver)"
        }

        let canMoveWindow = canCreateSpace && (moveWindowsToSpaceFn != nil || addWindowsToSpacesFn != nil)
        let degraded = !canMoveWindow
        if degraded && degradeReason.isEmpty {
            degradeReason = "SLSMoveWindowsToManagedSpace unavailable on macOS \(ver)"
        }

        return [
            "macos_version": ver,
            "framework_loaded": true,
            "symbols": symbols,
            "connection_id": Int(cid),
            "active_space_id": activeSpace,
            "can_detect_same_space": canDetectSameSpace,
            "can_create_space": canCreateSpace,
            "can_move_window": canMoveWindow,
            "degraded": degraded,
            "degrade_reason": degradeReason
        ]
    }

    func isPIDOnActiveSpace(_ pid: Int32) -> [String: Any] {
        let cid = connectionID()
        guard cid != 0, let activeFn = activeSpaceFn, let winSpacesFn = copySpacesForWindowsFn else {
            return [
                "supported": false,
                "same_space": true, // Conservative fallback: protect user when Space query is unavailable
                "active_space": 0,
                "window_spaces": []
            ]
        }
        let active = activeFn(cid)
        let wids = windowIDs(forPID: pid)
        if wids.isEmpty {
            return [
                "supported": true,
                "same_space": false,
                "active_space": active,
                "window_spaces": []
            ]
        }
        let cfWids = wids.map { NSNumber(value: $0) } as CFArray
        var spaces: [UInt64] = []
        if let raw = winSpacesFn(cid, 0x7, cfWids)?.takeRetainedValue() as? [NSNumber] {
            spaces = raw.map { $0.uint64Value }
        }
        let same = spaces.contains(active)
        return [
            "supported": true,
            "same_space": same,
            "active_space": active,
            "window_spaces": spaces
        ]
    }

    func isolatePIDToDedicatedSpace(_ pid: Int32) -> [String: Any] {
        let ver = macOSVersion()
        let cid = connectionID()
        guard cid != 0 else {
            return [
                "isolated": false,
                "degraded": true,
                "macos_version": ver,
                "degrade_reason": "WindowServer connection unavailable (SLSMainConnectionID=0)"
            ]
        }
        let wids = windowIDs(forPID: pid)
        guard !wids.isEmpty else {
            return [
                "isolated": false,
                "degraded": true,
                "macos_version": ver,
                "degrade_reason": "target PID \(pid) has no visible normal windows"
            ]
        }
        guard let createFn = spaceCreateFn, let moveFn = moveWindowsToSpaceFn else {
            return [
                "isolated": false,
                "degraded": true,
                "macos_version": ver,
                "degrade_reason": "SkyLight Space mutation symbols unavailable on macOS \(ver)"
            ]
        }
        let activeSpace = activeSpaceFn?(cid) ?? 0
        // Prefer an existing non-active user Space on the same display if present, else try SLSSpaceCreate.
        var targetSpace: UInt64 = 0
        if let displays = copyManagedSpacesFn?(cid)?.takeRetainedValue() as? [[String: Any]] {
            for d in displays {
                if let spaces = d["Spaces"] as? [[String: Any]] {
                    for sp in spaces {
                        let spType = (sp["type"] as? Int) ?? -1
                        let sid = (sp["ManagedSpaceID"] as? UInt64) ?? UInt64((sp["ManagedSpaceID"] as? Int) ?? 0)
                        if spType == 0 && sid != 0 && sid != activeSpace {
                            targetSpace = sid
                            break
                        }
                    }
                }
                if targetSpace != 0 { break }
            }
        }
        if targetSpace == 0 {
            targetSpace = createFn(cid, 1, nil)
        }
        guard targetSpace != 0 else {
            return [
                "isolated": false,
                "degraded": true,
                "macos_version": ver,
                "degrade_reason": "SLSSpaceCreate returned 0 on macOS \(ver); degrade to Mission Control guide"
            ]
        }
        let cfWids = wids.map { NSNumber(value: $0) } as CFArray
        let rc = moveFn(cid, cfWids, targetSpace)
        // Verify post-move space membership without activating the app.
        var verified = false
        if rc == 0, let winSpacesFn = copySpacesForWindowsFn,
           let raw = winSpacesFn(cid, 0x7, cfWids)?.takeRetainedValue() as? [NSNumber] {
            verified = raw.map { $0.uint64Value }.contains(targetSpace)
        }
        if !verified {
            return [
                "isolated": false,
                "degraded": true,
                "macos_version": ver,
                "target_space": targetSpace,
                "move_rc": Int(rc),
                "degrade_reason": "SLSMoveWindowsToManagedSpace did not move window (rc=\(rc)) on macOS \(ver); degrade to Mission Control guide"
            ]
        }
        return [
            "isolated": true,
            "degraded": false,
            "macos_version": ver,
            "target_space": targetSpace,
            "active_space": activeSpace
        ]
    }

    func userIdleSeconds() -> Double {
        let secs = CGEventSource.secondsSinceLastEventType(.combinedSessionState, eventType: .null)
        if secs.isNaN || secs.isInfinite || secs < 0 {
            return 0
        }
        return secs
    }
}

// Generic macOS Accessibility (AXUIElement) Executor.
// App-agnostic low-level primitives exposed via:
//   1. Persistent NDJSON JSON-RPC over stdio: `gemini-ax-helper serve`
//   2. Lightweight CLI subcommands for ad-hoc inspection: `check`, `frontmost`, `tree`

// MARK: - Handle Store

final class RefStore {
    private var map: [String: AXUIElement] = [:]
    private var order: [String] = []
    private var nextID: Int = 1
    private let maxEntries: Int = 4096

    func put(_ el: AXUIElement) -> String {
        let ref = "e\(nextID)"
        nextID += 1
        map[ref] = el
        order.append(ref)
        if order.count > maxEntries {
            let dropCount = order.count - maxEntries
            for old in order.prefix(dropCount) {
                map.removeValue(forKey: old)
            }
            order.removeFirst(dropCount)
        }
        return ref
    }

    func get(_ ref: String) -> AXUIElement? {
        return map[ref]
    }

    func clear(keeping: Set<String> = []) {
        if keeping.isEmpty {
            map.removeAll(keepingCapacity: true)
            order.removeAll(keepingCapacity: true)
            return
        }
        var newMap: [String: AXUIElement] = [:]
        var newOrder: [String] = []
        for k in order where keeping.contains(k) {
            if let v = map[k] {
                newMap[k] = v
                newOrder.append(k)
            }
        }
        map = newMap
        order = newOrder
    }
}

let store = RefStore()

// MARK: - Low-level AX Helpers

func axString(_ el: AXUIElement, _ attr: String) -> String {
    var val: AnyObject?
    guard AXUIElementCopyAttributeValue(el, attr as CFString, &val) == .success else { return "" }
    return (val as? String) ?? ""
}

func axBoolOptional(_ el: AXUIElement, _ attr: String) -> Bool? {
    var val: AnyObject?
    guard AXUIElementCopyAttributeValue(el, attr as CFString, &val) == .success, let v = val else { return nil }
    if let b = v as? Bool { return b }
    if let n = v as? NSNumber {
        // Avoid treating arbitrary strings as bools; NSNumber covers CFBoolean and numeric flags.
        return n.boolValue
    }
    return nil
}

func axBool(_ el: AXUIElement, _ attr: String) -> Bool {
    return axBoolOptional(el, attr) ?? false
}

func axChildren(_ el: AXUIElement) -> [AXUIElement] {
    var val: AnyObject?
    guard AXUIElementCopyAttributeValue(el, kAXChildrenAttribute as CFString, &val) == .success else { return [] }
    return (val as? [AXUIElement]) ?? []
}

func axParent(_ el: AXUIElement) -> AXUIElement? {
    var val: AnyObject?
    guard AXUIElementCopyAttributeValue(el, kAXParentAttribute as CFString, &val) == .success,
          let raw = val, CFGetTypeID(raw) == AXUIElementGetTypeID() else { return nil }
    return unsafeBitCast(raw, to: AXUIElement.self)
}

func axWindows(_ axApp: AXUIElement) -> [AXUIElement] {
    var val: AnyObject?
    if AXUIElementCopyAttributeValue(axApp, kAXWindowsAttribute as CFString, &val) == .success,
       let wins = val as? [AXUIElement], !wins.isEmpty {
        return wins
    }
    if AXUIElementCopyAttributeValue(axApp, kAXMainWindowAttribute as CFString, &val) == .success,
       let raw = val, CFGetTypeID(raw) == AXUIElementGetTypeID() {
        return [unsafeBitCast(raw, to: AXUIElement.self)]
    }
    if AXUIElementCopyAttributeValue(axApp, kAXFocusedWindowAttribute as CFString, &val) == .success,
       let raw = val, CFGetTypeID(raw) == AXUIElementGetTypeID() {
        return [unsafeBitCast(raw, to: AXUIElement.self)]
    }
    return []
}

func axMenuBar(_ axApp: AXUIElement) -> AXUIElement? {
    var val: AnyObject?
    guard AXUIElementCopyAttributeValue(axApp, kAXMenuBarAttribute as CFString, &val) == .success,
          let raw = val, CFGetTypeID(raw) == AXUIElementGetTypeID() else { return nil }
    return unsafeBitCast(raw, to: AXUIElement.self)
}

func visibleStaticTexts(_ el: AXUIElement, maxDepth: Int = 6) -> [String] {
    var texts: [String] = []
    var seen = Set<String>()
    func walk(_ node: AXUIElement, depth: Int) {
        if axString(node, kAXRoleAttribute) == "AXStaticText" {
            let v = axString(node, kAXValueAttribute).trimmingCharacters(in: .whitespacesAndNewlines)
            let t = axString(node, kAXTitleAttribute).trimmingCharacters(in: .whitespacesAndNewlines)
            let s = !v.isEmpty ? v : t
            if !s.isEmpty && seen.insert(s).inserted {
                texts.append(s)
            }
        }
        if depth >= maxDepth { return }
        for c in axChildren(node) {
            walk(c, depth: depth + 1)
        }
    }
    walk(el, depth: 0)
    return texts
}

func nodeToDict(_ el: AXUIElement, includeStaticTexts: Bool = false, existingRef: String? = nil) -> [String: Any] {
    let ref = existingRef ?? store.put(el)
    var dict: [String: Any] = [
        "ref": ref,
        "role": axString(el, kAXRoleAttribute),
        "enabled": axBool(el, kAXEnabledAttribute)
    ]
    let subrole = axString(el, kAXSubroleAttribute)
    if !subrole.isEmpty { dict["subrole"] = subrole }
    let ident = axString(el, "AXIdentifier")
    if !ident.isEmpty { dict["id"] = ident }
    let title = axString(el, kAXTitleAttribute)
    if !title.isEmpty { dict["title"] = title }
    let desc = axString(el, kAXDescriptionAttribute)
    if !desc.isEmpty { dict["desc"] = desc }
    let value = axString(el, kAXValueAttribute)
    if !value.isEmpty { dict["value"] = value }
    let help = axString(el, kAXHelpAttribute)
    if !help.isEmpty { dict["help"] = help }
    if let sel = axBoolOptional(el, kAXSelectedAttribute), sel {
        dict["selected"] = true
    }
    if let bval = axBoolOptional(el, kAXValueAttribute) {
        dict["bool_value"] = bval
    }
    if includeStaticTexts {
        let texts = visibleStaticTexts(el)
        if !texts.isEmpty {
            dict["static_texts"] = texts
        }
    }
    return dict
}

func dumpAXTree(_ el: AXUIElement, maxDepth: Int, pruneRoles: Set<String>, depth: Int = 0, out: inout [String]) {
    let indent = String(repeating: "  ", count: depth)
    let role = axString(el, kAXRoleAttribute)
    let subrole = axString(el, kAXSubroleAttribute)
    let enabled = axBool(el, kAXEnabledAttribute)
    let title = axString(el, kAXTitleAttribute)
    let desc = axString(el, kAXDescriptionAttribute)
    let val = axString(el, kAXValueAttribute)
    let help = axString(el, kAXHelpAttribute)
    let ident = axString(el, "AXIdentifier")
    var parts = ["\(indent)\(role)"]
    if !subrole.isEmpty { parts.append("sub=\(subrole)") }
    parts.append("en=\(enabled)")
    if !ident.isEmpty { parts.append("id=\(ident)") }
    if !title.isEmpty { parts.append("t=\(title)") }
    if !desc.isEmpty { parts.append("d=\(desc)") }
    if !val.isEmpty { parts.append("v=\(val)") }
    if !help.isEmpty { parts.append("h=\(help)") }
    out.append(parts.joined(separator: " | "))
    if depth >= maxDepth { return }
    if depth > 0 && pruneRoles.contains(role) { return }
    for c in axChildren(el) {
        dumpAXTree(c, maxDepth: maxDepth, pruneRoles: pruneRoles, depth: depth + 1, out: &out)
    }
}

// MARK: - Live Frontmost App

func liveFrontmostApp() -> (pid: Int32, bundleID: String, name: String) {
    // Query WindowServer directly via SystemWide AX (NSWorkspace.shared.frontmostApplication
    // caches stale state in CLI processes without an AppKit RunLoop).
    let sys = AXUIElementCreateSystemWide()
    var val: AnyObject?
    if AXUIElementCopyAttributeValue(sys, kAXFocusedApplicationAttribute as CFString, &val) == .success,
       let raw = val, CFGetTypeID(raw) == AXUIElementGetTypeID() {
        let appEl = unsafeBitCast(raw, to: AXUIElement.self)
        var pid: pid_t = 0
        if AXUIElementGetPid(appEl, &pid) == .success, pid > 0,
           let app = NSRunningApplication(processIdentifier: pid) {
            return (pid, app.bundleIdentifier ?? "", app.localizedName ?? "")
        }
    }
    if let app = NSWorkspace.shared.frontmostApplication {
        return (app.processIdentifier, app.bundleIdentifier ?? "", app.localizedName ?? "")
    }
    return (0, "", "")
}

// MARK: - Query Matcher

struct QueryMatcher {
    let roles: Set<String>
    let subroles: Set<String>
    let idExact: String?
    let idPrefix: String?
    let idContains: String?
    let descExact: String?
    let descContains: String?
    let titleExact: String?
    let titleContains: String?
    let helpContains: String?
    let textContains: String?
    let enabled: Bool?
    let caseSensitive: Bool

    init(dict: [String: Any]?) {
        let d = dict ?? [:]
        self.roles = Set((d["roles"] as? [String]) ?? [])
        self.subroles = Set((d["subroles"] as? [String]) ?? [])
        self.idExact = d["id_exact"] as? String
        self.idPrefix = d["id_prefix"] as? String
        self.idContains = d["id_contains"] as? String
        self.descExact = d["desc_exact"] as? String
        self.descContains = d["desc_contains"] as? String
        self.titleExact = d["title_exact"] as? String
        self.titleContains = d["title_contains"] as? String
        self.helpContains = d["help_contains"] as? String
        self.textContains = d["text_contains"] as? String
        self.enabled = d["enabled"] as? Bool
        self.caseSensitive = (d["case_sensitive"] as? Bool) ?? false
    }

    private func eq(_ a: String, _ b: String) -> Bool {
        return caseSensitive ? (a == b) : (a.lowercased() == b.lowercased())
    }

    private func has(_ a: String, _ b: String) -> Bool {
        return caseSensitive ? a.contains(b) : a.lowercased().contains(b.lowercased())
    }

    private func pref(_ a: String, _ b: String) -> Bool {
        return caseSensitive ? a.hasPrefix(b) : a.lowercased().hasPrefix(b.lowercased())
    }

    func matches(_ el: AXUIElement) -> Bool {
        if !roles.isEmpty {
            let r = axString(el, kAXRoleAttribute)
            if !roles.contains(r) { return false }
        }
        if !subroles.isEmpty {
            let sr = axString(el, kAXSubroleAttribute)
            if !subroles.contains(sr) { return false }
        }
        if let en = enabled {
            if axBool(el, kAXEnabledAttribute) != en { return false }
        }
        if idExact != nil || idPrefix != nil || idContains != nil {
            let ident = axString(el, "AXIdentifier")
            if let v = idExact, !eq(ident, v) { return false }
            if let v = idPrefix, !pref(ident, v) { return false }
            if let v = idContains, !has(ident, v) { return false }
        }
        if descExact != nil || descContains != nil {
            let desc = axString(el, kAXDescriptionAttribute)
            if let v = descExact, !eq(desc, v) { return false }
            if let v = descContains, !has(desc, v) { return false }
        }
        if titleExact != nil || titleContains != nil {
            let title = axString(el, kAXTitleAttribute)
            if let v = titleExact, !eq(title, v) { return false }
            if let v = titleContains, !has(title, v) { return false }
        }
        if let v = helpContains {
            let help = axString(el, kAXHelpAttribute)
            if !has(help, v) { return false }
        }
        if let v = textContains {
            let combined = [
                axString(el, "AXIdentifier"),
                axString(el, kAXTitleAttribute),
                axString(el, kAXDescriptionAttribute),
                axString(el, kAXValueAttribute),
                axString(el, kAXHelpAttribute)
            ].joined(separator: " ")
            if !has(combined, v) { return false }
        }
        return true
    }
}

// MARK: - RPC Dispatcher

func rpcOK(_ id: Any?, _ result: [String: Any]) -> [String: Any] {
    var out: [String: Any] = ["ok": true, "result": result]
    if let id = id { out["id"] = id }
    return out
}

func rpcErr(_ id: Any?, code: Int, error: String) -> [String: Any] {
    var out: [String: Any] = ["ok": false, "code": code, "error": error]
    if let id = id { out["id"] = id }
    return out
}

func handleRPC(id: Any?, method: String, params: [String: Any]) -> [String: Any] {
    switch method {
    case "system.check":
        return rpcOK(id, ["trusted": AXIsProcessTrusted()])

    case "session.clear_refs":
        let keep = Set((params["keep"] as? [String]) ?? [])
        store.clear(keeping: keep)
        return rpcOK(id, ["cleared": true])

    case "app.frontmost":
        let fm = liveFrontmostApp()
        return rpcOK(id, [
            "pid": Int(fm.pid),
            "bundle_id": fm.bundleID,
            "name": fm.name
        ])

    case "app.activate":
        guard let bundleID = params["bundle_id"] as? String, !bundleID.isEmpty else {
            return rpcErr(id, code: 2, error: "bundle_id is required")
        }
        let retries = max(1, (params["retries"] as? Int) ?? 2)
        for attempt in 0..<retries {
            if liveFrontmostApp().bundleID != bundleID {
                let p = Process()
                p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
                p.arguments = ["-b", bundleID]
                try? p.run()
                p.waitUntilExit()
            }
            if attempt + 1 < retries {
                usleep(250_000)
            }
        }
        let fm = liveFrontmostApp()
        return rpcOK(id, [
            "activated": fm.bundleID == bundleID,
            "frontmost_bundle_id": fm.bundleID
        ])

    case "app.launch":
        guard let appPath = params["app_path"] as? String, !appPath.isEmpty else {
            return rpcErr(id, code: 2, error: "app_path is required")
        }
        let background = (params["background"] as? Bool) ?? true
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/open")
        p.arguments = background ? ["-g", "-j", "-a", appPath] : ["-a", appPath]
        do {
            try p.run()
            p.waitUntilExit()
        } catch {
            return rpcErr(id, code: 11, error: "failed to launch \(appPath): \(error.localizedDescription)")
        }
        return rpcOK(id, ["launched": p.terminationStatus == 0, "status": Int(p.terminationStatus)])

    case "app.find":
        guard let bundleID = params["bundle_id"] as? String, !bundleID.isEmpty else {
            return rpcErr(id, code: 2, error: "bundle_id is required")
        }
        let pathContains = (params["path_contains"] as? String) ?? ""
        var apps = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
        if !pathContains.isEmpty {
            apps.sort { a, b in
                let am = (a.bundleURL?.path ?? "").contains(pathContains)
                let bm = (b.bundleURL?.path ?? "").contains(pathContains)
                if am != bm { return am }
                return a.processIdentifier < b.processIdentifier
            }
        }
        let list: [[String: Any]] = apps.map { app in
            let axApp = AXUIElementCreateApplication(app.processIdentifier)
            let ref = store.put(axApp)
            return [
                "pid": Int(app.processIdentifier),
                "bundle_id": app.bundleIdentifier ?? "",
                "bundle_path": app.bundleURL?.path ?? "",
                "name": app.localizedName ?? "",
                "ref": ref
            ]
        }
        return rpcOK(id, ["apps": list])

    case "app.windows":
        guard AXIsProcessTrusted() else {
            return rpcErr(id, code: 10, error: "macOS Accessibility permission not granted")
        }
        guard let appRef = params["app_ref"] as? String, let axApp = store.get(appRef) else {
            return rpcErr(id, code: 3, error: "invalid app_ref")
        }
        let wins = axWindows(axApp).map { nodeToDict($0) }
        return rpcOK(id, ["windows": wins])

    case "app.menu_bar":
        guard AXIsProcessTrusted() else {
            return rpcErr(id, code: 10, error: "macOS Accessibility permission not granted")
        }
        guard let appRef = params["app_ref"] as? String, let axApp = store.get(appRef) else {
            return rpcErr(id, code: 3, error: "invalid app_ref")
        }
        guard let mb = axMenuBar(axApp) else {
            return rpcOK(id, ["node": NSNull()])
        }
        return rpcOK(id, ["node": nodeToDict(mb)])

    case "ui.node":
        guard let ref = params["ref"] as? String, let el = store.get(ref) else {
            return rpcErr(id, code: 3, error: "invalid ref")
        }
        let incTexts = (params["include_static_texts"] as? Bool) ?? false
        return rpcOK(id, ["node": nodeToDict(el, includeStaticTexts: incTexts, existingRef: ref)])

    case "ui.parent":
        guard let ref = params["ref"] as? String, let el = store.get(ref) else {
            return rpcErr(id, code: 3, error: "invalid ref")
        }
        guard let parent = axParent(el) else {
            return rpcOK(id, ["node": NSNull()])
        }
        return rpcOK(id, ["node": nodeToDict(parent)])

    case "ui.children":
        guard let ref = params["ref"] as? String, let el = store.get(ref) else {
            return rpcErr(id, code: 3, error: "invalid ref")
        }
        let roleFilter = Set((params["roles"] as? [String]) ?? [])
        let incTexts = (params["include_static_texts"] as? Bool) ?? false
        var nodes: [[String: Any]] = []
        for child in axChildren(el) {
            if !roleFilter.isEmpty && !roleFilter.contains(axString(child, kAXRoleAttribute)) {
                continue
            }
            nodes.append(nodeToDict(child, includeStaticTexts: incTexts))
        }
        return rpcOK(id, ["nodes": nodes])

    case "ui.query":
        guard let rootRef = params["root_ref"] as? String, let root = store.get(rootRef) else {
            return rpcErr(id, code: 3, error: "invalid root_ref")
        }
        let maxDepth = (params["max_depth"] as? Int) ?? 18
        let limit = (params["limit"] as? Int) ?? 0
        let pruneRoles = Set((params["prune_roles"] as? [String]) ?? [])
        let stopOnMatch = (params["stop_on_match"] as? Bool) ?? false
        let incTexts = (params["include_static_texts"] as? Bool) ?? false
        let matcher = QueryMatcher(dict: params["match"] as? [String: Any])

        var results: [[String: Any]] = []
        func walk(_ node: AXUIElement, depth: Int) {
            if limit > 0 && results.count >= limit { return }
            let role = axString(node, kAXRoleAttribute)
            if depth > 0 && pruneRoles.contains(role) {
                return
            }
            let matched = matcher.matches(node)
            if matched {
                results.append(nodeToDict(node, includeStaticTexts: incTexts))
                if limit > 0 && results.count >= limit { return }
                if stopOnMatch { return }
            }
            if depth >= maxDepth { return }
            for child in axChildren(node) {
                walk(child, depth: depth + 1)
                if limit > 0 && results.count >= limit { return }
            }
        }
        walk(root, depth: 0)
        return rpcOK(id, ["nodes": results])

    case "ui.tree":
        guard let rootRef = params["root_ref"] as? String, let root = store.get(rootRef) else {
            return rpcErr(id, code: 3, error: "invalid root_ref")
        }
        let maxDepth = (params["max_depth"] as? Int) ?? 8
        let pruneRoles = Set((params["prune_roles"] as? [String]) ?? [])
        var lines: [String] = []
        dumpAXTree(root, maxDepth: maxDepth, pruneRoles: pruneRoles, out: &lines)
        return rpcOK(id, ["lines": lines])

    case "ui.action":
        guard let ref = params["ref"] as? String, let el = store.get(ref) else {
            return rpcErr(id, code: 3, error: "invalid ref")
        }
        let action = (params["action"] as? String) ?? (kAXPressAction as String)
        let err = AXUIElementPerformAction(el, action as CFString)
        return rpcOK(id, [
            "success": err == .success,
            "ax_error": Int(err.rawValue)
        ])

    case "ui.set_attr":
        guard let ref = params["ref"] as? String, let el = store.get(ref) else {
            return rpcErr(id, code: 3, error: "invalid ref")
        }
        let attr = (params["attr"] as? String) ?? (kAXValueAttribute as String)
        let err: AXError
        if let s = params["value_string"] as? String {
            err = AXUIElementSetAttributeValue(el, attr as CFString, s as CFTypeRef)
        } else if let b = params["value_bool"] as? Bool {
            err = AXUIElementSetAttributeValue(el, attr as CFString, (b ? kCFBooleanTrue : kCFBooleanFalse) as CFTypeRef)
        } else {
            return rpcErr(id, code: 2, error: "value_string or value_bool is required")
        }
        return rpcOK(id, [
            "success": err == .success,
            "ax_error": Int(err.rawValue)
        ])

    case "clipboard.copy_via_action":
        guard let ref = params["ref"] as? String, let el = store.get(ref) else {
            return rpcErr(id, code: 3, error: "invalid ref")
        }
        let action = (params["action"] as? String) ?? (kAXPressAction as String)
        let timeoutMs = (params["timeout_ms"] as? Int) ?? 2000
        let restore = (params["restore"] as? Bool) ?? true

        let pb = NSPasteboard.general
        let prevText = pb.string(forType: .string)
        let prevChangeCount = pb.changeCount
        let axErr = AXUIElementPerformAction(el, action as CFString)

        let deadline = Date().addingTimeInterval(Double(timeoutMs) / 1000.0)
        var changed = false
        while Date() < deadline {
            if pb.changeCount != prevChangeCount {
                changed = true
                break
            }
            usleep(50_000)
        }
        let copied = pb.string(forType: .string) ?? ""
        if restore, let prev = prevText {
            pb.clearContents()
            pb.setString(prev, forType: .string)
        }
        return rpcOK(id, [
            "success": axErr == .success,
            "ax_error": Int(axErr.rawValue),
            "changed": changed,
            "text": copied
        ])

    case "system.idle_time":
        return rpcOK(id, ["idle_seconds": SkyLightBridge.shared.userIdleSeconds()])

    case "space.probe":
        return rpcOK(id, SkyLightBridge.shared.probe())

    case "space.same_space":
        guard let pidInt = params["pid"] as? Int, pidInt > 0 else {
            return rpcErr(id, code: 2, error: "pid is required")
        }
        return rpcOK(id, SkyLightBridge.shared.isPIDOnActiveSpace(Int32(pidInt)))

    case "space.isolate":
        guard let pidInt = params["pid"] as? Int, pidInt > 0 else {
            return rpcErr(id, code: 2, error: "pid is required")
        }
        return rpcOK(id, SkyLightBridge.shared.isolatePIDToDedicatedSpace(Int32(pidInt)))

    case "app.window_bounds":
        guard let pidInt = params["pid"] as? Int, pidInt > 0 else {
            return rpcErr(id, code: 2, error: "pid is required")
        }
        if let b = SkyLightBridge.shared.mainWindowBounds(forPID: Int32(pidInt)) {
            return rpcOK(id, ["found": true, "bounds": b])
        }
        return rpcOK(id, ["found": false])

    default:
        return rpcErr(id, code: 2, error: "unknown method: \(method)")
    }
}

func writeJSONLine(_ obj: [String: Any]) {
    if let data = try? JSONSerialization.data(withJSONObject: obj, options: []),
       let line = String(data: data, encoding: .utf8) {
        print(line)
        fflush(stdout)
    } else {
        print("{\"ok\":false,\"code\":99,\"error\":\"json encode failed\"}")
        fflush(stdout)
    }
}

func runServe() -> Never {
    while let line = readLine(strippingNewline: true) {
        let trimmed = line.trimmingCharacters(in: .whitespacesAndNewlines)
        if trimmed.isEmpty { continue }
        guard let data = trimmed.data(using: .utf8),
              let obj = try? JSONSerialization.jsonObject(with: data) as? [String: Any] else {
            writeJSONLine(rpcErr(nil, code: 1, error: "invalid json request"))
            continue
        }
        let id = obj["id"]
        guard let method = obj["method"] as? String, !method.isEmpty else {
            writeJSONLine(rpcErr(id, code: 2, error: "missing method"))
            continue
        }
        let params = (obj["params"] as? [String: Any]) ?? [:]
        let resp = handleRPC(id: id, method: method, params: params)
        writeJSONLine(resp)
    }
    exit(0)
}

// MARK: - CLI Helpers

func parseFlag(_ args: [String], _ name: String) -> String {
    if let idx = args.firstIndex(of: name), idx + 1 < args.count {
        return args[idx + 1]
    }
    return ""
}

let args = Array(CommandLine.arguments.dropFirst())
let cmd = args.first ?? "serve"

switch cmd {
case "version", "--version":
    writeJSONLine([
        "ok": true,
        "code": 0,
        "version": AX_HELPER_INTERNAL_VERSION
    ])
    exit(0)

case "serve":
    runServe()

case "check":
    let trusted = AXIsProcessTrusted()
    writeJSONLine([
        "ok": trusted,
        "code": trusted ? 0 : 10,
        "trusted": trusted,
        "accessibility_ok": trusted
    ])
    exit(trusted ? 0 : 1)

case "frontmost":
    let fm = liveFrontmostApp()
    writeJSONLine([
        "ok": true,
        "code": 0,
        "pid": Int(fm.pid),
        "bundle_id": fm.bundleID,
        "name": fm.name
    ])
    exit(0)

case "tree":
    let bundleID = parseFlag(args, "--bundle")
    guard !bundleID.isEmpty else {
        writeJSONLine(["ok": false, "code": 2, "error": "--bundle is required"])
        exit(1)
    }
    guard AXIsProcessTrusted() else {
        writeJSONLine(["ok": false, "code": 10, "error": "macOS Accessibility permission not granted"])
        exit(1)
    }
    let pathContains = parseFlag(args, "--path-contains")
    let maxDepth = Int(parseFlag(args, "--max-depth")) ?? 8
    let pruneRaw = parseFlag(args, "--prune-roles")
    let pruneRoles = Set(pruneRaw.split(separator: ",").map { String($0) }.filter { !$0.isEmpty })

    var apps = NSRunningApplication.runningApplications(withBundleIdentifier: bundleID)
    if !pathContains.isEmpty {
        apps.sort { a, b in
            let am = (a.bundleURL?.path ?? "").contains(pathContains)
            let bm = (b.bundleURL?.path ?? "").contains(pathContains)
            if am != bm { return am }
            return a.processIdentifier < b.processIdentifier
        }
    }
    guard let app = apps.first else {
        writeJSONLine(["ok": false, "code": 11, "error": "app not running: \(bundleID)"])
        exit(1)
    }
    let axApp = AXUIElementCreateApplication(app.processIdentifier)
    let wins = axWindows(axApp)
    var lines: [String] = []
    for (idx, w) in wins.enumerated() {
        lines.append("=== Window \(idx) ===")
        dumpAXTree(w, maxDepth: maxDepth, pruneRoles: pruneRoles, out: &lines)
    }
    writeJSONLine(["ok": true, "code": 0, "pid": Int(app.processIdentifier), "windows": wins.count, "lines": lines])
    exit(0)

case "space-probe":
    var res = SkyLightBridge.shared.probe()
    res["ok"] = true
    res["code"] = 0
    writeJSONLine(res)
    exit(0)

case "idle-time":
    writeJSONLine([
        "ok": true,
        "code": 0,
        "idle_seconds": SkyLightBridge.shared.userIdleSeconds()
    ])
    exit(0)

default:
    writeJSONLine(["ok": false, "code": 2, "error": "unknown command: \(cmd). Use: version | serve | check | frontmost | tree | space-probe | idle-time"])
    exit(1)
}
