package service

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// DockerClient 轻量级 Docker Engine HTTP API 客户端（支持 Unix Socket 和 TCP）。
type DockerClient struct {
	baseURL string
	http    *http.Client
}

func NewDockerClient(responseTimeout time.Duration) (*DockerClient, error) {
	host := strings.TrimSpace(os.Getenv("DOCKER_HOST"))
	if host == "" {
		host = detectDockerSocket()
	}
	if host == "" {
		return nil, fmt.Errorf("未找到可用的 Docker Socket")
	}

	if strings.HasPrefix(host, "unix://") {
		sockPath := strings.TrimPrefix(host, "unix://")
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				d.Timeout = 4 * time.Second
				return d.DialContext(ctx, "unix", sockPath)
			},
		}
		return &DockerClient{
			baseURL: "http://docker",
			http: &http.Client{
				Transport: tr,
				Timeout:   responseTimeout,
			},
		}, nil
	}

	baseURL := host
	if strings.HasPrefix(baseURL, "tcp://") {
		baseURL = "http://" + strings.TrimPrefix(baseURL, "tcp://")
	}
	baseURL = strings.TrimRight(baseURL, "/")
	tr := &http.Transport{
		DialContext: (&net.Dialer{Timeout: 4 * time.Second}).DialContext,
	}
	return &DockerClient{
		baseURL: baseURL,
		http: &http.Client{
			Transport: tr,
			Timeout:   responseTimeout,
		},
	}, nil
}

func (c *DockerClient) Close() {
	if c != nil && c.http != nil {
		c.http.CloseIdleConnections()
	}
}

func detectDockerSocket() string {
	candidates := []string{"/var/run/docker.sock", "/run/docker.sock"}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		candidates = append(candidates, filepath.Join(home, ".docker", "run", "docker.sock"))
	}
	for _, p := range candidates {
		if _, err := os.Stat(p); err == nil {
			return "unix://" + p
		}
	}
	return ""
}

// --- Docker Engine API 数据结构 ---

type DockerContainerSummary struct {
	ID      string            `json:"Id"`
	Names   []string          `json:"Names"`
	Image   string            `json:"Image"`
	ImageID string            `json:"ImageID"`
	State   string            `json:"State"`
	Status  string            `json:"Status"`
	Labels  map[string]string `json:"Labels"`
}

type DockerContainerInspect struct {
	ID              string                   `json:"Id"`
	Name            string                   `json:"Name"`
	Image           string                   `json:"Image"`
	State           *DockerContainerState    `json:"State"`
	Config          *DockerContainerConfig   `json:"Config"`
	HostConfig      *DockerHostConfig        `json:"HostConfig"`
	Mounts          []DockerMountPoint       `json:"Mounts"`
	NetworkSettings *DockerNetworkSettings   `json:"NetworkSettings"`
}

type DockerContainerState struct {
	Status    string        `json:"Status"`
	Running   bool          `json:"Running"`
	StartedAt string        `json:"StartedAt"`
	Health    *DockerHealth `json:"Health"`
}

type DockerHealth struct {
	Status string `json:"Status"`
}

type DockerContainerConfig struct {
	Hostname        string                 `json:"Hostname,omitempty"`
	Domainname      string                 `json:"Domainname,omitempty"`
	User            string                 `json:"User,omitempty"`
	AttachStdin     bool                   `json:"AttachStdin,omitempty"`
	AttachStdout    bool                   `json:"AttachStdout,omitempty"`
	AttachStderr    bool                   `json:"AttachStderr,omitempty"`
	ExposedPorts    map[string]any         `json:"ExposedPorts,omitempty"`
	Tty             bool                   `json:"Tty,omitempty"`
	OpenStdin       bool                   `json:"OpenStdin,omitempty"`
	StdinOnce       bool                   `json:"StdinOnce,omitempty"`
	Env             []string               `json:"Env,omitempty"`
	Cmd             []string               `json:"Cmd,omitempty"`
	Healthcheck     map[string]any         `json:"Healthcheck,omitempty"`
	Image           string                 `json:"Image,omitempty"`
	Volumes         map[string]any         `json:"Volumes,omitempty"`
	WorkingDir      string                 `json:"WorkingDir,omitempty"`
	Entrypoint      []string               `json:"Entrypoint,omitempty"`
	NetworkDisabled bool                   `json:"NetworkDisabled,omitempty"`
	MacAddress      string                 `json:"MacAddress,omitempty"`
	Labels          map[string]string      `json:"Labels,omitempty"`
	StopSignal      string                 `json:"StopSignal,omitempty"`
	StopTimeout     *int                   `json:"StopTimeout,omitempty"`
}

type DockerRestartPolicy struct {
	Name              string `json:"Name,omitempty"`
	MaximumRetryCount int    `json:"MaximumRetryCount,omitempty"`
}

type DockerPortBinding struct {
	HostIP   string `json:"HostIp,omitempty"`
	HostPort string `json:"HostPort,omitempty"`
}

type DockerHostConfig struct {
	Binds           []string                       `json:"Binds,omitempty"`
	ContainerIDFile string                         `json:"ContainerIDFile,omitempty"`
	LogConfig       map[string]any                 `json:"LogConfig,omitempty"`
	NetworkMode     string                         `json:"NetworkMode,omitempty"`
	PortBindings    map[string][]DockerPortBinding `json:"PortBindings,omitempty"`
	RestartPolicy   *DockerRestartPolicy           `json:"RestartPolicy,omitempty"`
	AutoRemove      bool                           `json:"AutoRemove,omitempty"`
	VolumeDriver    string                         `json:"VolumeDriver,omitempty"`
	VolumesFrom     []string                       `json:"VolumesFrom,omitempty"`
	CapAdd          []string                       `json:"CapAdd,omitempty"`
	CapDrop         []string                       `json:"CapDrop,omitempty"`
	Dns             []string                       `json:"Dns,omitempty"`
	DnsOptions      []string                       `json:"DnsOptions,omitempty"`
	DnsSearch       []string                       `json:"DnsSearch,omitempty"`
	ExtraHosts      []string                       `json:"ExtraHosts,omitempty"`
	GroupAdd        []string                       `json:"GroupAdd,omitempty"`
	IpcMode         string                         `json:"IpcMode,omitempty"`
	Links           []string                       `json:"Links,omitempty"`
	PidMode         string                         `json:"PidMode,omitempty"`
	Privileged      bool                           `json:"Privileged,omitempty"`
	PublishAllPorts bool                           `json:"PublishAllPorts,omitempty"`
	ReadonlyRootfs  bool                           `json:"ReadonlyRootfs,omitempty"`
	SecurityOpt     []string                       `json:"SecurityOpt,omitempty"`
	Tmpfs           map[string]string              `json:"Tmpfs,omitempty"`
	UTSMode         string                         `json:"UTSMode,omitempty"`
	UsernsMode      string                         `json:"UsernsMode,omitempty"`
	ShmSize         int64                          `json:"ShmSize,omitempty"`
	Sysctls         map[string]string              `json:"Sysctls,omitempty"`
	Runtime         string                         `json:"Runtime,omitempty"`
	Devices         []any                          `json:"Devices,omitempty"`
	DeviceRequests  []any                          `json:"DeviceRequests,omitempty"`
	Memory          int64                          `json:"Memory,omitempty"`
	NanoCpus        int64                          `json:"NanoCpus,omitempty"`
	CpuShares       int64                          `json:"CpuShares,omitempty"`
	CpusetCpus      string                         `json:"CpusetCpus,omitempty"`
	Ulimits         []any                          `json:"Ulimits,omitempty"`
	Init            *bool                          `json:"Init,omitempty"`
	Mounts          []any                          `json:"Mounts,omitempty"`
}

type DockerMountPoint struct {
	Type        string `json:"Type"`
	Name        string `json:"Name"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
	RW          bool   `json:"RW"`
}

type DockerNetworkSettings struct {
	Networks map[string]*DockerEndpointSettings `json:"Networks"`
}

type DockerEndpointSettings struct {
	IPAMConfig *DockerEndpointIPAMConfig `json:"IPAMConfig,omitempty"`
	Aliases    []string                  `json:"Aliases,omitempty"`
	NetworkID  string                    `json:"NetworkID,omitempty"`
}

type DockerEndpointIPAMConfig struct {
	IPv4Address string `json:"IPv4Address,omitempty"`
	IPv6Address string `json:"IPv6Address,omitempty"`
}

type DockerContainerStats struct {
	CPUStats    DockerCPUStats    `json:"cpu_stats"`
	PreCPUStats DockerCPUStats    `json:"precpu_stats"`
	MemoryStats DockerMemoryStats `json:"memory_stats"`
}

type DockerCPUStats struct {
	CPUUsage struct {
		TotalUsage  uint64   `json:"total_usage"`
		PercpuUsage []uint64 `json:"percpu_usage"`
	} `json:"cpu_usage"`
	SystemCPUUsage uint64 `json:"system_cpu_usage"`
	OnlineCPUs     uint32 `json:"online_cpus"`
}

type DockerMemoryStats struct {
	Usage uint64 `json:"usage"`
	Limit uint64 `json:"limit"`
	Stats struct {
		Cache uint64 `json:"cache"`
	} `json:"stats"`
}

type DockerImageSummary struct {
	ID       string   `json:"Id"`
	RepoTags []string `json:"RepoTags"`
	Size     int64    `json:"Size"`
}

type DockerImageInspect struct {
	ID          string   `json:"Id"`
	RepoTags    []string `json:"RepoTags"`
	RepoDigests []string `json:"RepoDigests"`
}

type DockerPullEvent struct {
	ID             string `json:"id"`
	Status         string `json:"status"`
	Error          string `json:"error"`
	ErrorDetail    *struct {
		Message string `json:"message"`
	} `json:"errorDetail"`
	ProgressDetail *struct {
		Current int64 `json:"current"`
		Total   int64 `json:"total"`
	} `json:"progressDetail"`
}

// --- API 方法 ---

func (c *DockerClient) doJSON(ctx context.Context, method, path string, headers map[string]string, reqBody any, out any) error {
	var bodyReader io.Reader
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		bodyReader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, bodyReader)
	if err != nil {
		return err
	}
	if reqBody != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := extractDockerError(raw, resp.StatusCode)
		return fmt.Errorf("%s", msg)
	}
	if out != nil && len(raw) > 0 {
		return json.Unmarshal(raw, out)
	}
	return nil
}

func extractDockerError(raw []byte, code int) string {
	var e struct {
		Message string `json:"message"`
	}
	if json.Unmarshal(raw, &e) == nil && strings.TrimSpace(e.Message) != "" {
		return e.Message
	}
	return fmt.Sprintf("Docker API 返回 HTTP %d", code)
}

func (c *DockerClient) Ping(ctx context.Context) error {
	return c.doJSON(ctx, http.MethodGet, "/_ping", nil, nil, nil)
}

func (c *DockerClient) ListContainers(ctx context.Context, all bool) ([]DockerContainerSummary, error) {
	path := "/containers/json"
	if all {
		path += "?all=1"
	}
	var res []DockerContainerSummary
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &res); err != nil {
		return nil, err
	}
	return res, nil
}

func (c *DockerClient) InspectContainer(ctx context.Context, id string) (*DockerContainerInspect, error) {
	var res DockerContainerInspect
	if err := c.doJSON(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/json", nil, nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *DockerClient) ContainerStats(ctx context.Context, id string) (*DockerContainerStats, error) {
	var res DockerContainerStats
	if err := c.doJSON(ctx, http.MethodGet, "/containers/"+url.PathEscape(id)+"/stats?stream=0", nil, nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *DockerClient) StartContainer(ctx context.Context, id string) error {
	return c.doJSON(ctx, http.MethodPost, "/containers/"+url.PathEscape(id)+"/start", nil, nil, nil)
}

func (c *DockerClient) StopContainer(ctx context.Context, id string, timeoutSec int) error {
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/containers/%s/stop?t=%d", url.PathEscape(id), timeoutSec), nil, nil, nil)
}

func (c *DockerClient) RestartContainer(ctx context.Context, id string, timeoutSec int) error {
	return c.doJSON(ctx, http.MethodPost, fmt.Sprintf("/containers/%s/restart?t=%d", url.PathEscape(id), timeoutSec), nil, nil, nil)
}

func (c *DockerClient) RemoveContainer(ctx context.Context, id string, force, removeVolumes bool) error {
	path := fmt.Sprintf("/containers/%s?force=%t&v=%t", url.PathEscape(id), force, removeVolumes)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil)
}

func (c *DockerClient) CreateContainer(ctx context.Context, name string, payload map[string]any) (string, error) {
	var res struct {
		ID string `json:"Id"`
	}
	path := "/containers/create?name=" + url.QueryEscape(name)
	if err := c.doJSON(ctx, http.MethodPost, path, nil, payload, &res); err != nil {
		return "", err
	}
	return res.ID, nil
}

func (c *DockerClient) ConnectNetwork(ctx context.Context, networkID, containerID string, endpoint *DockerEndpointSettings) error {
	payload := map[string]any{
		"Container": containerID,
	}
	if endpoint != nil {
		payload["EndpointConfig"] = endpoint
	}
	return c.doJSON(ctx, http.MethodPost, "/networks/"+url.PathEscape(networkID)+"/connect", nil, payload, nil)
}

func (c *DockerClient) ListImages(ctx context.Context, all bool) ([]DockerImageSummary, error) {
	path := "/images/json"
	if all {
		path += "?all=1"
	}
	var res []DockerImageSummary
	if err := c.doJSON(ctx, http.MethodGet, path, nil, nil, &res); err != nil {
		return nil, err
	}
	return res, nil
}

func (c *DockerClient) InspectImage(ctx context.Context, ref string) (*DockerImageInspect, error) {
	var res DockerImageInspect
	if err := c.doJSON(ctx, http.MethodGet, "/images/"+url.PathEscape(ref)+"/json", nil, nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (c *DockerClient) TagImage(ctx context.Context, id, repo, tag string) error {
	path := fmt.Sprintf("/images/%s/tag?repo=%s&tag=%s", url.PathEscape(id), url.QueryEscape(repo), url.QueryEscape(tag))
	return c.doJSON(ctx, http.MethodPost, path, nil, nil, nil)
}

func (c *DockerClient) RemoveImage(ctx context.Context, ref string, force, noPrune bool) error {
	path := fmt.Sprintf("/images/%s?force=%t&noprune=%t", url.PathEscape(ref), force, noPrune)
	return c.doJSON(ctx, http.MethodDelete, path, nil, nil, nil)
}

func (c *DockerClient) DistributionDigest(ctx context.Context, image string) (string, error) {
	headers := map[string]string{}
	if authHeader := encodeRegistryAuthHeader(image); authHeader != "" {
		headers["X-Registry-Auth"] = authHeader
	}
	var res struct {
		Descriptor struct {
			Digest string `json:"digest"`
		} `json:"Descriptor"`
	}
	path := "/distribution/" + url.PathEscape(image) + "/json"
	if err := c.doJSON(ctx, http.MethodGet, path, headers, nil, &res); err != nil {
		return "", err
	}
	if strings.TrimSpace(res.Descriptor.Digest) == "" {
		return "", fmt.Errorf("远端仓库未返回镜像摘要")
	}
	return res.Descriptor.Digest, nil
}

func (c *DockerClient) PullImageStream(ctx context.Context, image string, onEvent func(DockerPullEvent)) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost,
		c.baseURL+"/images/create?fromImage="+url.QueryEscape(image), nil)
	if err != nil {
		return err
	}
	if authHeader := encodeRegistryAuthHeader(image); authHeader != "" {
		req.Header.Set("X-Registry-Auth", authHeader)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("%s", extractDockerError(raw, resp.StatusCode))
	}

	dec := json.NewDecoder(resp.Body)
	for {
		var ev DockerPullEvent
		if err := dec.Decode(&ev); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		if onEvent != nil {
			onEvent(ev)
		}
		if ev.Error != "" {
			return fmt.Errorf("%s", ev.Error)
		}
		if ev.ErrorDetail != nil && ev.ErrorDetail.Message != "" {
			return fmt.Errorf("%s", ev.ErrorDetail.Message)
		}
	}
}

// --- 读取 ~/.docker/config.json 认证信息 ---

type dockerAuthConfig struct {
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
	Auth     string `json:"auth,omitempty"`
}

func lookupDockerAuth(image string) *dockerAuthConfig {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	cfgPath := filepath.Join(home, ".docker", "config.json")
	if custom := strings.TrimSpace(os.Getenv("DOCKER_CONFIG")); custom != "" {
		cfgPath = filepath.Join(custom, "config.json")
	}
	raw, err := os.ReadFile(cfgPath)
	if err != nil {
		return nil
	}
	var parsed struct {
		Auths map[string]struct {
			Auth     string `json:"auth"`
			Username string `json:"username"`
			Password string `json:"password"`
		} `json:"auths"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil || len(parsed.Auths) == 0 {
		return nil
	}
	reg := extractRegistryHost(image)
	candidates := []string{reg, "https://" + reg, "https://" + reg + "/v1/"}
	if reg == "registry-1.docker.io" || reg == "docker.io" {
		candidates = append(candidates, "https://index.docker.io/v1/", "index.docker.io", "docker.io")
	}
	for _, key := range candidates {
		entry, ok := parsed.Auths[key]
		if !ok {
			continue
		}
		user, pass := entry.Username, entry.Password
		if user == "" && pass == "" && entry.Auth != "" {
			if decoded, err := base64.StdEncoding.DecodeString(entry.Auth); err == nil {
				if idx := strings.IndexByte(string(decoded), ':'); idx >= 0 {
					user = string(decoded[:idx])
					pass = string(decoded[idx+1:])
				}
			}
		}
		if user != "" || pass != "" {
			return &dockerAuthConfig{Username: user, Password: pass}
		}
	}
	return nil
}

func encodeRegistryAuthHeader(image string) string {
	auth := lookupDockerAuth(image)
	if auth == nil {
		return ""
	}
	b, err := json.Marshal(auth)
	if err != nil {
		return ""
	}
	return base64.URLEncoding.EncodeToString(b)
}

func extractRegistryHost(image string) string {
	repo := image
	if idx := strings.LastIndex(repo, ":"); idx > strings.LastIndex(repo, "/") {
		repo = repo[:idx]
	}
	slash := strings.IndexByte(repo, '/')
	if slash < 0 {
		return "registry-1.docker.io"
	}
	first := repo[:slash]
	if strings.Contains(first, ".") || strings.Contains(first, ":") || first == "localhost" {
		if first == "docker.io" || first == "index.docker.io" {
			return "registry-1.docker.io"
		}
		return first
	}
	return "registry-1.docker.io"
}
