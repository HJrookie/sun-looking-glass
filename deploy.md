# Sun Looking Glass · VPS 部署与 CI/CD 指南

本文档提供 **Sun Looking Glass** 的一键自动化部署方案、Nginx 反向代理配置、Docker 部署，以及 GitHub Actions CI/CD 自动构建发布流程。

---

## 一、 一键安装脚本能自动完成什么？

项目内置的 [`deploy/install.sh`](deploy/install.sh) 针对 **Debian / Ubuntu (`apt`)**、**CentOS / RHEL / Rocky / Alma / Fedora (`dnf` / `yum`)** 与 **Alpine (`apk`)** 做了健壮性适配，运行后会自动完成：

1. **包管理器锁等待与重试**：在 `apt-get` 场景下自动设置 `DEBIAN_FRONTEND=noninteractive`，若系统后台正执行 `unattended-upgrades` 会自动等待释放锁，并对 `apt-get update` 进行最多 3 次重试。
2. **依赖工具自动安装**：自动检查并安装 `curl`、`wget`、`ca-certificates`、`tar`、`gzip`、`libcap2-bin`、`traceroute`，以及 `mtr-tiny`（不可用时自动回退安装 `mtr`）。
3. **MTR / TCP 模式权限授权**：自动为 `mtr-packet` 授权 `cap_net_raw+ep`，确保以非 `root` 系统用户（`sunlg`）运行时也能正常执行 **MTR ICMP 与 MTR TCP 模式**。
4. **交互式端口分配与防冲突**：安装过程中会提示输入监听端口；若直接回车（或使用 `-y` 非交互模式），会自动检测本机端口占用并随机分配一个 `20000+` 的空闲端口，同时询问是否直接开放公网 IP 访问（默认允许，装完即可通过 `http://VPS_IP:端口` 立即打开）。
5. **程序安装与 SHA256 校验**：自动识别 CPU 架构（`amd64` / `arm64`），下载 GitHub Release 二进制并校对 `checksums.txt`；也支持本地源码编译或本地二进制导入。
6. **配置初始化与 Systemd 托管**：首次安装自动生成 `/etc/sun-looking-glass/config.yaml`（附带随机 `admin_secret`），升级时保留已有配置；写入并启动 `sun-looking-glass.service`，最后自动调用 `/api/info` 完成健康检查（若异常会自动打印最近日志方便定位）。

---

## 二、 快速部署到 VPS（三种方式）

> 先决条件：一台 Linux VPS（支持 Ubuntu / Debian / CentOS / Rocky / Alpine），使用 `root` 或 `sudo` 执行。

### 方式 1：通过 GitHub Release 一键安装（推荐）

先按照 [第四节](#四-配置-github-actions-ci--自动发版) 将仓库推送到 GitHub 并发布一个 Release Tag（如 `v0.1.0`），然后在 VPS 上执行：

**交互式一键安装（推荐，过程中可输入端口或直接回车自动分配 `20000+` 空闲端口）：**

```bash
curl -fsSL https://raw.githubusercontent.com/HJrookie/sun-looking-glass/main/deploy/install.sh -o install.sh
sudo bash install.sh --repo HJrookie/sun-looking-glass
```

**全自动非交互安装（自动分配 `20000+` 空闲端口并开启公网直连，或指定 `--port` / `--local-only`）：**

```bash
curl -fsSL https://raw.githubusercontent.com/HJrookie/sun-looking-glass/main/deploy/install.sh -o install.sh
sudo bash install.sh \
  --repo HJrookie/sun-looking-glass \
  --yes \
  --name "Tokyo Edge Node" \
  --location "Tokyo, JP"

# 如果是多次执行 把第二个命令替换为这个
sudo bash install.sh --repo HJrookie/sun-looking-glass --reconfigure
```

> * 若需要配合 Nginx 反代仅本地监听，可在交互时输入 `n` 或传入 `--local-only`。
> * 若已有旧配置想重新配置端口，可附加 `--reconfigure`（会自动备份旧配置）。
> * 若 VPS 访问 GitHub 较慢，可追加 `--gh-proxy https://ghfast.top/`（或自建加速前缀），脚本会自动同时对压缩包与 `checksums.txt` 走镜像下载。

---

### 方式 2：在 VPS 上直接从源码编译安装（无需等待 Release）

如果你的 VPS 上已经安装了 **Node.js 20+** 与 **Go 1.25+**，可以直接克隆仓库后一键编译部署：

```bash
git clone https://github.com/HJrookie/sun-looking-glass.git
cd sun-looking-glass
sudo bash deploy/install.sh --from-source --public --port 8080
```

---

### 方式 3：本地 Mac 交叉编译后上传到 VPS 安装

如果你的 VPS 内存很小（如 512MB 小鸡），可以在本地 Mac 一键编译 Linux 二进制：

```bash
# 在本地项目根目录执行（arm64 机器请用 build-linux-arm64）
make build-linux-amd64
scp dist/sun-looking-glass-linux-amd64 deploy/install.sh root@你的VPS_IP:/tmp/
```

然后在 VPS 上执行：

```bash
sudo bash /tmp/install.sh --local /tmp/sun-looking-glass-linux-amd64 --public --port 8080
```

---

## 三、 配置 Nginx 反向代理（生产环境强烈推荐）

为了启用 **HTTPS、HTTP/2** 并防止 Nginx 默认缓冲导致测速失真，请直接使用项目模板 [`deploy/nginx.conf.example`](deploy/nginx.conf.example)：

```bash
sudo cp deploy/nginx.conf.example /etc/nginx/sites-available/sun-looking-glass.conf
# 编辑修改 server_name 为你的域名，并申请 HTTPS 证书（如 certbot --nginx）
sudo ln -sf /etc/nginx/sites-available/sun-looking-glass.conf /etc/nginx/sites-enabled/
sudo nginx -t && sudo systemctl reload nginx
```

关键反代要点（模板中已配好）：
* `/api/` 与 `/files/` 必须关闭 `proxy_buffering off;`、`proxy_request_buffering off;` 与 `gzip off;`，否则测速曲线与速率会失真。
* `/api/ws-ping` 需开启 WebSocket `Upgrade` 与 `Connection "upgrade"`，保障满载延迟（Bufferbloat）探测不阻塞。
* `/api/vitals` 需关闭缓冲并调高 `proxy_read_timeout`，确保 SSE 实时体检推送不中断。
* `client_max_body_size 150m;` 保证 `/api/upload`（单包最大 128MB）正常上传。
* 传递 `X-Real-IP` 与 `X-Forwarded-For` 给后端，使访客公网 IP 识别和回程 MTR 准确生效。

---

## 四、 配置 GitHub Actions CI & 自动发版

项目已经内置两套工作流，无需额外配置即可使用：

1. **持续集成检查（[`.github/workflows/ci.yml`](.github/workflows/ci.yml)）**
   * 每次 `push` 到 `main`/`master` 或发起 PR 时自动触发。
   * 自动执行 `npm ci && npm run build` 构建前端资源至 `backend/web/dist`，随后运行 `go test -race -v ./...` 与 `go build` 校验。

2. **自动打包与发布 Release（[`.github/workflows/release.yml`](.github/workflows/release.yml)）**
   * 推送 `v*` 标签时自动触发（也支持在 GitHub Actions 页面手动 `workflow_dispatch` 指定 Tag 触发）。
   * 自动交叉编译 `linux-amd64`、`linux-arm64`、`darwin-amd64`、`darwin-arm64` 四个单二进制归档包，生成 `checksums.txt`（SHA256），并自动创建 GitHub Release 挂载所有资产与 `install.sh`。

**首次推送与触发发版示例：**

```bash
git remote add origin https://github.com/HJrookie/sun-looking-glass.git
git push -u origin main

# 打版本号标签触发自动编译发布
git tag v0.1.0
git push origin v0.1.1
```

等待 GitHub Actions 运行完成后，即可在仓库 `Releases` 页面看到产物，并配合 [方式 1](#方式-1通过-github-release-一键安装推荐) 一键安装到任意 VPS。

---

## 五、 Docker 部署（可选）

如果偏好容器化部署，可直接使用 [`deploy/Dockerfile`](deploy/Dockerfile)（已内置 `mtr`、`traceroute` 与 `cap_net_raw`）：

```bash
docker build -f deploy/Dockerfile -t sun-looking-glass:latest .
docker run -d \
  --name sun-looking-glass \
  --restart unless-stopped \
  -p 8080:8080 \
  --cap-add=NET_RAW \
  -v $(pwd)/deploy/config.example.yaml:/etc/sun-looking-glass/config.yaml:ro \
  -v sun_lg_data:/var/lib/sun-looking-glass/data \
  sun-looking-glass:latest
```

---

## 六、 常用运维与故障排查

### 1. 修改端口、监听方式或节点名称

直接编辑 `/etc/sun-looking-glass/config.yaml` 中的 `server.listen` 即可：

```bash
sudo nano /etc/sun-looking-glass/config.yaml
# 修改 server.listen：
#   "0.0.0.0:25678"   -> 允许公网 IP 直接通过 25678 端口访问
#   "127.0.0.1:25678" -> 仅本地监听（配合 Nginx 反向代理）
sudo systemctl restart sun-looking-glass
```

### 2. 服务管理命令

```bash
# 查看运行状态
sudo systemctl status sun-looking-glass

# 查看实时日志
sudo journalctl -u sun-looking-glass -f

# 修改配置后重启
sudo nano /etc/sun-looking-glass/config.yaml
sudo systemctl restart sun-looking-glass

# 卸载服务
sudo bash install.sh --uninstall
```

### 3. 排查 MTR TCP 模式或 Traceroute 报错

* 确认系统已正确授予 `mtr-packet` 原始套接字权限：
  ```bash
  getcap "$(command -v mtr-packet)"
  # 若输出为空，手动补授权：
  sudo setcap cap_net_raw+ep "$(command -v mtr-packet)"
  ```
* 若自建 systemd unit，请勿添加 `NoNewPrivileges=true`，否则会阻止 `mtr-packet` 使用 `cap_net_raw` / `setuid`。项目自带的 [`deploy/sun-lg.service`](deploy/sun-lg.service) 与 `install.sh` 已规避此问题。
* 若VPS 防火墙（UFW / firewalld / 云厂商安全组）拦截了直连端口，使用公网直连模式时请放行对应端口（如 `ufw allow <端口>/tcp`）。

---

## 七、 公网发帖防刷流量与防黑洞加固指南（必读）

如果在 NodeSeek 等社区公开发布测速地址，尤其是流量有限或无高防的小鸡 VPS，系统默认已开启多层服务端防护，你还可以按需叠加以下加固：

1. **安全 Looking Glass 模式（最省心，推荐公开发帖）**：
   编辑 `/etc/sun-looking-glass/config.yaml`：
   ```yaml
   security:
     enable_speedtest: false   # 彻底关闭下载/上传大流量接口，仅保留 Ping 与 MTR / Traceroute
   ```
   重启后即进入纯路由诊断模式，流量消耗以 KB 计，彻底杜绝刷流量。
2. **默认内置的防抓包护城河**（无需额外配置已自动生效）：
   * **绑定 IP 的短效签名会话门票**（`require_session_ticket: true`）：`curl` / Python 脚本直接抓取 `/api/download`、`/api/upload`、`/api/chunk` 会被直接拦截返回 `403`。
   * **单次请求体积封顶**：下载默认上限 `64MB`、上传默认 `32MB`，稳定性长测默认缩短为 **`10s`**，且默认关闭 `/files/*` 直链文件下载（`enable_static_files: false`）。
   * **日/月双维度熔断 + 单 IP 限流**：默认 `daily_traffic_gb: 50`、`monthly_traffic_gb: 300`、`per_ip_hourly_gb: 2`、`ip_requests_per_minute: 60`、`max_concurrent_per_ip: 8`、`max_global_concurrent: 24`。
   * **应用层全站出网限速**：可设置 `max_egress_mbps: 100` 保底限制出网峰值，避免跑满整机带宽。
3. **Cloudflare Turnstile 人机验证**（推荐开放测速时启用）：
   在 `/etc/sun-looking-glass/config.yaml` 中填入 `turnstile_site_key` 与 `turnstile_secret_key`（可选填 `turnstile_hostnames`），后端 `/api/session/start` 会在服务端强制调用 Cloudflare `siteverify` 校验通过后才签发测速门票，使自动化刷流量脚本失效。
4. **Nginx 前置反代 + 隐藏真实 IP**：
   生产环境建议将 `server.listen` 设为 `127.0.0.1:<端口>` 并配合 [`deploy/nginx.conf.example`](deploy/nginx.conf.example)（已预置 `limit_req` / `limit_conn` 防护），前端套用 Cloudflare CDN 隐藏源站真实 IP 防止被直接打进黑洞。
