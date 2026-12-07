package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/wushuo894/open-panel/internal/model"
)

var errMissingAPIKey = errors.New("missing api key")

type SoftwareServiceStatusService struct {
	client *http.Client
}

func NewSoftwareServiceStatusService() *SoftwareServiceStatusService {
	return &SoftwareServiceStatusService{
		client: &http.Client{
			Timeout: 4 * time.Second,
		},
	}
}

type httpProbeResp struct {
	statusCode int
	body       string
	elapsedMs  int64
}

func (s *SoftwareServiceStatusService) Status(svc *model.ServiceCard) map[string]any {
	svcType := strings.ToLower(strings.TrimSpace(svc.ServiceType))
	if svcType == "" {
		svcType = "generic"
	}
	var res map[string]any
	var err error
	switch svcType {
	case "emby":
		res, err = s.emby(svc)
	case "ani-rss":
		res, err = s.aniRss(svc)
	case "qbit":
		res, err = s.qBittorrent(svc)
	case "openlist":
		res, err = s.openList(svc)
	default:
		res, err = s.generic(svc, svcType)
	}
	if err != nil {
		if errors.Is(err, errMissingAPIKey) {
			return s.fallback(svc, svcType, "缺少 API Key")
		}
		return s.fallback(svc, svcType, "连接失败")
	}
	return res
}

func (s *SoftwareServiceStatusService) emby(svc *model.ServiceCard) (map[string]any, error) {
	base, err := requireBase(svc)
	if err != nil {
		return nil, err
	}
	headers, err := apiKeyHeader(svc, "X-Emby-Token")
	if err != nil {
		return nil, err
	}
	info, err := s.doRequest(http.MethodGet, joinEndpoint(base, "/System/Info/Public"), headers)
	if err != nil {
		return nil, err
	}
	if info.statusCode == 404 && !strings.HasSuffix(strings.ToLower(base), "/emby") {
		info, err = s.doRequest(http.MethodGet, joinEndpoint(base, "/emby/System/Info/Public"), headers)
		if err != nil {
			return nil, err
		}
	}
	if !isHTTP2xx(info.statusCode) {
		return s.specialFailure(svc, "emby", info), nil
	}

	data := parseJSONObject(info.body)
	serverName := jsonString(data, "ServerName")
	version := jsonString(data, "Version")
	activeSessions := -1
	transcoding := -1

	sessionsResp, err := s.doRequest(http.MethodGet, joinEndpoint(base, "/Sessions"), headers)
	if err == nil && sessionsResp.statusCode == 404 && !strings.HasSuffix(strings.ToLower(base), "/emby") {
		sessionsResp, err = s.doRequest(http.MethodGet, joinEndpoint(base, "/emby/Sessions"), headers)
	}
	if err == nil && isHTTP2xx(sessionsResp.statusCode) {
		sessions := parseJSONArray(sessionsResp.body)
		activeSessions = 0
		transcoding = 0
		for _, item := range sessions {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			if _, has := obj["NowPlayingItem"]; has {
				activeSessions++
			}
			if _, has := obj["TranscodingInfo"]; has {
				transcoding++
			}
		}
	}

	res := onlineResult("emby", info.elapsedMs, "服务正常")
	putNonBlank(res, "serverName", serverName)
	putNonBlank(res, "version", version)
	if activeSessions >= 0 {
		res["activeSessions"] = activeSessions
	}
	if transcoding >= 0 {
		res["transcoding"] = transcoding
	}
	vLabel := ""
	if strings.TrimSpace(version) != "" {
		vLabel = "v" + strings.TrimSpace(version)
	}
	playLabel := ""
	if activeSessions >= 0 {
		playLabel = fmt.Sprintf("播放 %d", activeSessions)
	}
	transLabel := ""
	if transcoding > 0 {
		transLabel = fmt.Sprintf("转码 %d", transcoding)
	}
	res["summary"] = joinSummary(serverName, vLabel, playLabel, transLabel)
	return res, nil
}

func (s *SoftwareServiceStatusService) aniRss(svc *model.ServiceCard) (map[string]any, error) {
	base, err := requireBase(svc)
	if err != nil {
		return nil, err
	}
	headers, err := apiKeyHeader(svc, "api-key")
	if err != nil {
		return nil, err
	}
	about, err := s.doRequest(http.MethodPost, joinEndpoint(base, "/api/about"), headers)
	if err != nil {
		return nil, err
	}
	if !isHTTP2xx(about.statusCode) {
		return s.specialFailure(svc, "ani-rss", about), nil
	}
	envelope := parseJSONObject(about.body)
	if jsonInt(envelope, "code", 500) >= 300 {
		return authFailureResult("ani-rss", about.elapsedMs), nil
	}

	version := jsonString(jsonObject(envelope, "data"), "version")
	subscriptions := -1
	torrents := -1
	activeTorrents := -1

	if subResp, err := s.doRequest(http.MethodPost, joinEndpoint(base, "/api/listAni"), headers); err == nil && isHTTP2xx(subResp.statusCode) {
		subscriptions = jsonInt(jsonObject(parseJSONObject(subResp.body), "data"), "total", -1)
	}
	if torResp, err := s.doRequest(http.MethodPost, joinEndpoint(base, "/api/torrentsInfos"), headers); err == nil && isHTTP2xx(torResp.statusCode) {
		items := jsonArray(parseJSONObject(torResp.body), "data")
		torrents = len(items)
		activeTorrents = 0
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			st := jsonString(obj, "state")
			if !strings.EqualFold(st, "stoppedUP") && !strings.EqualFold(st, "pausedUP") {
				activeTorrents++
			}
		}
	}

	res := onlineResult("ani-rss", about.elapsedMs, "服务正常")
	putNonBlank(res, "version", version)
	if subscriptions >= 0 {
		res["subscriptions"] = subscriptions
	}
	if torrents >= 0 {
		res["torrents"] = torrents
	}
	if activeTorrents >= 0 {
		res["activeTorrents"] = activeTorrents
	}
	vLabel := ""
	if strings.TrimSpace(version) != "" {
		vLabel = "v" + strings.TrimSpace(version)
	}
	subLabel := ""
	if subscriptions >= 0 {
		subLabel = fmt.Sprintf("订阅 %d", subscriptions)
	}
	actLabel := ""
	if activeTorrents >= 0 {
		actLabel = fmt.Sprintf("活动任务 %d", activeTorrents)
	}
	res["summary"] = joinSummary(vLabel, subLabel, actLabel)
	return res, nil
}

func (s *SoftwareServiceStatusService) qBittorrent(svc *model.ServiceCard) (map[string]any, error) {
	base, err := requireBase(svc)
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(svc.Token) == "" {
		return nil, errMissingAPIKey
	}
	headers := map[string]string{
		"Authorization": "Bearer " + strings.TrimSpace(svc.Token),
	}
	verResp, err := s.doRequest(http.MethodGet, joinEndpoint(base, "/api/v2/app/version"), headers)
	if err != nil {
		return nil, err
	}
	if !isHTTP2xx(verResp.statusCode) {
		return s.specialFailure(svc, "qbit", verResp), nil
	}

	version := strings.TrimSpace(verResp.body)
	var downloadSpeed int64 = -1
	var uploadSpeed int64 = -1
	torrents := -1
	downloading := -1
	seeding := -1

	if trResp, err := s.doRequest(http.MethodGet, joinEndpoint(base, "/api/v2/transfer/info"), headers); err == nil && isHTTP2xx(trResp.statusCode) {
		tr := parseJSONObject(trResp.body)
		downloadSpeed = jsonInt64(tr, "dl_info_speed", -1)
		uploadSpeed = jsonInt64(tr, "up_info_speed", -1)
	}
	if torResp, err := s.doRequest(http.MethodGet, joinEndpoint(base, "/api/v2/torrents/info"), headers); err == nil && isHTTP2xx(torResp.statusCode) {
		items := parseJSONArray(torResp.body)
		torrents = len(items)
		downloading = 0
		seeding = 0
		for _, item := range items {
			obj, ok := item.(map[string]any)
			if !ok {
				continue
			}
			st := strings.ToLower(jsonString(obj, "state"))
			if strings.Contains(st, "dl") || strings.Contains(st, "download") {
				downloading++
			}
			if strings.Contains(st, "up") || strings.Contains(st, "seed") {
				seeding++
			}
		}
	}

	res := onlineResult("qbit", verResp.elapsedMs, "服务正常")
	putNonBlank(res, "version", version)
	if downloadSpeed >= 0 {
		res["downloadSpeed"] = downloadSpeed
	}
	if uploadSpeed >= 0 {
		res["uploadSpeed"] = uploadSpeed
	}
	if torrents >= 0 {
		res["torrents"] = torrents
	}
	if downloading >= 0 {
		res["downloading"] = downloading
	}
	if seeding >= 0 {
		res["seeding"] = seeding
	}
	vLabel := ""
	if version != "" {
		if strings.HasPrefix(version, "v") || strings.HasPrefix(version, "V") {
			vLabel = version
		} else {
			vLabel = "v" + version
		}
	}
	dlLabel := ""
	if downloading >= 0 {
		dlLabel = fmt.Sprintf("下载%d", downloading)
	}
	upLabel := ""
	if seeding >= 0 {
		upLabel = fmt.Sprintf("做种%d", seeding)
	}
	res["summary"] = joinSummary(vLabel, dlLabel, upLabel)
	return res, nil
}

func (s *SoftwareServiceStatusService) openList(svc *model.ServiceCard) (map[string]any, error) {
	base, err := requireBase(svc)
	if err != nil {
		return nil, err
	}
	headers, err := apiKeyHeader(svc, "Authorization")
	if err != nil {
		return nil, err
	}
	stResp, err := s.doRequest(http.MethodGet, joinEndpoint(base, "/api/admin/storage/list"), headers)
	if err != nil {
		return nil, err
	}
	if !isHTTP2xx(stResp.statusCode) {
		return s.specialFailure(svc, "openlist", stResp), nil
	}

	envelope := parseJSONObject(stResp.body)
	apiCode := jsonInt(envelope, "code", 500)
	if apiCode == 401 || apiCode == 403 {
		return authFailureResult("openlist", stResp.elapsedMs), nil
	}
	if apiCode < 200 || apiCode >= 300 {
		return s.fallback(svc, "openlist", "OpenList API 不可用"), nil
	}

	data := jsonObject(envelope, "data")
	storages := jsonArray(data, "content")
	storageCount := jsonInt(data, "total", len(storages))
	var totalSpace int64
	storageDetailsCount := 0
	for _, item := range storages {
		obj, ok := item.(map[string]any)
		if !ok {
			continue
		}
		details := jsonObject(obj, "mount_details")
		if len(details) == 0 {
			continue
		}
		capVal := jsonInt64(details, "total_space", 0)
		if capVal < 0 {
			capVal = 0
		}
		if capVal > math.MaxInt64-totalSpace {
			totalSpace = math.MaxInt64
		} else {
			totalSpace += capVal
		}
		storageDetailsCount++
	}

	res := onlineResult("openlist", stResp.elapsedMs, "服务正常")
	res["storageCount"] = storageCount
	res["totalSpace"] = totalSpace
	res["storageDetailsCount"] = storageDetailsCount
	spaceLabel := "容量未知"
	if storageDetailsCount > 0 {
		spaceLabel = formatBytes(totalSpace)
	}
	res["summary"] = joinSummary(spaceLabel, fmt.Sprintf("存储 %d", storageCount))
	return res, nil
}

func (s *SoftwareServiceStatusService) generic(svc *model.ServiceCard, svcType string) (map[string]any, error) {
	url := strings.TrimSpace(svc.StatusUrl)
	if url == "" {
		var err error
		url, err = requireBase(svc)
		if err != nil {
			return nil, err
		}
	}
	resp, err := s.doRequest(http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	ok := resp.statusCode >= 200 && resp.statusCode < 500
	summary := "服务异常"
	if ok {
		summary = "服务在线"
	}
	return map[string]any{
		"online":      ok,
		"status":      fmt.Sprintf("HTTP %d", resp.statusCode),
		"summary":     summary,
		"serviceType": svcType,
		"latencyMs":   resp.elapsedMs,
	}, nil
}

func (s *SoftwareServiceStatusService) fallback(svc *model.ServiceCard, svcType, message string) map[string]any {
	if message == "连接失败" && strings.TrimSpace(svc.Token) != "" {
		return offlineResult(svcType, message)
	}
	res, err := s.generic(svc, svcType)
	if err != nil {
		return offlineResult(svcType, message)
	}
	if online, _ := res["online"].(bool); online {
		res["status"] = message
		if message == "缺少 API Key" {
			res["summary"] = message
		} else {
			res["summary"] = "服务在线"
		}
	}
	return res
}

func (s *SoftwareServiceStatusService) specialFailure(svc *model.ServiceCard, svcType string, resp *httpProbeResp) map[string]any {
	if resp.statusCode == 401 || resp.statusCode == 403 {
		return authFailureResult(svcType, resp.elapsedMs)
	}
	return s.fallback(svc, svcType, "专用接口不可用")
}

func (s *SoftwareServiceStatusService) doRequest(method, url string, headers map[string]string) (*httpProbeResp, error) {
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "Open-Panel/1.0")
	req.Header.Set("Accept", "application/json, text/plain, */*")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	started := time.Now()
	resp, err := s.client.Do(req)
	elapsed := time.Since(started).Milliseconds()
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	bodyBytes, err := io.ReadAll(io.LimitReader(resp.Body, 2*1024*1024))
	if err != nil {
		return nil, err
	}
	return &httpProbeResp{
		statusCode: resp.StatusCode,
		body:       string(bodyBytes),
		elapsedMs:  elapsed,
	}, nil
}

func apiKeyHeader(svc *model.ServiceCard, header string) (map[string]string, error) {
	if strings.TrimSpace(svc.Token) == "" {
		return nil, errMissingAPIKey
	}
	return map[string]string{header: strings.TrimSpace(svc.Token)}, nil
}

func requireBase(svc *model.ServiceCard) (string, error) {
	base := strings.TrimSpace(svc.InternalUrl)
	if base == "" {
		base = strings.TrimSpace(svc.ExternalUrl)
	}
	if base == "" {
		return "", model.BadRequest("服务 URL 不能为空")
	}
	return strings.TrimRight(base, "/"), nil
}

func joinEndpoint(base, path string) string {
	b := strings.TrimRight(base, "/")
	if strings.HasPrefix(path, "/") {
		return b + path
	}
	return b + "/" + path
}

func isHTTP2xx(code int) bool {
	return code >= 200 && code < 300
}

func onlineResult(svcType string, elapsedMs int64, status string) map[string]any {
	return map[string]any{
		"online":      true,
		"status":      status,
		"serviceType": svcType,
		"latencyMs":   elapsedMs,
	}
}

func authFailureResult(svcType string, elapsedMs int64) map[string]any {
	return map[string]any{
		"online":      true,
		"status":      "API Key 鉴权失败",
		"summary":     "请检查 API Key",
		"serviceType": svcType,
		"latencyMs":   elapsedMs,
	}
}

func offlineResult(svcType, status string) map[string]any {
	return map[string]any{
		"online":      false,
		"status":      status,
		"summary":     status,
		"serviceType": svcType,
	}
}

func putNonBlank(m map[string]any, key, val string) {
	if trimmed := strings.TrimSpace(val); trimmed != "" {
		m[key] = trimmed
	}
}

func joinSummary(parts ...string) string {
	var values []string
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			values = append(values, trimmed)
		}
	}
	if len(values) == 0 {
		return "服务在线"
	}
	return strings.Join(values, " · ")
}

func formatBytes(b int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB", "PB"}
	size := float64(b)
	if size < 0 {
		size = 0
	}
	unit := 0
	for size >= 1024 && unit < len(units)-1 {
		size /= 1024
		unit++
	}
	if unit == 0 {
		return fmt.Sprintf("%d %s", int64(math.Round(size)), units[unit])
	}
	return fmt.Sprintf("%.1f %s", size, units[unit])
}

func parseJSONObject(body string) map[string]any {
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil || m == nil {
		return map[string]any{}
	}
	return m
}

func parseJSONArray(body string) []any {
	var a []any
	if err := json.Unmarshal([]byte(body), &a); err != nil || a == nil {
		return []any{}
	}
	return a
}

func jsonObject(m map[string]any, key string) map[string]any {
	if v, ok := m[key].(map[string]any); ok {
		return v
	}
	return map[string]any{}
}

func jsonArray(m map[string]any, key string) []any {
	if v, ok := m[key].([]any); ok {
		return v
	}
	return []any{}
}

func jsonString(m map[string]any, key string) string {
	switch v := m[key].(type) {
	case string:
		return v
	case float64:
		return fmt.Sprintf("%g", v)
	default:
		return ""
	}
}

func jsonInt(m map[string]any, key string, fallback int) int {
	return int(jsonInt64(m, key, int64(fallback)))
}

func jsonInt64(m map[string]any, key string, fallback int64) int64 {
	switch v := m[key].(type) {
	case float64:
		return int64(v)
	case int64:
		return v
	case int:
		return int64(v)
	default:
		return fallback
	}
}
