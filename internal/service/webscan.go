package service

import (
	"bytes"
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

const (
	scanMaxConcurrency   = 256
	scanConnectTimeout   = 300 * time.Millisecond
	scanWebTimeout       = 1800 * time.Millisecond
	scanMaxResponseBytes = 256 * 1024
)

var (
	whitespacePattern = regexp.MustCompile(`\s+`)
	ipLiteralPattern  = regexp.MustCompile(`^[0-9.]+$`)
)

type scanJobState struct {
	mu     sync.Mutex
	job    *model.ScanJob
	cancel context.CancelFunc
}

type WebScanService struct {
	mu         sync.Mutex
	jobs       map[string]*scanJobState
	metaClient *http.Client
}

func NewWebScanService() *WebScanService {
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{InsecureSkipVerify: true},
		DialContext: (&net.Dialer{
			Timeout: 3 * time.Second,
		}).DialContext,
	}
	return &WebScanService{
		jobs: make(map[string]*scanJobState),
		metaClient: &http.Client{
			Transport: tr,
			Timeout:   5 * time.Second,
		},
	}
}

func (s *WebScanService) Start(req *model.ScanRequest) (*model.ScanJob, error) {
	if req == nil {
		return nil, model.BadRequest("请输入 IP 或域名")
	}
	s.mu.Lock()
	for _, st := range s.jobs {
		st.mu.Lock()
		status := st.job.Status
		st.mu.Unlock()
		if status == "queued" || status == "running" {
			s.mu.Unlock()
			return nil, model.Conflict("已有端口扫描任务正在运行")
		}
	}
	s.mu.Unlock()

	target, err := normalizeScanTarget(req.Target)
	if err != nil {
		return nil, err
	}
	startPort := req.StartPort
	endPort := req.EndPort
	if startPort == 0 && endPort == 0 {
		startPort = 80
		endPort = 65535
	}
	if startPort < 80 || endPort > 65535 || startPort > endPort {
		return nil, model.BadRequest("端口范围必须在 80 到 65535 之间")
	}

	ctx, cancel := context.WithCancel(context.Background())
	job := &model.ScanJob{
		Id:        config.NewUUID(),
		Target:    target,
		StartPort: startPort,
		EndPort:   endPort,
		Total:     endPort - startPort + 1,
		Status:    "queued",
		StartedAt: time.Now().UnixMilli(),
		Results:   []model.Candidate{},
	}
	st := &scanJobState{job: job, cancel: cancel}

	s.mu.Lock()
	s.jobs[job.Id] = st
	s.trimJobsLocked()
	s.mu.Unlock()

	go s.runScan(ctx, st)
	return snapshotScanJob(st), nil
}

func (s *WebScanService) Get(id string) (*model.ScanJob, error) {
	s.mu.Lock()
	st, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return nil, model.BadRequest("扫描任务不存在")
	}
	return snapshotScanJob(st), nil
}

func (s *WebScanService) Cancel(id string) error {
	s.mu.Lock()
	st, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return model.BadRequest("扫描任务不存在")
	}
	st.mu.Lock()
	st.job.Status = "cancelling"
	st.mu.Unlock()
	st.cancel()
	return nil
}

func (s *WebScanService) Shutdown() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.jobs {
		st.cancel()
	}
}

func (s *WebScanService) Lookup(value string) (*model.Candidate, error) {
	input := strings.TrimSpace(value)
	if input == "" {
		return nil, model.BadRequest("请先填写内网或公网 URL")
	}
	if strings.Contains(input, "://") {
		u, err := normalizeLinkURI(input)
		if err != nil {
			return nil, err
		}
		return s.fetchMetadata(u)
	}
	if u, err := normalizeLinkURI("https://" + input); err == nil {
		if cand, err := s.fetchMetadata(u); err == nil {
			return cand, nil
		}
	}
	u, err := normalizeLinkURI("http://" + input)
	if err != nil {
		return nil, err
	}
	return s.fetchMetadata(u)
}

func (s *WebScanService) runScan(ctx context.Context, st *scanJobState) {
	st.mu.Lock()
	st.job.Status = "running"
	target := st.job.Target
	startPort := st.job.StartPort
	endPort := st.job.EndPort
	total := st.job.Total
	st.mu.Unlock()

	defer func() {
		st.mu.Lock()
		st.job.CompletedAt = time.Now().UnixMilli()
		st.mu.Unlock()
	}()

	ips, err := net.LookupHost(target)
	if err != nil || len(ips) == 0 {
		st.mu.Lock()
		st.job.Status = "failed"
		if err != nil {
			st.job.Error = err.Error()
		} else {
			st.job.Error = "无法解析目标主机"
		}
		st.mu.Unlock()
		return
	}
	addr := ips[0]

	concurrency := scanMaxConcurrency
	if total < concurrency {
		concurrency = total
	}
	ports := make(chan int, concurrency)
	var wg sync.WaitGroup
	for i := 0; i < concurrency; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for port := range ports {
				if ctx.Err() != nil {
					return
				}
				cand := inspectPort(addr, target, port)
				st.mu.Lock()
				st.job.Scanned++
				if cand != nil {
					st.job.Results = append(st.job.Results, *cand)
				}
				st.mu.Unlock()
			}
		}()
	}

	for port := startPort; port <= endPort; port++ {
		select {
		case <-ctx.Done():
			break
		case ports <- port:
		}
		if ctx.Err() != nil {
			break
		}
	}
	close(ports)
	wg.Wait()

	st.mu.Lock()
	sort.Slice(st.job.Results, func(i, j int) bool {
		return st.job.Results[i].Port < st.job.Results[j].Port
	})
	if ctx.Err() != nil {
		st.job.Status = "cancelled"
	} else {
		st.job.Status = "completed"
	}
	st.mu.Unlock()
}

func inspectPort(addr, host string, port int) *model.Candidate {
	if !isPortOpen(addr, port) {
		return nil
	}
	tlsFirst := port == 443 || port == 8443 || port == 9443
	if cand := probeHTTP(addr, host, port, tlsFirst); cand != nil {
		return cand
	}
	return probeHTTP(addr, host, port, !tlsFirst)
}

func isPortOpen(addr string, port int) bool {
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(addr, strconv.Itoa(port)), scanConnectTimeout)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

func probeHTTP(addr, host string, port int, secure bool) *model.Candidate {
	rawConn, err := net.DialTimeout("tcp", net.JoinHostPort(addr, strconv.Itoa(port)), scanConnectTimeout)
	if err != nil {
		return nil
	}
	var conn net.Conn = rawConn
	_ = conn.SetDeadline(time.Now().Add(scanWebTimeout))
	if secure {
		tlsCfg := &tls.Config{InsecureSkipVerify: true}
		if !isIPLiteral(host) {
			tlsCfg.ServerName = host
		}
		tlsConn := tls.Client(rawConn, tlsCfg)
		if err := tlsConn.Handshake(); err != nil {
			_ = rawConn.Close()
			return nil
		}
		conn = tlsConn
	}
	defer conn.Close()

	hostHeader := host
	if strings.Contains(host, ":") {
		hostHeader = "[" + host + "]"
	}
	reqText := fmt.Sprintf(
		"GET / HTTP/1.1\r\nHost: %s:%d\r\nUser-Agent: Open-Panel-Scanner/1.0\r\nAccept: text/html,application/xhtml+xml\r\nConnection: close\r\n\r\n",
		hostHeader, port,
	)
	if _, err := conn.Write([]byte(reqText)); err != nil {
		return nil
	}
	respBytes, _ := io.ReadAll(io.LimitReader(conn, scanMaxResponseBytes))
	headerEnd := bytes.Index(respBytes, []byte("\r\n\r\n"))
	if headerEnd < 0 {
		return nil
	}
	headerBlock := string(respBytes[:headerEnd])
	lines := strings.Split(headerBlock, "\r\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "HTTP/") {
		return nil
	}
	statusCode := parseHTTPStatus(lines[0])
	contentType := strings.ToLower(extractRawHeader(lines[1:], "Content-Type"))
	if statusCode != 200 ||
		!(strings.HasPrefix(contentType, "text/html") || strings.HasPrefix(contentType, "application/xhtml+xml")) ||
		strings.EqualFold(extractRawHeader(lines[1:], "X-Open-Panel"), "true") {
		return nil
	}

	protocol := "http"
	if secure {
		protocol = "https"
	}
	portPart := ""
	if !(secure && port == 443) && !(!secure && port == 80) {
		portPart = fmt.Sprintf(":%d", port)
	}
	pageURL := fmt.Sprintf("%s://%s%s/", protocol, hostHeader, portPart)
	meta := parseHTMLMeta(respBytes[headerEnd+4:], pageURL, fmt.Sprintf("%s:%d", host, port))
	desc := meta.description
	if desc == "" {
		desc = fmt.Sprintf("发现的 Web 服务 · HTTP %d", statusCode)
	}
	return &model.Candidate{
		Id:          fmt.Sprintf("%s-%d", protocol, port),
		Host:        host,
		Port:        port,
		Protocol:    protocol,
		Url:         pageURL,
		Title:       limitRunes(meta.title, 100),
		Description: limitRunes(desc, 240),
		IconUrl:     meta.iconURL,
		StatusCode:  statusCode,
	}
}

func (s *WebScanService) fetchMetadata(u *url.URL) (*model.Candidate, error) {
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, model.BadRequestf("无法读取链接信息: %v", err)
	}
	req.Header.Set("User-Agent", "Open-Panel/1.0")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,*/*")

	resp, err := s.metaClient.Do(req)
	if err != nil {
		return nil, model.BadRequestf("无法读取链接信息: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != 200 {
		return nil, model.BadRequestf("链接返回 HTTP %d", resp.StatusCode)
	}
	ct := strings.ToLower(resp.Header.Get("Content-Type"))
	if !(strings.HasPrefix(ct, "text/html") || strings.HasPrefix(ct, "application/xhtml+xml")) {
		return nil, model.BadRequest("链接返回的内容不是 HTML")
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, scanMaxResponseBytes))
	if err != nil {
		return nil, model.BadRequestf("无法读取链接信息: %v", err)
	}
	finalURL := resp.Request.URL.String()
	meta := parseHTMLMeta(body, finalURL, u.Hostname())
	desc := meta.description
	if desc == "" {
		desc = "访问 " + meta.title
	}
	resolved := resp.Request.URL
	port := 80
	if resolved.Scheme == "https" {
		port = 443
	}
	if p := resolved.Port(); p != "" {
		if parsed, err := strconv.Atoi(p); err == nil {
			port = parsed
		}
	}
	return &model.Candidate{
		Id:          config.NewUUID(),
		Host:        resolved.Hostname(),
		Port:        port,
		Protocol:    resolved.Scheme,
		Url:         finalURL,
		Title:       limitRunes(meta.title, 100),
		Description: limitRunes(desc, 240),
		IconUrl:     meta.iconURL,
		StatusCode:  resp.StatusCode,
	}, nil
}

type htmlMeta struct {
	title       string
	description string
	iconURL     string
}

func parseHTMLMeta(body []byte, baseURL, fallbackTitle string) htmlMeta {
	doc, err := html.Parse(bytes.NewReader(body))
	base, _ := url.Parse(baseURL)
	defaultIcon := ""
	if base != nil {
		if fav, err := base.Parse("/favicon.ico"); err == nil {
			defaultIcon = fav.String()
		}
	}
	if err != nil || doc == nil {
		return htmlMeta{title: fallbackTitle, iconURL: defaultIcon}
	}

	var (
		titleTag     string
		h1Text       string
		ogTitle      string
		twTitle      string
		appName      string
		appleTitle   string
		itemName     string
		ogSiteName   string
		descMeta     string
		ogDesc       string
		twDesc       string
		iconHref     string
	)

	var walk func(*html.Node)
	walk = func(n *html.Node) {
		if n.Type == html.ElementNode {
			switch n.Data {
			case "title":
				if titleTag == "" {
					titleTag = cleanText(nodeText(n))
				}
			case "h1":
				if h1Text == "" {
					h1Text = cleanText(nodeText(n))
				}
			case "meta":
				name := strings.ToLower(getAttr(n, "name"))
				prop := strings.ToLower(getAttr(n, "property"))
				itemprop := strings.ToLower(getAttr(n, "itemprop"))
				content := cleanText(getAttr(n, "content"))
				if content != "" {
					switch {
					case prop == "og:title" && ogTitle == "":
						ogTitle = content
					case name == "twitter:title" && twTitle == "":
						twTitle = content
					case name == "application-name" && appName == "":
						appName = content
					case name == "apple-mobile-web-app-title" && appleTitle == "":
						appleTitle = content
					case itemprop == "name" && itemName == "":
						itemName = content
					case prop == "og:site_name" && ogSiteName == "":
						ogSiteName = content
					case name == "description" && descMeta == "":
						descMeta = content
					case prop == "og:description" && ogDesc == "":
						ogDesc = content
					case name == "twitter:description" && twDesc == "":
						twDesc = content
					}
				}
			case "link":
				if iconHref == "" {
					rel := strings.ToLower(getAttr(n, "rel"))
					href := strings.TrimSpace(getAttr(n, "href"))
					if href != "" && strings.Contains(rel, "icon") {
						iconHref = href
					}
				}
			}
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(doc)

	title := firstNonEmpty(titleTag, ogTitle, twTitle, appName, appleTitle, itemName, ogSiteName, h1Text, fallbackTitle)
	desc := firstNonEmpty(descMeta, ogDesc, twDesc)
	icon := defaultIcon
	if iconHref != "" && base != nil {
		if resolved, err := base.Parse(iconHref); err == nil && resolved.String() != "" {
			icon = resolved.String()
		}
	}
	return htmlMeta{title: title, description: desc, iconURL: icon}
}

func getAttr(n *html.Node, key string) string {
	for _, a := range n.Attr {
		if strings.EqualFold(a.Key, key) {
			return a.Val
		}
	}
	return ""
}

func nodeText(n *html.Node) string {
	var buf strings.Builder
	var walk func(*html.Node)
	walk = func(cur *html.Node) {
		if cur.Type == html.TextNode {
			buf.WriteString(cur.Data)
		}
		for c := cur.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(n)
	return buf.String()
}

func cleanText(s string) string {
	return strings.TrimSpace(whitespacePattern.ReplaceAllString(s, " "))
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

func limitRunes(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max])
}

func parseHTTPStatus(line string) int {
	parts := strings.SplitN(line, " ", 3)
	if len(parts) < 2 {
		return 0
	}
	code, _ := strconv.Atoi(parts[1])
	return code
}

func extractRawHeader(lines []string, name string) string {
	for _, line := range lines {
		idx := strings.IndexByte(line, ':')
		if idx > 0 && strings.EqualFold(strings.TrimSpace(line[:idx]), name) {
			return strings.TrimSpace(line[idx+1:])
		}
	}
	return ""
}

func normalizeScanTarget(value string) (string, error) {
	target := strings.TrimSpace(value)
	if target == "" {
		return "", model.BadRequest("请输入 IP 或域名")
	}
	if strings.Contains(target, "://") {
		u, err := url.Parse(target)
		if err != nil || u.Hostname() == "" {
			return "", model.BadRequest("IP 或域名格式不正确")
		}
		target = u.Hostname()
	}
	if target == "" || strings.Contains(target, "/") || strings.Contains(target, " ") {
		return "", model.BadRequest("IP 或域名格式不正确")
	}
	return target, nil
}

func normalizeLinkURI(value string) (*url.URL, error) {
	u, err := url.Parse(value)
	if err != nil {
		return nil, model.BadRequest("链接必须是有效的 HTTP 或 HTTPS URL")
	}
	scheme := strings.ToLower(u.Scheme)
	if (scheme != "http" && scheme != "https") || u.Hostname() == "" {
		return nil, model.BadRequest("链接必须是有效的 HTTP 或 HTTPS URL")
	}
	return u, nil
}

func isIPLiteral(host string) bool {
	return ipLiteralPattern.MatchString(host) || strings.Contains(host, ":")
}

func snapshotScanJob(st *scanJobState) *model.ScanJob {
	st.mu.Lock()
	defer st.mu.Unlock()
	copied := *st.job
	copied.Results = make([]model.Candidate, len(st.job.Results))
	copy(copied.Results, st.job.Results)
	return &copied
}

func (s *WebScanService) trimJobsLocked() {
	if len(s.jobs) <= 20 {
		return
	}
	type item struct {
		id        string
		startedAt int64
	}
	var finished []item
	for id, st := range s.jobs {
		st.mu.Lock()
		status := st.job.Status
		startedAt := st.job.StartedAt
		st.mu.Unlock()
		if status != "running" && status != "queued" {
			finished = append(finished, item{id: id, startedAt: startedAt})
		}
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].startedAt < finished[j].startedAt })
	excess := len(s.jobs) - 20
	for i := 0; i < excess && i < len(finished); i++ {
		delete(s.jobs, finished[i].id)
	}
}
