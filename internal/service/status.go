package service

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/cpu"
	"github.com/shirou/gopsutil/v4/disk"
	"github.com/shirou/gopsutil/v4/mem"
	gopsnet "github.com/shirou/gopsutil/v4/net"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

type StatusService struct {
	repo        *config.Repository
	softwareSvc *SoftwareServiceStatusService
	cpuMu       sync.Mutex
	prevCPUTime *cpu.TimesStat
}

func NewStatusService(repo *config.Repository, softwareSvc *SoftwareServiceStatusService) *StatusService {
	s := &StatusService{
		repo:        repo,
		softwareSvc: softwareSvc,
	}
	if times, err := cpu.Times(false); err == nil && len(times) > 0 {
		t := times[0]
		s.prevCPUTime = &t
	}
	return s
}

func (s *StatusService) SystemStatuses() map[string]any {
	cfg := s.repo.Get()
	var cards []model.Card
	commonNeeded := false
	for _, c := range cfg.Cards {
		if c.Enabled && c.Type == "system" {
			cards = append(cards, c)
			if c.System == nil || c.System.Metric != "storage" {
				commonNeeded = true
			}
		}
	}
	var common map[string]any
	if commonNeeded {
		common = s.systemStatus()
	}
	res := make(map[string]any, len(cards))
	for _, c := range cards {
		if c.System != nil && c.System.Metric == "storage" {
			res[c.Id] = s.storageStatus(c.System)
		} else {
			res[c.Id] = common
		}
	}
	return res
}

func (s *StatusService) ServiceStatuses() map[string]any {
	cfg := s.repo.Get()
	var cards []model.Card
	for _, c := range cfg.Cards {
		if c.Enabled && c.Type == "service" && c.Service != nil {
			cards = append(cards, c)
		}
	}
	res := make(map[string]any, len(cards))
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, card := range cards {
		card := card
		wg.Add(1)
		go func() {
			defer wg.Done()
			st := s.softwareSvc.Status(card.Service)
			mu.Lock()
			res[card.Id] = st
			mu.Unlock()
		}()
	}
	wg.Wait()
	return res
}

func (s *StatusService) DockerStatuses() map[string]any {
	cfg := s.repo.Get()
	containerStatuses := s.collectDockerStatuses(cfg.Cards)
	res := make(map[string]any)
	for _, c := range cfg.Cards {
		if c.Enabled && c.Type == "docker" && c.Docker != nil {
			if st, ok := containerStatuses[c.Docker.ContainerId]; ok {
				res[c.Id] = st
			} else {
				res[c.Id] = statusOffline("未找到容器")
			}
		}
	}
	return res
}

func (s *StatusService) Containers() ([]map[string]any, error) {
	docker, err := NewDockerClient(4 * time.Second)
	if err != nil {
		return nil, model.Conflict("Docker 不可用，请检查 Socket 挂载和权限")
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	containers, err := docker.ListContainers(ctx, true)
	if err != nil {
		return nil, model.Conflict("Docker 不可用，请检查 Socket 挂载和权限")
	}
	result := make([]map[string]any, 0, len(containers))
	for _, c := range containers {
		name := shortID(c.ID)
		if len(c.Names) > 0 {
			name = strings.TrimPrefix(c.Names[0], "/")
		}
		result = append(result, map[string]any{
			"id":          name,
			"containerId": c.ID,
			"name":        name,
			"image":       c.Image,
			"state":       c.State,
			"label":       fmt.Sprintf("%s · %s · %s", name, c.Image, c.State),
		})
	}
	return result, nil
}

func (s *StatusService) ContainerAction(containerID, action string) (map[string]any, error) {
	if strings.TrimSpace(containerID) == "" {
		return nil, model.BadRequest("容器 ID 或名称不能为空")
	}
	if action != "start" && action != "stop" && action != "restart" {
		return nil, model.BadRequest("不支持的容器操作")
	}
	docker, err := NewDockerClient(12 * time.Second)
	if err != nil {
		return nil, model.Conflictf("容器操作失败: %v", err)
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	switch action {
	case "start":
		err = docker.StartContainer(ctx, containerID)
	case "stop":
		err = docker.StopContainer(ctx, containerID, 10)
	case "restart":
		err = docker.RestartContainer(ctx, containerID, 10)
	}
	if err != nil {
		return nil, model.Conflictf("容器操作失败: %v", err)
	}
	st, err := s.containerStatus(ctx, docker, containerID)
	if err != nil {
		return nil, model.Conflictf("容器操作失败: %v", err)
	}
	return st, nil
}

func (s *StatusService) systemStatus() map[string]any {
	cpuPercent := s.readCPUPercent()
	var memUsed, memTotal uint64
	if vm, err := mem.VirtualMemory(); err == nil && vm != nil {
		memTotal = vm.Total
		if vm.Total >= vm.Available {
			memUsed = vm.Total - vm.Available
		} else {
			memUsed = vm.Used
		}
	}
	var recv, sent uint64
	if counters, err := gopsnet.IOCounters(true); err == nil {
		for _, c := range counters {
			recv += c.BytesRecv
			sent += c.BytesSent
		}
	}
	return map[string]any{
		"online":          true,
		"cpuPercent":      math.Round(math.Max(0, cpuPercent)*10) / 10.0,
		"memoryUsed":      memUsed,
		"memoryTotal":     memTotal,
		"networkReceived": recv,
		"networkSent":     sent,
	}
}

func (s *StatusService) readCPUPercent() float64 {
	s.cpuMu.Lock()
	defer s.cpuMu.Unlock()

	times, err := cpu.Times(false)
	if err != nil || len(times) == 0 {
		return 0
	}
	cur := times[0]
	if s.prevCPUTime == nil {
		s.prevCPUTime = &cur
		return 0
	}
	prev := *s.prevCPUTime
	s.prevCPUTime = &cur

	prevTotal := cpuTotalTicks(prev)
	curTotal := cpuTotalTicks(cur)
	totalDelta := curTotal - prevTotal
	if totalDelta <= 0 {
		return 0
	}
	idleDelta := (cur.Idle + cur.Iowait) - (prev.Idle + prev.Iowait)
	busy := totalDelta - idleDelta
	if busy < 0 {
		busy = 0
	}
	pct := (busy / totalDelta) * 100.0
	if pct > 100 {
		pct = 100
	}
	return pct
}

func cpuTotalTicks(t cpu.TimesStat) float64 {
	return t.User + t.System + t.Idle + t.Nice + t.Iowait + t.Irq + t.Softirq + t.Steal
}

func (s *StatusService) storageStatus(card *model.SystemCard) map[string]any {
	configuredPath := strings.TrimSpace(card.StoragePath)
	if configuredPath == "" {
		configuredPath = "."
	}
	absPath, err := filepath.Abs(configuredPath)
	if err != nil {
		return map[string]any{
			"online":   false,
			"diskPath": configuredPath,
			"status":   "无法读取路径: " + err.Error(),
		}
	}
	info, err := os.Stat(absPath)
	if err != nil || !info.IsDir() {
		return map[string]any{
			"online":   false,
			"diskPath": configuredPath,
			"status":   "无法读取路径: 文件夹不存在",
		}
	}
	usage, err := disk.Usage(absPath)
	if err != nil {
		return map[string]any{
			"online":   false,
			"diskPath": configuredPath,
			"status":   "无法读取路径: " + err.Error(),
		}
	}
	used := uint64(0)
	if usage.Total >= usage.Free {
		used = usage.Total - usage.Free
	}
	return map[string]any{
		"online":        true,
		"diskPath":      absPath,
		"diskUsed":      used,
		"diskAvailable": usage.Free,
		"diskTotal":     usage.Total,
	}
}

func (s *StatusService) collectDockerStatuses(cards []model.Card) map[string]map[string]any {
	requested := make(map[string]bool)
	needed := false
	for _, c := range cards {
		if c.Enabled && c.Type == "docker" {
			needed = true
			if c.Docker != nil && strings.TrimSpace(c.Docker.ContainerId) != "" {
				requested[c.Docker.ContainerId] = true
			}
		}
	}
	if !needed {
		return map[string]map[string]any{}
	}

	result := make(map[string]map[string]any)
	docker, err := NewDockerClient(4 * time.Second)
	if err != nil {
		result[""] = statusOffline("Docker 不可用")
		return result
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	containers, err := docker.ListContainers(ctx, true)
	if err != nil {
		result[""] = statusOffline("Docker 不可用")
		return result
	}

	details := make(map[string]map[string]any)
	var mu sync.Mutex
	var wg sync.WaitGroup
	for _, c := range containers {
		if isContainerRequested(c, requested) {
			c := c
			wg.Add(1)
			go func() {
				defer wg.Done()
				if st, err := s.containerStatus(ctx, docker, c.ID); err == nil {
					mu.Lock()
					details[c.ID] = st
					mu.Unlock()
				}
			}()
		}
	}
	wg.Wait()

	for _, c := range containers {
		st, ok := details[c.ID]
		if !ok {
			st = basicContainerStatus(c)
		}
		result[c.ID] = st
		for _, name := range c.Names {
			result[strings.TrimPrefix(name, "/")] = st
		}
	}
	return result
}

func isContainerRequested(c DockerContainerSummary, requested map[string]bool) bool {
	for id := range requested {
		if strings.HasPrefix(c.ID, id) {
			return true
		}
	}
	for _, name := range c.Names {
		if requested[strings.TrimPrefix(name, "/")] {
			return true
		}
	}
	return false
}

func basicContainerStatus(c DockerContainerSummary) map[string]any {
	running := strings.EqualFold(c.State, "running")
	summary := dockerStateLabel(c.State)
	if running {
		summary = "运行中"
	}
	return map[string]any{
		"online":  running,
		"state":   c.State,
		"status":  c.Status,
		"summary": summary,
	}
}

func (s *StatusService) containerStatus(ctx context.Context, docker *DockerClient, containerID string) (map[string]any, error) {
	inspect, err := docker.InspectContainer(ctx, containerID)
	if err != nil {
		return nil, err
	}
	running := inspect.State != nil && inspect.State.Running
	stateValue := "unknown"
	health := ""
	startedAt := ""
	if inspect.State != nil {
		if inspect.State.Status != "" {
			stateValue = inspect.State.Status
		}
		if inspect.State.Health != nil {
			health = inspect.State.Health.Status
		}
		startedAt = inspect.State.StartedAt
	}

	status := map[string]any{
		"online": running && !strings.EqualFold(health, "unhealthy"),
		"state":  stateValue,
		"status": dockerStateLabel(stateValue),
	}
	if strings.TrimSpace(health) != "" {
		status["health"] = health
	}
	var uptime int64
	if running {
		uptime = calcUptimeSeconds(startedAt)
	}
	status["uptimeSeconds"] = uptime

	if running {
		statsCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
		stats, err := docker.ContainerStats(statsCtx, containerID)
		cancel()
		if err == nil && stats != nil {
			addDockerResourceUsage(status, stats)
		}
	}
	if running {
		status["summary"] = "运行 " + formatDurationCN(uptime)
	} else {
		status["summary"] = dockerStateLabel(stateValue)
	}
	return status, nil
}

func addDockerResourceUsage(status map[string]any, stats *DockerContainerStats) {
	cpuPct := calcDockerCPUPercent(stats)
	status["cpuPercent"] = math.Round(math.Max(0, cpuPct)*10.0) / 10.0
	used := uint64(0)
	if stats.MemoryStats.Usage > stats.MemoryStats.Stats.Cache {
		used = stats.MemoryStats.Usage - stats.MemoryStats.Stats.Cache
	}
	status["memoryUsed"] = used
	status["memoryLimit"] = stats.MemoryStats.Limit
}

func calcDockerCPUPercent(stats *DockerContainerStats) float64 {
	if stats.CPUStats.CPUUsage.TotalUsage <= stats.PreCPUStats.CPUUsage.TotalUsage ||
		stats.CPUStats.SystemCPUUsage <= stats.PreCPUStats.SystemCPUUsage {
		return 0
	}
	cpuDelta := float64(stats.CPUStats.CPUUsage.TotalUsage - stats.PreCPUStats.CPUUsage.TotalUsage)
	sysDelta := float64(stats.CPUStats.SystemCPUUsage - stats.PreCPUStats.SystemCPUUsage)
	cpus := float64(stats.CPUStats.OnlineCPUs)
	if cpus <= 0 {
		cpus = float64(len(stats.CPUStats.CPUUsage.PercpuUsage))
	}
	if cpus < 1 {
		cpus = 1
	}
	return (cpuDelta / sysDelta) * cpus * 100.0
}

func calcUptimeSeconds(startedAt string) int64 {
	if strings.TrimSpace(startedAt) == "" {
		return 0
	}
	t, err := time.Parse(time.RFC3339Nano, startedAt)
	if err != nil {
		return 0
	}
	sec := int64(time.Since(t).Seconds())
	if sec < 0 {
		return 0
	}
	return sec
}

func formatDurationCN(seconds int64) string {
	days := seconds / 86400
	hours := (seconds % 86400) / 3600
	if days > 0 {
		if hours > 0 {
			return fmt.Sprintf("%d天%d小时", days, hours)
		}
		return fmt.Sprintf("%d天", days)
	}
	minutes := (seconds % 3600) / 60
	if hours > 0 {
		if minutes > 0 {
			return fmt.Sprintf("%d小时%d分", hours, minutes)
		}
		return fmt.Sprintf("%d小时", hours)
	}
	if minutes < 0 {
		minutes = 0
	}
	return fmt.Sprintf("%d分钟", minutes)
}

func dockerStateLabel(state string) string {
	switch strings.ToLower(state) {
	case "running":
		return "运行中"
	case "created":
		return "已创建"
	case "exited":
		return "已停止"
	case "paused":
		return "已暂停"
	case "restarting":
		return "重启中"
	case "dead":
		return "异常退出"
	case "":
		return "未知"
	default:
		return state
	}
}

func statusOffline(msg string) map[string]any {
	return map[string]any{
		"online": false,
		"status": msg,
	}
}
