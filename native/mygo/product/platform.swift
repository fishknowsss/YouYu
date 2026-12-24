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
func restoreFields(
  _ current: ServiceSettings, _ before: ServiceSettings, _ applied: ServiceSettings
) -> ServiceSettings {
  var restored = current
  for keys in [
    ["HTTPEnable", "HTTPProxy", "HTTPPort"], ["HTTPSEnable", "HTTPSProxy", "HTTPSPort"],
    ["SOCKSEnable", "SOCKSProxy", "SOCKSPort"], ["ProxyAutoConfigEnable"],
    ["ProxyAutoDiscoveryEnable"],
  ] {
    if keys.allSatisfy({ matches(current[$0], applied[$0]) }) {
      for key in keys { restored[key] = before[key] }
      if keys == ["ProxyAutoConfigEnable"],
        let beforeURL = before["ProxyAutoConfigURLString"] as? String,
        !beforeURL.isEmpty,
        current["ProxyAutoConfigURLString"] == nil
          || matches(current["ProxyAutoConfigURLString"], beforeURL)
      {
        restored["ProxyAutoConfigURLString"] = beforeURL
      }
    }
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
func networksetupCommands(for item: ProxyPlanItem) -> [[String]] {
  var commands: [[String]] = []
  let specs: [(String, String, String)] = [
    ("HTTP", "-setwebproxy", "-setwebproxystate"),
    ("HTTPS", "-setsecurewebproxy", "-setsecurewebproxystate"),
    ("SOCKS", "-setsocksfirewallproxy", "-setsocksfirewallproxystate"),
  ]
  for (kind, setCmd, stateCmd) in specs {
    let curOn = isProxyEnabled(item.current[kind + "Enable"])
    let curHost = (item.current[kind + "Proxy"] as? String) ?? ""
    let curPort = (item.current[kind + "Port"] as? NSNumber)?.intValue ?? 0
    let wantOn = isProxyEnabled(item.target[kind + "Enable"])
    let wantHost = (item.target[kind + "Proxy"] as? String) ?? ""
    let wantPort = (item.target[kind + "Port"] as? NSNumber)?.intValue ?? 0
    if wantOn {
      if !curOn || curHost != wantHost || curPort != wantPort {
        if !wantHost.isEmpty && wantPort > 0 {
          commands.append([setCmd, item.serviceName, wantHost, String(wantPort)])
        } else {
          commands.append([stateCmd, item.serviceName, "on"])
        }
      }
    } else {
      if !wantHost.isEmpty && wantPort > 0 {
        if curHost != wantHost || curPort != wantPort {
          commands.append([setCmd, item.serviceName, wantHost, String(wantPort)])
          commands.append([stateCmd, item.serviceName, "off"])
        } else if curOn {
          commands.append([stateCmd, item.serviceName, "off"])
        }
      } else if curOn {
        commands.append([stateCmd, item.serviceName, "off"])
      }
    }
  }
  let curPacOn = isProxyEnabled(item.current["ProxyAutoConfigEnable"])
  let curPacURL = (item.current["ProxyAutoConfigURLString"] as? String) ?? ""
  let wantPacOn = isProxyEnabled(item.target["ProxyAutoConfigEnable"])
  let wantPacURL = (item.target["ProxyAutoConfigURLString"] as? String) ?? ""
  if wantPacOn {
    if !wantPacURL.isEmpty && (curPacURL != wantPacURL || !curPacOn) {
      commands.append(["-setautoproxyurl", item.serviceName, wantPacURL])
    } else if !curPacOn {
      commands.append(["-setautoproxystate", item.serviceName, "on"])
    }
  } else if curPacOn {
    commands.append(["-setautoproxystate", item.serviceName, "off"])
  }
  let curAutoDisc = isProxyEnabled(item.current["ProxyAutoDiscoveryEnable"])
  let wantAutoDisc = isProxyEnabled(item.target["ProxyAutoDiscoveryEnable"])
  if curAutoDisc != wantAutoDisc {
    commands.append(["-setproxyautodiscovery", item.serviceName, wantAutoDisc ? "on" : "off"])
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
func verifyNetworksetupReadback(
  _ readPrefs: SCPreferences, _ plan: [ProxyPlanItem],
  attempts: Int = 6, delayMicroseconds: useconds_t = 50_000
) -> Bool {
  for attempt in 0..<attempts {
    SCPreferencesSynchronize(readPrefs)
    var allMatched = true
    for item in plan {
      guard let service = SCNetworkServiceCopy(readPrefs, item.serviceID as CFString),
        let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies)
      else {
        allMatched = false
        break
      }
      let actual = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
      if !matchesExpectedProxyState(actual, item.target) {
        allMatched = false
        break
      }
    }
    if allMatched { return true }
    if attempt + 1 < attempts { usleep(delayMicroseconds) }
  }
  return false
}
func hasUniqueServiceName(_ services: [SCNetworkService], _ name: String) -> Bool {
  guard !name.isEmpty else { return false }
  var count = 0
  for service in services {
    if serviceDisplayName(service) == name { count += 1 }
  }
  return count == 1
}
func primaryServiceIDs() throws -> [String] {
  guard let store = SCDynamicStoreCreate(nil, "YouYu" as CFString, nil, nil) else {
    throw PlatformError.message("无法读取当前网络")
  }
  return ["IPv4", "IPv6"].compactMap {
    (SCDynamicStoreCopyValue(store, "State:/Network/Global/\($0)" as CFString)
      as? ServiceSettings)?["PrimaryService"] as? String
  }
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
        let cached = AuthorizationCopyRights(ref, &rights, nil, [.extendRights], nil)
        if cached == errAuthorizationSuccess || !interactive { return cached }
        return AuthorizationCopyRights(ref, &rights, nil, [.extendRights, .interactionAllowed], nil)
      }
    }
    try require(status == errAuthorizationSuccess, interactive ? "未获得修改网络设置的授权" : "网络授权已失效，请重新连接")
    guard let prefs = SCPreferencesCreateWithAuthorization(nil, "YouYu" as CFString, nil, ref)
    else { throw PlatformError.message("无法读取网络设置") }
    return prefs
  }
}

func verifyOwnedProxy(_ port: Int, journal: URL, fixture: IsolatedPreferences? = nil) throws {
  let records = try readJournal(journal)
  let primary = try fixture.map { [$0.service] } ?? primaryServiceIDs()
  let error = "系统代理已更改，请停止后重新连接"
  guard !records.isEmpty, Set(records.keys) == Set(primary),
    let prefs = SCPreferencesCreate(nil, "YouYu" as CFString, fixture?.file.path as CFString?)
  else { throw PlatformError.message(error) }
  SCPreferencesSynchronize(prefs)
  let expected = proxyFields(port)
  for (id, entry) in records {
    guard entry["pending"] == nil, entry["pendingOff"] == nil, entry["applyPending"] == nil,
      NSDictionary(dictionary: entry["applied"] ?? [:]).isEqual(to: expected),
      let service = SCNetworkServiceCopy(prefs, id as CFString), SCNetworkServiceGetEnabled(service),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies),
      SCNetworkProtocolGetEnabled(proto),
      let actual = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings,
      matchesExpectedProxyState(actual, expected)
    else { throw PlatformError.message(error) }
  }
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
  return restoreFields(current, before, applied)
}

func proxySession(journal: URL) {
  let authorization = ProxyAuthorization()
  while let command = readLine() {
    autoreleasepool {
      let parts = command.split(separator: " ")
      do {
        if command == "restore" {
          try changeProxy(nil, journalURL: journal, authorization: authorization, interactive: false)
        } else {
          guard parts.count == 2, ["enable", "resume", "rebind", "verify"].contains(parts[0]),
            let port = Int(parts[1]), (1...65535).contains(port)
          else { throw PlatformError.message("无效的系统代理操作") }
          if parts[0] == "verify" {
            try verifyOwnedProxy(port, journal: journal)
          } else {
            try changeProxy(port, journalURL: journal, rebind: parts[0] == "rebind",
              authorization: authorization, interactive: parts[0] == "enable")
          }
        }
        print("ok")
      } catch PlatformError.message(let message) {
        print("error " + message)
      } catch {
        print("error 无法读写代理恢复记录")
      }
      fflush(stdout)
    }
  }
}

func changeProxy(
  _ port: Int?, journalURL: URL, fixture: IsolatedPreferences? = nil,
  rebind: Bool = false, authorization: ProxyPreferenceAuthorizer = ProxyAuthorization(),
  interactive: Bool = true, useNetworksetup: Bool? = nil,
  networksetup: NetworksetupRunner = runSystemNetworksetup
) throws {
  let fm = FileManager.default
  if port == nil && !fm.fileExists(atPath: journalURL.path) { return }
  let saved: Journal = (port == nil || rebind) ? try readJournal(journalURL) : [:]
  let needsApply = saved.values.contains { $0["applyPending"] != nil }
  let interrupted = needsApply || saved.values.contains { $0["pending"] != nil || $0["pendingOff"] != nil }
  var staged = saved
  if rebind, let port {
    let expected = proxyFields(port)
    try require(saved.values.allSatisfy {
      NSDictionary(dictionary: $0["applied"] ?? [:]).isEqual(to: expected)
    }, "代理端口已变化，请重新连接")
    let primary = try fixture.map { [$0.service] } ?? primaryServiceIDs()
    // Repeated wake and address changes must never rewrite user edits.
    if primary.isEmpty || (!interrupted && Set(primary) == Set(saved.keys)) { return }
  }
  if port != nil && fixture == nil { try checkProxyTarget() }
  guard let readPrefs = SCPreferencesCreate(nil, "YouYu" as CFString, fixture?.file.path as CFString?)
  else { throw PlatformError.message("无法读取网络设置") }
  SCPreferencesSynchronize(readPrefs)
  guard let set = SCNetworkSetCopyCurrent(readPrefs),
    let services = SCNetworkSetCopyServices(set) as? [SCNetworkService]
  else {
    throw PlatformError.message("找不到网络服务")
  }
  var journal: Journal = [:]
  var plan: [ProxyPlanItem] = []
  if let port {
    try require(rebind || !fm.fileExists(atPath: journalURL.path), "上次的代理设置仍待恢复")
    let fields = proxyFields(port)
    let primary = try fixture.map { [$0.service] } ?? primaryServiceIDs()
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
        owned.removeValue(forKey: "applyPending")
        if owned.removeValue(forKey: "pending") != nil {
          // The handoff was interrupted. Reapply only groups still at their
          // pre-handoff values, preserving any edits made in the meantime.
          let retry = restoreFields(before, fields, owned["before"] ?? [:])
          if !NSDictionary(dictionary: before).isEqual(to: retry) {
            plan.append(ProxyPlanItem(serviceID: id, serviceName: name, current: before, target: retry))
          }
        }
        journal[id] = owned
        continue
      }
      var beforeSnapshot = before.filter { fields[$0.key] != nil }
      if let pacURL = before["ProxyAutoConfigURLString"] as? String, !pacURL.isEmpty {
        beforeSnapshot["ProxyAutoConfigURLString"] = pacURL
      }
      var entry: [String: ServiceSettings] = ["before": beforeSnapshot, "applied": fields]
      if !name.isEmpty { entry["meta"] = ["serviceName": name] }
      journal[id] = entry
      plan.append(
        ProxyPlanItem(
          serviceID: id, serviceName: name, current: before,
          target: before.merging(fields) { _, new in new }))
    }
    try require(!journal.isEmpty, "当前网络没有可设置的代理服务")
    // Both sides of the handoff remain recoverable until the commit succeeds.
    staged = saved.merging(journal) { old, _ in old }
    if rebind {
      for id in journal.keys where saved[id] == nil { staged[id]?["pending"] = [:] }
    }
    try writeJournal(staged, to: journalURL)
  }
  for (id, entry) in saved where journal[id] == nil {
    guard let service = SCNetworkServiceCopy(readPrefs, id as CFString),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies)
    else { throw PlatformError.message("原网络服务暂不可用，已保留恢复记录") }
    var name = serviceDisplayName(service)
    if name.isEmpty { name = savedServiceName(entry) }
    let current = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
    let restored = restoreTarget(current, entry)
    if !NSDictionary(dictionary: current).isEqual(to: restored) {
      plan.append(ProxyPlanItem(serviceID: id, serviceName: name, current: current, target: restored))
    }
  }
  func finishJournal() throws {
    if port == nil {
      try fm.removeItem(at: journalURL)
    } else if rebind {
      try writeJournal(journal, to: journalURL)
    }
  }
  if plan.isEmpty && !needsApply {
    try finishJournal()
    return
  }

  let preferNetworksetup = useNetworksetup ?? (fixture == nil)
  var anyNetworksetupMutated = false
  if preferNetworksetup && !needsApply {
    try require(plan.allSatisfy { hasUniqueServiceName(services, $0.serviceName) },
      "网络服务名不唯一或已变化，已保留恢复记录")
    let setters = ["-setwebproxy": "HTTP", "-setsecurewebproxy": "HTTPS", "-setsocksfirewallproxy": "SOCKS"]
    var denied = false
    commandLoop: for item in plan {
      for cmd in networksetupCommands(for: item) {
        if let kind = setters[cmd[0]], !isProxyEnabled(item.target[kind + "Enable"]) {
          var groups = staged[item.serviceID]?["pendingOff"] ?? [:]
          groups[kind] = 1
          staged[item.serviceID]?["pendingOff"] = groups
          try writeJournal(staged, to: journalURL)
        }
        let result = networksetup(cmd)
        if result == networksetupDenied {
          denied = true
          break commandLoop
        }
        try require(result == 0, "系统代理命令失败，已保留恢复记录")
        anyNetworksetupMutated = true
      }
    }
    if !denied {
      try require(verifyNetworksetupReadback(readPrefs, plan), "系统代理回读不一致")
      try finishJournal()
      return
    }
  }

  let allowInteractive = (port != nil) && interactive && !rebind
  func rollbackUnappliedJournal() {
    guard !anyNetworksetupMutated else { return }
    if port != nil && !rebind {
      try? fm.removeItem(at: journalURL)
    } else if rebind && !saved.isEmpty {
      try? writeJournal(saved, to: journalURL)
    }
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
  var appliedChanges: [(SCNetworkProtocol, ServiceSettings)] = []
  for item in plan {
    guard let service = SCNetworkServiceCopy(prefs, item.serviceID as CFString),
      let proto = SCNetworkServiceCopyProtocol(service, kSCNetworkProtocolTypeProxies)
    else { throw PlatformError.message("网络服务已变化，已保留恢复记录") }
    let live = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
    let target: ServiceSettings
    if journal[item.serviceID] == nil, let entry = staged[item.serviceID] {
      target = restoreTarget(live, entry)
    } else {
      // Only change groups still at their pre-authorization values.
      target = restoreFields(live, item.target, item.current)
      try require(matchesExpectedProxyState(target, item.target), "授权期间系统代理已更改，请重新连接")
    }
    if NSDictionary(dictionary: live).isEqual(to: target) { continue }
    try require(SCNetworkProtocolSetConfiguration(proto, target as CFDictionary), "无法更新网络服务")
    appliedChanges.append((proto, target))
  }
  if let fixture {
    try fixture.commit(prefs)
  } else {
    if !appliedChanges.isEmpty {
      for id in staged.keys { staged[id]?["applyPending"] = [:] }
      try writeJournal(staged, to: journalURL)
      try require(SCPreferencesCommitChanges(prefs), "无法写入系统代理，请检查网络设置权限")
    }
    // Commit can have persisted the desired values before Apply failed.
    // A retry must still apply them before retiring the journal.
    try require(SCPreferencesApplyChanges(prefs), "系统代理设置尚未生效")
    if port != nil && !rebind { try writeJournal(journal, to: journalURL) }
  }
  SCPreferencesSynchronize(prefs)
  for (proto, expected) in appliedChanges {
    let actual = SCNetworkProtocolGetConfiguration(proto) as? ServiceSettings ?? [:]
    try require(NSDictionary(dictionary: expected).isEqual(to: actual), "系统代理回读不一致")
  }
  try finishJournal()
}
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
  try changeProxy(
    nil, journalURL: journal, fixture: ethFixture, authorization: auth,
    interactive: false, useNetworksetup: true, networksetup: mockNetworksetup)
  try require(
    auth.calls.isEmpty && !fm.fileExists(atPath: journal.path)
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
}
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

// A network switch may replace IPv4 while keeping IPv6, or change the physical
// uplink interface (e.g. Wi-Fi en0 <-> USB Ethernet en9) while utun is active.
func publishServices(_ store: SCDynamicStore) {
  let ids = Set(
    ["IPv4", "IPv6"].compactMap {
      (SCDynamicStoreCopyValue(store, "State:/Network/Global/\($0)" as CFString) as? ServiceSettings)?[
        "PrimaryService"] as? String
    }
  ).sorted()
  writeNetworkEvent(ids, resolvePhysicalUplink(store) ?? "")
}

// Only the shared service knows if the last handoff committed. Forward each
// OS notification so a later identical one can retry a failed handoff.
func writeNetworkEvent(_ ids: [String], _ uplink: String) {
  let payload: [String: Any] = ["services": ids, "uplink": uplink]
  guard var data = try? JSONSerialization.data(withJSONObject: payload, options: [.sortedKeys]) else { return }
  data.append(10)
  FileHandle.standardOutput.write(data)
}
func watchServices() throws {
  guard
    let store = SCDynamicStoreCreate(
      nil, "YouYu" as CFString, { store, _, _ in publishServices(store) }, nil),
    SCDynamicStoreSetNotificationKeys(
      store,
      ["State:/Network/Global/IPv4", "State:/Network/Global/IPv6"] as CFArray,
      ["State:/Network/Service/[^/]+/IPv4", "State:/Network/Service/[^/]+/IPv6"] as CFArray),
    let source = SCDynamicStoreCreateRunLoopSource(nil, store, 0)
  else { throw PlatformError.message("无法监听网络切换") }
  CFRunLoopAddSource(CFRunLoopGetCurrent(), source, .defaultMode)
  publishServices(store)
  CFRunLoopRun()
}

// Verify cross-NIC journal handoff and physical-interface filtering logic without
// requiring root or mutating host SystemConfiguration preferences.
func verifyCrossNICTransaction() throws {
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
do {
  let args = Array(CommandLine.arguments.dropFirst())
  switch args.first {
  case "check-target": try checkProxyTarget()
  case "proxy-url": print(try currentSystemProxyURL())
  case "uplink":
    guard let store = SCDynamicStoreCreate(nil, "YouYu" as CFString, nil, nil) else {
      throw PlatformError.message("无法读取网络接口")
    }
    guard let active = resolvePhysicalUplink(store) else {
      throw PlatformError.message("没有可用网络接口")
    }
    print(active)
  case "watch": try watchServices()
  case "key", "read-key": FileHandle.standardOutput.write(try encryptionKey(create: args.first == "key"))
  case "proxy-session" where args.count == 2:
    proxySession(journal: URL(fileURLWithPath: args[1]))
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
