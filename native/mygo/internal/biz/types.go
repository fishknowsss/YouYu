package biz

// Types mirror src/shared/ipc.ts exactly so the existing React frontend and
// persisted Application Support/YouYu JSON files stay 100% compatible.

type FeatureSettings struct {
	SystemProxyEnabled               bool `json:"systemProxyEnabled"`
	DNSEnhanced                      bool `json:"dnsEnhanced"`
	SnifferEnabled                   bool `json:"snifferEnabled"`
	TUNEnabled                       bool `json:"tunEnabled"`
	StrictRouteEnabled               bool `json:"strictRouteEnabled"`
	AllowLan                         bool `json:"allowLan"`
	SubscriptionRefreshIntervalHours int  `json:"subscriptionRefreshIntervalHours"`
}

type PetWindowPosition struct {
	X int `json:"x"`
	Y int `json:"y"`
}

type AppSettings struct {
	FeatureSettings
	SettingsVersion       int                `json:"settingsVersion"`
	SubscriptionURL       string             `json:"subscriptionUrl"`
	LocalSubscriptionURL  string             `json:"-"`
	RemoteSubscriptionURL string             `json:"remoteSubscriptionUrl,omitempty"`
	ControllerSecret      string             `json:"controllerSecret"`
	Mode                  string             `json:"mode"`
	Strategy              string             `json:"strategy"`
	RuleProfile           string             `json:"ruleProfile"`
	SelectedNode          string             `json:"selectedNode"`
	PetWindow             *PetWindowPosition `json:"petWindow,omitempty"`
}

type AppSettingsInput struct {
	SystemProxyEnabled               *bool              `json:"systemProxyEnabled,omitempty"`
	DNSEnhanced                      *bool              `json:"dnsEnhanced,omitempty"`
	SnifferEnabled                   *bool              `json:"snifferEnabled,omitempty"`
	TUNEnabled                       *bool              `json:"tunEnabled,omitempty"`
	StrictRouteEnabled               *bool              `json:"strictRouteEnabled,omitempty"`
	AllowLan                         *bool              `json:"allowLan,omitempty"`
	SubscriptionRefreshIntervalHours *int               `json:"subscriptionRefreshIntervalHours,omitempty"`
	SubscriptionURL                  *string            `json:"subscriptionUrl,omitempty"`
	RemoteSubscriptionURL            NullableString     `json:"remoteSubscriptionUrl,omitempty"`
	Mode                             *string            `json:"mode,omitempty"`
	Strategy                         *string            `json:"strategy,omitempty"`
	RuleProfile                      *string            `json:"ruleProfile,omitempty"`
	SelectedNode                     NullableString     `json:"selectedNode,omitempty"`
	PetWindow                        *PetWindowPosition `json:"petWindow,omitempty"`
	HasPetWindow                     bool               `json:"-"`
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
	Name      string `json:"name"`
	Delay     *int   `json:"delay,omitempty"`
	Active    bool   `json:"active,omitempty"`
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
	Delay          *int                     `json:"delay,omitempty"`
	DelayCheckedAt string                   `json:"delayCheckedAt,omitempty"`
	Availability   NodeAvailabilitySnapshot `json:"availability"`
}

type StrategyGroup struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Target string `json:"target"`
	Active bool   `json:"active"`
	Now    string `json:"now,omitempty"`
	Delay  *int   `json:"delay,omitempty"`
}

type RuntimeConnectionMetadata struct {
	Network         string `json:"network,omitempty"`
	Type            string `json:"type,omitempty"`
	Host            string `json:"host,omitempty"`
	DestinationIP   string `json:"destinationIP,omitempty"`
	Process         string `json:"process,omitempty"`
	ProcessPath     string `json:"processPath,omitempty"`
	SourceIP        string `json:"sourceIP,omitempty"`
	SourcePort      string `json:"sourcePort,omitempty"`
	DestinationPort string `json:"destinationPort,omitempty"`
}

type RuntimeConnectionStats struct {
	ID       string                     `json:"id,omitempty"`
	Start    string                     `json:"start,omitempty"`
	Upload   *int64                     `json:"upload,omitempty"`
	Download *int64                     `json:"download,omitempty"`
	Chains   []string                   `json:"chains,omitempty"`
	Rule     string                     `json:"rule,omitempty"`
	Payload  string                     `json:"rulePayload,omitempty"`
	Metadata *RuntimeConnectionMetadata `json:"metadata,omitempty"`
}

type RuntimeStats struct {
	ActiveConnections int                      `json:"activeConnections"`
	UploadTotal       int64                    `json:"uploadTotal"`
	DownloadTotal     int64                    `json:"downloadTotal"`
	Connections       []RuntimeConnectionStats `json:"connections,omitempty"`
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
	CanEditManagedConfig  bool     `json:"canEditManagedConfig,omitempty"`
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

type NodeBandwidthResult struct {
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
	Percent          float64 `json:"percent,omitempty"`
	Transferred      int64   `json:"transferredBytes,omitempty"`
	Total            int64   `json:"totalBytes,omitempty"`
	CheckedAt        string  `json:"checkedAt,omitempty"`
	Message          string  `json:"message,omitempty"`
}

type NodeSelectionNotice struct {
	ID      int    `json:"id"`
	Message string `json:"message"`
}

type AppSnapshot struct {
	NodeListUnavailable   bool                   `json:"nodeListUnavailable,omitempty"`
	CloudRuleProfile      string                 `json:"cloudRuleProfile,omitempty"`
	CloudEnabled          bool                   `json:"cloudEnabled"`
	Status                string                 `json:"status"`
	CurrentNode           string                 `json:"currentNode"`
	Nodes                 []ProxyNode            `json:"nodes"`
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
	Traffic               PersistentTrafficStats `json:"traffic"`
	TrafficIdentity       *TrafficIdentity       `json:"trafficIdentity,omitempty"`
	RegistrationDraft     *RegistrationDraft     `json:"registrationDraft,omitempty"`
	UserNotice            *UserNotice            `json:"userNotice,omitempty"`
	NodeSelectionNotice   *NodeSelectionNotice   `json:"nodeSelectionNotice,omitempty"`
	SubscriptionURL       string                 `json:"subscriptionUrl"`
	RemoteSubscriptionURL string                 `json:"remoteSubscriptionUrl,omitempty"`
	SubscriptionRevision  int                    `json:"subscriptionRevision"`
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
