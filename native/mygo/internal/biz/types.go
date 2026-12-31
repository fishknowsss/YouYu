package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Types mirror src/shared/ipc.ts exactly so the existing React frontend and
// persisted Application Support/YouYu JSON files stay 100% compatible.

type FeatureSettings struct {
	AutoRegion                       string `json:"autoRegion,omitempty"`
	AutoFavoritesOnly                bool   `json:"autoFavoritesOnly,omitempty"`
	AutoFailover                     bool   `json:"autoFailover"`
	AIExit                           string `json:"aiExit,omitempty"`
	AINode                           string `json:"aiNode,omitempty"`
	SystemProxyEnabled               bool   `json:"systemProxyEnabled"`
	AdBlockEnabled                   bool   `json:"adBlockEnabled"`
	DNSEnhanced                      bool   `json:"dnsEnhanced"`
	DNSSystemFallback                bool   `json:"dnsSystemFallback"`
	SnifferEnabled                   bool   `json:"snifferEnabled"`
	IPv6Enabled                      bool   `json:"ipv6Enabled"`
	TUNEnabled                       bool   `json:"tunEnabled"`
	StrictRouteEnabled               bool   `json:"strictRouteEnabled"`
	AllowLan                         bool   `json:"allowLan"`
	CustomMixedPort                  int    `json:"customMixedPort"`
	CloseConnectionsOnNodeSwitch     bool   `json:"closeConnectionsOnNodeSwitch"`
	UpdateProxyOnly                  bool   `json:"updateProxyOnly"`
	AutoConnectOnLaunch              bool   `json:"autoConnectOnLaunch"`
	DesktopPetEnabled                bool   `json:"desktopPetEnabled"`
	CloseBehavior                    string `json:"closeBehavior"`
	MenuBarDisplay                   string `json:"menuBarDisplay"`
	ThemePreference                  string `json:"themePreference"`
	SubscriptionRefreshIntervalHours int    `json:"subscriptionRefreshIntervalHours"`
	DelayTestTarget                  string `json:"delayTestTarget"`
	DelayTestTimeoutMs               int    `json:"delayTestTimeoutMs"`
}

type SubscriptionPace struct {
	DailyBytes     float64 `json:"dailyBytes"`
	ElapsedSeconds int64   `json:"elapsedSeconds"`
	ObservedAt     int64   `json:"observedAt"`
}

type SubscriptionUserinfo struct {
	Upload   *int64 `json:"upload,omitempty"`
	Download *int64 `json:"download,omitempty"`
	Total    *int64 `json:"total,omitempty"`
	Expire   *int64 `json:"expire,omitempty"`
}

type SubscriptionProfile struct {
	ID          string                `json:"id"`
	Name        string                `json:"name"`
	Kind        string                `json:"kind"` // "url" | "manual" | "yaml"
	URL         string                `json:"url,omitempty"`
	AllowLocal  bool                  `json:"allowLocal,omitempty"`
	NodeLinks   string                `json:"nodeLinks,omitempty"`
	ContentHash string                `json:"contentHash,omitempty"`
	Userinfo    *SubscriptionUserinfo `json:"userinfo,omitempty"`
	UpdatedAt   string                `json:"updatedAt,omitempty"`
	NodeCount   int                   `json:"nodeCount,omitempty"`
}

type SubscriptionProfileInput struct {
	ID          string `json:"id,omitempty"`
	Name        string `json:"name"`
	Kind        string `json:"kind"`
	URL         string `json:"url,omitempty"`
	AllowLocal  bool   `json:"allowLocal,omitempty"`
	NodeLinks   string `json:"nodeLinks,omitempty"`
	YamlContent string `json:"yamlContent,omitempty"`
	Activate    bool   `json:"activate,omitempty"`
}

type UserRule struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // "DOMAIN" | "DOMAIN-SUFFIX" | "DOMAIN-KEYWORD" | "IP-CIDR" | "PROCESS-NAME" | "PROCESS-PATH"
	Value     string `json:"value"`
	Action    string `json:"action"` // "DIRECT" | "PROXY" | "REJECT"
	CreatedAt string `json:"createdAt,omitempty"`
}

type UserRuleInput struct {
	Type   string `json:"type"`
	Value  string `json:"value"`
	Action string `json:"action"`
}

type ActiveConnection struct {
	ID              string   `json:"id"`
	Host            string   `json:"host"`
	DestinationIP   string   `json:"destinationIP,omitempty"`
	DestinationPort string   `json:"destinationPort"`
	SourceIP        string   `json:"sourceIP,omitempty"`
	Network         string   `json:"network"`
	Type            string   `json:"type,omitempty"`
	Process         string   `json:"process,omitempty"`
	Rule            string   `json:"rule"`
	RulePayload     string   `json:"rulePayload,omitempty"`
	Chains          []string `json:"chains"`
	Upload          int64    `json:"upload"`
	Download        int64    `json:"download"`
	Start           string   `json:"start"`
}

type ConnectionCounters struct {
	ID       string `json:"id"`
	Upload   int64  `json:"up"`
	Download int64  `json:"down"`
}
type ConnectionsSnapshot struct {
	AppIcons      map[string]string    `json:"appIcons,omitempty"`
	Cursor        string               `json:"cursor,omitempty"`
	BasedOn       string               `json:"basedOn,omitempty"`
	Counters      []ConnectionCounters `json:"counters,omitempty"`
	TotalCount    int                  `json:"totalCount,omitempty"`
	UploadTotal   int64                `json:"uploadTotal"`
	DownloadTotal int64                `json:"downloadTotal"`
	Connections   []ActiveConnection   `json:"connections"`
}

type PetWindowPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type AppSettings struct {
	SubscriptionPreferences map[string]SubscriptionPreference `json:"-"`
	FeatureSettings
	SettingsVersion      int                   `json:"settingsVersion"`
	SubscriptionURL      string                `json:"subscriptionUrl"`
	LocalSubscriptionURL string                `json:"-"`
	Subscriptions        []SubscriptionProfile `json:"subscriptions,omitempty"`
	ActiveSubscriptionID string                `json:"activeSubscriptionId,omitempty"`
	FavoriteNodes        []string              `json:"favoriteNodes,omitempty"`
	UserRules            []UserRule            `json:"userRules,omitempty"`
	ControllerSecret     string                `json:"controllerSecret"`
	Mode                 string                `json:"mode"`
	Strategy             string                `json:"strategy"`
	RuleProfile          string                `json:"ruleProfile"`
	SelectedNode         string                `json:"selectedNode"`
	PetWindow            *PetWindowPosition    `json:"petWindow,omitempty"`
}

func (s AppSettings) ActiveSubscription() *SubscriptionProfile {
	if s.ActiveSubscriptionID == "" {
		return nil
	}
	for i := range s.Subscriptions {
		if s.Subscriptions[i].ID == s.ActiveSubscriptionID {
			p := s.Subscriptions[i]
			p.Userinfo = cloneUserinfo(p.Userinfo)
			return &p
		}
	}
	return nil
}

func (s AppSettings) ManualNodeLinks() string {
	active := s.ActiveSubscription()
	if active == nil || active.Kind != "manual" {
		return ""
	}
	return strings.TrimSpace(active.NodeLinks)
}

func (s AppSettings) LocalYAMLID() string {
	active := s.ActiveSubscription()
	if active == nil || active.Kind != "yaml" {
		return ""
	}
	return strings.TrimSpace(active.ID)
}

func (s AppSettings) ActiveAllowLocal() bool {
	active := s.ActiveSubscription()
	return active != nil && active.Kind == "url" && active.AllowLocal
}

func (s AppSettings) HasActiveSource() bool {
	return strings.TrimSpace(s.SubscriptionURL) != "" || s.ManualNodeLinks() != "" || s.LocalYAMLID() != ""
}

func (s AppSettings) EffectiveSourceKey() string {
	if active := s.ActiveSubscription(); active != nil {
		if active.Kind == "manual" && strings.TrimSpace(active.NodeLinks) != "" {
			return "manual:" + active.ID
		}
		if active.Kind == "yaml" && strings.TrimSpace(active.ID) != "" {
			return "yaml:" + active.ID
		}
	}
	return strings.TrimSpace(s.SubscriptionURL)
}

func (s AppSettings) EffectiveSourceFingerprint() string {
	if active := s.ActiveSubscription(); active != nil {
		if active.Kind == "manual" && strings.TrimSpace(active.NodeLinks) != "" {
			sum := sha256.Sum256([]byte(strings.TrimSpace(active.NodeLinks)))
			return "manual:" + active.ID + ":" + hex.EncodeToString(sum[:])
		}
		if active.Kind == "yaml" && strings.TrimSpace(active.ID) != "" {
			return "yaml:" + active.ID + ":" + strings.TrimSpace(active.ContentHash)
		}
		if active.Kind == "url" && strings.TrimSpace(active.URL) != "" {
			if active.AllowLocal {
				return "url:local:" + strings.TrimSpace(active.URL)
			}
			return "url:" + strings.TrimSpace(active.URL)
		}
	}
	if u := strings.TrimSpace(s.SubscriptionURL); u != "" {
		return "url:" + u
	}
	return ""
}

func cloneUserinfo(u *SubscriptionUserinfo) *SubscriptionUserinfo {
	if u == nil {
		return nil
	}
	cp := &SubscriptionUserinfo{}
	if u.Upload != nil {
		v := *u.Upload
		cp.Upload = &v
	}
	if u.Download != nil {
		v := *u.Download
		cp.Download = &v
	}
	if u.Total != nil {
		v := *u.Total
		cp.Total = &v
	}
	if u.Expire != nil {
		v := *u.Expire
		cp.Expire = &v
	}
	return cp
}

func cloneSubscriptionProfiles(in []SubscriptionProfile) []SubscriptionProfile {
	if len(in) == 0 {
		return []SubscriptionProfile{}
	}
	out := make([]SubscriptionProfile, len(in))
	for i, p := range in {
		p.Userinfo = cloneUserinfo(p.Userinfo)
		out[i] = p
	}
	return out
}

type AppSettingsInput struct {
	AINode                           *string        `json:"aiNode,omitempty"`
	AIExit                           *string        `json:"aiExit,omitempty"`
	AutoFailover                     *bool          `json:"autoFailover,omitempty"`
	AutoFavoritesOnly                *bool          `json:"autoFavoritesOnly,omitempty"`
	AutoRegion                       *string        `json:"autoRegion,omitempty"`
	SystemProxyEnabled               *bool          `json:"systemProxyEnabled,omitempty"`
	AdBlockEnabled                   *bool          `json:"adBlockEnabled,omitempty"`
	DNSEnhanced                      *bool          `json:"dnsEnhanced,omitempty"`
	DNSSystemFallback                *bool          `json:"dnsSystemFallback,omitempty"`
	SnifferEnabled                   *bool          `json:"snifferEnabled,omitempty"`
	IPv6Enabled                      *bool          `json:"ipv6Enabled,omitempty"`
	TUNEnabled                       *bool          `json:"tunEnabled,omitempty"`
	AllowLan                         *bool          `json:"allowLan,omitempty"`
	CustomMixedPort                  *int           `json:"customMixedPort,omitempty"`
	CloseConnectionsOnNodeSwitch     *bool          `json:"closeConnectionsOnNodeSwitch,omitempty"`
	UpdateProxyOnly                  *bool          `json:"updateProxyOnly,omitempty"`
	AutoConnectOnLaunch              *bool          `json:"autoConnectOnLaunch,omitempty"`
	DesktopPetEnabled                *bool          `json:"desktopPetEnabled,omitempty"`
	CloseBehavior                    *string        `json:"closeBehavior,omitempty"`
	MenuBarDisplay                   *string        `json:"menuBarDisplay,omitempty"`
	ThemePreference                  *string        `json:"themePreference,omitempty"`
	SubscriptionRefreshIntervalHours *int           `json:"subscriptionRefreshIntervalHours,omitempty"`
	DelayTestTarget                  *string        `json:"delayTestTarget,omitempty"`
	DelayTestTimeoutMs               *int           `json:"delayTestTimeoutMs,omitempty"`
	SubscriptionURL                  *string        `json:"subscriptionUrl,omitempty"`
	Mode                             *string        `json:"mode,omitempty"`
	Strategy                         *string        `json:"strategy,omitempty"`
	RuleProfile                      *string        `json:"ruleProfile,omitempty"`
	SelectedNode                     NullableString `json:"selectedNode,omitempty"`
}

// NullableString distinguishes omitted, explicit null, and string values in JSON.
type NullableString struct {
	Set   bool
	Valid bool
	Value string
}

func (n *NullableString) UnmarshalJSON(data []byte) error {
	n.Set = true
	if string(data) == "null" {
		n.Valid = false
		n.Value = ""
		return nil
	}
	var s string
	if err := jsonUnmarshal(data, &s); err != nil {
		return err
	}
	n.Valid = true
	n.Value = s
	return nil
}

type ProxyNode struct {
	DelayCheckedAt     string  `json:"delayCheckedAt,omitempty"`
	BandwidthMbps      float64 `json:"bandwidthMbps,omitempty"`
	BandwidthCheckedAt string  `json:"bandwidthCheckedAt,omitempty"`
	checkedAt          int64
	Name               string `json:"name"`
	Delay              int    `json:"delay,omitzero"`
	Active             bool   `json:"active,omitzero"`
	Favorite           bool   `json:"favorite,omitzero"`
	Unstable           bool   `json:"unstable,omitzero"`
	TestState          string `json:"testState,omitempty"`
}

type NodeAvailabilitySnapshot struct {
	Status         string `json:"status"`
	TotalCount     int    `json:"totalCount"`
	AvailableCount *int   `json:"availableCount,omitempty"`
	Percent        *int   `json:"percent,omitempty"`
	Tone           string `json:"tone,omitempty"`
	CheckedAt      string `json:"checkedAt,omitempty"`
}

type CurrentNodeHealth struct {
	NodeName       string                   `json:"nodeName"`
	DelayStatus    string                   `json:"delayStatus"`
	Delay          int                      `json:"delay,omitzero"`
	DelayUnstable  bool                     `json:"delayUnstable,omitzero"`
	DelayCheckedAt string                   `json:"delayCheckedAt,omitempty"`
	RouteWarning   string                   `json:"routeWarning,omitempty"`
	Availability   NodeAvailabilitySnapshot `json:"availability"`
}

type StrategyGroup struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Target string `json:"target"`
	Active bool   `json:"active"`
	Now    string `json:"now,omitempty"`
	Delay  int    `json:"delay,omitzero"`
}

type RateSample struct {
	At   int64 `json:"at"`
	Down int64 `json:"down"`
	Up   int64 `json:"up"`
}

type RuntimeStats struct {
	SampledAt         int64 `json:"sampledAt,omitempty"`
	ActiveConnections int   `json:"activeConnections"`
	UploadTotal       int64 `json:"uploadTotal"`
	DownloadTotal     int64 `json:"downloadTotal"`
	UploadPerSecond   int64 `json:"uploadPerSecond"`
	DownloadPerSecond int64 `json:"downloadPerSecond"`
}

type PortChange struct {
	Previous int   `json:"previous"`
	ID       int64 `json:"id"`
}

type NetworkOverview struct {
	Exits        []ServiceExit `json:"exits,omitempty"`
	CheckingExit bool          `json:"checkingExit,omitempty"`
	PublicIP     string        `json:"publicIP,omitempty"`
	Region       string        `json:"region,omitempty"`
	Colo         string        `json:"colo,omitempty"`
	DNSMode      string        `json:"dnsMode,omitempty"`
	DNSEndpoint  string        `json:"dnsEndpoint,omitempty"`
	MixedPort    int           `json:"mixedPort,omitempty"`
	PortChange   *PortChange   `json:"portChange,omitempty"`
	LANAddresses []string      `json:"lanAddresses,omitempty"`
}

type TrafficNodeUsageSummary struct {
	Name       string `json:"name"`
	Upload     int64  `json:"upload"`
	Download   int64  `json:"download"`
	DurationMs int64  `json:"durationMs"`
	LastUsedAt string `json:"lastUsedAt,omitempty"`
}

type TrafficNodeUsageStats struct {
	MostUsed    *TrafficNodeUsageSummary `json:"mostUsed,omitempty"`
	LongestUsed *TrafficNodeUsageSummary `json:"longestUsed,omitempty"`
}

type DailyTraffic struct {
	Date     string `json:"date"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
}

type TrafficHistory struct {
	Today          string         `json:"today"`
	SubscriptionID string         `json:"subscriptionId,omitempty"`
	Days           []DailyTraffic `json:"days"`
}

type UsageQuery struct {
	Scope  string `json:"scope"`
	Period string `json:"period"`
	Until  string `json:"until,omitempty"`
	Hour   *int   `json:"hour,omitempty"`
	App    string `json:"app,omitempty"`
	Offset int    `json:"offset,omitempty"`
}
type UsagePoint struct {
	Icon     string `json:"icon,omitempty"`
	Label    string `json:"label"`
	Upload   int64  `json:"upload"`
	Download int64  `json:"download"`
	Node     string `json:"node,omitempty"`
}
type ProxyUsage struct {
	Today            string       `json:"today"`
	First            string       `json:"first,omitempty"`
	SubscriptionID   string       `json:"subscriptionId,omitempty"`
	Timeline         []UsagePoint `json:"timeline"`
	Apps             []UsagePoint `json:"apps"`
	Destinations     []UsagePoint `json:"destinations"`
	DestinationCount int          `json:"destinationCount"`
	SelectedApp      string       `json:"selectedApp"`
}
type ProxyTotals struct {
	TotalUpload     int64 `json:"totalUpload"`
	TotalDownload   int64 `json:"totalDownload"`
	TodayUpload     int64 `json:"todayUpload"`
	TodayDownload   int64 `json:"todayDownload"`
	AverageDays     int   `json:"averageDays"`
	AverageUpload   int64 `json:"averageUpload"`
	AverageDownload int64 `json:"averageDownload"`
}

type PersistentTrafficStats struct {
	Proxy           *ProxyTotals          `json:"proxy,omitempty"`
	AverageDays     int                   `json:"averageDays,omitzero"`
	AverageDownload int64                 `json:"averageDownload,omitzero"`
	AverageUpload   int64                 `json:"averageUpload,omitzero"`
	TotalUpload     int64                 `json:"totalUpload"`
	TotalDownload   int64                 `json:"totalDownload"`
	TodayUpload     int64                 `json:"todayUpload"`
	TodayDownload   int64                 `json:"todayDownload"`
	NodeUsage       TrafficNodeUsageStats `json:"nodeUsage"`
	LastUpdatedAt   string                `json:"lastUpdatedAt,omitempty"`
}

type RemoteControlConfig struct {
	Version               int      `json:"version"`
	Enabled               bool     `json:"enabled"`
	ConfigSource          string   `json:"configSource,omitempty"`
	CanEditManagedConfig  bool     `json:"canEditManagedConfig,omitzero"`
	SubscriptionURL       string   `json:"subscriptionUrl,omitempty"`
	RuleProfile           string   `json:"ruleProfile,omitempty"`
	PreferredRegion       string   `json:"preferredRegion,omitempty"`
	RegionFallback        string   `json:"regionFallback,omitempty"`
	PreferredNode         string   `json:"preferredNode,omitempty"`
	PreferredStrategy     string   `json:"preferredStrategy,omitempty"`
	DirectRules           []string `json:"directRules"`
	ProxyRules            []string `json:"proxyRules"`
	AnomalyThresholdBytes *int64   `json:"anomalyThresholdBytes,omitempty"`
	UpdatedAt             string   `json:"updatedAt,omitempty"`
}

type ConnectivityTimings struct {
	ConnectMs   *int `json:"connectMs,omitempty"`
	TLSMs       *int `json:"tlsMs,omitempty"`
	FirstByteMs *int `json:"firstByteMs,omitempty"`
	TotalMs     *int `json:"totalMs,omitempty"`
}

type ConnectivityResult struct {
	Key          string              `json:"key"`
	Name         string              `json:"name"`
	URL          string              `json:"url"`
	Category     string              `json:"category,omitempty"`
	Status       string              `json:"status"`
	StatusText   string              `json:"statusText"`
	Reachability string              `json:"reachability,omitempty"`
	CheckedAt    string              `json:"checkedAt,omitempty"`
	HTTPCode     *int                `json:"httpCode,omitempty"`
	FinalURL     string              `json:"finalUrl,omitempty"`
	Region       string              `json:"region,omitempty"`
	IP           string              `json:"ip,omitempty"`
	Colo         string              `json:"colo,omitempty"`
	Timings      ConnectivityTimings `json:"timings"`
	Rule         string              `json:"rule,omitempty"`
	RulePayload  string              `json:"rulePayload,omitempty"`
	Chains       []string            `json:"chains,omitempty"`
	Error        string              `json:"error,omitempty"`
}

type NodeDelayResult struct {
	Name      string `json:"name"`
	Delay     int    `json:"delay,omitzero"`
	Unstable  bool   `json:"unstable,omitzero"`
	TestState string `json:"testState"`
}

type NodeBandwidthResult struct {
	SetupMs        int64   `json:"setupMs,omitempty"`
	SampleBytes    int64   `json:"sampleBytes,omitempty"`
	ShortSample    bool    `json:"shortSample,omitempty"`
	NodeName       string  `json:"nodeName"`
	Bytes          int64   `json:"bytes"`
	DurationMs     int64   `json:"durationMs"`
	BytesPerSecond float64 `json:"bytesPerSecond"`
	Mbps           float64 `json:"mbps"`
	Error          string  `json:"error,omitempty"`
}

type TestTask struct {
	Targets   []string `json:"targets,omitempty"`
	RequestID string   `json:"requestId"`
	Target    string   `json:"target"`
	StartedAt int64    `json:"startedAt"`
}

type TestSession struct {
	TestEpoch  uint64                         `json:"testEpoch,omitempty"`
	RouteEpoch uint64                         `json:"routeEpoch,omitempty"`
	Running    []TestTask                     `json:"running,omitempty"`
	Sites      []ConnectivityResult           `json:"sites,omitempty"`
	Bandwidth  map[string]NodeBandwidthResult `json:"bandwidth,omitempty"`
	Delays     []NodeDelayResult              `json:"delays,omitempty"`
}

type RepairProgress struct {
	RequestID string   `json:"requestId,omitempty"`
	Stage     string   `json:"stage,omitempty"`
	Checks    []string `json:"checks"`
	Summary   string   `json:"summary,omitempty"`
}

type AppDiagnostics struct {
	RecordingUntil  int64           `json:"recordingUntil,omitempty"`
	Repair          *RepairProgress `json:"repair,omitempty"`
	LastError       string          `json:"lastError,omitempty"`
	ErrorCount      int             `json:"errorCount"`
	Logs            []string        `json:"logs"`
	LogCount        int             `json:"logCount"`
	LogCapacity     int             `json:"logCapacity"`
	DroppedLogCount int             `json:"droppedLogCount"`
	IssueKind       string          `json:"issueKind,omitempty"`
}

type AppUpdateSnapshot struct {
	Revision         uint64  `json:"revision"`
	CurrentVersion   string  `json:"currentVersion"`
	BuildChannel     string  `json:"buildChannel"`
	UpdateChannel    string  `json:"updateChannel"`
	Status           string  `json:"status"`
	AvailableVersion string  `json:"availableVersion,omitempty"`
	Percent          float64 `json:"percent,omitzero"`
	Transferred      int64   `json:"transferredBytes,omitzero"`
	Total            int64   `json:"totalBytes,omitzero"`
	CanResume        bool    `json:"canResume,omitempty"`
	DownloadPhase    string  `json:"downloadPhase,omitempty"`
	BytesPerSecond   float64 `json:"bytesPerSecond,omitzero"`
	CheckedAt        string  `json:"checkedAt,omitempty"`
	Message          string  `json:"message,omitempty"`
}

type NodeSelectionNotice struct {
	ID      int    `json:"id"`
	Message string `json:"message"`
}

type AppSnapshot struct {
	TestEpoch            uint64                  `json:"testEpoch"`
	RouteEpoch           uint64                  `json:"routeEpoch,omitempty"`
	DelayBatchID         string                  `json:"delayBatchId,omitempty"`
	SubscriptionDiff     *SubscriptionDiff       `json:"subscriptionDiff,omitempty"`
	SubscriptionTraffic  *PersistentTrafficStats `json:"subscriptionTraffic,omitempty"`
	NodeListUnavailable  bool                    `json:"nodeListUnavailable,omitzero"`
	Status               string                  `json:"status"`
	CurrentNode          string                  `json:"currentNode"`
	Nodes                []ProxyNode             `json:"nodes"`
	ChangeRevision       uint64                  `json:"changeRevision"`
	NodesRevision        uint64                  `json:"nodesRevision,omitzero"`
	NodeHealth           CurrentNodeHealth       `json:"nodeHealth"`
	Strategies           []StrategyGroup         `json:"strategies"`
	Mode                 string                  `json:"mode"`
	Strategy             string                  `json:"strategy"`
	RuleProfile          string                  `json:"ruleProfile"`
	Features             FeatureSettings         `json:"features"`
	Runtime              RuntimeStats            `json:"runtime"`
	Network              NetworkOverview         `json:"network,omitempty"`
	Traffic              PersistentTrafficStats  `json:"traffic"`
	NodeSelectionNotice  *NodeSelectionNotice    `json:"nodeSelectionNotice,omitempty"`
	SubscriptionURL      string                  `json:"subscriptionUrl"`
	SubscriptionRevision int                     `json:"subscriptionRevision"`
	Subscriptions        []SubscriptionProfile   `json:"subscriptions"`
	ActiveSubscriptionID string                  `json:"activeSubscriptionId,omitempty"`
	SubscriptionUserinfo *SubscriptionUserinfo   `json:"subscriptionUserinfo,omitempty"`
	SubscriptionPace     *SubscriptionPace       `json:"subscriptionPace,omitempty"`
	FavoriteNodes        []string                `json:"favoriteNodes"`
	UserRules            []UserRule              `json:"userRules"`
	OpenAtLogin          *bool                   `json:"openAtLogin,omitempty"`
	Update               AppUpdateSnapshot       `json:"update"`
	Diagnostics          AppDiagnostics          `json:"diagnostics"`
}

type OperationRequest struct {
	RequestID string `json:"requestId"`
}

type DiagnosticExportPayload struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

type KernelLogEntry struct {
	Seq     uint64 `json:"seq"`
	At      string `json:"at"`
	Level   string `json:"level"`
	Message string `json:"message"`
}

type KernelLogsSnapshot struct {
	Level   string           `json:"level"`
	Entries []KernelLogEntry `json:"entries"`
}

type RuleMatchInput struct {
	Target      string `json:"target"`
	Process     string `json:"process,omitempty"`
	ProcessPath string `json:"processPath,omitempty"`
}

type RuleMatchResult struct {
	Inferred     bool     `json:"inferred,omitempty"`
	Target       string   `json:"target"`
	Mode         string   `json:"mode"`
	RuleProfile  string   `json:"ruleProfile"`
	Matched      bool     `json:"matched"`
	RuleType     string   `json:"ruleType"`
	RulePayload  string   `json:"rulePayload,omitempty"`
	Policy       string   `json:"policy"`
	ResolvedNode string   `json:"resolvedNode,omitempty"`
	Chain        []string `json:"chain"`
	Source       string   `json:"source"`
	Note         string   `json:"note,omitempty"`
}

type RuntimePorts struct {
	MixedPort      int
	ControllerPort int
	DNSPort        int
}

type NodeSelectionPolicy struct {
	passive         bool
	excluded        map[string]bool
	favorites       map[string]bool
	history         map[string]selectionHistory
	since           int64
	PreferredRegion string
	RegionFallback  string
}

type SubscriptionPreference struct {
	SelectedNode  string   `json:"selectedNode,omitempty"`
	Strategy      string   `json:"strategy,omitempty"`
	FavoriteNodes []string `json:"favoriteNodes,omitempty"`
	AIExit        string   `json:"aiExit,omitempty"`
	AINode        string   `json:"aiNode,omitempty"`
}

type SubscriptionDiff struct {
	Added        []string `json:"added"`
	Removed      []string `json:"removed"`
	PreviousNode string   `json:"previousNode,omitempty"`
	CurrentNode  string   `json:"currentNode,omitempty"`
	UpdatedAt    string   `json:"updatedAt,omitempty"`
	CanRestore   bool     `json:"canRestore"`
	Pending      bool     `json:"pending,omitempty"`
}

type ServiceExit struct {
	Service string `json:"service"`
	Node    string `json:"node"`
}

type RuntimeEvent struct {
	ID         string `json:"id"`
	At         string `json:"at"`
	Level      string `json:"level"`
	Category   string `json:"category"`
	Stage      string `json:"stage"`
	Message    string `json:"message"`
	Before     string `json:"before,omitempty"`
	After      string `json:"after,omitempty"`
	Reason     string `json:"reason,omitempty"`
	Error      string `json:"error,omitempty"`
	DurationMs int64  `json:"durationMs,omitempty"`
	Attempt    int    `json:"attempt,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
}

type BackupPreview struct {
	Unchanged bool   `json:"unchanged,omitempty"`
	Token     string `json:"token,omitempty"`
	CreatedAt string `json:"createdAt,omitempty"`
	Profiles  int    `json:"profiles"`
	Rules     int    `json:"rules"`
	Favorites int    `json:"favorites"`
	Canceled  bool   `json:"canceled"`
}
