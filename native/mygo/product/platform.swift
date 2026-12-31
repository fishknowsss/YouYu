import CryptoKit
import Foundation
import Security
import SystemConfiguration

enum PlatformError: Error { case message(String) }
func require(_ success: Bool, _ description: String) throws {
  if !success { throw PlatformError.message(description) }
}

func encryptionKey(create: Bool) throws -> Data {
  let query: [String: Any] = [
    kSecClass as String: kSecClassGenericPassword,
    kSecAttrService as String: "studio.youyu.mac", kSecAttrAccount as String: "traffic-storage-v1",
  ]
  var result: CFTypeRef?
  var read = query
  read[kSecReturnData as String] = true
  let status = SecItemCopyMatching(read as CFDictionary, &result)
  if status == errSecSuccess, let data = result as? Data, data.count == 32 { return data }
  try require(create && status == errSecItemNotFound, "无法读取登录钥匙串")
  var bytes = [UInt8](repeating: 0, count: 32)
  try require(SecRandomCopyBytes(kSecRandomDefault, bytes.count, &bytes) == errSecSuccess, "无法生成密钥")
  var item = query
  item[kSecAttrAccessible as String] = kSecAttrAccessibleWhenUnlockedThisDeviceOnly
  item[kSecValueData as String] = Data(bytes)
  try require(SecItemAdd(item as CFDictionary, nil) == errSecSuccess, "无法保存到登录钥匙串")
  return Data(bytes)
}

let networksetupPath = "/usr/sbin/networksetup"

typealias ServiceSettings = [String: Any]
typealias Journal = [String: [String: ServiceSettings]]
typealias NetworksetupRunner = ([String]) -> Int32

struct ProxyPlanItem {
  let serviceID: String
  let serviceName: String
  let current: ServiceSettings
  let target: ServiceSettings
}

func proxyFields(_ port: Int) -> ServiceSettings {
  var values: ServiceSettings = ["ProxyAutoConfigEnable": 0, "ProxyAutoDiscoveryEnable": 0]
  for kind in ["HTTP", "HTTPS", "SOCKS"] {
    values[kind + "Enable"] = 1
    values[kind + "Proxy"] = "127.0.0.1"
    values[kind + "Port"] = port
  }
  return values
}
func isProxyEnabled(_ value: Any?) -> Bool {
  return (value as? NSNumber)?.intValue == 1
}
func matches(_ lhs: Any?, _ rhs: Any?) -> Bool {
  guard let lhs else { return rhs == nil }
  return (lhs as? NSObject)?.isEqual(rhs) == true
}
let proxyGroups = [
  ["HTTPEnable", "HTTPProxy", "HTTPPort"], ["HTTPSEnable", "HTTPSProxy", "HTTPSPort"],
  ["SOCKSEnable", "SOCKSProxy", "SOCKSPort"], ["ProxyAutoConfigEnable", "ProxyAutoConfigURLString"],
  ["ProxyAutoDiscoveryEnable"],
]

func sameGroup(_ keys: [String], _ a: ServiceSettings, _ b: ServiceSettings) -> Bool {
  keys.allSatisfy { matches(a[$0], b[$0]) }
}

func restoreFields(
  _ current: ServiceSettings, _ before: ServiceSettings, _ applied: ServiceSettings
) -> ServiceSettings {
  var restored = current
  var expected = applied
  // YouYu toggles PAC without claiming its URL. A manual URL change also
  // releases its enable flag, even if that flag is still off.
  let url = "ProxyAutoConfigURLString"
  if expected[url] == nil { expected[url] = before[url] }
  for keys in proxyGroups where sameGroup(keys, current, expected) {
    for key in keys where key != url { restored[key] = before[key] }
  }
  return restored
}

func savedServiceName(_ entry: [String: ServiceSettings]) -> String {
  return ((entry["meta"]?["serviceName"] as? String) ?? "")
    .trimmingCharacters(in: .whitespacesAndNewlines)
}
func serviceDisplayName(_ service: SCNetworkService) -> String {
  return ((SCNetworkServiceGetName(service) as String?) ?? "")
    .trimmingCharacters(in: .whitespacesAndNewlines)
}
let networksetupDenied: Int32 = -2

func runSystemNetworksetup(_ args: [String]) -> Int32 {
  let process = Process()
  process.executableURL = URL(fileURLWithPath: networksetupPath)
  process.arguments = args
  process.environment = ["PATH": "/usr/sbin:/usr/bin:/bin:/sbin", "LC_ALL": "C"]
  process.standardInput = FileHandle.nullDevice
  let output = Pipe()
  process.standardOutput = output
  process.standardError = output
  do {
    try process.run()
    let text = String(decoding: output.fileHandleForReading.readDataToEndOfFile(), as: UTF8.self).lowercased()
    process.waitUntilExit()
    if ["permission denied", "not authorized", "administrator privileges", "admin privileges",
        "must be run as root", "authorization failed", "requires admin", "access denied",
        "must be an administrator", "not permitted"].contains(where: text.contains) {
      return networksetupDenied
    }
    return process.terminationStatus
  } catch {
    return -1
  }
}
struct ProxyCommand {
  let arguments: [String]
  let keys: [String]
  let pendingOff: String?

  init(_ arguments: [String], _ keys: [String], pendingOff: String? = nil) {
    self.arguments = arguments
    self.keys = keys
    self.pendingOff = pendingOff
  }
}

func networksetupCommands(for item: ProxyPlanItem, enabling: Bool = false) -> [ProxyCommand] {
  var commands: [ProxyCommand] = []
  let http = ("HTTP", "-setwebproxy", "-setwebproxystate")
  let https = ("HTTPS", "-setsecurewebproxy", "-setsecurewebproxystate")
  let socks = ("SOCKS", "-setsocksfirewallproxy", "-setsocksfirewallproxystate")
  // Each command can publish a separate snapshot. Resolve HTTPS first;
  // CFNetwork clients querying a raw wss URL instead rely on SOCKS.
  let specs = enabling ? [https, socks, http] : [http, https, socks]
  for (kind, setCmd, stateCmd) in specs {
    let keys = [kind + "Enable", kind + "Proxy", kind + "Port"]
    let curOn = isProxyEnabled(item.current[keys[0]])
    let wantOn = isProxyEnabled(item.target[keys[0]])
    let host = (item.target[keys[1]] as? String) ?? ""
    let port = (item.target[keys[2]] as? NSNumber)?.intValue ?? 0
    let different = !matches(item.current[keys[1]], host) || !matches(item.current[keys[2]], port)
    if !host.isEmpty && port > 0 && (different || wantOn && !curOn) {
      commands.append(ProxyCommand([setCmd, item.serviceName, host, String(port)], keys, pendingOff: wantOn ? nil : kind))
      if !wantOn { commands.append(ProxyCommand([stateCmd, item.serviceName, "off"], keys)) }
    } else if curOn != wantOn {
      commands.append(ProxyCommand([stateCmd, item.serviceName, wantOn ? "on" : "off"], keys))
    }
  }
  let pac = ["ProxyAutoConfigEnable", "ProxyAutoConfigURLString"]
  let wantPacOn = isProxyEnabled(item.target[pac[0]])
  if isProxyEnabled(item.current[pac[0]]) != wantPacOn {
    if wantPacOn, let url = item.target[pac[1]] as? String, !url.isEmpty {
      commands.append(ProxyCommand(["-setautoproxyurl", item.serviceName, url], pac))
    } else {
      commands.append(ProxyCommand(["-setautoproxystate", item.serviceName, wantPacOn ? "on" : "off"], pac))
    }
  }
  let auto = "ProxyAutoDiscoveryEnable"
  let wantAuto = isProxyEnabled(item.target[auto])
  if isProxyEnabled(item.current[auto]) != wantAuto {
    commands.append(ProxyCommand(["-setproxyautodiscovery", item.serviceName, wantAuto ? "on" : "off"], [auto]))
  }
  return commands
}

func matchesExpectedProxyState(_ actual: ServiceSettings, _ target: ServiceSettings) -> Bool {
  for kind in ["HTTP", "HTTPS", "SOCKS"] {
    let wantOn = isProxyEnabled(target[kind + "Enable"])
    if isProxyEnabled(actual[kind + "Enable"]) != wantOn { return false }
    let wantHost = (target[kind + "Proxy"] as? String) ?? ""
    let wantPort = (target[kind + "Port"] as? NSNumber)?.intValue ?? 0
    if wantOn || (!wantHost.isEmpty && wantPort > 0) {
      let actualHost = (actual[kind + "Proxy"] as? String) ?? ""
      let actualPort = (actual[kind + "Port"] as? NSNumber)?.intValue ?? 0
      if actualHost != wantHost || actualPort != wantPort { return false }
    }
  }
  let wantPacOn = isProxyEnabled(target["ProxyAutoConfigEnable"])
  if isProxyEnabled(actual["ProxyAutoConfigEnable"]) != wantPacOn { return false }
  if wantPacOn, let wantPacURL = target["ProxyAutoConfigURLString"] as? String, !wantPacURL.isEmpty {
    if (actual["ProxyAutoConfigURLString"] as? String) != wantPacURL { return false }
  }
  if isProxyEnabled(actual["ProxyAutoDiscoveryEnable"]) != isProxyEnabled(target["ProxyAutoDiscoveryEnable"]) {
    return false
  }
  return true
}
func serviceProtocol(
  _ prefs: SCPreferences, _ item: ProxyPlanItem, uniqueName: Bool, enabling: Bool
) throws -> SCNetworkProtocol {
  guard let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService],
    let service = services.first(where: { SCNetworkServiceGetServiceID($0) as String? == item.serviceID }),
    serviceDisplayName(service) == item.serviceName,
    !uniqueName || (!item.serviceName.isEmpty && services.filter({ serviceDisplayName($0) == item.serviceName }).count == 1),
    let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
    !enabling || (SCNetworkServiceGetEnabled(service) && SCNetworkProtocolGetEnabled(proto))
  else { throw PlatformError.message("网络服务已变化，已保留恢复记录") }
  return proto
}

func readNetworksetup(
  _ prefs: SCPreferences, _ item: ProxyPlanItem, enabling: Bool
) throws -> ServiceSettings {
  SCPreferencesSynchronize(prefs)
  let proto = try serviceProtocol(prefs, item, uniqueName: true, enabling: enabling)
  return SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
}

func primaryServiceIDs() throws -> [String] {
  guard let store = SCDynamicStoreCreate(nil, "YouYu" as CFString, nil, nil) else {
    throw PlatformError.message("无法读取当前网络")
  }
  return primaryServiceIDs(store)
}

func primaryServiceIDs(_ store: SCDynamicStore) -> [String] {
  Set(["IPv4", "IPv6"].compactMap {
    (SCDynamicStoreCopyValue(store, "State:/Network/Global/\($0)" as CFString)
      as? ServiceSettings)?["PrimaryService"] as? String
  }).sorted()
}

func proxyFingerprint(_ services: [SCNetworkService], _ primary: [String]) throws -> String {
  var snapshot: [String: ServiceSettings] = [:]
  for service in services {
    guard let id = SCNetworkServiceGetServiceID(service) as String?, primary.contains(id),
      SCNetworkServiceGetEnabled(service),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
      SCNetworkProtocolGetEnabled(proto)
    else { continue }
    snapshot[id] = [
      "name": serviceDisplayName(service),
      "proxies": SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:],
    ]
  }
  try require(!snapshot.isEmpty && JSONSerialization.isValidJSONObject(snapshot), "无法核对系统代理设置")
  let data = try JSONSerialization.data(withJSONObject: snapshot, options: [.sortedKeys])
  return SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
}

func currentProxyFingerprint() throws -> String {
  guard let prefs = SCPreferencesCreate(nil, "YouYu" as CFString, nil),
    let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else { throw PlatformError.message("无法读取网络服务") }
  return try proxyFingerprint(services, primaryServiceIDs())
}

func checkProxyTarget() throws {
  guard let prefs = SCPreferencesCreate(nil, "YouYu" as CFString, nil),
    let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else { throw PlatformError.message("无法读取网络服务") }
  let primary = try primaryServiceIDs()
  let available = services.contains { service in
    guard let id = SCNetworkServiceGetServiceID(service) as String?,
      primary.contains(id), SCNetworkServiceGetEnabled(service),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies)
    else { return false }
    return SCNetworkProtocolGetEnabled(proto)
  }
  try require(available, "当前网络没有可接管的代理服务。若正在使用其他 VPN，请先断开再连接 YouYu")
}

// Read an already active user proxy without taking ownership or requesting
// administrator rights. It lets the subscription bootstrap through another
// trusted proxy before YouYu changes the system preference.
func currentSystemProxyURL() throws -> String {
  guard let prefs = SCPreferencesCreate(nil, "YouYu" as CFString, nil),
    let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else { throw PlatformError.message("无法读取网络服务") }
  let primary = try primaryServiceIDs()
  for service in services {
    guard let id = SCNetworkServiceGetServiceID(service) as String?, primary.contains(id),
      SCNetworkServiceGetEnabled(service),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
      SCNetworkProtocolGetEnabled(proto),
      let values = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings
    else { continue }
    for kind in ["HTTPS", "HTTP", "SOCKS"] {
      guard (values[kind + "Enable"] as? NSNumber)?.intValue == 1,
        let rawHost = values[kind + "Proxy"] as? String,
        let port = (values[kind + "Port"] as? NSNumber)?.intValue,
        (1...65535).contains(port)
      else { continue }
      let host = rawHost.trimmingCharacters(in: .whitespacesAndNewlines)
      let forbidden: Set<Character> = ["/", "\\", "@", "?", "#"]
      guard !host.isEmpty,
        !host.contains(where: { forbidden.contains($0) || $0.isWhitespace || $0.isNewline })
      else { continue }
      let scheme = (kind == "SOCKS") ? "socks5" : "http"
      let formattedHost =
        (host.contains(":") && !(host.hasPrefix("[") && host.hasSuffix("]")))
        ? "[\(host)]" : host
      return "\(scheme)://\(formattedHost):\(port)"
    }
  }
  throw PlatformError.message("系统代理未开启")
}
func readJournal(_ url: URL) throws -> Journal {
  let bytes = try Data(contentsOf: url)
  guard let saved = try PropertyListSerialization.propertyList(from: bytes, format: nil) as? Journal,
    !saved.isEmpty, saved.values.allSatisfy({ $0["before"] != nil && $0["applied"] != nil })
  else { throw PlatformError.message("代理恢复记录不完整") }
  return saved
}
func writeJournal(_ saved: Journal, to url: URL) throws {
  let bytes = try PropertyListSerialization.data(fromPropertyList: saved, format: .binary, options: 0)
  try bytes.write(to: url, options: .atomic)
}

// SystemConfiguration requires authorization even for a private prefsID.
// Use its real sets, protocols and plist format in a fresh test directory.
// No system preference or authorization session enters this fixture.
struct IsolatedPreferences {
  let file: URL
  let service: String
  var failCommit = false
  var failApply = false
  var additionalServices: [String] = []

  func commit(_ prefs: SCPreferences) throws {
    if failCommit { throw CocoaError(.fileWriteOutOfSpace) }
    guard let keys = SCPreferencesCopyKeyList(prefs) as? [String], !keys.isEmpty else {
      throw PlatformError.message("无法读取隔离网络设置")
    }
    var values: ServiceSettings = [:]
    for key in keys { values[key] = SCPreferencesGetValue(prefs, key as CFString) }
    let data = try PropertyListSerialization.data(fromPropertyList: values, format: .binary, options: 0)
    try data.write(to: file, options: .atomic)
    SCPreferencesSynchronize(prefs)
  }
}

protocol ProxyPreferenceAuthorizer {
  func preferences(interactive: Bool) throws -> SCPreferences
}

func networkRights(interactive: Bool, request: (AuthorizationFlags) -> OSStatus) -> OSStatus {
  let cached = request([.extendRights])
  if cached == errAuthorizationSuccess || !interactive { return cached }
  return request([.extendRights, .interactionAllowed])
}

func mayPromptForProxy(_ operation: Substring) -> Bool { operation == "enable" }

// Keep one AuthorizationRef for the lifetime of this app's private pipe.
// No bearer token, listening socket, login item or privileged daemon.
final class ProxyAuthorization: ProxyPreferenceAuthorizer {
  private var ref: AuthorizationRef?

  deinit {
    if let ref { AuthorizationFree(ref, []) }
  }

  func preferences(interactive: Bool) throws -> SCPreferences {
    if ref == nil {
      try require(AuthorizationCreate(nil, nil, [], &ref) == errAuthorizationSuccess, "无法创建网络授权会话")
    }
    guard let ref else { throw PlatformError.message("网络授权不可用") }
    let status = "system.preferences.network".withCString { name -> OSStatus in
      var right = AuthorizationItem(name: name, valueLength: 0, value: nil, flags: 0)
      return withUnsafeMutablePointer(to: &right) { item in
        var rights = AuthorizationRights(count: 1, items: item)
        // Check the existing right first. Only an explicit request can renew it.
        return networkRights(interactive: interactive) { flags in
          AuthorizationCopyRights(ref, &rights, nil, flags, nil)
        }
      }
    }
    try require(status == errAuthorizationSuccess, interactive ? "未获得修改网络设置的授权" : "网络授权已失效，请重新连接")
    guard let prefs = SCPreferencesCreateWithAuthorization(nil, "YouYu" as CFString, nil, ref)
    else { throw PlatformError.message("无法读取网络设置") }
    return prefs
  }
}

func matchesRestoredGroup(
  _ keys: [String], _ actual: ServiceSettings, _ before: ServiceSettings, _ applied: ServiceSettings
) -> Bool {
  guard isProxyEnabled(actual[keys[0]]) == isProxyEnabled(before[keys[0]]) else { return false }
  if keys.dropFirst().allSatisfy({ matches(actual[$0], before[$0]) }) { return true }
  // networksetup can turn off an address but cannot clear it.
  return keys.count == 3 && !isProxyEnabled(before[keys[0]])
    && ((before[keys[1]] as? String) ?? "").isEmpty
    && keys.dropFirst().allSatisfy { matches(actual[$0], applied[$0]) }
}

func checkedProxyFingerprint(
  _ port: Int?, records: Journal, fixture: IsolatedPreferences?
) throws -> String {
  let primary = try fixture.map { [$0.service] + $0.additionalServices } ?? primaryServiceIDs()
  let error = "系统代理已更改，请停止后重新连接"
  guard let prefs = SCPreferencesCreate(nil, "YouYu" as CFString, fixture?.file.path as CFString?),
    let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else { throw PlatformError.message(error) }
  let ids = Set(services.compactMap { SCNetworkServiceGetServiceID($0) as String? })
  let active = records.filter { $0.value["deferred"] == nil }
  try require(!active.isEmpty && Set(active.keys) == Set(primary)
    && !records.contains { $0.value["deferred"] != nil && ids.contains($0.key) }, error)
  for (id, entry) in active {
    guard let service = services.first(where: { SCNetworkServiceGetServiceID($0) as String? == id }),
      SCNetworkServiceGetEnabled(service), savedServiceName(entry) == serviceDisplayName(service),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
      SCNetworkProtocolGetEnabled(proto),
      let before = entry["before"], let applied = entry["applied"]
    else { throw PlatformError.message(error) }
    let actual = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
    let expected = port.map(proxyFields) ?? before
    try require(matchesExpectedProxyState(actual, expected)
      && matches(actual["ProxyAutoConfigURLString"], before["ProxyAutoConfigURLString"]), error)
    if port != nil {
      try require(entry["manual"] == nil && entry["pending"] == nil && entry["pendingOff"] == nil && entry["restoring"] == nil
        && entry["applyPending"] == nil && NSDictionary(dictionary: applied).isEqual(to: expected), error)
    } else {
      try require(proxyGroups.allSatisfy { matchesRestoredGroup($0, actual, before, applied) }, error)
    }
  }
  return try proxyFingerprint(services, primary)
}

func verifyOwnedProxy(_ port: Int, journal: URL, fixture: IsolatedPreferences? = nil) throws {
  _ = try checkedProxyFingerprint(port, records: readJournal(journal), fixture: fixture)
}

// A saved but disabled endpoint requires two commands. Only a journaled
// intermediate endpoint can be switched off after interruption.
func restoreTarget(_ current: ServiceSettings, _ entry: [String: ServiceSettings]) -> ServiceSettings {
  let before = entry["before"] ?? [:]
  var applied = entry["applied"] ?? [:]
  for kind in ["HTTP", "HTTPS", "SOCKS"] where entry["pendingOff"]?[kind] != nil {
    if !isProxyEnabled(before[kind + "Enable"]) && isProxyEnabled(current[kind + "Enable"])
      && matches(current[kind + "Proxy"], before[kind + "Proxy"])
      && matches(current[kind + "Port"], before[kind + "Port"]) {
      applied[kind + "Proxy"] = before[kind + "Proxy"]
      applied[kind + "Port"] = before[kind + "Port"]
    }
  }
  var restored = restoreFields(current, before, applied)
  for keys in proxyGroups where entry["manual"]?[keys[0]] != nil {
    for key in keys { restored[key] = current[key] }
  }
  return restored
}

func interruptedTarget(_ current: ServiceSettings, _ entry: [String: ServiceSettings]) -> ServiceSettings {
  let original = entry["before"] ?? [:]
  let fields = entry["applied"] ?? [:]
  var retry = current
  for keys in proxyGroups where entry["manual"]?[keys[0]] == nil {
    let kind = String(keys[0].dropLast("Enable".count))
    let pendingOff = entry["pendingOff"]?[kind] != nil
    let restoring = entry["restoring"]?[keys[0]] != nil
    if !pendingOff && !restoring && entry["pending"] == nil { continue }
    var expected = original
    if pendingOff && isProxyEnabled(current[keys[0]]) {
      expected[keys[0]] = 1
    } else if restoring && !isProxyEnabled(current[keys[0]]) && !isProxyEnabled(original[keys[0]]) {
      // networksetup can leave a disabled loopback endpoint in place of
      // the originally absent host and port.
      expected[keys[0]] = current[keys[0]]
      if keys.count == 3 && original[keys[1]] == nil && current[keys[1]] != nil {
        for key in keys.dropFirst() { expected[key] = fields[key] }
      }
    }
    if sameGroup(keys, current, expected) {
      for key in keys where fields[key] != nil { retry[key] = fields[key] }
    }
  }
  return retry
}

// A committed preference can precede the dynamic view consumed by clients.
// Observe it after releasing the preferences lock, without reapplying settings.
func waitForPublishedProxy(
  _ port: Int,
  read: () -> ServiceSettings? = { SCDynamicStoreCopyProxies(nil) as? ServiceSettings }
) throws {
  let expected = proxyFields(port)
  for delay: useconds_t in [0, 10_000, 20_000, 40_000, 80_000, 160_000, 320_000, 400_000] {
    if delay != 0 { usleep(delay) }
    if let actual = read(), matchesExpectedProxyState(actual, expected) { return }
  }
  throw PlatformError.message("系统代理尚未生效，请检查当前网络后重试")
}

func proxySession(journal: URL) {
  let authorization = ProxyAuthorization()
  while let command = readLine() {
    autoreleasepool {
      let parts = command.split(separator: " ")
      do {
        var reply = "ok"
        if command == "restore" {
          if let fingerprint = try changeProxy(nil, journalURL: journal, authorization: authorization, interactive: mayPromptForProxy(parts[0])) {
            reply += " " + fingerprint
          }
        } else {
          guard parts.count == 2 || (parts.count == 3 && parts[0] == "resume"),
            ["enable", "resume", "rebind", "verify"].contains(parts[0]),
            let port = Int(parts[1]), (1...65535).contains(port)
          else { throw PlatformError.message("无效的系统代理操作") }
          if parts[0] == "verify" {
            try verifyOwnedProxy(port, journal: journal)
          } else {
            try changeProxy(port, journalURL: journal, rebind: parts[0] == "rebind",
              authorization: authorization, interactive: mayPromptForProxy(parts[0]),
              expectedFingerprint: parts.count == 3 ? String(parts[2]) : nil)
          }
          if parts[0] == "rebind" {
            // No active service while offline. Never retry a write to force publication.
            if !(try primaryServiceIDs()).isEmpty {
              try verifyOwnedProxy(port, journal: journal)
              try waitForPublishedProxy(port)
            }
          } else {
            try waitForPublishedProxy(port)
          }
        }
        print(reply)
      } catch PlatformError.message(let message) {
        print("error " + message)
      } catch {
        print("error 无法读写代理恢复记录")
      }
      fflush(stdout)
    }
  }
}

// networksetup addresses the current location by name. Only an existing
// non-interactive right can restore an inactive location, by service ID.
func restoreInactiveServices(
  _ entries: Journal, _ authorization: ProxyPreferenceAuthorizer, _ fixture: IsolatedPreferences?
) -> Set<String> {
  guard !entries.isEmpty, fixture == nil || !(authorization is ProxyAuthorization),
    let prefs = try? authorization.preferences(interactive: false),
    fixture != nil || SCPreferencesLock(prefs, false)
  else { return [] }
  defer { if fixture == nil { SCPreferencesUnlock(prefs) } }
  SCPreferencesSynchronize(prefs)
  guard let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService] else { return [] }
  let activeIDs = Set(services.compactMap { SCNetworkServiceGetServiceID($0) as String? })
  var changed: [String: ServiceSettings] = [:]
  for (id, entry) in entries where !activeIDs.contains(id) {
    guard let service = SCNetworkServiceCopy(prefs, id as CFString),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies)
    else { continue }
    let live = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
    let target = restoreTarget(live, entry)
    if !NSDictionary(dictionary: live).isEqual(to: target)
      && SCNetworkProtocolSetConfiguration(proto, target as CFDictionary) {
      changed[id] = target
    }
  }
  guard !changed.isEmpty else { return [] }
  // Inactive locations take effect when selected. Applying the active
  // configuration here would also reload unrelated live services.
  if let fixture {
    do { try fixture.commit(prefs) } catch { return [] }
  } else if !SCPreferencesCommitChanges(prefs) { return [] }
  SCPreferencesSynchronize(prefs)
  return Set(changed.compactMap { id, expected in
    guard let service = SCNetworkServiceCopy(prefs, id as CFString),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
      let actual = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings,
      NSDictionary(dictionary: actual).isEqual(to: expected)
    else { return nil }
    return id
  })
}

@discardableResult
func changeProxy(
  _ port: Int?, journalURL: URL, fixture: IsolatedPreferences? = nil,
  rebind: Bool = false, authorization: ProxyPreferenceAuthorizer = ProxyAuthorization(),
  interactive: Bool = true, expectedFingerprint: String? = nil, useNetworksetup: Bool? = nil,
  deferredOnly: Bool = false, networksetup: NetworksetupRunner = runSystemNetworksetup
) throws -> String? {
  let fm = FileManager.default
  func records() throws -> Journal {
    try fm.fileExists(atPath: journalURL.path) ? readJournal(journalURL) : [:]
  }
  var existing = try records()
  if port == nil && existing.isEmpty { return nil }
  let returning = rebind ? existing.filter { $0.value["deferred"] != nil } : [:]
  if port != nil {
    let hasActive = existing.values.contains { $0["deferred"] == nil }
    try require(rebind == hasActive, "系统代理恢复记录已变化，请先停止")
    if existing.values.contains(where: { $0["deferred"] != nil }) {
      // A previously inactive location may have become current while stopped
      // or running on a different port. Restore it before taking a new snapshot.
      try changeProxy(nil, journalURL: journalURL, fixture: fixture, authorization: authorization,
        interactive: false, useNetworksetup: useNetworksetup, deferredOnly: true, networksetup: networksetup)
      existing = try records()
    }
  }
  var saved = existing.filter { deferredOnly ? $0.value["deferred"] != nil : port == nil || $0.value["deferred"] == nil }
  let retained = existing.filter { saved[$0.key] == nil }
  var needsApply = saved.values.contains { $0["applyPending"] != nil }
  let interrupted = needsApply || saved.values.contains { $0["pending"] != nil || $0["pendingOff"] != nil || $0["restoring"] != nil }
  var staged = saved
  if rebind, let port {
    let expected = proxyFields(port)
    try require(saved.values.allSatisfy {
      NSDictionary(dictionary: $0["applied"] ?? [:]).isEqual(to: expected)
    }, "代理端口已变化，请重新连接")
    let primary = try fixture.map { [$0.service] + $0.additionalServices } ?? primaryServiceIDs()
    // Repeated wake and address changes must never rewrite user edits.
    if !interrupted && (primary.isEmpty || Set(primary) == Set(saved.keys)) { return nil }
  }

  guard let readPrefs = SCPreferencesCreate(nil, "YouYu" as CFString, fixture?.file.path as CFString?)
  else { throw PlatformError.message("无法读取网络设置") }
  SCPreferencesSynchronize(readPrefs)
  guard let set = SCNetworkSetCopyCurrent(readPrefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else {
    throw PlatformError.message("找不到网络服务")
  }
  let locationIDs = Set(services.compactMap { SCNetworkServiceGetServiceID($0) as String? })
  if deferredOnly && locationIDs.isDisjoint(with: saved.keys) { return nil }
  if port != nil {
    try require(locationIDs.isDisjoint(with: retained.keys), "网络位置已变化，请重试")
  }
  var inactive: Journal = [:]
  var journal: Journal = [:]
  var plan: [ProxyPlanItem] = []
  var failures: [String: Error] = [:]
  if let port {
    let fields = proxyFields(port)
    let primary = try fixture.map { [$0.service] + $0.additionalServices } ?? primaryServiceIDs()
    if let expectedFingerprint {
      let actual = try proxyFingerprint(services, primary)
      try require(actual == expectedFingerprint, "系统代理已变化，请手动连接")
    }
    for service in services {
      let id = SCNetworkServiceGetServiceID(service) as String? ?? ""
      guard primary.contains(id), SCNetworkServiceGetEnabled(service),
        let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
        SCNetworkProtocolGetEnabled(proto)
      else { continue }
      let name = serviceDisplayName(service)
      let before = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
      if var owned = saved[id] {
        if !name.isEmpty { owned["meta"] = ["serviceName": name] }
        let retry = interruptedTarget(before, owned)
        for key in ["pending", "pendingOff", "restoring", "applyPending"] { owned[key] = nil }
        if !NSDictionary(dictionary: before).isEqual(to: retry) {
          plan.append(ProxyPlanItem(serviceID: id, serviceName: name, current: before, target: retry))
        }
        journal[id] = owned
        continue
      }
      var beforeSnapshot = before.filter { fields[$0.key] != nil }
      beforeSnapshot["ProxyAutoConfigURLString"] = before["ProxyAutoConfigURLString"]
      var entry: [String: ServiceSettings] = ["before": beforeSnapshot, "applied": fields]
      if !name.isEmpty { entry["meta"] = ["serviceName": name] }
      journal[id] = entry
      var target = before.merging(fields) { _, new in new }
      if let prior = returning[id], let original = prior["before"], let applied = prior["applied"] {
        var manual = prior["manual"] ?? [:]
        for keys in proxyGroups where manual[keys[0]] != nil || !matchesRestoredGroup(keys, before, original, applied) {
          for key in keys { target[key] = before[key] }
          manual[keys[0]] = 1
        }
        if !manual.isEmpty { journal[id]?["manual"] = manual }
      }
      plan.append(ProxyPlanItem(serviceID: id, serviceName: name, current: before, target: target))
    }
    try require(!journal.isEmpty, "当前网络没有可设置的代理服务")
    // Both sides of the handoff remain recoverable until the commit succeeds.
    staged = saved.merging(journal) { old, _ in old }
    if rebind {
      for id in journal.keys where saved[id] == nil { staged[id]?["pending"] = [:] }
    }
  }
  let catalog = SCPreferencesGetValue(readPrefs, "NetworkServices" as CFString) as? [String: ServiceSettings]
  for (id, entry) in saved where journal[id] == nil {
    guard let service = SCNetworkServiceCopy(readPrefs, id as CFString),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies)
    else {
      // A confirmed deletion has nothing to restore. A new service with the
      // same name has an independent ID and must never receive this record.
      if let catalog, catalog[id]?["Proxies"] == nil {
        staged[id] = nil
        continue
      }
      failures[id] = PlatformError.message("原网络服务暂不可用，已保留恢复记录")
      continue
    }
    let current = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
    let restored = restoreTarget(current, entry)
    if !locationIDs.contains(id) {
      let primary = fixture.map { [$0.service] + $0.additionalServices } ?? (try? primaryServiceIDs())
      guard let primary, !primary.contains(id),
        let locations = SCNetworkSetCopyAll(readPrefs) as? [SCNetworkSet],
        locations.contains(where: { location in
          (SCNetworkSetCopyServices(location) as? [SCNetworkService])?.contains {
            SCNetworkServiceGetServiceID($0) as String? == id
          } == true
        })
      else {
        failures[id] = PlatformError.message("原网络服务暂不可用，已保留恢复记录")
        continue
      }
      staged[id] = nil
      saved[id] = nil
      if !NSDictionary(dictionary: current).isEqual(to: restored) {
        inactive[id] = entry
        inactive[id]?["deferred"] = [:]
      }
      continue
    }
    saved[id]?["deferred"] = nil
    staged[id]?["deferred"] = nil
    if !NSDictionary(dictionary: current).isEqual(to: restored) {
      var groups = entry["restoring"] ?? [:]
      for keys in proxyGroups where !sameGroup(keys, current, restored) { groups[keys[0]] = 1 }
      staged[id]?["restoring"] = groups
      plan.append(ProxyPlanItem(serviceID: id, serviceName: serviceDisplayName(service), current: current, target: restored))
    }
  }
  needsApply = staged.values.contains { $0["applyPending"] != nil }
  func persist(_ active: Journal) throws {
    let all = active.merging(retained) { active, _ in active }.merging(inactive) { active, _ in active }
    if all.isEmpty {
      try fm.removeItem(at: journalURL)
    } else {
      try writeJournal(all, to: journalURL)
    }
  }
  func finishJournal() throws -> String? {
    for id in failures.keys { journal[id] = staged[id] }
    for id in restoreInactiveServices(inactive, authorization, fixture) { inactive[id] = nil }
    if port == nil && NSDictionary(dictionary: inactive).isEqual(to: existing) { return nil }
    try persist(journal)
    if let failure = failures.values.first { throw failure }
    guard port == nil && !deferredOnly else { return nil }
    if saved.isEmpty && existing.values.allSatisfy({ $0["deferred"] != nil }) { return nil }
    return (try? checkedProxyFingerprint(nil, records: saved, fixture: fixture)) ?? "changed"
  }
  if plan.isEmpty && !needsApply { return try finishJournal() }

  func verifyPrimary(_ id: String) throws {
    if fixture == nil && journal[id] != nil {
      let primary = try primaryServiceIDs()
      try require(primary.contains(id), "当前网络已切换，请重试")
    }
  }
  let preferNetworksetup = useNetworksetup ?? (fixture == nil)
  var anyNetworksetupMutated = false
  if port != nil { try persist(staged) }
  if preferNetworksetup && !needsApply {
    var fallback: [ProxyPlanItem] = []
    for item in plan {
      let id = item.serviceID
      let enabling = journal[id] != nil
      func compensatePendingOff() {
        guard let entry = staged[id], entry["pendingOff"] != nil,
          let live = try? readNetworksetup(readPrefs, item, enabling: false)
        else { return }
        let original = entry["before"] ?? [:]
        let restore = ProxyPlanItem(serviceID: id, serviceName: item.serviceName,
          current: live, target: restoreTarget(live, entry))
        for command in networksetupCommands(for: restore) where command.arguments.last == "off" {
          let keys = command.keys
          guard keys.count == 3,
            entry["pendingOff"]?[String(keys[0].dropLast("Enable".count))] != nil,
            matches(live[keys[1]], original[keys[1]]), matches(live[keys[2]], original[keys[2]]),
            let actual = try? readNetworksetup(readPrefs, item, enabling: false),
            sameGroup(keys, live, actual)
          else { continue }
          _ = networksetup(command.arguments)
        }
      }
      do {
        var expected = item.current
        var denied = false
        for command in networksetupCommands(for: item, enabling: enabling) {
          let keys = command.keys
          let live = try readNetworksetup(readPrefs, item, enabling: enabling)
          if !sameGroup(keys, live, expected) {
            try require(!enabling, "写入期间系统代理已更改，请重新连接")
            continue
          }
          if let kind = command.pendingOff {
            var groups = staged[id]?["pendingOff"] ?? [:]
            groups[kind] = 1
            staged[id]?["pendingOff"] = groups
            try persist(staged)
            let check = try readNetworksetup(readPrefs, item, enabling: enabling)
            if !sameGroup(keys, check, live) {
              staged[id]?["pendingOff"]?[kind] = nil
              try persist(staged)
              continue
            }
          }
          try verifyPrimary(id)
          let result = networksetup(command.arguments)
          if result == networksetupDenied {
            // A refused command may still have written its endpoint.
            let actual = try? readNetworksetup(readPrefs, item, enabling: enabling)
            if actual.map({ sameGroup(keys, $0, live) }) != true { anyNetworksetupMutated = true }
            denied = true
            break
          }
          anyNetworksetupMutated = true
          try require(result == 0, "系统代理命令失败，已保留恢复记录")
          for key in keys { expected[key] = item.target[key] }
          if command.pendingOff != nil { expected[keys[0]] = 1 }
          for attempt in 0..<6 {
            let actual = try readNetworksetup(readPrefs, item, enabling: enabling)
            if isProxyEnabled(actual[keys[0]]) == isProxyEnabled(expected[keys[0]])
              && keys.dropFirst().allSatisfy({ expected[$0] == nil || matches(actual[$0], expected[$0]) }) {
              break
            }
            try require(attempt < 5, "系统代理回读不一致")
            usleep(50_000)
          }
          if command.arguments.last == "off" && keys.count == 3 {
            staged[id]?["pendingOff"]?[String(keys[0].dropLast("Enable".count))] = nil
          }
        }
        if denied {
          compensatePendingOff()
          fallback.append(item)
        } else if enabling {
          try verifyPrimary(id)
          let actual = try readNetworksetup(readPrefs, item, enabling: true)
          try require(matchesExpectedProxyState(actual, item.target)
            && matches(actual["ProxyAutoConfigURLString"], item.target["ProxyAutoConfigURLString"]), "系统代理回读不一致")
        }
      } catch {
        compensatePendingOff()
        failures[id] = error
      }
    }
    if fallback.isEmpty { return try finishJournal() }
    plan = fallback
  }

  let allowInteractive = (port != nil) && interactive && !rebind
  func rollbackUnappliedJournal() {
    guard !anyNetworksetupMutated && failures.isEmpty && !needsApply else { return }
    if port != nil { try? persist(saved) }
  }
  let prefs: SCPreferences
  do {
    if let fixture {
      if preferNetworksetup {
        prefs = try authorization.preferences(interactive: allowInteractive)
      } else {
        guard let p = SCPreferencesCreate(nil, "YouYu" as CFString, fixture.file.path as CFString?)
        else { throw PlatformError.message("无法读取网络设置") }
        prefs = p
      }
    } else if geteuid() == 0 {
      guard let p = SCPreferencesCreate(nil, "YouYu" as CFString, nil)
      else { throw PlatformError.message("无法读取网络设置") }
      prefs = p
    } else {
      prefs = try authorization.preferences(interactive: allowInteractive)
    }
  } catch {
    rollbackUnappliedJournal()
    throw error
  }
  if fixture == nil {
    if !SCPreferencesLock(prefs, true) {
      rollbackUnappliedJournal()
      throw PlatformError.message("无法锁定网络设置")
    }
  }
  defer { if fixture == nil { SCPreferencesUnlock(prefs) } }
  SCPreferencesSynchronize(prefs)
  var changed: [(ProxyPlanItem, ServiceSettings)] = []
  for item in plan {
    let id = item.serviceID
    do {
      try verifyPrimary(id)
      let proto = try serviceProtocol(prefs, item, uniqueName: false, enabling: journal[id] != nil)
      let live = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
      let target: ServiceSettings
      if journal[id] == nil, let entry = staged[id] {
        target = restoreTarget(live, entry)
      } else {
        target = restoreFields(live, item.target, item.current)
        try require(matchesExpectedProxyState(target, item.target)
          && matches(target["ProxyAutoConfigURLString"], item.target["ProxyAutoConfigURLString"]),
          "授权期间系统代理已更改，请重新连接")
      }
      if NSDictionary(dictionary: live).isEqual(to: target) { continue }
      try require(SCNetworkProtocolSetConfiguration(proto, target as CFDictionary), "无法更新网络服务")
      changed.append((item, target))
    } catch {
      failures[id] = error
    }
  }
  if !changed.isEmpty {
    for (item, _) in changed { staged[item.serviceID]?["applyPending"] = [:] }
    try persist(staged)
    if let fixture {
      try fixture.commit(prefs)
    } else {
      try require(SCPreferencesCommitChanges(prefs), "无法写入系统代理，请检查网络设置权限")
    }
  }
  if !changed.isEmpty || needsApply {
    let applied = fixture.map { !$0.failApply } ?? SCPreferencesApplyChanges(prefs)
    try require(applied, "系统代理设置尚未生效")
  }
  SCPreferencesSynchronize(prefs)
  for (item, expected) in changed {
    do {
      let proto = try serviceProtocol(prefs, item, uniqueName: false, enabling: journal[item.serviceID] != nil)
      let actual = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
      try require(NSDictionary(dictionary: expected).isEqual(to: actual), "系统代理回读不一致")
    } catch {
      failures[item.serviceID] = error
    }
  }
  return try finishJournal()
}
#if !YOUYU_RELEASE
// Exercise the complete transaction against a disposable SystemConfiguration
// preferences file. ApplyChanges is reserved for the real, user-initiated path.
func verifyPreferenceTransaction() throws {
  let fm = FileManager.default
  let directory = fm.temporaryDirectory.appendingPathComponent(UUID().uuidString)
  try fm.createDirectory(
    at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
  defer { try? fm.removeItem(at: directory) }
  let file = directory.appendingPathComponent("network.plist")
  let journal = directory.appendingPathComponent("ownership.plist")
  guard let p = SCPreferencesCreate(nil, "YouYu isolated check" as CFString, file.path as CFString),
    let set = SCNetworkSetCreate(p),
    let interfaces = SCNetworkInterfaceCopyAll() as? [SCNetworkInterface],
    let iface = interfaces.first(where: { SCNetworkInterfaceGetBSDName($0) != nil }),
    let net = SCNetworkServiceCreate(p, iface),
    let id = SCNetworkServiceGetServiceID(net) as String?,
    let second = SCNetworkServiceCreate(p, iface),
    let nextID = SCNetworkServiceGetServiceID(second) as String?
  else { throw PlatformError.message("无法创建隔离网络服务") }
  try require(
    SCNetworkServiceEstablishDefaultConfiguration(net) && SCNetworkSetAddService(set, net)
      && SCNetworkServiceEstablishDefaultConfiguration(second) && SCNetworkSetAddService(set, second)
      && SCNetworkSetSetCurrent(set), "无法初始化隔离配置")
  guard let proto = SCNetworkServiceCopyProtocol(net, kSCNetworkProtocolTypeProxies),
        let next = SCNetworkServiceCopyProtocol(second, kSCNetworkProtocolTypeProxies) else {
    throw PlatformError.message("隔离配置缺少代理协议")
  }
  let original: ServiceSettings = [
    "HTTPEnable": 1, "HTTPProxy": "existing.example", "HTTPPort": 3128,
    "ExceptionsList": ["localhost"],
  ]
  try require(
    SCNetworkProtocolSetConfiguration(proto, original as CFDictionary), "无法写入隔离代理 (\(SCError()))")
  let other: ServiceSettings = ["ExceptionsList": ["test.invalid"]]
  try require(SCNetworkProtocolSetConfiguration(next, other as CFDictionary), "无法写入第二个服务")
  let isolated = IsolatedPreferences(file: file, service: id)
  if geteuid() != 0 {
    // Verify the actual permission boundary, without requesting elevation.
    try require(!SCPreferencesLock(p, false) && SCError() == kSCStatusAccessError,
                "隔离环境意外获得了系统偏好锁")
    try require(!SCPreferencesCommitChanges(p) && SCError() == kSCStatusAccessError
                && !fm.fileExists(atPath: file.path), "未授权提交没有被系统拒绝")
  } else {
    try require(SCPreferencesCommitChanges(p), "无法提交隔离代理")
  }
  try isolated.commit(p)
  try changeProxy(19283, journalURL: journal, fixture: isolated)
  SCPreferencesSynchronize(p)
  var changed = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
  try require(changed["HTTPPort"] as? Int == 19283, "未接管隔离代理")
  changed["HTTPSProxy"] = "manually-changed.example"
  try require(SCNetworkProtocolSetConfiguration(proto, changed as CFDictionary), "无法模拟后续修改")
  try isolated.commit(p)
  try changeProxy(19283, journalURL: journal, fixture: isolated, rebind: true)
  SCPreferencesSynchronize(p)
  let stillEdited = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
  try require(stillEdited["HTTPSProxy"] as? String == "manually-changed.example",
              "重复切网覆盖了手动修改")
  try changeProxy(nil, journalURL: journal, fixture: isolated)
  SCPreferencesSynchronize(p)
  let final = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
  try require(
    final["HTTPProxy"] as? String == "existing.example" && final["HTTPPort"] as? Int == 3128
      && final["HTTPSProxy"] as? String == "manually-changed.example" && final["SOCKSProxy"] == nil
      && final["ExceptionsList"] as? [String] == ["localhost"]
      && !fm.fileExists(atPath: journal.path), "隔离代理恢复失败")

  // Interrupt the handoff after journaling both services but before the
  // preferences commit. An identical follow-up notification must recover.
  try changeProxy(19283, journalURL: journal, fixture: isolated)
  let destination = IsolatedPreferences(file: file, service: nextID)
  var failure = destination
  failure.failCommit = true
  do {
    try changeProxy(19283, journalURL: journal, fixture: failure, rebind: true)
    throw PlatformError.message("跨网卡提交失败却返回成功")
  } catch CocoaError.fileWriteOutOfSpace {}
  SCPreferencesSynchronize(p)
  let prior = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
  try require(prior["HTTPPort"] as? Int == 19283 && fm.fileExists(atPath: journal.path),
              "提交中断后旧服务或恢复记录丢失")
  var edited = other
  edited["HTTPSProxy"] = "manual.invalid"
  edited["HTTPSPort"] = 8080
  edited["HTTPSEnable"] = 1
  try require(SCNetworkProtocolSetConfiguration(next, edited as CFDictionary),
              "无法模拟切网期间的手动更改")
  try isolated.commit(p)
  try changeProxy(19283, journalURL: journal, fixture: destination, rebind: true)
  SCPreferencesSynchronize(p)
  let former = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
  let active = SCNetworkProtocolGetConfiguration(next) as? ServiceSettings ?? [:]
  try require(NSDictionary(dictionary: former).isEqual(to: final)
              && active["HTTPPort"] as? Int == 19283 && active["SOCKSPort"] as? Int == 19283
              && active["HTTPSProxy"] as? String == "manual.invalid",
              "重试没有完成跨网卡代理交接")
  try changeProxy(nil, journalURL: journal, fixture: destination)
  SCPreferencesSynchronize(p)
  let restored = SCNetworkProtocolGetConfiguration(next) as? ServiceSettings ?? [:]
  try require(NSDictionary(dictionary: restored).isEqual(to: edited)
              && !fm.fileExists(atPath: journal.path), "跨网卡恢复未保留第二个服务的原始值")
}

// Exercise the networksetup primary channel, read-back verification, PAC/WPAD
// restoration, cross-NIC handoff, and non-interactive fallback boundaries inside
// a disposable preferences file. Never touches host SystemConfiguration.
func verifyNetworksetupTransaction() throws {
  // Observe the actual Security framework flags without creating any system rights.
  for op: Substring in ["enable", "restore", "resume", "rebind"] {
    for cached in [true, false] {
      var attempts: [AuthorizationFlags] = []
      let status = networkRights(interactive: mayPromptForProxy(op)) { flags in
        attempts.append(flags)
        return cached || flags.contains(.interactionAllowed) ? errAuthorizationSuccess : errAuthorizationDenied
      }
      let prompt = !cached && op == "enable"
      let expected: [AuthorizationFlags] = prompt ? [[.extendRights], [.extendRights, .interactionAllowed]] : [[.extendRights]]
      try require(attempts == expected && (status == errAuthorizationSuccess) == (cached || prompt),
        "系统代理授权交互边界错误：\(op)")
    }
  }
  let fm = FileManager.default
  let directory = fm.temporaryDirectory.appendingPathComponent(UUID().uuidString)
  try fm.createDirectory(
    at: directory, withIntermediateDirectories: true, attributes: [.posixPermissions: 0o700])
  defer { try? fm.removeItem(at: directory) }
  let file = directory.appendingPathComponent("network.plist")
  let journal = directory.appendingPathComponent("ownership.plist")

  guard let p = SCPreferencesCreate(nil, "YouYu networksetup check" as CFString, file.path as CFString),
    let set = SCNetworkSetCreate(p),
    let interfaces = SCNetworkInterfaceCopyAll() as? [SCNetworkInterface],
    let iface = interfaces.first(where: { SCNetworkInterfaceGetBSDName($0) != nil }),
    let wifi = SCNetworkServiceCreate(p, iface),
    let wifiID = SCNetworkServiceGetServiceID(wifi) as String?,
    let eth = SCNetworkServiceCreate(p, iface),
    let ethID = SCNetworkServiceGetServiceID(eth) as String?
  else { throw PlatformError.message("无法创建隔离网络服务") }

  let wifiName = "YouYu Test Wi-Fi"
  let ethName = "YouYu Test Ethernet"
  try require(
    SCNetworkServiceSetName(wifi, wifiName as CFString)
      && SCNetworkServiceSetName(eth, ethName as CFString)
      && SCNetworkServiceEstablishDefaultConfiguration(wifi) && SCNetworkSetAddService(set, wifi)
      && SCNetworkServiceEstablishDefaultConfiguration(eth) && SCNetworkSetAddService(set, eth)
      && SCNetworkSetSetCurrent(set), "无法初始化隔离网络配置")

  guard let wifiProto = SCNetworkServiceCopyProtocol(wifi, kSCNetworkProtocolTypeProxies),
    let ethProto = SCNetworkServiceCopyProtocol(eth, kSCNetworkProtocolTypeProxies)
  else { throw PlatformError.message("隔离网络配置缺少代理协议") }

  let wifiInitial: ServiceSettings = [
    "HTTPEnable": 1, "HTTPProxy": "existing.example", "HTTPPort": 3128,
    "ProxyAutoConfigEnable": 1, "ProxyAutoConfigURLString": "https://pac.example/proxy.pac",
    "ProxyAutoDiscoveryEnable": 1,
    "ExceptionsList": ["localhost"],
  ]
  let ethInitial: ServiceSettings = [
    "HTTPEnable": 0, "HTTPProxy": "saved-off.example", "HTTPPort": 8888,
    "ExceptionsList": ["eth.invalid"],
  ]
  try require(
    SCNetworkProtocolSetConfiguration(wifiProto, wifiInitial as CFDictionary)
      && SCNetworkProtocolSetConfiguration(ethProto, ethInitial as CFDictionary),
    "无法写入初始隔离代理配置")

  let wifiFixture = IsolatedPreferences(file: file, service: wifiID)
  let ethFixture = IsolatedPreferences(file: file, service: ethID)
  try wifiFixture.commit(p)

  final class MockAuthorizer: ProxyPreferenceAuthorizer {
    let file: URL
    var calls: [Bool] = []
    var denyNonInteractive = false
    init(file: URL) { self.file = file }
    func preferences(interactive: Bool) throws -> SCPreferences {
      calls.append(interactive)
      if denyNonInteractive && !interactive {
        throw PlatformError.message("网络授权已失效，请重新连接")
      }
      guard let prefs = SCPreferencesCreate(nil, "YouYu mock auth" as CFString, file.path as CFString)
      else { throw PlatformError.message("无法读取隔离网络设置") }
      return prefs
    }
  }

  var recordedCommands: [[String]] = []
  var firstPublished: ServiceSettings?
  var forceNetworksetupFail = false
  let mockNetworksetup: NetworksetupRunner = { args in
    recordedCommands.append(args)
    if forceNetworksetupFail { return networksetupDenied }
    guard args.count >= 3,
      let raw = try? Data(contentsOf: file),
      var root = (try? PropertyListSerialization.propertyList(from: raw, format: nil)) as? [String: Any],
      var netServices = root["NetworkServices"] as? [String: [String: Any]]
    else { return 1 }
    let svcName = args[1]
    guard let matchID = netServices.first(where: { ($0.value["UserDefinedName"] as? String) == svcName })?.key,
      var svc = netServices[matchID]
    else { return 1 }
    var proxies = svc["Proxies"] as? ServiceSettings ?? [:]
    switch args[0] {
    case "-setwebproxy" where args.count == 4:
      guard let port = Int(args[3]) else { return 1 }
      proxies["HTTPEnable"] = 1
      proxies["HTTPProxy"] = args[2]
      proxies["HTTPPort"] = port
    case "-setwebproxystate":
      proxies["HTTPEnable"] = (args[2] == "on") ? 1 : 0
    case "-setsecurewebproxy" where args.count == 4:
      guard let port = Int(args[3]) else { return 1 }
      proxies["HTTPSEnable"] = 1
      proxies["HTTPSProxy"] = args[2]
      proxies["HTTPSPort"] = port
    case "-setsecurewebproxystate":
      proxies["HTTPSEnable"] = (args[2] == "on") ? 1 : 0
    case "-setsocksfirewallproxy" where args.count == 4:
      guard let port = Int(args[3]) else { return 1 }
      proxies["SOCKSEnable"] = 1
      proxies["SOCKSProxy"] = args[2]
      proxies["SOCKSPort"] = port
    case "-setsocksfirewallproxystate":
      proxies["SOCKSEnable"] = (args[2] == "on") ? 1 : 0
    case "-setautoproxyurl":
      proxies["ProxyAutoConfigEnable"] = 1
      proxies["ProxyAutoConfigURLString"] = args[2]
    case "-setautoproxystate":
      proxies["ProxyAutoConfigEnable"] = (args[2] == "on") ? 1 : 0
    case "-setproxyautodiscovery":
      proxies["ProxyAutoDiscoveryEnable"] = (args[2] == "on") ? 1 : 0
    default:
      return 1
    }
    svc["Proxies"] = proxies
    netServices[matchID] = svc
    root["NetworkServices"] = netServices
    if firstPublished == nil { firstPublished = proxies }
    guard let out = try? PropertyListSerialization.data(fromPropertyList: root, format: .binary, options: 0),
      (try? out.write(to: file, options: .atomic)) != nil
    else { return 1 }
    return 0
  }

  let auth = MockAuthorizer(file: file)

  // 1. Enable on Wi-Fi via networksetup: zero authorization calls, PAC/WPAD disabled, journal records serviceName.
  try changeProxy(
    19283, journalURL: journal, fixture: wifiFixture, authorization: auth,
    interactive: true, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(auth.calls.isEmpty, "networksetup 启用时意外触发了系统授权")
  try require(isProxyEnabled(firstPublished?["HTTPSEnable"]) && firstPublished?["HTTPSPort"] as? Int == 19283,
    "系统代理在 HTTPS 就绪前发布了其他协议")
  try require(
    recordedCommands.contains(["-setwebproxy", wifiName, "127.0.0.1", "19283"])
      && recordedCommands.contains(["-setsecurewebproxy", wifiName, "127.0.0.1", "19283"])
      && recordedCommands.contains(["-setsocksfirewallproxy", wifiName, "127.0.0.1", "19283"])
      && recordedCommands.contains(["-setautoproxystate", wifiName, "off"])
      && recordedCommands.contains(["-setproxyautodiscovery", wifiName, "off"]),
    "networksetup 启用命令不完整")
  let savedJournal = try readJournal(journal)
  try require(
    savedJournal[wifiID].map(savedServiceName) == wifiName
      && savedJournal[wifiID]?["before"]?["ProxyAutoConfigURLString"] as? String == "https://pac.example/proxy.pac",
    "账本未保存服务名或 PAC URL")

  try verifyOwnedProxy(19283, journal: journal, fixture: wifiFixture)
  SCPreferencesSynchronize(p)
  var events: [[String]] = []
  try writeInitialNetworkEvent([wifiID], "en0", journal: journal) { ids, _ in events.append(ids) }
  try writeInitialNetworkEvent([ethID], "en9", journal: journal) { ids, _ in events.append(ids) }
  try require(events == [[wifiID], [], [ethID]], "网络监听未区分同网启动与首次通知前切换")
  let ready = SCNetworkProtocolGetConfiguration(wifiProto) as? ServiceSettings ?? [:]
  var stale = ready
  stale["HTTPSPort"] = 19282
  var pacActive = ready
  pacActive["ProxyAutoConfigEnable"] = 1
  var snapshots: [ServiceSettings?] = [nil, stale, pacActive, ready]
  try waitForPublishedProxy(19283) { snapshots.isEmpty ? nil : snapshots.removeFirst() }
  try require(snapshots.isEmpty, "误认尚未生效的系统代理")
  do {
    try waitForPublishedProxy(19283) { stale }
    throw PlatformError.message("错误接受旧系统端口")
  } catch PlatformError.message(let msg) where msg.contains("尚未生效") {}
  try require(auth.calls.isEmpty && fm.fileExists(atPath: journal.path), "等待生效不应授权或撤销恢复记录")

  // 2. Manual user edit to HTTPS must survive rebind and restore.
  SCPreferencesSynchronize(p)
  var editedWifi = SCNetworkProtocolGetConfiguration(wifiProto) as? ServiceSettings ?? [:]
  editedWifi["HTTPSProxy"] = "manual-https.example"
  editedWifi["HTTPSPort"] = 8443
  try require(SCNetworkProtocolSetConfiguration(wifiProto, editedWifi as CFDictionary), "无法模拟用户手动修改")
  try wifiFixture.commit(p)
  do {
    try verifyOwnedProxy(19283, journal: journal, fixture: wifiFixture)
    throw PlatformError.message("错误认领手动修改的服务")
  } catch PlatformError.message(let msg) where msg.contains("系统代理已更改") {}

  recordedCommands.removeAll()
  try changeProxy(
    19283, journalURL: journal, fixture: wifiFixture, rebind: true, authorization: auth,
    interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(recordedCommands.isEmpty && auth.calls.isEmpty, "同网卡重复 rebind 不应改写用户设置")

  try changeProxy(
    nil, journalURL: journal, fixture: wifiFixture, authorization: auth,
    interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(auth.calls.isEmpty && !fm.fileExists(atPath: journal.path), "networksetup 恢复触发了授权或未清理账本")
  try require(
    recordedCommands.contains(["-setwebproxy", wifiName, "existing.example", "3128"])
      && recordedCommands.contains(["-setsocksfirewallproxystate", wifiName, "off"])
      && recordedCommands.contains(["-setautoproxyurl", wifiName, "https://pac.example/proxy.pac"])
      && recordedCommands.contains(["-setproxyautodiscovery", wifiName, "on"]),
    "networksetup 恢复命令不完整")
  SCPreferencesSynchronize(p)
  let wifiRestored = SCNetworkProtocolGetConfiguration(wifiProto) as? ServiceSettings ?? [:]
  try require(
    wifiRestored["HTTPProxy"] as? String == "existing.example"
      && (wifiRestored["HTTPPort"] as? NSNumber)?.intValue == 3128
      && isProxyEnabled(wifiRestored["HTTPEnable"])
      && wifiRestored["HTTPSProxy"] as? String == "manual-https.example"
      && (wifiRestored["HTTPSPort"] as? NSNumber)?.intValue == 8443
      && !isProxyEnabled(wifiRestored["SOCKSEnable"])
      && isProxyEnabled(wifiRestored["ProxyAutoConfigEnable"])
      && wifiRestored["ProxyAutoConfigURLString"] as? String == "https://pac.example/proxy.pac"
      && isProxyEnabled(wifiRestored["ProxyAutoDiscoveryEnable"])
      && wifiRestored["ExceptionsList"] as? [String] == ["localhost"],
    "networksetup 恢复未保留用户修改或未完整还原原配置")

  // 3. Cross-NIC switch (Wi-Fi -> Ethernet) and restore including disabled saved host/port.
  recordedCommands.removeAll()
  try changeProxy(
    19284, journalURL: journal, fixture: wifiFixture, authorization: auth,
    interactive: true, useNetworksetup: true, networksetup: mockNetworksetup)
  try changeProxy(
    19284, journalURL: journal, fixture: ethFixture, rebind: true, authorization: auth,
    interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  let switchedJournal = try readJournal(journal)
  try require(
    auth.calls.isEmpty && Set(switchedJournal.keys) == Set([ethID])
      && switchedJournal[ethID].map(savedServiceName) == ethName,
    "跨网卡切换账本未更新到新服务")
  SCPreferencesSynchronize(p)
  let wifiAfterSwitch = SCNetworkProtocolGetConfiguration(wifiProto) as? ServiceSettings ?? [:]
  let ethAfterSwitch = SCNetworkProtocolGetConfiguration(ethProto) as? ServiceSettings ?? [:]
  try require(
    wifiAfterSwitch["HTTPProxy"] as? String == "existing.example"
      && (ethAfterSwitch["HTTPPort"] as? NSNumber)?.intValue == 19284
      && isProxyEnabled(ethAfterSwitch["HTTPEnable"]),
    "跨网卡切换未还原旧网卡或未接管新网卡")

  recordedCommands.removeAll()
  let restoredFingerprint = try changeProxy(
    nil, journalURL: journal, fixture: ethFixture, authorization: auth,
    interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(
    restoredFingerprint?.count == 64 && auth.calls.isEmpty && !fm.fileExists(atPath: journal.path)
      && recordedCommands.contains(["-setwebproxy", ethName, "saved-off.example", "8888"])
      && recordedCommands.contains(["-setwebproxystate", ethName, "off"]),
    "跨网卡停止后未正确还原原已关闭代理")
  SCPreferencesSynchronize(p)
  let ethRestored = SCNetworkProtocolGetConfiguration(ethProto) as? ServiceSettings ?? [:]
  try require(
    !isProxyEnabled(ethRestored["HTTPEnable"])
      && ethRestored["HTTPProxy"] as? String == "saved-off.example"
      && (ethRestored["HTTPPort"] as? NSNumber)?.intValue == 8888,
    "Ethernet 原禁用代理字段未保留")

  try changeProxy(19284, journalURL: journal, fixture: ethFixture, authorization: auth,
    useNetworksetup: true, networksetup: mockNetworksetup)
  do {
    try changeProxy(nil, journalURL: journal, fixture: ethFixture, authorization: auth,
      useNetworksetup: true, networksetup: { args in
        args[0] == "-setwebproxystate" ? 1 : mockNetworksetup(args)
      })
    throw PlatformError.message("恢复中断却返回成功")
  } catch PlatformError.message(let msg) where msg.contains("命令失败") {}
  try require(auth.calls.isEmpty && fm.fileExists(atPath: journal.path), "非权限错误不应请求授权或丢失记录")
  try changeProxy(nil, journalURL: journal, fixture: ethFixture, authorization: auth,
    useNetworksetup: true, networksetup: mockNetworksetup)
  SCPreferencesSynchronize(p)
  let retried = SCNetworkProtocolGetConfiguration(ethProto) as? ServiceSettings ?? [:]
  try require(!isProxyEnabled(retried["HTTPEnable"]) && retried["HTTPProxy"] as? String == "saved-off.example",
    "未恢复中断前的停用状态")

  // A change between the networksetup failure and the preferences lock is user-owned.
  try changeProxy(19284, journalURL: journal, fixture: ethFixture, authorization: auth,
    useNetworksetup: true, networksetup: mockNetworksetup)
  try changeProxy(nil, journalURL: journal, fixture: ethFixture, authorization: auth,
    interactive: false, useNetworksetup: true, networksetup: { _ in
      let changed = mockNetworksetup(["-setsecurewebproxy", ethName, "manual.example", "9000"])
      return changed == 0 ? networksetupDenied : 1
    })
  SCPreferencesSynchronize(p)
  let concurrent = SCNetworkProtocolGetConfiguration(ethProto) as? ServiceSettings ?? [:]
  try require(concurrent["HTTPSProxy"] as? String == "manual.example"
    && !isProxyEnabled(concurrent["HTTPEnable"]) && auth.calls == [false],
    "降级恢复覆盖了授权期间的用户更改")

  func simulate(_ port: Int?, _ fixture: IsolatedPreferences, rebind: Bool = false,
    run: NetworksetupRunner? = nil) throws {
    try changeProxy(port, journalURL: journal, fixture: fixture, rebind: rebind, authorization: auth,
      interactive: false, useNetworksetup: true, networksetup: run ?? mockNetworksetup)
  }
  func read(_ proto: SCNetworkProtocol) -> ServiceSettings {
    SCPreferencesSynchronize(p)
    return SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
  }
  func failOff(_ args: [String]) -> Int32 {
    args[0] == "-setwebproxystate" && args[1] == ethName ? 1 : mockNetworksetup(args)
  }

  // Locations may contain identically named services. Restoring the old one
  // by name would edit the new one, and can never repair the old location.
  let firstWifi = read(wifiProto)
  let firstEth = read(ethProto)
  try simulate(19289, wifiFixture)
  SCPreferencesSynchronize(p)
  guard let other = SCNetworkSetCreate(p), SCNetworkSetRemoveService(set, eth),
    SCNetworkSetAddService(other, eth), SCNetworkSetSetCurrent(other),
    SCNetworkServiceSetName(eth, wifiName as CFString)
  else { throw PlatformError.message("无法模拟切换网络位置") }
  try ethFixture.commit(p)
  auth.denyNonInteractive = true
  auth.calls.removeAll()
  recordedCommands.removeAll()
  try simulate(nil, ethFixture)
  let deferred = try readJournal(journal)
  let idle = try changeProxy(nil, journalURL: journal, fixture: ethFixture,
    authorization: auth, interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(idle == nil && deferred[wifiID]?["deferred"] != nil
    && recordedCommands.isEmpty && auth.calls == [false, false]
    && read(wifiProto)["HTTPPort"] as? Int == 19289
    && NSDictionary(dictionary: read(ethProto)).isEqual(to: firstEth),
    "非当前网络位置阻塞恢复或改写了同名服务")
  do {
    try verifyOwnedProxy(19289, journal: journal, fixture: ethFixture)
    throw PlatformError.message("把延期服务误认为当前接管")
  } catch PlatformError.message(let msg) where msg.contains("系统代理已更改") {}
  try require(SCNetworkServiceSetName(eth, ethName as CFString), "无法还原服务名")
  try ethFixture.commit(p)
  try simulate(19290, ethFixture)
  try verifyOwnedProxy(19290, journal: journal, fixture: ethFixture)
  let fingerprintWithDeferred = try changeProxy(nil, journalURL: journal, fixture: ethFixture,
    authorization: auth, interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(fingerprintWithDeferred?.count == 64, "延期服务影响当前服务更新核验")
  try simulate(19290, ethFixture)
  var edited = read(wifiProto)
  try require(SCNetworkSetSetCurrent(set), "无法切回原网络位置")
  edited["HTTPProxy"] = "changed-while-inactive.invalid"
  edited["HTTPPort"] = 9000
  try require(SCNetworkProtocolSetConfiguration(wifiProto, edited as CFDictionary), "无法修改原网络位置")
  try wifiFixture.commit(p)
  try simulate(19290, wifiFixture, rebind: true)
  try require(read(wifiProto)["HTTPPort"] as? Int == 9000 && read(wifiProto)["HTTPSPort"] as? Int == 19290,
    "切回网络位置覆盖了手动修改或遗失其他协议")
  do {
    try verifyOwnedProxy(19290, journal: journal, fixture: wifiFixture)
    throw PlatformError.message("未识别原网络位置的手动修改")
  } catch PlatformError.message(let msg) where msg.contains("系统代理已更改") {}
  auth.denyNonInteractive = false
  auth.calls.removeAll()
  recordedCommands.removeAll()
  try simulate(nil, wifiFixture)
  let expectedWifi = firstWifi.merging(["HTTPProxy": "changed-while-inactive.invalid", "HTTPPort": 9000]) { _, new in new }
  try require(auth.calls == [false] && !fm.fileExists(atPath: journal.path)
    && recordedCommands.allSatisfy { $0[1] == wifiName }
    && matchesExpectedProxyState(read(wifiProto), expectedWifi)
    && matchesExpectedProxyState(read(ethProto), firstEth),
    "切回网络位置后未按原服务身份恢复")
  try require(SCNetworkSetRemoveService(other, eth) && SCNetworkSetAddService(set, eth)
    && SCNetworkProtocolSetConfiguration(wifiProto, firstWifi as CFDictionary), "无法还原隔离位置")
  try wifiFixture.commit(p)

  // A failed restore during a handoff can be followed by a return to the
  // old primary service before the next retry.
  try simulate(19284, ethFixture)
  do {
    try simulate(19284, wifiFixture, rebind: true, run: failOff)
    throw PlatformError.message("切网恢复中断却返回成功")
  } catch PlatformError.message(let msg) where msg.contains("命令失败") {}
  let interrupted = try readJournal(journal)
  try require(interrupted[ethID]?["pendingOff"]?["HTTP"] != nil
    && interrupted[wifiID] != nil, "切网中断丢失了两个服务的状态")
  try simulate(19284, ethFixture, rebind: true)
  try verifyOwnedProxy(19284, journal: journal, fixture: ethFixture)
  try simulate(nil, ethFixture)
  try require(!isProxyEnabled(read(ethProto)["HTTPEnable"]), "切回旧网卡后启用了原本停用的代理")

  var both = wifiFixture
  both.additionalServices = [ethID]
  try simulate(19284, both)
  do {
    try simulate(nil, both, run: failOff)
    throw PlatformError.message("多服务恢复中断却返回成功")
  } catch PlatformError.message(let msg) where msg.contains("命令失败") {}
  let remaining = try readJournal(journal)
  try require(Set(remaining.keys) == [ethID] && read(wifiProto)["HTTPProxy"] as? String == "existing.example",
    "异常服务阻塞了其他服务恢复")
  try simulate(nil, both)

  try simulate(19284, ethFixture)
  var interruptedWrite: (Data, Data)?
  do {
    try simulate(nil, ethFixture) { args in
      let status = mockNetworksetup(args)
      guard args[0] == "-setwebproxy" && status == 0 else { return status }
      interruptedWrite = try? (Data(contentsOf: file), Data(contentsOf: journal))
      return 1
    }
    throw PlatformError.message("命令写入后失败却返回成功")
  } catch PlatformError.message(let msg) where msg.contains("命令失败") {}
  try require(!isProxyEnabled(read(ethProto)["HTTPEnable"]), "代理地址命令失败后未及时关闭中间状态")
  try simulate(nil, ethFixture)
  // Replay the persisted state before the interrupted helper could compensate.
  guard let (partial, ledger) = interruptedWrite else { throw PlatformError.message("未捕获恢复断点") }
  try partial.write(to: file, options: .atomic)
  try ledger.write(to: journal, options: .atomic)
  try require(isProxyEnabled(read(ethProto)["HTTPEnable"]), "恢复断点未包含中间状态")
  try simulate(nil, ethFixture)
  try require(matchesExpectedProxyState(read(ethProto), firstEth) && !fm.fileExists(atPath: journal.path),
    "会话中断后未按原记录恢复已关闭的代理")

  do {
    try simulate(19284, wifiFixture) { args in
      args[0] == "-setwebproxy" ? 0 : mockNetworksetup(args)
    }
    throw PlatformError.message("无效命令写入却返回成功")
  } catch PlatformError.message(let msg) where msg.contains("回读不一致") {}
  try require(fm.fileExists(atPath: journal.path), "回读失败丢失了恢复记录")
  try simulate(nil, wifiFixture)

  let fingerprint = try proxyFingerprint([wifi, eth], [wifiID])
  try simulate(19284, wifiFixture)
  let afterManual = try changeProxy(nil, journalURL: journal, fixture: wifiFixture,
    authorization: auth, interactive: false, useNetworksetup: true) { args in
    let result = mockNetworksetup(args)
    if args[0] == "-setwebproxy" {
      _ = mockNetworksetup(["-setsecurewebproxy", wifiName, "manual-during-restore.invalid", "8443"])
      _ = mockNetworksetup(["-setautoproxyurl", wifiName, "https://manual.invalid/pac"])
      _ = mockNetworksetup(["-setautoproxystate", wifiName, "off"])
    }
    return result
  }
  let editedDuringRestore = read(wifiProto)
  try require(afterManual == "changed" && editedDuringRestore["HTTPSProxy"] as? String == "manual-during-restore.invalid"
    && !isProxyEnabled(editedDuringRestore["ProxyAutoConfigEnable"])
    && editedDuringRestore["ProxyAutoConfigURLString"] as? String == "https://manual.invalid/pac",
    "正常恢复路径覆盖了操作期间的手动修改")
  do {
    try changeProxy(19284, journalURL: journal, fixture: wifiFixture, authorization: auth,
      interactive: false, expectedFingerprint: fingerprint, useNetworksetup: true, networksetup: mockNetworksetup)
    throw PlatformError.message("更新恢复覆盖了修改后的代理")
  } catch PlatformError.message(let msg) where msg.contains("系统代理已变化") {}
  try require(!fm.fileExists(atPath: journal.path), "指纹变化时不应创建账本")

  // 4. Fall back only on permission denial:
  //    - enable allows interactive: true
  //    - rebind / resume / restore MUST force interactive: false (never prompt on quit!)
  forceNetworksetupFail = true
  auth.calls.removeAll()
  try changeProxy(
    19285, journalURL: journal, fixture: wifiFixture, authorization: auth,
    interactive: true, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(auth.calls == [true], "networksetup 失败时 enable 降级未使用 interactive: true")

  auth.calls.removeAll()
  try changeProxy(
    19285, journalURL: journal, fixture: ethFixture, rebind: true, authorization: auth,
    interactive: true, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(auth.calls == [false], "networksetup 失败时 rebind 降级绝不能弹窗")

  // Restore with non-interactive auth denied: must fail WITHOUT requesting interactive prompt.
  auth.calls.removeAll()
  auth.denyNonInteractive = true
  do {
    try changeProxy(
      nil, journalURL: journal, fixture: ethFixture, authorization: auth,
      interactive: true, useNetworksetup: true, networksetup: mockNetworksetup)
    throw PlatformError.message("restore 无缓存授权却意外成功")
  } catch PlatformError.message(let msg) where msg == "网络授权已失效，请重新连接" {}
  try require(auth.calls == [false], "restore 降级触发了交互弹窗")

  // Restore with cached non-interactive auth succeeds silently and removes journal.
  auth.calls.removeAll()
  auth.denyNonInteractive = false
  try changeProxy(
    nil, journalURL: journal, fixture: ethFixture, authorization: auth,
    interactive: true, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(auth.calls == [false] && !fm.fileExists(atPath: journal.path), "restore 降级恢复失败")

  // Resume with networksetup failing and non-interactive auth denied: must not prompt and must clean fresh journal.
  auth.calls.removeAll()
  auth.denyNonInteractive = true
  do {
    try changeProxy(
      19285, journalURL: journal, fixture: wifiFixture, authorization: auth,
      interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
    throw PlatformError.message("resume 无缓存授权却意外成功")
  } catch PlatformError.message(let msg) where msg == "网络授权已失效，请重新连接" {}
  try require(
    auth.calls == [false] && !fm.fileExists(atPath: journal.path),
    "resume 失败触发了交互弹窗或遗留了空账本")

  auth.denyNonInteractive = false
  try simulate(19285, ethFixture)
  var applyFailure = ethFixture
  applyFailure.failApply = true
  do {
    try simulate(nil, applyFailure)
    throw PlatformError.message("应用偏好失败却返回成功")
  } catch PlatformError.message(let msg) where msg.contains("尚未生效") {}
  let pending = try readJournal(journal)
  try require(pending[ethID]?["applyPending"] != nil, "应用失败丢失了恢复记录")
  try simulate(nil, ethFixture)
  try require(!fm.fileExists(atPath: journal.path), "应用偏好失败后无法重试")

  forceNetworksetupFail = false
  try simulate(19285, both)
  SCPreferencesSynchronize(p)
  let renamed = "Renamed Wi-Fi"
  try require(SCNetworkServiceSetName(wifi, renamed as CFString)
    && SCNetworkSetRemoveService(set, eth) && SCNetworkServiceRemove(eth),
    "无法模拟服务改名和删除")
  guard let rebuilt = SCNetworkServiceCreate(p, iface),
    SCNetworkServiceSetName(rebuilt, ethName as CFString),
    SCNetworkServiceEstablishDefaultConfiguration(rebuilt), SCNetworkSetAddService(set, rebuilt),
    let replacement = SCNetworkServiceCopyProtocol(rebuilt, kSCNetworkProtocolTypeProxies),
    SCNetworkProtocolSetConfiguration(replacement, proxyFields(19285) as CFDictionary)
  else { throw PlatformError.message("无法模拟同名服务重建") }
  try both.commit(p)
  recordedCommands.removeAll()
  try simulate(nil, both)
  try require(!fm.fileExists(atPath: journal.path)
    && read(wifiProto)["HTTPProxy"] as? String == "existing.example"
    && read(replacement)["HTTPPort"] as? Int == 19285
    && recordedCommands.allSatisfy { $0[1] == renamed },
    "改名服务恢复失败或旧记录覆盖了同名新服务")

}
#endif
func isTunnelOrLoopback(_ iface: String) -> Bool {
  return iface.hasPrefix("utun") || iface.hasPrefix("lo") || iface.hasPrefix("tun")
    || iface.hasPrefix("tap") || iface.hasPrefix("bridge")
}

func resolvePhysicalUplink(_ store: SCDynamicStore) -> String? {
  for family in ["IPv4", "IPv6"] {
    if let iface = (SCDynamicStoreCopyValue(store, "State:/Network/Global/\(family)" as CFString)
      as? ServiceSettings)?["PrimaryInterface"] as? String,
      !iface.isEmpty, !isTunnelOrLoopback(iface)
    {
      return iface
    }
  }
  // When a utun interface owns the global default route, scan enabled physical
  // services in macOS network-set priority order for the highest-priority active uplink.
  guard let prefs = SCPreferencesCreate(nil, "YouYu" as CFString, nil),
    let set = SCNetworkSetCopyCurrent(prefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else { return nil }
  let order = (SCNetworkSetGetServiceOrder(set) as? [String]) ?? []
  let orderedServices: [SCNetworkService] = services.sorted { lhs, rhs in
    let lID = SCNetworkServiceGetServiceID(lhs) as String? ?? ""
    let rID = SCNetworkServiceGetServiceID(rhs) as String? ?? ""
    let lIdx = order.firstIndex(of: lID) ?? Int.max
    let rIdx = order.firstIndex(of: rID) ?? Int.max
    return lIdx < rIdx
  }
  for service in orderedServices {
    guard SCNetworkServiceGetEnabled(service),
      let id = SCNetworkServiceGetServiceID(service) as String?
    else { continue }
    for family in ["IPv4", "IPv6"] {
      if let state = SCDynamicStoreCopyValue(
        store, "State:/Network/Service/\(id)/\(family)" as CFString) as? ServiceSettings,
        let iface = state["InterfaceName"] as? String,
        !iface.isEmpty, !isTunnelOrLoopback(iface)
      {
        return iface
      }
    }
  }
  return nil
}

// Include changes within the same service (DHCP renewal, DNS and DNS64).
// Keep addresses and resolver search domains out of the event stream.
func networkSignatures(_ states: [String: ServiceSettings], _ ids: [String], _ uplink: String)
  -> (route: String, dns: String)
{
  var routes = [String: [String]](), resolvers = [String: [String]]()
  var active = Set(ids.map { "State:/Network/Service/" + $0 })
  active.insert("State:/Network/Global")
  for (key, state) in states where key.hasSuffix("/IPv4") || key.hasSuffix("/IPv6") {
    if !uplink.isEmpty && state["InterfaceName"] as? String == uplink {
      active.insert(String(key.dropLast(5)))
    }
  }
  for service in active {
    for family in ["IPv4", "IPv6"] {
      let key = service + "/" + family
      guard let state = states[key] else { continue }
      for field in ["Router", "PrimaryInterface", "PrimaryService", "InterfaceName"] {
        if let value = state[field] as? String { routes[key + field] = [value] }
      }
      for field in ["Addresses", "SubnetMasks"] {
        if let values = state[field] as? [String] { routes[key + field] = values.sorted() }
      }
    }
    let key = service + "/DNS"
    guard let state = states[key] else { continue }
    for field in ["ServerAddresses", "SearchDomains", "SupplementalMatchDomains"] {
      if let values = state[field] as? [String] { resolvers[key + field] = values }
    }
    if let domain = state["DomainName"] as? String { resolvers[key + "DomainName"] = [domain] }
  }
  func digest(_ fields: [String: [String]]) -> String {
    guard let data = try? JSONSerialization.data(withJSONObject: fields, options: [.sortedKeys]) else { return "" }
    return Data(SHA256.hash(data: data)).base64EncodedString()
  }
  return (digest(routes), digest(resolvers))
}

let networkKeys = ["State:/Network/Global/IPv4", "State:/Network/Global/IPv6", "State:/Network/Global/DNS"]
let networkPatterns = ["State:/Network/Service/[^/]+/(IPv4|IPv6|DNS)"]

func publishServices(_ store: SCDynamicStore, journal: URL? = nil) throws {
  let ids = primaryServiceIDs(store)
  let uplink = resolvePhysicalUplink(store) ?? ""
  let states = SCDynamicStoreCopyMultiple(store, networkKeys as CFArray, networkPatterns as CFArray)
    as? [String: ServiceSettings] ?? [:]
  let signature = networkSignatures(states, ids, uplink)
  try writeInitialNetworkEvent(ids, uplink, journal: journal) { services, interface in
    writeNetworkEvent(services, interface, route: signature.route, dns: signature.dns)
  }
}

// A handoff between enabling the proxy and registering the watcher must not
// become the initial baseline. Reuse the service's existing pending-event path.
func writeInitialNetworkEvent(
  _ ids: [String], _ uplink: String, journal: URL?, emit: ([String], String) -> Void
) throws {
  if let journal, !ids.isEmpty, FileManager.default.fileExists(atPath: journal.path) {
    let active = try readJournal(journal).filter { $0.value["deferred"] == nil }
    if !active.isEmpty && Set(active.keys) != Set(ids) { emit([], "") }
  }
  emit(ids, uplink)
}

// Only the shared service knows if the last handoff committed. Forward each
// OS notification so a later identical one can retry a failed handoff.
func writeNetworkEvent(_ ids: [String], _ uplink: String, route: String = "", dns: String = "") {
  var payload: [String: Any] = ["services": ids, "uplink": uplink]
  if !route.isEmpty { payload["route"] = route }
  if !dns.isEmpty { payload["dns"] = dns }
  guard var data = try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys]) else { return }
  data.append(10)
  FileHandle.standardOutput.write(data)
}
func watchServices(journal: URL?) throws {
  guard
    let store = SCDynamicStoreCreate(
      nil, "YouYu" as CFString, { store, _, _ in try? publishServices(store) }, nil),
    SCDynamicStoreSetNotificationKeys(store, networkKeys as CFArray, networkPatterns as CFArray),
    let source = SCDynamicStoreCreateRunLoopSource(nil, store, 0)
  else { throw PlatformError.message("无法监听网络切换") }
  CFRunLoopAddSource(CFRunLoopGetCurrent(), source, .defaultMode)
  try publishServices(store, journal: journal)
  let audit = CFRunLoopTimerCreateWithHandler(nil, CFAbsoluteTimeGetCurrent() + 30, 30, 0, 0) { _ in
    try? publishServices(store)
  }
  CFRunLoopAddTimer(CFRunLoopGetCurrent(), audit, .defaultMode)
  CFRunLoopRun()
}

#if !YOUYU_RELEASE
// Verify cross-NIC journal handoff and physical-interface filtering logic without
// requiring root or mutating host SystemConfiguration preferences.
func verifyCrossNICTransaction() throws {
  let wifi = "State:/Network/Service/wifi"
  var states: [String: ServiceSettings] = [
    wifi + "/IPv4": ["InterfaceName": "en0", "Addresses": ["192.0.2.2"]],
    wifi + "/DNS": ["ServerAddresses": ["192.0.2.1"]]
  ]
  func sample() -> (route: String, dns: String) { networkSignatures(states, ["tunnel"], "en0") }
  let initial = sample()
  states["State:/Network/Service/other/DNS"] = ["ServerAddresses": ["192.0.2.3"]]
  try require(initial == sample(), "未使用网卡的 DNS 触发了网络切换")
  states[wifi + "/DNS"] = ["ServerAddresses": ["2001:db8::1"]]
  let dns = sample()
  try require(initial.route == dns.route && initial.dns != dns.dns, "未区分单独的 DNS 变化")
  states[wifi + "/IPv4"]?["Addresses"] = ["192.0.2.4"]
  try require(dns.route != sample().route && dns.dns == sample().dns, "同一服务更换地址未被识别")

  try require(
    !isTunnelOrLoopback("en0") && !isTunnelOrLoopback("en9")
      && isTunnelOrLoopback("utun30") && isTunnelOrLoopback("lo0")
      && isTunnelOrLoopback("tun0") && isTunnelOrLoopback("bridge100"),
    "物理网卡过滤规则校验失败")
  // Simulate NIC A (Wi-Fi en0) enabled -> switched to NIC B (Ethernet en9) -> stopped.
  let beforeA: ServiceSettings = ["HTTPProxy": "corp.local", "HTTPEnable": 1, "HTTPPort": 8080]
  let appliedA = proxyFields(19101)
  let currentA = beforeA.merging(appliedA) { _, new in new }
  // Step 1: restore NIC A before switching to NIC B
  let restoredA = restoreFields(currentA, beforeA, appliedA)
  try require(
    restoredA["HTTPProxy"] as? String == "corp.local" && restoredA["HTTPPort"] as? Int == 8080
      && restoredA["SOCKSProxy"] == nil && restoredA["HTTPSProxy"] == nil,
    "跨网卡切换后旧网卡恢复失败")
  // Step 2: enable NIC B, then stop and restore NIC B
  let beforeB: ServiceSettings = ["ExceptionsList": ["localhost"]]
  let appliedB = proxyFields(19102)
  let currentB = beforeB.merging(appliedB) { _, new in new }
  try require(currentB["HTTPPort"] as? Int == 19102 && currentB["SOCKSPort"] as? Int == 19102, "新网卡未接管代理")
  let restoredB = restoreFields(currentB, beforeB, appliedB)
  try require(
    restoredB["HTTPPort"] == nil && restoredB["SOCKSPort"] == nil
      && restoredB["ExceptionsList"] as? [String] == ["localhost"],
    "跨网卡停止后新网卡恢复失败")
}
#endif
do {
  let args = Array(CommandLine.arguments.dropFirst())
  switch args.first {
  case "check-target": try checkProxyTarget()
  case "proxy-url": print(try currentSystemProxyURL())
  case "proxy-fingerprint": print(try currentProxyFingerprint())
  case "uplink":
    guard let store = SCDynamicStoreCreate(nil, "YouYu" as CFString, nil, nil) else {
      throw PlatformError.message("无法读取网络接口")
    }
    guard let active = resolvePhysicalUplink(store) else {
      throw PlatformError.message("没有可用网络接口")
    }
    print(active)
  case "watch": try watchServices(journal: args.count == 2 ? URL(fileURLWithPath: args[1]) : nil)
  case "key", "read-key": FileHandle.standardOutput.write(try encryptionKey(create: args.first == "key"))
  case "proxy-session" where args.count == 2:
    proxySession(journal: URL(fileURLWithPath: args[1]))
#if !YOUYU_RELEASE
  case "verify-preferences": try verifyPreferenceTransaction()
  case "verify-networksetup": try verifyNetworksetupTransaction()
  case "verify-cross-nic":
    try verifyCrossNICTransaction()
    // Failure, retry and a further notification after success in check.mjs.
    for _ in 0..<3 { writeNetworkEvent(["ethernet"], "en9") }
  case "verify-restore":
    let applied = proxyFields(19374)
    let before: ServiceSettings = ["HTTPProxy": "original", "HTTPEnable": 0, "HTTPPort": 3128]
    var edited = applied
    edited["HTTPSProxy"] = "user-choice"
    edited["ExceptionsList"] = ["localhost"]
    let result = restoreFields(edited, before, applied)
    try require(
      result["HTTPProxy"] as? String == "original"
        && result["HTTPSProxy"] as? String == "user-choice" && result["SOCKSEnable"] == nil
        && result["ExceptionsList"] != nil, "恢复检查失败")
#endif
  default: throw PlatformError.message("未知操作")
  }
} catch {
  let message: String
  if case PlatformError.message(let detail) = error {
    message = detail
  } else {
    message = error.localizedDescription
  }
  FileHandle.standardError.write(Data((message + "\n").utf8))
  exit(1)
}
