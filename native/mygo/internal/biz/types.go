package biz

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

// Types mirror src/shared/ipc.ts exactly so the existing React frontend and
// persisted Application Support/YouYu JSON files stay 100% compatible.

type FeatureSettings struct {
	SystemProxyEnabled               bool   `json:"systemProxyEnabled"`
	AdBlockEnabled                   bool   `json:"adBlockEnabled"`
	DNSEnhanced                      bool   `json:"dnsEnhanced"`
	SnifferEnabled                   bool   `json:"snifferEnabled"`
	TUNEnabled                       bool   `json:"tunEnabled"`
	StrictRouteEnabled               bool   `json:"strictRouteEnabled"`
	AllowLan                         bool   `json:"allowLan"`
	CustomMixedPort                  int    `json:"customMixedPort"`
	CloseConnectionsOnNodeSwitch     bool   `json:"closeConnectionsOnNodeSwitch"`
	AutoConnectOnLaunch              bool   `json:"autoConnectOnLaunch"`
	DesktopPetEnabled                bool   `json:"desktopPetEnabled"`
	CloseBehavior                    string `json:"closeBehavior"`
	MenuBarDisplay                   string `json:"menuBarDisplay"`
	ThemePreference                  string `json:"themePreference"`
	SubscriptionRefreshIntervalHours int    `json:"subscriptionRefreshIntervalHours"`
	DelayTestTarget                  string `json:"delayTestTarget"`
	DelayTestTimeoutMs               int    `json:"delayTestTimeoutMs"`
}

type SubscriptionUserinfo struct {
	Upload   *int64 `json:"upload,omitempty"`
	Download *int64 `json:"download,omitempty"`
	Total    *int64 `json:"total,omitempty"`
	Expire   *int64 `json:"expire,omitempty"`
}

type SubscriptionProfile struct {
	ID        string                `json:"id"`
	Name      string                `json:"name"`
	Kind      string                `json:"kind"` // "url" | "manual"
	URL       string                `json:"url,omitempty"`
	NodeLinks string                `json:"nodeLinks,omitempty"`
	Userinfo  *SubscriptionUserinfo `json:"userinfo,omitempty"`
	UpdatedAt string                `json:"updatedAt,omitempty"`
	NodeCount int                   `json:"nodeCount,omitempty"`
}

type SubscriptionProfileInput struct {
	ID        string `json:"id,omitempty"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	URL       string `json:"url,omitempty"`
	NodeLinks string `json:"nodeLinks,omitempty"`
	Activate  bool   `json:"activate,omitempty"`
}

type UserRule struct {
	ID        string `json:"id"`
	Type      string `json:"type"` // "DOMAIN" | "DOMAIN-SUFFIX" | "PROCESS-NAME"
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

type ConnectionsSnapshot struct {
	TotalCount    int                `json:"totalCount,omitempty"`
	UploadTotal   int64              `json:"uploadTotal"`
	DownloadTotal int64              `json:"downloadTotal"`
	Connections   []ActiveConnection `json:"connections"`
}

type PetWindowPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type AppSettings struct {
	FeatureSettings
	SettingsVersion       int                   `json:"settingsVersion"`
	SubscriptionURL       string                `json:"subscriptionUrl"`
	LocalSubscriptionURL  string                `json:"-"`
	RemoteSubscriptionURL string                `json:"remoteSubscriptionUrl,omitempty"`
	Subscriptions         []SubscriptionProfile `json:"subscriptions,omitempty"`
	ActiveSubscriptionID  string                `json:"activeSubscriptionId,omitempty"`
	FavoriteNodes         []string              `json:"favoriteNodes,omitempty"`
	UserRules             []UserRule            `json:"userRules,omitempty"`
	ControllerSecret      string                `json:"controllerSecret"`
	Mode                  string                `json:"mode"`
	Strategy              string                `json:"strategy"`
	RuleProfile           string                `json:"ruleProfile"`
	SelectedNode          string                `json:"selectedNode"`
	PetWindow             *PetWindowPosition    `json:"petWindow,omitempty"`
}

func (s AppSettings) ActiveSubscription() *SubscriptionProfile {
	if s.RemoteSubscriptionURL != "" || s.ActiveSubscriptionID == "" {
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

func (s AppSettings) HasActiveSource() bool {
	return strings.TrimSpace(s.SubscriptionURL) != "" || s.ManualNodeLinks() != ""
}

func (s AppSettings) EffectiveSourceKey() string {
	if remote := strings.TrimSpace(s.RemoteSubscriptionURL); remote != "" {
		return remote
	}
	if active := s.ActiveSubscription(); active != nil && active.Kind == "manual" && strings.TrimSpace(active.NodeLinks) != "" {
		return "manual:" + active.ID
	}
	return strings.TrimSpace(s.SubscriptionURL)
}

func (s AppSettings) EffectiveSourceFingerprint() string {
	if remote := strings.TrimSpace(s.RemoteSubscriptionURL); remote != "" {
		return "url:" + remote
	}
	if active := s.ActiveSubscription(); active != nil && active.Kind == "manual" && strings.TrimSpace(active.NodeLinks) != "" {
		sum := sha256.Sum256([]byte(strings.TrimSpace(active.NodeLinks)))
		return "manual:" + active.ID + ":" + hex.EncodeToString(sum[:])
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
	SystemProxyEnabled               *bool          `json:"systemProxyEnabled,omitempty"`
	AdBlockEnabled                   *bool          `json:"adBlockEnabled,omitempty"`
	TUNEnabled                       *bool          `json:"tunEnabled,omitempty"`
	AllowLan                         *bool          `json:"allowLan,omitempty"`
	CustomMixedPort                  *int           `json:"customMixedPort,omitempty"`
	CloseConnectionsOnNodeSwitch     *bool          `json:"closeConnectionsOnNodeSwitch,omitempty"`
	AutoConnectOnLaunch              *bool          `json:"autoConnectOnLaunch,omitempty"`
	DesktopPetEnabled                *bool          `json:"desktopPetEnabled,omitempty"`
	CloseBehavior                    *string        `json:"closeBehavior,omitempty"`
	MenuBarDisplay                   *string        `json:"menuBarDisplay,omitempty"`
	ThemePreference                  *string        `json:"themePreference,omitempty"`
	SubscriptionRefreshIntervalHours *int           `json:"subscriptionRefreshIntervalHours,omitempty"`
	DelayTestTarget                  *string        `json:"delayTestTarget,omitempty"`
	DelayTestTimeoutMs               *int           `json:"delayTestTimeoutMs,omitempty"`
	SubscriptionURL                  *string        `json:"subscriptionUrl,omitempty"`
	RemoteSubscriptionURL            NullableString `json:"remoteSubscriptionUrl,omitempty"`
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
	checkedAt int64
	Name      string `json:"name"`
	Delay     int    `json:"delay,omitzero"`
	Active    bool   `json:"active,omitzero"`
	Favorite  bool   `json:"favorite,omitzero"`
	TestState string `json:"testState,omitempty"`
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
	DelayCheckedAt string                   `json:"delayCheckedAt,omitempty"`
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

type RuntimeConnectionMetadata struct {
	PendingHTTPS bool   `json:"pendingHTTPS,omitempty"`
	Network      string `json:"network"`
	Host         string `json:"host"`
	Process      string `json:"process"`
}

type RuntimeConnectionStats struct {
	ID       string                     `json:"id,omitempty"`
	Start    string                     `json:"start,omitempty"`
	Upload   *int64                     `json:"upload,omitempty"`
	Download *int64                     `json:"download,omitempty"`
	Metadata *RuntimeConnectionMetadata `json:"metadata,omitempty"`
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

type NetworkOverview struct {
	PublicIP     string   `json:"publicIP,omitempty"`
	Region       string   `json:"region,omitempty"`
	Colo         string   `json:"colo,omitempty"`
	DNSMode      string   `json:"dnsMode,omitempty"`
	DNSEndpoint  string   `json:"dnsEndpoint,omitempty"`
	MixedPort    int      `json:"mixedPort,omitempty"`
	LANAddresses []string `json:"lanAddresses,omitempty"`
}

type TrafficIdentity struct {
	UserID             string `json:"userId"`
	DeviceID           string `json:"deviceId"`
	Name               string `json:"name"`
	DeviceName         string `json:"deviceName,omitempty"`
	RegisteredAt       string `json:"registeredAt"`
	LastReportedAt     string `json:"lastReportedAt,omitempty"`
	VerificationStatus string `json:"verificationStatus,omitempty"`
}

type UserNotice struct {
	Revision  int64  `json:"revision"`
	Message   string `json:"message"`
	Tone      string `json:"tone"`
	ExpiresAt string `json:"expiresAt"`
	UpdatedAt string `json:"updatedAt"`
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

type PersistentTrafficStats struct {
	TotalUpload     int64                 `json:"totalUpload"`
	TotalDownload   int64                 `json:"totalDownload"`
	TodayUpload     int64                 `json:"todayUpload"`
	TodayDownload   int64                 `json:"todayDownload"`
	PendingUpload   int64                 `json:"pendingUpload"`
	PendingDownload int64                 `json:"pendingDownload"`
	TotalSource     string                `json:"totalSource,omitempty"`
	ServerSyncedAt  string                `json:"serverSyncedAt,omitempty"`
	NodeUsage       TrafficNodeUsageStats `json:"nodeUsage"`
	LastUpdatedAt   string                `json:"lastUpdatedAt,omitempty"`
	LastReportedAt  string                `json:"lastReportedAt,omitempty"`
	ReportStatus    string                `json:"reportStatus"`
	ReportError     string                `json:"reportError,omitempty"`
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

type AppDiagnostics struct {
	LastError       string   `json:"lastError,omitempty"`
	ErrorCount      int      `json:"errorCount"`
	Logs            []string `json:"logs"`
	LogCount        int      `json:"logCount"`
	LogCapacity     int      `json:"logCapacity"`
	DroppedLogCount int      `json:"droppedLogCount"`
	IssueKind       string   `json:"issueKind,omitempty"`
}

type AppUpdateSnapshot struct {
	CurrentVersion   string  `json:"currentVersion"`
	BuildChannel     string  `json:"buildChannel"`
	UpdateChannel    string  `json:"updateChannel"`
	Status           string  `json:"status"`
	AvailableVersion string  `json:"availableVersion,omitempty"`
	Percent          float64 `json:"percent,omitzero"`
	Transferred      int64   `json:"transferredBytes,omitzero"`
	Total            int64   `json:"totalBytes,omitzero"`
	CheckedAt        string  `json:"checkedAt,omitempty"`
	Message          string  `json:"message,omitempty"`
}

type NodeSelectionNotice struct {
	ID      int    `json:"id"`
	Message string `json:"message"`
}

type AppSnapshot struct {
	NodeListUnavailable   bool                   `json:"nodeListUnavailable,omitzero"`
	CloudRuleProfile      string                 `json:"cloudRuleProfile,omitempty"`
	CloudEnabled          bool                   `json:"cloudEnabled"`
	Status                string                 `json:"status"`
	CurrentNode           string                 `json:"currentNode"`
	Nodes                 []ProxyNode            `json:"nodes"`
	NodesRevision         uint64                 `json:"nodesRevision,omitzero"`
	NodeHealth            CurrentNodeHealth      `json:"nodeHealth"`
	Strategies            []StrategyGroup        `json:"strategies"`
	Mode                  string                 `json:"mode"`
	Strategy              string                 `json:"strategy"`
	RuleProfile           string                 `json:"ruleProfile"`
	ConfigSource          string                 `json:"configSource,omitempty"`
	CanEditManagedConfig  bool                   `json:"canEditManagedConfig"`
	RemoteConfigReady     bool                   `json:"remoteConfigReady"`
	ConfigUpdatedAt       string                 `json:"configUpdatedAt,omitempty"`
	Features              FeatureSettings        `json:"features"`
	Runtime               RuntimeStats           `json:"runtime"`
	Network               NetworkOverview        `json:"network,omitempty"`
	Traffic               PersistentTrafficStats `json:"traffic"`
	TrafficIdentity       *TrafficIdentity       `json:"trafficIdentity,omitempty"`
	RegistrationDraft     *RegistrationDraft     `json:"registrationDraft,omitempty"`
	UserNotice            *UserNotice            `json:"userNotice,omitempty"`
	NodeSelectionNotice   *NodeSelectionNotice   `json:"nodeSelectionNotice,omitempty"`
	SubscriptionURL       string                 `json:"subscriptionUrl"`
	RemoteSubscriptionURL string                 `json:"remoteSubscriptionUrl,omitempty"`
	SubscriptionRevision  int                    `json:"subscriptionRevision"`
	Subscriptions         []SubscriptionProfile  `json:"subscriptions"`
	ActiveSubscriptionID  string                 `json:"activeSubscriptionId,omitempty"`
	SubscriptionUserinfo  *SubscriptionUserinfo  `json:"subscriptionUserinfo,omitempty"`
	FavoriteNodes         []string               `json:"favoriteNodes"`
	UserRules             []UserRule             `json:"userRules"`
	OpenAtLogin           *bool                  `json:"openAtLogin,omitempty"`
	Update                AppUpdateSnapshot      `json:"update"`
	Diagnostics           AppDiagnostics         `json:"diagnostics"`
}

type OperationRequest struct {
	RequestID string `json:"requestId"`
}

// The UI can resume an old registration, but never receives stored secrets.
type RegistrationDraft struct {
	Name       string `json:"name"`
	DeviceName string `json:"deviceName,omitempty"`
}
type TrafficRegistrationInput struct {
	DeviceName string `json:"deviceName,omitempty"`
	Name       string `json:"name"`
	Passphrase string `json:"passphrase"`
}

type DiagnosticExportPayload struct {
	Text  string `json:"text"`
	Count int    `json:"count"`
}

type RuntimePorts struct {
	MixedPort      int
	ControllerPort int
	DNSPort        int
}

type NodeSelectionPolicy struct {
	PreferredRegion string
	RegionFallback  string
}
