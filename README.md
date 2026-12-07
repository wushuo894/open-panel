# Open Panel

[![Build](https://github.com/wushuo894/open-panel/actions/workflows/build.yml/badge.svg)](https://github.com/wushuo894/open-panel/actions/workflows/build.yml)
[![License: GPL-2.0](https://img.shields.io/badge/License-GPL--2.0-blue.svg)](LICENSE)

Open Panel 是一个面向家庭服务器和自托管服务的轻量级导航面板。基于 Go 单二进制与 Vue 3 构建，把常用网站、内外网服务地址、主机指标和 Docker 容器状态凝聚在同一个响应式毛玻璃页面中，并提供带权限控制的可视化设置。

## 功能

- **大封面与列表两种模式**：内置 WebP 壁纸，支持自定义背景上传、多壁纸轮换与可调壁纸遮罩；大封面元素（搜索栏、标题、时钟、胶囊与透明无边框分组卡片）随浅色/深色主题自动适配；支持轻量节日雪花效果（默认 12/1 – 1/1 自动飘雪，可在外观设置切换自动/始终开启/关闭）
- **可配置 Banner 与页脚**：支持时间、秒数、日期、周几、标题、一句话及最多四行页脚
- **灵活的卡片与分组布局**：支持「图标 + 标题 + 备注」与「仅图标」两种卡片样式，以及纵向分组或悬浮毛玻璃 Dock 标签栏布局；支持统一调整卡片透明度与圆角
- **直观的卡片排序**：管理员可在首页直接新增、编辑、删除卡片，支持桌面端拖拽与移动端长按触摸拖拽（含跨分组拖放与边缘自动滚动）；设置页专注于分组与搜索引擎管理
- **智能内外网链接**：自定义链接支持内网/公网地址切换、新窗口/当前窗口打开、自定义图标上传，以及从网页自动抓取标题、简介和图标
- **主机与存储监控**：系统卡片展示 CPU、内存和网络实时指标与渐变进度条；存储卡片可按目录路径展示所在分区的已用与总容量
- **软件服务状态采集**：支持 Emby、ani-rss、qBittorrent、OpenList 的 API Key 专属状态采集，并保留通用 Web 探活；系统、软件与 Docker 状态通过独立接口并行加载，互不阻塞
- **Docker 容器管理**：首页卡片展示容器运行状态与运行时间，管理员可直接启停或重启容器；设置页提供透明化容器管理卡片，支持实时搜索、多维度排序（有可用更新的容器始终优先置顶）、查看 `docker-compose.yaml` 与清理未使用镜像。启动后及每 3 小时仅检测远端镜像摘要，只有手动点击更新才会拉取并重建容器，同时展示实时进度与日志
- **端口服务发现**：管理员可扫描指定 IP/域名的 80-65535 端口（默认当前访问主机），自动筛选 HTTP 200 的 HTML 页面并识别标题、图标与简介后批量添加到指定分组，自动跳过 Open Panel 自身
- **可编辑搜索引擎**：内置 Google、Bing、GitHub 等搜索引擎，支持自定义名称、MDI 图标与搜索 URL 模板，首页支持 `/` 与 `Ctrl/Cmd+K` 快速聚焦
- **完整安全体系**：用户名密码登录、BCrypt 哈希、JWT 会话及浏览器密码管理器兼容；支持修改用户名、免登录只读访问、单会话、公网访问限制、登录 IP 绑定、尝试次数限制、CORS、IP 白名单、可信反代 IP 和登录有效期
- **备份、PWA 与自更新**：支持 ZIP 配置备份与恢复（包含上传壁纸与图标）；支持 PWA 安装与公开页面离线缓存；支持 GitHub Releases 自更新（可配置 GitHub Token），二进制与 Docker 部署均可校验 SHA-256 后自动替换并重启

首次启动按「系统信息、Docker、常用网站」创建默认分组：系统信息包含 CPU、内存和网络卡片；检测到 Docker Socket 或 `DOCKER_HOST` 时创建 Docker 分组；常用网站包含知乎、百度贴吧、QQ 邮箱、GitHub、哔哩哔哩、YouTube、ChatGPT 和 Cloudflare。
大封面默认不放置卡片分组，向下滚动后展示完整导航；管理员可按需选择一个分组展示在封面底部。

软件服务填写访问地址后即可作为导航打开；填写 API Key 后，进入首页时会并行采集专属摘要：Emby 显示播放与转码，ani-rss 显示订阅和下载任务，qBittorrent 显示版本、下载数和做种数，OpenList 显示存储总容量和存储数量。API Key 仅由后端请求对应服务，不会随公开配置返回。

## 快速开始

### Docker Compose

运行镜像基于极简 `alpine:3.21`，直接启动官方预构建镜像：

```bash
docker compose up -d
```

如需本地构建镜像，可先执行 `make release` 编译 `release/open-panel-linux-*` 二进制后再通过 `docker/Dockerfile` 打包。

访问 `http://localhost:57788`。首次点击右上角登录按钮时会进入管理员初始化页面。

配置保存在 `./config/open-panel.json`，运行日志保存在 `./config/logs/open-panel.log`，按天或单文件达到 20 MB 时滚动，默认保留 7 天。如需启用 Docker 容器管理，请按 `docker-compose.yml` 中的注释挂载 `/var/run/docker.sock`，并设置宿主机 Docker 组的 `DOCKER_GID`。

### 本地编译与运行

环境要求：Go 1.26+、Node.js 22+、pnpm。

```bash
make build-all
./bin/open-panel
```

默认监听 `0.0.0.0:57788`，配置目录为当前路径下的 `config`。可通过环境变量自定义端口与配置目录：

```bash
SERVER_PORT=57788 OPEN_PANEL_CONFIG_DIR=/path/to/config ./bin/open-panel
```

### 前端开发

先启动后端（`make run` 或 `./bin/open-panel`），再运行：

```bash
cd open-panel-ui
pnpm install
pnpm dev
```

开发服务器地址为 `http://localhost:37788`，`/api` 会代理至 `http://127.0.0.1:57788`。

## 安全说明

- 首次初始化密码至少 8 个字符，密码仅以 BCrypt 哈希保存。
- JWT 保存在浏览器 `localStorage`，关闭标签页、浏览器或重启服务后继续有效；登录有效时间设为 `0` 时 Token 永久有效。主动退出、到期或服务端撤销后会清除本地 Token。浏览器可通过标准登录表单自行记住密码，Open Panel 不保存明文密码。
- IP 白名单限制登录与管理接口，不代表免认证，也不会绕过管理员权限。
- 只有请求来源属于「信任的反代 IP」时，服务才读取 `X-Forwarded-For`。
- ZIP 配置备份包含服务凭据、登录密钥及上传图片，应按敏感文件保管。
- Docker Socket 拥有较高宿主机权限，并允许管理员通过面板控制容器，只应挂载到可信 Open Panel 实例。
- 端口扫描功能仅供扫描自己拥有或已获授权的主机，扫描接口只对已登录管理员开放。

## 更新

设置页可检查 [GitHub Releases](https://github.com/wushuo894/open-panel/releases)，并可选填 GitHub Token 用于更新检查。Token 会持久化保存，管理接口仅返回脱敏值。非 Windows 平台的二进制与 Docker 部署均可在校验发行文件 SHA-256 后自动替换并重启；Docker 容器由启动脚本托管进程，更新后无需重建容器。也可以通过镜像完成升级：

```bash
docker compose pull
docker compose up -d
```

## 技术栈

- **后端**：Go 1.26、标准库 `net/http` & `embed.FS`、`gopsutil`、原生 Docker Engine HTTP/Unix Socket 客户端
- **前端**：Vue 3、Vite、pnpm、Vuetify 3、PWA

## 开源协议

本项目采用 [GNU General Public License v2.0](LICENSE) 开源。

项目地址：[github.com/wushuo894/open-panel](https://github.com/wushuo894/open-panel)
