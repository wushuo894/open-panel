package service

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

var composeServiceNameInvalid = regexp.MustCompile(`[^a-zA-Z0-9_.-]`)

func (s *DockerUpdateService) generateComposeYAML(ctx context.Context, docker *DockerClient,
	c DockerContainerSummary, inspect *DockerContainerInspect) (string, error) {
	name := strings.TrimPrefix(inspect.Name, "/")
	svc := make(map[string]any)
	svc["image"] = s.resolveContainerImage(ctx, docker, c, inspect)
	svc["container_name"] = name

	if cfg := inspect.Config; cfg != nil {
		putIfNonEmpty(svc, "hostname", cfg.Hostname)
		putIfNonEmpty(svc, "domainname", cfg.Domainname)
		putIfNonEmpty(svc, "user", cfg.User)
		putIfNonEmpty(svc, "working_dir", cfg.WorkingDir)
		if len(cfg.Entrypoint) > 0 {
			svc["entrypoint"] = cfg.Entrypoint
		}
		if len(cfg.Cmd) > 0 {
			svc["command"] = cfg.Cmd
		}
		if len(cfg.Env) > 0 {
			svc["environment"] = cfg.Env
		}
		if cfg.OpenStdin {
			svc["stdin_open"] = true
		}
		if cfg.Tty {
			svc["tty"] = true
		}
		if len(cfg.Labels) > 0 {
			labels := make(map[string]string)
			for k, v := range cfg.Labels {
				if !strings.HasPrefix(k, "com.docker.compose.") {
					labels[k] = v
				}
			}
			if len(labels) > 0 {
				svc["labels"] = labels
			}
		}
	}

	if hc := inspect.HostConfig; hc != nil {
		addComposeHostConfig(svc, hc, inspect)
	}

	root := map[string]any{
		"services": map[string]any{
			composeServiceName(name): svc,
		},
	}
	addComposeResources(root, svc, inspect)

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(root); err != nil {
		return "", err
	}
	_ = enc.Close()
	return buf.String(), nil
}

func addComposeHostConfig(svc map[string]any, hc *DockerHostConfig, inspect *DockerContainerInspect) {
	if hc.RestartPolicy != nil && strings.TrimSpace(hc.RestartPolicy.Name) != "" && hc.RestartPolicy.Name != "no" {
		restart := hc.RestartPolicy.Name
		if restart == "on-failure" && hc.RestartPolicy.MaximumRetryCount > 0 {
			restart = fmt.Sprintf("%s:%d", restart, hc.RestartPolicy.MaximumRetryCount)
		}
		svc["restart"] = restart
	}

	mode := hc.NetworkMode
	if mode != "" && (mode == "host" || mode == "none" || strings.HasPrefix(mode, "container:")) {
		svc["network_mode"] = mode
	} else {
		if mode == "default" || mode == "bridge" {
			svc["network_mode"] = "bridge"
		}
		if ports := composePorts(hc); len(ports) > 0 {
			svc["ports"] = ports
		}
	}

	if vols := composeVolumes(hc, inspect); len(vols) > 0 {
		svc["volumes"] = vols
	}
	if len(hc.VolumesFrom) > 0 {
		svc["volumes_from"] = hc.VolumesFrom
	}
	if hc.Privileged {
		svc["privileged"] = true
	}
	if hc.ReadonlyRootfs {
		svc["read_only"] = true
	}
	if len(hc.CapAdd) > 0 {
		svc["cap_add"] = hc.CapAdd
	}
	if len(hc.CapDrop) > 0 {
		svc["cap_drop"] = hc.CapDrop
	}
	if len(hc.Dns) > 0 {
		svc["dns"] = hc.Dns
	}
	if len(hc.DnsSearch) > 0 {
		svc["dns_search"] = hc.DnsSearch
	}
	if len(hc.ExtraHosts) > 0 {
		svc["extra_hosts"] = hc.ExtraHosts
	}
	if len(hc.GroupAdd) > 0 {
		svc["group_add"] = hc.GroupAdd
	}
	if len(hc.Sysctls) > 0 {
		svc["sysctls"] = hc.Sysctls
	}
	if len(hc.Tmpfs) > 0 {
		svc["tmpfs"] = hc.Tmpfs
	}
	putIfNonEmpty(svc, "pid", hc.PidMode)
	putIfNonEmpty(svc, "ipc", hc.IpcMode)
	if hc.ShmSize > 0 {
		svc["shm_size"] = hc.ShmSize
	}
}

func composePorts(hc *DockerHostConfig) []string {
	if len(hc.PortBindings) == 0 {
		return nil
	}
	keys := make([]string, 0, len(hc.PortBindings))
	for k := range hc.PortBindings {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	var res []string
	for _, portSpec := range keys {
		bindings := hc.PortBindings[portSpec]
		containerPort := portSpec
		if strings.HasSuffix(strings.ToLower(containerPort), "/tcp") {
			containerPort = containerPort[:len(containerPort)-4]
		}
		for _, b := range bindings {
			hostPort := strings.TrimSpace(b.HostPort)
			hostIP := strings.TrimSpace(b.HostIP)
			if hostPort == "" {
				res = append(res, containerPort)
			} else if hostIP != "" && hostIP != "0.0.0.0" && hostIP != "::" {
				res = append(res, fmt.Sprintf("%s:%s:%s", hostIP, hostPort, containerPort))
			} else {
				res = append(res, fmt.Sprintf("%s:%s", hostPort, containerPort))
			}
		}
	}
	return res
}

func composeVolumes(hc *DockerHostConfig, inspect *DockerContainerInspect) []string {
	var res []string
	destinations := make(map[string]bool)
	for _, b := range hc.Binds {
		res = append(res, b)
		parts := strings.Split(b, ":")
		if len(parts) >= 2 {
			destinations[parts[1]] = true
		}
	}
	for _, m := range inspect.Mounts {
		if strings.TrimSpace(m.Name) == "" || strings.TrimSpace(m.Destination) == "" {
			continue
		}
		if destinations[m.Destination] {
			continue
		}
		destinations[m.Destination] = true
		entry := m.Name + ":" + m.Destination
		if !m.RW {
			entry += ":ro"
		}
		res = append(res, entry)
	}
	return res
}

func addComposeResources(root, svc map[string]any, inspect *DockerContainerInspect) {
	volumes := make(map[string]any)
	for _, m := range inspect.Mounts {
		if strings.TrimSpace(m.Name) != "" {
			volumes[m.Name] = map[string]any{
				"external": true,
				"name":     m.Name,
			}
		}
	}
	if len(volumes) > 0 {
		root["volumes"] = volumes
	}

	if inspect.NetworkSettings == nil || len(inspect.NetworkSettings.Networks) == 0 || inspect.HostConfig == nil {
		return
	}
	if _, hasMode := svc["network_mode"]; hasMode {
		return
	}
	var names []string
	for k := range inspect.NetworkSettings.Networks {
		if k != "bridge" {
			names = append(names, k)
		}
	}
	sort.Strings(names)
	if len(names) == 0 {
		return
	}
	svc["networks"] = names
	networks := make(map[string]any, len(names))
	for _, n := range names {
		networks[n] = map[string]any{
			"external": true,
			"name":     n,
		}
	}
	root["networks"] = networks
}

func composeServiceName(name string) string {
	n := composeServiceNameInvalid.ReplaceAllString(name, "-")
	if strings.TrimSpace(n) == "" {
		return "service"
	}
	return n
}

func putIfNonEmpty(m map[string]any, key, val string) {
	if strings.TrimSpace(val) != "" {
		m[key] = val
	}
}
