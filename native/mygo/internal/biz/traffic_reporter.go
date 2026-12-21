package biz

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"
)

type TrafficReporter struct {
	transport            *http.Transport
	store                *TrafficStore
	endpoint, appVersion string
	getProxyURL          func() string
	deviceKey            func() string
}

func (r *TrafficReporter) Register(ctx context.Context, in TrafficRegistrationInput) (*TrafficIdentity, error) {
	if r.endpoint == "" {
		return nil, errors.New("traffic endpoint not configured")
	}
	name := strings.TrimSpace(in.Name)
	pass := strings.TrimSpace(in.Passphrase)
	if name == "" {
		return nil, errors.New("请填写姓名")
	}
	if pass == "" {
		return nil, errors.New("请填写登记口令")
	}
	if previous, stats := r.store.snapshot(time.Now(), false); previous != nil && previous.VerificationStatus == "pending" && previous.Name != "" &&
		!strings.EqualFold(strings.TrimSpace(previous.Name), name) && (stats.PendingUpload > 0 || stats.PendingDownload > 0) {
		return nil, errors.New("请先使用原姓名完成登记并同步用量")
	}
	seed := r.store.GetDeviceSeed()
	host := strings.TrimSpace(in.DeviceName)
	if len([]rune(host)) > 120 || strings.ContainsAny(host, "\r\n\x00") {
		return nil, errors.New("设备名称无效")
	}
	if host == "" {
		host, _ = os.Hostname()
	}
	platformName := "darwin"
	if r.store != nil && r.store.platform != nil {
		platformName = r.store.platform.PlatformName()
	}
	activation := map[string]any{
		"name":       name,
		"passphrase": pass,
		"deviceSeed": seed,
		"deviceName": host,
		"appVersion": r.appVersion,
		"platform":   platformName,
	}
	if r.deviceKey != nil {
		if key := r.deviceKey(); journalIDPattern.MatchString(key) {
			activation["deviceKey"] = strings.ToLower(key)
		}
	}
	payload, _ := json.Marshal(activation)
	status, data, err := requestJSONWithFallback(ctx, r.transport, http.MethodPost, r.endpoint+"/api/activate", string(payload),
		map[string]string{"content-type": "application/json"}, r.proxyURL(), 1<<20)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &errBody)
		return nil, fmt.Errorf("traffic activation failed: %d %s", status, errBody.Error)
	}
	var resp struct {
		UserID   string            `json:"userId"`
		DeviceID string            `json:"deviceId"`
		Name     string            `json:"name"`
		Traffic  *ActivationTotals `json:"traffic"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || resp.UserID == "" || resp.DeviceID == "" || resp.Traffic == nil || resp.Traffic.Date == "" {
		return nil, errors.New("traffic activation response invalid")
	}
	if resp.Name == "" {
		resp.Name = name
	}
	return r.store.ActivateIdentity(TrafficIdentity{
		UserID:     resp.UserID,
		DeviceID:   resp.DeviceID,
		Name:       resp.Name,
		DeviceName: host,
	}, *resp.Traffic, time.Now())
}

func (s *TrafficStore) pendingReportCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.cached
	if f == nil || f.Identity == nil || f.Identity.VerificationStatus == "pending" {
		return 0
	}
	up, down, count := f.PendingUpload, f.PendingDownload, 0
	if p := f.PendingReport; p != nil {
		count++
		up -= p.Upload
		down -= p.Download
	}
	if p := f.LegacyBatch; p != nil {
		count++
		up -= p.Upload
		down -= p.Download
	}
	if up > 0 || down > 0 {
		count++
	}
	return count
}

type reportDelivery func(context.Context, *pendingTrafficReport, *TrafficIdentity, string) (*ActivationTotals, error)

func (r *TrafficReporter) ReportPending(ctx context.Context) error {
	return r.drainPending(ctx, r.sendReport)
}

func (r *TrafficReporter) drainPending(ctx context.Context, deliver reportDelivery) error {
	if r.endpoint == "" {
		return nil
	}
	for range r.store.pendingReportCount() {
		if err := ctx.Err(); err != nil {
			return err
		}
		rep, id, seed, err := r.store.GetOrCreatePendingReport(time.Now())
		if err != nil {
			if isLegacyUsageError(err) {
				return err
			}
			return errors.New("无法保存待报批次，未上报流量")
		}
		if rep == nil || id == nil || seed == "" {
			return nil
		}
		totals, err := deliver(ctx, rep, id, seed)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			r.store.MarkReportFailed(rep.ID, err.Error())
			return err
		}
		if err := r.store.MarkReported(rep.ID, rep.Upload, rep.Download, totals, time.Now()); err != nil {
			return err
		}
	}
	return nil
}

func (r *TrafficReporter) sendReport(ctx context.Context, rep *pendingTrafficReport, id *TrafficIdentity, seed string) (*ActivationTotals, error) {
	bodyBytes, _ := json.Marshal(map[string]any{
		"reportId":      rep.ID,
		"userId":        id.UserID,
		"deviceId":      id.DeviceID,
		"uploadDelta":   rep.Upload,
		"downloadDelta": rep.Download,
		"appVersion":    r.appVersion,
		"reportedAt":    rep.ReportedAt,
	})
	urlStr := r.endpoint + "/api/traffic/report"
	headers := CreateDeviceAuthHeaders(http.MethodPost, urlStr, string(bodyBytes), seed, "", time.Now())
	headers["content-type"] = "application/json"

	status, data, err := requestJSONWithFallback(ctx, r.transport, http.MethodPost, urlStr, string(bodyBytes), headers, r.proxyURL(), 1<<20)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		var errBody struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(data, &errBody)
		msg := fmt.Sprintf("traffic report failed: %d %s", status, errBody.Error)
		return nil, errors.New(msg)
	}
	var resp struct {
		OK      bool              `json:"ok"`
		Traffic *ActivationTotals `json:"traffic"`
	}
	if err := json.Unmarshal(data, &resp); err != nil || !resp.OK || resp.Traffic == nil {
		return nil, errors.New("traffic report response invalid")
	}
	return resp.Traffic, nil
}

func (r *TrafficReporter) proxyURL() string {
	if r.getProxyURL == nil {
		return ""
	}
	return r.getProxyURL()
}
