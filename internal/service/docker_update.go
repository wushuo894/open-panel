package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wushuo894/open-panel/internal/config"
	"github.com/wushuo894/open-panel/internal/model"
)

const (
	dockerMaxJobs          = 12
	dockerMaxLogs          = 300
	dockerSourceImageLabel = "io.github.wushuo894.open-panel.source-image"
	dockerManifestAccept   = "application/vnd.oci.image.index.v1+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.docker.distribution.manifest.v2+json"
)

var (
	authParamPattern  = regexp.MustCompile(`([a-zA-Z]+)="([^"]*)"`)
	hashTagPattern    = regexp.MustCompile(`(?i)^(?:[a-f0-9]{12}|[a-f0-9]{64})$`)
	sha64Pattern      = regexp.MustCompile(`(?i)^[a-f0-9]{64}$`)
	errDockerJobCancel = errors.New("docker job cancelled")
)

type imageRef struct {
	repository string
	tag        string
}

func (r imageRef) named() string {
	return r.repository + ":" + r.tag
}

type registryRef struct {
	registry   string
	repository string
	tag        string
}

type stagedImage struct {
	ref             imageRef
	previousImageID string
	newImageID      string
	hashReference   string
}

type imageCleanupTarget struct {
	image            DockerImageSummary
	removalReference string
	tagOnly          bool
}

type dockerJobState struct {
	mu              sync.Mutex
	job             *model.DockerJob
	cancelRequested atomic.Bool
	cancelFunc      context.CancelFunc
	pullLogKeys     map[string]bool
}

type DockerUpdateService struct {
	repo           *config.Repository
	registryClient *http.Client

	mu                 sync.Mutex
	jobs               map[string]*dockerJobState
	activeJobID        string
	checkedImages      map[string]bool
	imageCheckErrors   map[string]string
	remoteImageDigests map[string]string
	stagedImages       map[string]stagedImage

	stopCh chan struct{}
}

func NewDockerUpdateService(repo *config.Repository) *DockerUpdateService {
	return &DockerUpdateService{
		repo: repo,
		registryClient: &http.Client{
			Timeout: 20 * time.Second,
		},
		jobs:               make(map[string]*dockerJobState),
		checkedImages:      make(map[string]bool),
		imageCheckErrors:   make(map[string]string),
		remoteImageDigests: make(map[string]string),
		stagedImages:       make(map[string]stagedImage),
		stopCh:             make(chan struct{}),
	}
}

// StartBackgroundScheduler 启动后自动检查更新，之后每 3 小时自动检查一次。
func (s *DockerUpdateService) StartBackgroundScheduler() {
	go func() {
		s.startAutomaticCheck()
		ticker := time.NewTicker(3 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-s.stopCh:
				return
			case <-ticker.C:
				s.startAutomaticCheck()
			}
		}
	}()
}

func (s *DockerUpdateService) Shutdown() {
	select {
	case <-s.stopCh:
	default:
		close(s.stopCh)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, st := range s.jobs {
		st.cancelRequested.Store(true)
		if st.cancelFunc != nil {
			st.cancelFunc()
		}
	}
}

func (s *DockerUpdateService) startAutomaticCheck() {
	if !config.DockerAvailable() {
		return
	}
	_, _ = s.StartCheck()
}

func (s *DockerUpdateService) Overview() *model.DockerOverview {
	res := &model.DockerOverview{
		Containers: []model.ContainerInfo{},
	}
	docker, err := NewDockerClient(8 * time.Second)
	if err != nil {
		res.Available = false
		res.Error = "Docker 不可用，请检查 Socket 挂载和权限"
		return res
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	if err := docker.Ping(ctx); err != nil {
		res.Available = false
		res.Error = "Docker 不可用，请检查 Socket 挂载和权限"
		return res
	}
	containers, err := docker.ListContainers(ctx, true)
	if err != nil {
		res.Available = false
		res.Error = "Docker 不可用，请检查 Socket 挂载和权限"
		return res
	}

	localDigestCache := make(map[string]map[string]bool)
	infos := make([]model.ContainerInfo, 0, len(containers))
	for _, c := range containers {
		if isOpenPanelContainer(c) {
			continue
		}
		infos = append(infos, s.buildContainerInfo(ctx, docker, c, localDigestCache))
	}
	sort.Slice(infos, func(i, j int) bool {
		return strings.ToLower(infos[i].Name) < strings.ToLower(infos[j].Name)
	})
	res.Available = true
	res.Containers = infos
	res.ActiveJob = s.activeJob()
	return res
}

func (s *DockerUpdateService) Compose(containerID string) (*model.ComposeView, error) {
	id := strings.TrimSpace(containerID)
	if id == "" {
		return nil, model.BadRequest("容器 ID 或名称不能为空")
	}
	docker, err := NewDockerClient(12 * time.Second)
	if err != nil {
		return nil, model.Conflictf("读取容器配置失败: %v", err)
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	c, err := findContainer(ctx, docker, id)
	if err != nil {
		return nil, err
	}
	inspect, err := docker.InspectContainer(ctx, c.ID)
	if err != nil {
		return nil, model.Conflictf("读取容器配置失败: %v", err)
	}
	yamlContent, err := s.generateComposeYAML(ctx, docker, *c, inspect)
	if err != nil {
		return nil, model.Conflictf("读取容器配置失败: %v", err)
	}
	return &model.ComposeView{
		ContainerId:   c.ID,
		ContainerName: dockerContainerName(*c),
		Filename:      "docker-compose.yaml",
		Content:       yamlContent,
	}, nil
}

func (s *DockerUpdateService) PreviewUnusedImages() (*model.ImageCleanupPreview, error) {
	if err := s.assertIdle(); err != nil {
		return nil, err
	}
	docker, err := NewDockerClient(12 * time.Second)
	if err != nil {
		return nil, model.Conflictf("读取待清理镜像失败: %v", err)
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	targets, err := s.imageCleanupTargets(ctx, docker)
	if err != nil {
		return nil, model.Conflictf("读取待清理镜像失败: %v", err)
	}
	images := make([]model.UnusedImage, 0, len(targets))
	var totalSize int64
	for _, t := range targets {
		item := buildUnusedImage(t)
		images = append(images, item)
		totalSize += item.Size
	}
	sort.Slice(images, func(i, j int) bool {
		ki := images[i].Id
		if len(images[i].References) > 0 {
			ki = images[i].References[0]
		}
		kj := images[j].Id
		if len(images[j].References) > 0 {
			kj = images[j].References[0]
		}
		return strings.ToLower(ki) < strings.ToLower(kj)
	})
	return &model.ImageCleanupPreview{
		Images:    images,
		TotalSize: totalSize,
	}, nil
}

func (s *DockerUpdateService) CleanupUnusedImages(imageIDs []string) (*model.ImageCleanupResult, error) {
	if err := s.assertIdle(); err != nil {
		return nil, err
	}
	var requested map[string]bool
	if imageIDs != nil {
		requested = make(map[string]bool)
		for _, id := range imageIDs {
			if strings.TrimSpace(id) != "" {
				requested[cleanupTargetKey(id)] = true
			}
		}
		if len(requested) == 0 {
			return nil, model.BadRequest("请至少选择一个待清理镜像")
		}
	}

	docker, err := NewDockerClient(5 * time.Minute)
	if err != nil {
		return nil, model.Conflictf("清理未使用镜像失败: %v", err)
	}
	defer docker.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	available, err := s.imageCleanupTargets(ctx, docker)
	if err != nil {
		return nil, model.Conflictf("清理未使用镜像失败: %v", err)
	}

	var targets []imageCleanupTarget
	if requested == nil {
		targets = available
	} else {
		for _, t := range available {
			if requested[cleanupTargetKey(t.removalReference)] {
				targets = append(targets, t)
			}
		}
	}
	skipped := 0
	if requested != nil {
		skipped = len(requested) - len(targets)
		if skipped < 0 {
			skipped = 0
		}
	}
	deletedImages := 0
	removedTags := 0
	var reclaimed int64

	for _, t := range targets {
		if err := docker.RemoveImage(ctx, t.removalReference, true, true); err != nil {
			skipped++
			slog.Warn("清理镜像目标失败", "target", t.removalReference, "err", err)
			continue
		}
		s.invalidateStagedImage(ctx, docker, t)
		if t.tagOnly {
			removedTags++
		} else {
			deletedImages++
			reclaimed += t.image.Size
		}
	}
	return &model.ImageCleanupResult{
		DeletedImages:  deletedImages,
		RemovedTags:    removedTags,
		SkippedImages:  skipped,
		SpaceReclaimed: reclaimed,
	}, nil
}

func (s *DockerUpdateService) StartCheck() (*model.DockerJob, error) {
	s.mu.Lock()
	if err := s.assertIdleLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	st := s.createJobLocked("check", cancel)
	s.mu.Unlock()

	s.submitJob(st, func() error {
		return s.runCheckImages(ctx, st)
	})
	return snapshotDockerJob(st), nil
}

func (s *DockerUpdateService) StartUpdate(containerID string) (*model.DockerJob, error) {
	id := strings.TrimSpace(containerID)
	if id == "" {
		return nil, model.BadRequest("容器 ID 或名称不能为空")
	}
	s.mu.Lock()
	if err := s.assertIdleLocked(); err != nil {
		s.mu.Unlock()
		return nil, err
	}
	ctx, cancel := context.WithCancel(context.Background())
	st := s.createJobLocked("update", cancel)
	st.mu.Lock()
	st.job.ContainerId = id
	st.mu.Unlock()
	s.mu.Unlock()

	s.submitJob(st, func() error {
		return s.runUpdateContainer(ctx, st, id)
	})
	return snapshotDockerJob(st), nil
}

func (s *DockerUpdateService) Job(id string) (*model.DockerJob, error) {
	s.mu.Lock()
	st, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return nil, model.BadRequest("Docker 任务不存在")
	}
	return snapshotDockerJob(st), nil
}

func (s *DockerUpdateService) Cancel(id string) error {
	s.mu.Lock()
	st, ok := s.jobs[id]
	s.mu.Unlock()
	if !ok {
		return model.BadRequest("Docker 任务不存在")
	}
	st.mu.Lock()
	if isTerminalJobStatus(st.job.Status) {
		st.mu.Unlock()
		return nil
	}
	if !st.job.Cancellable {
		st.mu.Unlock()
		return model.Conflict("容器正在安全替换，当前阶段不能中断")
	}
	st.cancelRequested.Store(true)
	st.job.Status = "cancelling"
	st.job.Phase = "cancelling"
	cancel := st.cancelFunc
	st.mu.Unlock()

	s.logJob(st, "warn", "正在中断任务")
	if cancel != nil {
		cancel()
	}
	return nil
}

func (s *DockerUpdateService) createJobLocked(jobType string, cancel context.CancelFunc) *dockerJobState {
	id := config.NewUUID()
	st := &dockerJobState{
		job: &model.DockerJob{
			Id:          id,
			Type:        jobType,
			Status:      "queued",
			Phase:       "queued",
			Cancellable: true,
			StartedAt:   time.Now().UnixMilli(),
			Logs:        []model.JobLog{},
		},
		cancelFunc:  cancel,
		pullLogKeys: make(map[string]bool),
	}
	s.jobs[id] = st
	s.activeJobID = id
	s.trimJobsLocked()
	return st
}

func (s *DockerUpdateService) submitJob(st *dockerJobState, task func() error) {
	go func() {
		err := task()
		if err != nil {
			if errors.Is(err, errDockerJobCancel) || errors.Is(err, context.Canceled) {
				st.mu.Lock()
				st.job.Status = "cancelled"
				st.job.Phase = "cancelled"
				st.job.Cancellable = false
				st.mu.Unlock()
				s.logJob(st, "warn", "任务已中断")
			} else {
				st.mu.Lock()
				st.job.Status = "failed"
				st.job.Phase = "failed"
				st.job.Error = err.Error()
				st.job.Cancellable = false
				st.mu.Unlock()
				s.logJob(st, "error", err.Error())
			}
		}
		st.mu.Lock()
		st.job.CompletedAt = time.Now().UnixMilli()
		jobID := st.job.Id
		st.mu.Unlock()

		s.mu.Lock()
		if s.activeJobID == jobID {
			s.activeJobID = ""
		}
		s.mu.Unlock()
	}()
}

func (s *DockerUpdateService) runCheckImages(ctx context.Context, st *dockerJobState) error {
	st.mu.Lock()
	st.job.Status = "running"
	st.job.Phase = "loading"
	st.mu.Unlock()
	s.logJob(st, "info", "正在读取容器列表")

	docker, err := NewDockerClient(30 * time.Minute)
	if err != nil {
		return err
	}
	defer docker.Close()

	containers, err := docker.ListContainers(ctx, true)
	if err != nil {
		return err
	}

	var imageOrder []string
	seen := make(map[string]bool)
	for _, c := range containers {
		if isOpenPanelContainer(c) {
			continue
		}
		inspect, _ := docker.InspectContainer(ctx, c.ID)
		img := s.resolveContainerImage(ctx, docker, c, inspect)
		if pullableImage(img) && !seen[img] {
			seen[img] = true
			imageOrder = append(imageOrder, img)
		}
	}

	st.mu.Lock()
	st.job.TotalItems = len(imageOrder)
	st.mu.Unlock()

	if len(imageOrder) == 0 {
		s.completeJob(st, "没有可检查更新的镜像")
		return nil
	}

	for idx, img := range imageOrder {
		if st.cancelRequested.Load() || ctx.Err() != nil {
			return errDockerJobCancel
		}
		st.mu.Lock()
		st.job.Image = img
		st.job.Phase = "checking"
		st.mu.Unlock()
		s.logJob(st, "info", "查询远端镜像摘要 "+img)

		remoteDigest, err := s.inspectRemoteDigest(ctx, docker, img)
		if err == nil {
			localDigests := inspectLocalDigests(ctx, docker, img)
			if len(localDigests) == 0 {
				err = fmt.Errorf("本地镜像没有仓库摘要，无法判断是否有更新")
			} else {
				updateAvailable := !localDigests[remoteDigest]
				s.mu.Lock()
				s.checkedImages[img] = true
				delete(s.imageCheckErrors, img)
				s.remoteImageDigests[img] = remoteDigest
				s.mu.Unlock()
				if updateAvailable {
					s.logJob(st, "success", "发现新镜像 "+img+" · "+shortID(remoteDigest)+" 🌸")
				} else {
					s.logJob(st, "success", "镜像已是最新 "+img+" ✅")
				}
			}
		}
		if err != nil {
			if st.cancelRequested.Load() || errors.Is(err, context.Canceled) {
				return errDockerJobCancel
			}
			s.mu.Lock()
			s.checkedImages[img] = true
			delete(s.remoteImageDigests, img)
			s.imageCheckErrors[img] = err.Error()
			s.mu.Unlock()
			s.logJob(st, "error", img+"："+err.Error())
		}

		done := idx + 1
		st.mu.Lock()
		st.job.CompletedItems = done
		st.job.Progress = int(math.Round(float64(done) * 100.0 / float64(len(imageOrder))))
		st.mu.Unlock()
	}

	s.completeJob(st, "镜像更新检查完成")
	return nil
}

func (s *DockerUpdateService) runUpdateContainer(ctx context.Context, st *dockerJobState, containerID string) error {
	st.mu.Lock()
	st.job.Status = "running"
	st.job.Phase = "loading"
	st.job.Progress = 2
	st.mu.Unlock()
	s.logJob(st, "info", "正在读取容器配置")

	docker, err := NewDockerClient(30 * time.Minute)
	if err != nil {
		return err
	}
	defer docker.Close()

	listed, err := findContainer(ctx, docker, containerID)
	if err != nil {
		return err
	}
	inspect, err := docker.InspectContainer(ctx, listed.ID)
	if err != nil {
		return err
	}
	name := dockerContainerName(*listed)
	img := s.resolveContainerImage(ctx, docker, *listed, inspect)
	st.mu.Lock()
	st.job.ContainerId = listed.ID
	st.job.ContainerName = name
	st.job.Image = img
	st.mu.Unlock()

	if reason := updateBlockReason(*listed, inspect, img); reason != "" {
		return fmt.Errorf("%s", reason)
	}
	if st.cancelRequested.Load() || ctx.Err() != nil {
		return errDockerJobCancel
	}

	st.mu.Lock()
	st.job.Phase = "pulling"
	st.job.Progress = 5
	st.mu.Unlock()

	s.mu.Lock()
	staged, hasStaged := s.stagedImages[img]
	s.mu.Unlock()

	if !hasStaged || sameImageID(inspect.Image, staged.newImageID) {
		s.logJob(st, "info", "正在拉取 "+img)
		staged, err = s.stageImage(ctx, docker, img, inspect.Image, st, func(pct int) {
			st.mu.Lock()
			st.job.Progress = 5 + int(math.Round(float64(pct)*0.60))
			st.mu.Unlock()
		})
		if err != nil {
			return err
		}
	} else {
		s.logJob(st, "info", "使用已暂存的新镜像 "+staged.hashReference)
		st.mu.Lock()
		st.job.Progress = 65
		st.mu.Unlock()
	}

	s.mu.Lock()
	s.checkedImages[img] = true
	delete(s.imageCheckErrors, img)
	s.mu.Unlock()

	currentImageID := inspect.Image
	latestImageID := staged.newImageID
	if sameImageID(currentImageID, latestImageID) {
		s.completeJob(st, "容器已使用最新镜像")
		return nil
	}
	if st.cancelRequested.Load() || ctx.Err() != nil {
		return errDockerJobCancel
	}

	st.mu.Lock()
	st.job.Cancellable = false
	st.job.Phase = "recreating"
	st.job.Progress = 70
	st.mu.Unlock()
	s.logJob(st, "success", "发现新镜像 "+shortID(latestImageID))

	if err := s.replaceContainer(context.Background(), docker, st, inspect, img, currentImageID, staged); err != nil {
		return err
	}
	s.completeJob(st, "容器更新完成 🌸")
	return nil
}

func (s *DockerUpdateService) replaceContainer(ctx context.Context, docker *DockerClient, st *dockerJobState,
	original *DockerContainerInspect, image, oldImageID string, staged stagedImage) error {
	oldID := original.ID
	name := strings.TrimPrefix(original.Name, "/")
	wasRunning := original.State != nil && original.State.Running
	var newID string

	err := func() error {
		if _, err := tagHash(ctx, docker, staged.newImageID, staged.ref); err != nil {
			return err
		}
		if err := tagOriginal(ctx, docker, oldImageID, staged.ref); err != nil {
			return err
		}
		if wasRunning {
			s.logJob(st, "info", "正在停止容器 "+name)
			if err := docker.StopContainer(ctx, oldID, 20); err != nil {
				return err
			}
		}
		setJobProgress(st, 78)
		s.logJob(st, "info", "正在移除旧容器，数据卷将保留")
		if err := docker.RemoveContainer(ctx, oldID, true, false); err != nil {
			return err
		}
		setJobProgress(st, 82)
		oldHashRef, err := tagHash(ctx, docker, oldImageID, staged.ref)
		if err != nil {
			return err
		}
		s.logJob(st, "info", "旧镜像已保存为 "+oldHashRef)
		setJobProgress(st, 86)
		if err := tagOriginal(ctx, docker, staged.newImageID, staged.ref); err != nil {
			return err
		}
		s.logJob(st, "info", "新镜像已恢复标签 "+image)
		setJobProgress(st, 90)
		s.logJob(st, "info", "正在使用新镜像重建容器")
		newID, err = createContainerFromSnapshot(ctx, docker, original, image)
		if err != nil {
			return err
		}
		if err := connectAdditionalNetworks(ctx, docker, newID, original); err != nil {
			return err
		}
		if wasRunning {
			setJobProgress(st, 93)
			s.logJob(st, "info", "正在启动新容器")
			if err := docker.StartContainer(ctx, newID); err != nil {
				return err
			}
		}
		s.updateCardReferences(oldID, name)
		removeTemporaryTag(ctx, docker, staged.hashReference)
		return nil
	}()
	if err != nil {
		s.logJob(st, "error", "更新失败，正在恢复旧镜像")
		if rbErr := s.rollbackContainer(ctx, docker, original, oldImageID, newID, wasRunning, st, staged.ref); rbErr != nil {
			return rbErr
		}
		return fmt.Errorf("容器更新失败，已恢复旧版本: %v", err)
	}
	return nil
}

func (s *DockerUpdateService) rollbackContainer(ctx context.Context, docker *DockerClient,
	original *DockerContainerInspect, oldImageID, newID string, wasRunning bool,
	st *dockerJobState, ref imageRef) error {
	if newID != "" {
		_ = docker.RemoveContainer(ctx, newID, true, false)
	}
	if err := tagOriginal(ctx, docker, oldImageID, ref); err != nil {
		s.logJob(st, "error", "自动恢复失败: "+err.Error())
		return fmt.Errorf("自动恢复旧容器失败: %v", err)
	}
	restoredID, err := createContainerFromSnapshot(ctx, docker, original, ref.named())
	if err != nil {
		s.logJob(st, "error", "自动恢复失败: "+err.Error())
		return fmt.Errorf("自动恢复旧容器失败: %v", err)
	}
	if err := connectAdditionalNetworks(ctx, docker, restoredID, original); err != nil {
		s.logJob(st, "error", "自动恢复失败: "+err.Error())
		return fmt.Errorf("自动恢复旧容器失败: %v", err)
	}
	if wasRunning {
		if err := docker.StartContainer(ctx, restoredID); err != nil {
			s.logJob(st, "error", "自动恢复失败: "+err.Error())
			return fmt.Errorf("自动恢复旧容器失败: %v", err)
		}
	}
	s.logJob(st, "warn", "旧容器已恢复")
	return nil
}

func createContainerFromSnapshot(ctx context.Context, docker *DockerClient, snapshot *DockerContainerInspect, image string) (string, error) {
	name := strings.TrimPrefix(snapshot.Name, "/")
	payload := map[string]any{
		"Image": image,
	}
	if snapshot.Config != nil {
		cfg := *snapshot.Config
		labels := make(map[string]string, len(cfg.Labels)+1)
		for k, v := range cfg.Labels {
			labels[k] = v
		}
		labels[dockerSourceImageLabel] = image
		cfg.Labels = labels
		cfg.Image = image

		rawCfg, _ := json.Marshal(cfg)
		_ = json.Unmarshal(rawCfg, &payload)
	}

	hostCfg := preserveNamedVolumes(snapshot)
	payload["HostConfig"] = hostCfg

	if netCfg := buildPrimaryNetworkingConfig(snapshot); netCfg != nil {
		payload["NetworkingConfig"] = netCfg
	}
	return docker.CreateContainer(ctx, name, payload)
}

func preserveNamedVolumes(snapshot *DockerContainerInspect) *DockerHostConfig {
	var hc DockerHostConfig
	if snapshot.HostConfig != nil {
		hc = *snapshot.HostConfig
	}
	binds := append([]string{}, hc.Binds...)
	destinations := make(map[string]bool)
	for _, b := range binds {
		parts := strings.Split(b, ":")
		if len(parts) >= 2 {
			destinations[parts[1]] = true
		}
	}
	for _, m := range snapshot.Mounts {
		if strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.Destination) == "" {
			continue
		}
		if destinations[m.Destination] {
			continue
		}
		destinations[m.Destination] = true
		mode := "ro"
		if m.RW {
			mode = "rw"
		}
		binds = append(binds, fmt.Sprintf("%s:%s:%s", m.Name, m.Destination, mode))
	}
	if len(binds) > 0 {
		hc.Binds = binds
	}
	return &hc
}

func buildPrimaryNetworkingConfig(snapshot *DockerContainerInspect) map[string]any {
	if snapshot.HostConfig == nil || snapshot.NetworkSettings == nil || len(snapshot.NetworkSettings.Networks) == 0 {
		return nil
	}
	mode := snapshot.HostConfig.NetworkMode
	if mode == "default" || mode == "bridge" {
		return nil
	}
	netName, netObj := findPrimaryNetwork(mode, snapshot.NetworkSettings.Networks)
	if netName == "" || netObj == nil {
		return nil
	}
	ep := &DockerEndpointSettings{
		Aliases:    cleanAliases(netObj.Aliases, snapshot.ID),
		IPAMConfig: netObj.IPAMConfig,
	}
	return map[string]any{
		"EndpointsConfig": map[string]any{
			netName: ep,
		},
	}
}

func connectAdditionalNetworks(ctx context.Context, docker *DockerClient, containerID string, snapshot *DockerContainerInspect) error {
	if snapshot.HostConfig == nil || snapshot.NetworkSettings == nil || len(snapshot.NetworkSettings.Networks) == 0 {
		return nil
	}
	primaryName, _ := findPrimaryNetwork(snapshot.HostConfig.NetworkMode, snapshot.NetworkSettings.Networks)
	for netName, orig := range snapshot.NetworkSettings.Networks {
		if netName == primaryName {
			continue
		}
		ep := &DockerEndpointSettings{}
		if netName != "bridge" && orig != nil {
			ep.Aliases = cleanAliases(orig.Aliases, snapshot.ID)
			ep.IPAMConfig = orig.IPAMConfig
		}
		if err := docker.ConnectNetwork(ctx, netName, containerID, ep); err != nil {
			return err
		}
	}
	return nil
}

func findPrimaryNetwork(mode string, networks map[string]*DockerEndpointSettings) (string, *DockerEndpointSettings) {
	if mode == "" || len(networks) == 0 || mode == "host" || mode == "none" || strings.HasPrefix(mode, "container:") {
		return "", nil
	}
	wanted := mode
	if wanted == "default" {
		wanted = "bridge"
	}
	for k, v := range networks {
		if k == wanted || (v != nil && v.NetworkID != "" && strings.HasPrefix(v.NetworkID, wanted)) {
			return k, v
		}
	}
	if len(networks) == 1 {
		for k, v := range networks {
			return k, v
		}
	}
	return "", nil
}

func (s *DockerUpdateService) stageImage(ctx context.Context, docker *DockerClient, image, fallbackImageID string,
	st *dockerJobState, onProgress func(int)) (stagedImage, error) {
	ref := parseImageRef(image)
	taggedBefore := inspectImageID(ctx, docker, image)
	if taggedBefore == "" {
		taggedBefore = fallbackImageID
	}

	layers := make(map[string][2]int64)
	err := docker.PullImageStream(ctx, image, func(ev DockerPullEvent) {
		if st.cancelRequested.Load() {
			return
		}
		if ev.ProgressDetail != nil && ev.ProgressDetail.Total > 0 {
			lid := ev.ID
			if lid == "" {
				lid = "layer"
			}
			layers[lid] = [2]int64{ev.ProgressDetail.Current, ev.ProgressDetail.Total}
			var cur, tot int64
			for _, v := range layers {
				cur += v[0]
				tot += v[1]
			}
			if tot > 0 && onProgress != nil {
				pct := int(cur * 100 / tot)
				if pct > 99 {
					pct = 99
				}
				onProgress(pct)
			}
		}
		if ev.Status != "" {
			key := ev.ID + "|" + ev.Status
			st.mu.Lock()
			seen := st.pullLogKeys[key]
			if !seen {
				st.pullLogKeys[key] = true
			}
			st.mu.Unlock()
			if !seen {
				prefix := ""
				if strings.TrimSpace(ev.ID) != "" {
					prefix = shortID(ev.ID) + " "
				}
				s.logJob(st, "info", prefix+ev.Status)
			}
		}
	})
	if err != nil {
		s.safeguardPulledImage(context.Background(), docker, image, taggedBefore, ref, st)
		if st.cancelRequested.Load() || errors.Is(err, context.Canceled) {
			return stagedImage{}, errDockerJobCancel
		}
		return stagedImage{}, err
	}
	if onProgress != nil {
		onProgress(100)
	}

	newImageID := inspectImageID(ctx, docker, image)
	if newImageID == "" {
		return stagedImage{}, fmt.Errorf("拉取完成后无法读取新镜像")
	}
	hashRef, err := tagHash(ctx, docker, newImageID, ref)
	if err != nil {
		return stagedImage{}, err
	}
	if taggedBefore != "" && !sameImageID(taggedBefore, newImageID) {
		if err := tagOriginal(ctx, docker, taggedBefore, ref); err != nil {
			return stagedImage{}, err
		}
		s.logJob(st, "info", "原镜像标签保持不变，新镜像暂存为 "+hashRef)
	}
	staged := stagedImage{
		ref:             ref,
		previousImageID: taggedBefore,
		newImageID:      newImageID,
		hashReference:   hashRef,
	}
	s.mu.Lock()
	s.stagedImages[image] = staged
	s.mu.Unlock()
	return staged, nil
}

func (s *DockerUpdateService) safeguardPulledImage(ctx context.Context, docker *DockerClient,
	image, originalImageID string, ref imageRef, st *dockerJobState) {
	if originalImageID == "" {
		return
	}
	pulledID := inspectImageID(ctx, docker, image)
	if pulledID == "" || sameImageID(originalImageID, pulledID) {
		return
	}
	hashRef, err := tagHash(ctx, docker, pulledID, ref)
	if err != nil {
		s.logJob(st, "error", "恢复原镜像标签失败: "+err.Error())
		return
	}
	if err := tagOriginal(ctx, docker, originalImageID, ref); err != nil {
		s.logJob(st, "error", "恢复原镜像标签失败: "+err.Error())
		return
	}
	s.mu.Lock()
	s.stagedImages[image] = stagedImage{
		ref:             ref,
		previousImageID: originalImageID,
		newImageID:      pulledID,
		hashReference:   hashRef,
	}
	s.mu.Unlock()
	s.logJob(st, "warn", "任务中断前已恢复原镜像标签，新镜像保留为 "+hashRef)
}

func (s *DockerUpdateService) inspectRemoteDigest(ctx context.Context, docker *DockerClient, image string) (string, error) {
	digest, engineErr := docker.DistributionDigest(ctx, image)
	if engineErr == nil {
		return digest, nil
	}
	digest, regErr := s.inspectRegistryDigest(ctx, image)
	if regErr == nil {
		return digest, nil
	}
	return "", fmt.Errorf("Docker Engine 查询失败: %s；直连镜像仓库失败: %s",
		conciseErr(engineErr), conciseErr(regErr))
}

func (s *DockerUpdateService) inspectRegistryDigest(ctx context.Context, image string) (string, error) {
	ref, err := parseRegistryRef(image)
	if err != nil {
		return "", err
	}
	manifestURL := fmt.Sprintf("https://%s/v2/%s/manifests/%s",
		ref.registry, ref.repository, url.PathEscape(ref.tag))
	status, headers, body, err := s.sendManifestRequest(ctx, manifestURL, "")
	if err != nil {
		return "", err
	}
	if status == 401 {
		challenge := headers.Get("WWW-Authenticate")
		token, err := s.requestRegistryToken(ctx, image, ref, challenge)
		if err != nil {
			return "", err
		}
		status, headers, body, err = s.sendManifestRequest(ctx, manifestURL, "Bearer "+token)
		if err != nil {
			return "", err
		}
	}
	if status < 200 || status >= 300 {
		return "", fmt.Errorf("HTTP %d%s", status, formatRegistryErr(body))
	}
	digest := strings.TrimSpace(headers.Get("Docker-Content-Digest"))
	if digest == "" {
		sum := sha256.Sum256(body)
		digest = "sha256:" + hex.EncodeToString(sum[:])
	}
	return digest, nil
}

func (s *DockerUpdateService) sendManifestRequest(ctx context.Context, rawURL, authHeader string) (int, http.Header, []byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return 0, nil, nil, err
	}
	req.Header.Set("Accept", dockerManifestAccept)
	req.Header.Set("User-Agent", "Open-Panel/1.0")
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	resp, err := s.registryClient.Do(req)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	return resp.StatusCode, resp.Header, body, err
}

func (s *DockerUpdateService) requestRegistryToken(ctx context.Context, image string, ref registryRef, challenge string) (string, error) {
	if len(challenge) < 7 || !strings.EqualFold(challenge[:7], "Bearer ") {
		return "", fmt.Errorf("镜像仓库要求不支持的认证方式")
	}
	params := make(map[string]string)
	for _, m := range authParamPattern.FindAllStringSubmatch(challenge[7:], -1) {
		params[strings.ToLower(m[1])] = m[2]
	}
	realm := params["realm"]
	if strings.TrimSpace(realm) == "" {
		return "", fmt.Errorf("镜像仓库认证响应缺少 realm")
	}
	scope := params["scope"]
	if scope == "" {
		scope = "repository:" + ref.repository + ":pull"
	}
	sep := "?"
	if strings.Contains(realm, "?") {
		sep = "&"
	}
	var tokenURL strings.Builder
	tokenURL.WriteString(realm)
	tokenURL.WriteString(sep)
	if svc := params["service"]; svc != "" {
		tokenURL.WriteString("service=")
		tokenURL.WriteString(url.QueryEscape(svc))
		tokenURL.WriteString("&")
	}
	tokenURL.WriteString("scope=")
	tokenURL.WriteString(url.QueryEscape(scope))

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, tokenURL.String(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Open-Panel/1.0")
	if auth := lookupDockerAuth(image); auth != nil && auth.Username != "" && auth.Password != "" {
		cred := base64.StdEncoding.EncodeToString([]byte(auth.Username + ":" + auth.Password))
		req.Header.Set("Authorization", "Basic "+cred)
	}
	resp, err := s.registryClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", err
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("认证服务返回 HTTP %d%s", resp.StatusCode, formatRegistryErr(body))
	}
	var parsed struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", err
	}
	tok := parsed.Token
	if tok == "" {
		tok = parsed.AccessToken
	}
	if tok == "" {
		return "", fmt.Errorf("认证服务未返回访问令牌")
	}
	return tok, nil
}

func (s *DockerUpdateService) buildContainerInfo(ctx context.Context, docker *DockerClient,
	c DockerContainerSummary, localDigestCache map[string]map[string]bool) model.ContainerInfo {
	inspect, _ := docker.InspectContainer(ctx, c.ID)
	img := s.resolveContainerImage(ctx, docker, c, inspect)

	s.mu.Lock()
	staged, hasStaged := s.stagedImages[img]
	checked := s.checkedImages[img]
	checkErr := s.imageCheckErrors[img]
	remoteDigest := s.remoteImageDigests[img]
	s.mu.Unlock()

	latestID := remoteDigest
	if hasStaged {
		latestID = staged.newImageID
	}
	reason := updateBlockReason(c, inspect, img)
	updateAvailable := false
	if checked && latestID != "" && checkErr == "" {
		if hasStaged {
			updateAvailable = !sameImageID(c.ImageID, latestID)
		} else {
			digests, ok := localDigestCache[img]
			if !ok {
				digests = inspectLocalDigests(ctx, docker, img)
				localDigestCache[img] = digests
			}
			updateAvailable = !digests[latestID]
		}
	}
	var uptime int64
	if inspect != nil && inspect.State != nil && inspect.State.Running {
		uptime = calcUptimeSeconds(inspect.State.StartedAt)
	}
	return model.ContainerInfo{
		Id:              c.ID,
		Name:            dockerContainerName(c),
		Image:           img,
		ImageId:         c.ImageID,
		LatestImageId:   latestID,
		State:           c.State,
		Status:          c.Status,
		UptimeSeconds:   uptime,
		UpdateChecked:   checked,
		UpdateAvailable: updateAvailable,
		Updatable:       reason == "",
		Self:            isSelfContainer(c),
		Reason:          reason,
		CheckError:      checkErr,
	}
}

func (s *DockerUpdateService) imageCleanupTargets(ctx context.Context, docker *DockerClient) ([]imageCleanupTarget, error) {
	containers, err := docker.ListContainers(ctx, true)
	if err != nil {
		return nil, err
	}
	images, err := docker.ListImages(ctx, true)
	if err != nil {
		return nil, err
	}
	usedRefs := make(map[string]map[string]bool)
	for _, c := range containers {
		idKey := imageIDKey(c.ImageID)
		if idKey == "" {
			continue
		}
		if usedRefs[idKey] == nil {
			usedRefs[idKey] = make(map[string]bool)
		}
		if strings.TrimSpace(c.Image) != "" {
			usedRefs[idKey][strings.ToLower(normalizeImageRef(c.Image))] = true
		}
	}
	var targets []imageCleanupTarget
	for _, img := range images {
		used, exists := usedRefs[imageIDKey(img.ID)]
		if !exists {
			targets = append(targets, imageCleanupTarget{
				image:            img,
				removalReference: img.ID,
				tagOnly:          false,
			})
			continue
		}
		for _, ref := range imageReferences(img) {
			if !used[strings.ToLower(normalizeImageRef(ref))] {
				targets = append(targets, imageCleanupTarget{
					image:            img,
					removalReference: ref,
					tagOnly:          true,
				})
			}
		}
	}
	return targets, nil
}

func (s *DockerUpdateService) invalidateStagedImage(ctx context.Context, docker *DockerClient, t imageCleanupTarget) {
	imgID := t.image.ID
	s.mu.Lock()
	matched := false
	for _, st := range s.stagedImages {
		if sameImageID(st.newImageID, imgID) {
			matched = true
			break
		}
	}
	s.mu.Unlock()
	if !matched {
		return
	}
	if t.tagOnly && sameImageID(imgID, inspectImageID(ctx, docker, imgID)) {
		return
	}
	s.mu.Lock()
	for k, st := range s.stagedImages {
		if sameImageID(st.newImageID, imgID) {
			delete(s.stagedImages, k)
		}
	}
	s.mu.Unlock()
}

func (s *DockerUpdateService) resolveContainerImage(ctx context.Context, docker *DockerClient,
	c DockerContainerSummary, inspect *DockerContainerInspect) string {
	configured := ""
	if inspect != nil && inspect.Config != nil {
		configured = inspect.Config.Image
	}
	if strings.Contains(configured, "@sha256:") || usableImageName(configured) {
		return configured
	}
	listed := c.Image
	if strings.Contains(listed, "@sha256:") || usableImageName(listed) {
		return listed
	}
	imgID := c.ImageID
	if inspect != nil && strings.TrimSpace(inspect.Image) != "" {
		imgID = inspect.Image
	}
	s.mu.Lock()
	for k, st := range s.stagedImages {
		if sameImageID(st.newImageID, imgID) && usableImageName(k) {
			s.mu.Unlock()
			return k
		}
	}
	s.mu.Unlock()

	if inspect != nil && inspect.Config != nil && inspect.Config.Labels != nil {
		if src := inspect.Config.Labels[dockerSourceImageLabel]; usableImageName(src) {
			return src
		}
	}
	if imgInfo, err := docker.InspectImage(ctx, imgID); err == nil && imgInfo != nil {
		var valid []string
		for _, tag := range imgInfo.RepoTags {
			if usableImageName(tag) {
				valid = append(valid, tag)
			}
		}
		sort.Slice(valid, func(i, j int) bool { return strings.ToLower(valid[i]) < strings.ToLower(valid[j]) })
		if len(valid) > 0 {
			return valid[0]
		}
	}
	if strings.TrimSpace(configured) != "" {
		return configured
	}
	return listed
}

func (s *DockerUpdateService) updateCardReferences(oldID, name string) {
	_, _ = s.repo.Update(func(cfg *model.PanelConfig) {
		for i := range cfg.Cards {
			card := &cfg.Cards[i]
			if card.Type == "docker" && card.Docker != nil && strings.TrimSpace(card.Docker.ContainerId) != "" {
				if oldID == card.Docker.ContainerId || strings.HasPrefix(oldID, card.Docker.ContainerId) {
					card.Docker.ContainerId = name
				}
			}
		}
	})
}

// --- 辅助函数 ---

func (s *DockerUpdateService) assertIdle() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.assertIdleLocked()
}

func (s *DockerUpdateService) assertIdleLocked() error {
	if s.activeJobID == "" {
		return nil
	}
	if st, ok := s.jobs[s.activeJobID]; ok {
		st.mu.Lock()
		status := st.job.Status
		st.mu.Unlock()
		if !isTerminalJobStatus(status) {
			return model.Conflict("已有 Docker 任务正在运行")
		}
	}
	return nil
}

func (s *DockerUpdateService) activeJob() *model.DockerJob {
	s.mu.Lock()
	id := s.activeJobID
	st := s.jobs[id]
	s.mu.Unlock()
	if st == nil {
		return nil
	}
	return snapshotDockerJob(st)
}

func (s *DockerUpdateService) trimJobsLocked() {
	if len(s.jobs) <= dockerMaxJobs {
		return
	}
	type item struct {
		id        string
		startedAt int64
	}
	var finished []item
	for id, st := range s.jobs {
		st.mu.Lock()
		term := isTerminalJobStatus(st.job.Status)
		started := st.job.StartedAt
		st.mu.Unlock()
		if term {
			finished = append(finished, item{id: id, startedAt: started})
		}
	}
	sort.Slice(finished, func(i, j int) bool { return finished[i].startedAt < finished[j].startedAt })
	excess := len(s.jobs) - dockerMaxJobs
	for i := 0; i < excess && i < len(finished); i++ {
		delete(s.jobs, finished[i].id)
	}
}

func (s *DockerUpdateService) completeJob(st *dockerJobState, msg string) {
	st.mu.Lock()
	st.job.Status = "completed"
	st.job.Phase = "completed"
	st.job.Progress = 100
	st.job.Cancellable = false
	st.mu.Unlock()
	s.logJob(st, "success", msg)
}

func (s *DockerUpdateService) logJob(st *dockerJobState, level, msg string) {
	st.mu.Lock()
	if len(st.job.Logs) >= dockerMaxLogs {
		st.job.Logs = st.job.Logs[1:]
	}
	st.job.Logs = append(st.job.Logs, model.JobLog{
		Timestamp: time.Now().UnixMilli(),
		Level:     level,
		Message:   msg,
	})
	jobID := st.job.Id
	st.mu.Unlock()

	switch level {
	case "error":
		slog.Error("Docker task", "jobId", jobID, "message", msg)
	case "warn":
		slog.Warn("Docker task", "jobId", jobID, "message", msg)
	default:
		slog.Info("Docker task", "jobId", jobID, "message", msg)
	}
}

func setJobProgress(st *dockerJobState, pct int) {
	st.mu.Lock()
	st.job.Progress = pct
	st.mu.Unlock()
}

func snapshotDockerJob(st *dockerJobState) *model.DockerJob {
	st.mu.Lock()
	defer st.mu.Unlock()
	copied := *st.job
	copied.Logs = make([]model.JobLog, len(st.job.Logs))
	copy(copied.Logs, st.job.Logs)
	return &copied
}

func isTerminalJobStatus(status string) bool {
	return status == "completed" || status == "cancelled" || status == "failed"
}

func buildUnusedImage(t imageCleanupTarget) model.UnusedImage {
	refs := imageReferences(t.image)
	if t.tagOnly {
		refs = []string{t.removalReference}
	}
	size := t.image.Size
	if t.tagOnly {
		size = 0
	}
	return model.UnusedImage{
		Id:            t.image.ID,
		CleanupTarget: t.removalReference,
		TagOnly:       t.tagOnly,
		References:    refs,
		Size:          size,
	}
}

func imageReferences(img DockerImageSummary) []string {
	seen := make(map[string]bool)
	refs := make([]string, 0, len(img.RepoTags))
	for _, r := range img.RepoTags {
		if strings.TrimSpace(r) == "" || strings.Contains(r, "<none>") || seen[r] {
			continue
		}
		seen[r] = true
		refs = append(refs, r)
	}
	sort.Slice(refs, func(i, j int) bool { return strings.ToLower(refs[i]) < strings.ToLower(refs[j]) })
	return refs
}

func parseImageRef(image string) imageRef {
	slash := strings.LastIndex(image, "/")
	colon := strings.LastIndex(image, ":")
	if colon > slash {
		return imageRef{repository: image[:colon], tag: image[colon+1:]}
	}
	return imageRef{repository: image, tag: "latest"}
}

func parseRegistryRef(image string) (registryRef, error) {
	tagged := parseImageRef(image)
	repo := tagged.repository
	slash := strings.IndexByte(repo, '/')
	first := repo
	if slash >= 0 {
		first = repo[:slash]
	}
	explicit := strings.Contains(first, ".") || strings.Contains(first, ":") || first == "localhost"
	if !explicit {
		if slash < 0 {
			repo = "library/" + repo
		}
		return registryRef{registry: "registry-1.docker.io", repository: repo, tag: tagged.tag}, nil
	}
	reg := first
	if slash < 0 {
		repo = ""
	} else {
		repo = repo[slash+1:]
	}
	if reg == "docker.io" || reg == "index.docker.io" || reg == "registry-1.docker.io" {
		reg = "registry-1.docker.io"
		if !strings.Contains(repo, "/") {
			repo = "library/" + repo
		}
	}
	if strings.TrimSpace(repo) == "" {
		return registryRef{}, model.BadRequest("镜像名称缺少仓库路径")
	}
	return registryRef{registry: reg, repository: repo, tag: tagged.tag}, nil
}

func normalizeImageRef(value string) string {
	ref := strings.TrimSpace(value)
	if strings.Contains(ref, "@") {
		return ref
	}
	slash := strings.LastIndex(ref, "/")
	colon := strings.LastIndex(ref, ":")
	if colon > slash {
		return ref
	}
	return ref + ":latest"
}

func cleanupTargetKey(value string) string {
	t := strings.TrimSpace(value)
	if strings.HasPrefix(t, "sha256:") || sha64Pattern.MatchString(t) {
		return imageIDKey(t)
	}
	return t
}

func imageIDKey(v string) string {
	return strings.ToLower(normalizeImageID(v))
}

func normalizeImageID(v string) string {
	return strings.TrimPrefix(v, "sha256:")
}

func sameImageID(a, b string) bool {
	return normalizeImageID(a) == normalizeImageID(b)
}

func shortID(v string) string {
	n := normalizeImageID(v)
	if len(n) > 12 {
		return n[:12]
	}
	return n
}

func pullableImage(image string) bool {
	if strings.TrimSpace(image) == "" || strings.Contains(image, "<none>") {
		return false
	}
	lower := strings.ToLower(image)
	return !strings.HasPrefix(lower, "sha256:") && !sha64Pattern.MatchString(lower) && !strings.Contains(lower, "@sha256:")
}

func usableImageName(image string) bool {
	return pullableImage(image) && !hasHashTag(image)
}

func hasHashTag(image string) bool {
	if strings.TrimSpace(image) == "" {
		return false
	}
	slash := strings.LastIndex(image, "/")
	colon := strings.LastIndex(image, ":")
	return colon > slash && hashTagPattern.MatchString(image[colon+1:])
}

func isSelfContainer(c DockerContainerSummary) bool {
	hostname := strings.ToLower(strings.TrimSpace(os.Getenv("HOSTNAME")))
	if hostname == "" {
		return false
	}
	if strings.HasPrefix(strings.ToLower(c.ID), hostname) {
		return true
	}
	for _, n := range c.Names {
		if strings.EqualFold(strings.TrimPrefix(n, "/"), hostname) {
			return true
		}
	}
	return false
}

func isOpenPanelContainer(c DockerContainerSummary) bool {
	if isSelfContainer(c) {
		return true
	}
	repo := strings.ToLower(parseImageRef(c.Image).repository)
	return repo == "wushuo894/open-panel" || strings.HasSuffix(repo, "/wushuo894/open-panel")
}

func updateBlockReason(c DockerContainerSummary, inspect *DockerContainerInspect, image string) string {
	if isSelfContainer(c) {
		return "Open Panel 自身容器请通过 Docker Compose 更新"
	}
	if !pullableImage(image) {
		return "镜像使用固定 ID 或 Digest，无法检测更新"
	}
	labels := c.Labels
	if inspect != nil && inspect.Config != nil && inspect.Config.Labels != nil {
		labels = inspect.Config.Labels
	}
	if _, ok := labels["com.docker.swarm.service.id"]; ok {
		return "容器由 Docker Swarm 管理"
	}
	if inspect != nil && inspect.HostConfig != nil && inspect.HostConfig.AutoRemove {
		return "自动删除容器不支持更新"
	}
	return ""
}

func dockerContainerName(c DockerContainerSummary) string {
	if len(c.Names) == 0 {
		return shortID(c.ID)
	}
	return strings.TrimPrefix(c.Names[0], "/")
}

func findContainer(ctx context.Context, docker *DockerClient, requested string) (*DockerContainerSummary, error) {
	containers, err := docker.ListContainers(ctx, true)
	if err != nil {
		return nil, err
	}
	for i := range containers {
		c := &containers[i]
		if c.ID == requested || strings.HasPrefix(c.ID, requested) || dockerContainerName(*c) == requested {
			return c, nil
		}
	}
	return nil, model.BadRequest("未找到容器")
}

func inspectImageID(ctx context.Context, docker *DockerClient, ref string) string {
	info, err := docker.InspectImage(ctx, ref)
	if err != nil || info == nil {
		return ""
	}
	return info.ID
}

func inspectLocalDigests(ctx context.Context, docker *DockerClient, image string) map[string]bool {
	res := make(map[string]bool)
	info, err := docker.InspectImage(ctx, image)
	if err != nil || info == nil {
		return res
	}
	for _, d := range info.RepoDigests {
		idx := strings.LastIndex(d, "@")
		if idx >= 0 {
			val := d[idx+1:]
			if strings.HasPrefix(val, "sha256:") {
				res[val] = true
			}
		}
	}
	return res
}

func tagHash(ctx context.Context, docker *DockerClient, imageID string, ref imageRef) (string, error) {
	hash := shortID(imageID)
	if err := docker.TagImage(ctx, imageID, ref.repository, hash); err != nil {
		return "", err
	}
	return ref.repository + ":" + hash, nil
}

func tagOriginal(ctx context.Context, docker *DockerClient, imageID string, ref imageRef) error {
	return docker.TagImage(ctx, imageID, ref.repository, ref.tag)
}

func removeTemporaryTag(ctx context.Context, docker *DockerClient, ref string) {
	if strings.TrimSpace(ref) == "" {
		return
	}
	if err := docker.RemoveImage(ctx, ref, true, true); err != nil {
		slog.Warn("移除临时镜像标签失败", "ref", ref, "err", err)
	}
}

func cleanAliases(aliases []string, oldID string) []string {
	seen := make(map[string]bool)
	var out []string
	for _, a := range aliases {
		if a == "" || a == oldID || strings.HasPrefix(oldID, a) || seen[a] {
			continue
		}
		seen[a] = true
		out = append(out, a)
	}
	return out
}

func formatRegistryErr(body []byte) string {
	s := strings.TrimSpace(whitespacePattern.ReplaceAllString(string(bytes.TrimSpace(body)), " "))
	if s == "" {
		return ""
	}
	if len(s) > 180 {
		s = s[:180]
	}
	return ": " + s
}

func conciseErr(err error) string {
	if err == nil {
		return ""
	}
	s := strings.TrimSpace(whitespacePattern.ReplaceAllString(err.Error(), " "))
	if len(s) > 180 {
		s = s[:180]
	}
	return s
}
