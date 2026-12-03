# cyrene-subrefine

单二进制、低内存的代理订阅聚合与分发服务：用 Go 实现 [Sub-Store](https://github.com/sub-store-org/Sub-Store) 的核心订阅处理能力，并内置密码会话鉴权、全局密钥池与完整客户端配置模板渲染。

## 核心能力

- **协议与格式**：解析并归一化 Shadowsocks（含 SS2022 / SIP003 插件）、VMess、VLESS（Reality / Vision / gRPC / WS / HTTPUpgrade）、Trojan、Hysteria2、TUIC、AnyTLS、WireGuard；支持 URL 与内联输入（URI / Base64 / Clash YAML / sing-box JSON）。
- **多目标下发**：按 `?target=`（`sing-box` / `clash` / `uri`）或客户端 `User-Agent` 自动输出 sing-box JSON、Clash.Meta (Mihomo) YAML、Base64 URI。sing-box 1.13+ 已移除 `wireguard` 出站，因此 `sing-box` 目标会跳过 WG 节点并在响应头 `X-Cyrene-Subrefine-Skipped: wireguard=N` 声明；`clash` 与 `uri` 正常下发（支持解析上游 `endpoints[]` 中的 WG）。
- **管线算子**：`filter`（正则包含/排除与协议白名单）、`rename`（正则重命名）、`deduplicate`（连接指纹去重）、`decorate`（uTLS 指纹 / detour / insecure）、`sort`（按标签或协议升/降序）、`flag`（`add` / `remove` / `normalize`，内置中英文国家/城市词典）；保存时严格校验，错误配置直接 `400` 拒绝。
- **完整配置分发**：通过官方 schema 模板（`CYRENE_TEMPLATES`）将节点原地注入并渲染整套可运行配置，支持在生成链接时按需开关入站（`mixed` / `tun` / `tproxy`）与 IPv6。
- **全局密钥与状态透传**：统一管理下发密钥池并按引用挂载到订阅，支持按「订阅 × 密钥」独立屏蔽节点；透传并合并上游 `subscription-userinfo` 与 `profile-update-interval` 响应头（默认 UA `v2rayN/6.23 cyrene-subrefine/1.0`，可按订阅覆盖）。
- **内嵌控制台**：基于 SolidJS + Tailwind (`cyrene-ui`)，经 `//go:embed all:dist` 编译进单个二进制。

| | cyrene-subrefine | Node.js Sub-Store |
|---|---|---|
| 交付物 | 单个静态二进制 | Node 运行时 + 包目录 |
| 常驻内存 | ~15MB（活跃堆 ~1MB） | ~140MB |
| 管理鉴权 | 密码 + HMAC 会话 | 无 |

## 快速开始

```bash
./cyrene-subrefine -host 0.0.0.0 -port 3000
# 或显式指定管理密码（每次启动重置密码并吊销已有会话）：
CYRENE_ADMIN_PASSWORD=change-me ./cyrene-subrefine -host 0.0.0.0 -port 3000
```

1. 未设置 `CYRENE_ADMIN_PASSWORD` 且首次启动时，会在日志中打印一次初始密码 `cs-admin-<16 位十六进制>`；打开 `http://<host>:3000/` 登录后建议在「设置」页修改。
2. 在「密钥」页管理全局下发密钥（留空 token 由服务端自动生成），在「订阅」页填写机场 URL 或粘贴节点文本、挂载密钥并配置管线。
3. 订阅链接支持 `?token=` 或 `Authorization: Bearer <token>` 鉴权：

```text
http://<host>:3000/s/<id>?token=<订阅 token>                                  # 按 User-Agent 自动识别格式
http://<host>:3000/s/<id>?token=<订阅 token>&target=sing-box                   # 指定片段格式（sing-box / clash / uri）
http://<host>:3000/s/<id>?token=<订阅 token>&target=sing-box&full=1&inbounds=mixed,tun&ipv6=1
```

## 完整配置模板

官方 sing-box 无订阅概念，指向 URL 时需返回整套配置。设置 `CYRENE_TEMPLATES=<目录>` 后启用完整配置模式（模板损坏会在启动时报错退出）：

- **模板文件**：目录内放置 `singbox.json`、`clash.yaml`（亦兼容 `clash.yml`），示例见 [`templates.example/`](templates.example/)。
- **注入标记**：支持 `@cyrene-subrefine`（亦兼容旧 `@subrefine`）：
  - `outbounds` / `proxies` 中 `{"type":"direct","tag":"@cyrene-subrefine"}` 或 `{"name":"@cyrene-subrefine"}` 处原地替换为节点列表；
  - 分组列表中 `@cyrene-subrefine` 展开为全部节点，`@cyrene-subrefine:<regex>` 按正则筛选（零匹配时回退模板直连标签，防止客户端拒载空分组）。
- **URL 开关**：`&full=1`（`1`/`true`/`yes`）启用完整模式；可选 `&inbounds=mixed,tun,tproxy`（或 `none`，省略则保留模板声明的全部受管入站，自定义入站始终保留）与 `&ipv6=1|0`。
- **回退策略**：未配置模板或可下发节点为空时自动回退片段输出，并通过响应头 `X-Cyrene-Subrefine-Full: no-template|empty-nodes` 标明（成功渲染为 `singbox` / `clash`）。

## 配置项

命令行参数优先于环境变量（另支持 `-v` 打印版本并退出）：

| 环境变量 | 参数 | 默认值 | 说明 |
|---|---|---|---|
| `CYRENE_HOST` | `-host` | `0.0.0.0` | 监听地址 |
| `CYRENE_PORT` | `-port` | `3000` | 监听端口 |
| `CYRENE_DATA_DIR` | `-data` | `./data` | 订阅、密钥与管理凭据持久化目录 |
| `CYRENE_ADMIN_PASSWORD` | | 空 | 若设置则在每次启动时重置管理密码并吊销旧会话 |
| `CYRENE_TEMPLATES` | | 空 | 完整配置模板目录；留空则仅提供片段格式 |
| `CYRENE_DASHBOARD` | | 空 | 用本地磁盘目录覆盖内嵌控制台（前端调试用） |
| `CYRENE_TRUST_PROXY` | | `false` | 仅在可信反代后开启：按 `X-Forwarded-For` 最右 IP 限流及识别 HTTPS |

运行时默认设置 `GOGC=50`、`GOMEMLIMIT=12MiB`（显式配置同名环境变量时优先）。

## 鉴权、密钥与安全

- **管理会话**：密码以 argon2id 哈希存盘，登录签发 24 小时 `cyrene_auth` HttpOnly Cookie（管理 API 同时兼容 `Authorization: Bearer <会话 token>`）；改密（最短 6 字符）立即吊销所有旧会话并为当前操作者换发新会话（当前密码错误返回 `403`）。
- **限流与防跨站**：登录、改密与管理接口共用失败预算（5 分钟内失败 20 次返回 `429 + Retry-After`），`/s/{id}` 不限流；所有变更端点校验同源（`Origin` / `Sec-Fetch-Site`）与 `application/json`，控制台下发严格 CSP。
- **全局密钥池**：轮换密钥会同步更新所有挂载该密钥的订阅链接；删除正在被使用的密钥默认返回 `409`，传 `?cascade=1` 可强制解除挂载（失去唯一密钥的订阅会自动补发默认密钥）。旧版内嵌密钥与单 token 数据在启动时自动迁移且原 token 保持有效。
- **文件权限**：数据目录与 JSON/密钥文件以 `0700`/`0600` 写入（Windows 需通过目录 ACL 控制访问权限）。

## HTTP API

| 方法 | 路径 | 鉴权 | 说明 |
|---|---|---|---|
| `GET` | `/healthz` | 无 | 存活检查 |
| `GET` | `/` | 无 | 内嵌控制台 |
| `GET` | `/s/{id}` | 订阅 token | 分发订阅（`?token=` 或 `Bearer`） |
| `POST` | `/api/auth/login` | 无（限流） | 密码登录，签发会话 Cookie |
| `POST` | `/api/auth/logout` | 无 | 退出登录，清除 Cookie |
| `GET` | `/api/auth/status` | 无 | 探测当前会话态 |
| `POST` | `/api/auth/password` | 管理会话 | 修改管理密码并换发新会话 |
| `GET` | `/api/admin/info` | 管理会话 | 服务名称、版本、监听地址 |
| `GET` | `/api/admin/templates` | 管理会话 | 已加载模板及可用入站列表 |
| `GET` | `/api/admin/keys` | 管理会话 | 密钥列表及关联订阅 |
| `POST` | `/api/admin/keys` | 管理会话 | 新建全局密钥 |
| `PUT` | `/api/admin/keys/{id}` | 管理会话 | 重命名或轮换 token（冲突返回 `409`） |
| `DELETE` | `/api/admin/keys/{id}` | 管理会话 | 删除密钥（占用时 `409`，`?cascade=1` 级联解除） |
| `GET` | `/api/admin/subscriptions` | 管理会话 | 订阅列表 |
| `POST` | `/api/admin/subscriptions` | 管理会话 | 新建或更新订阅 |
| `DELETE` | `/api/admin/subscriptions/{id}` | 管理会话 | 删除订阅 |
| `GET` | `/api/admin/subscriptions/{id}/nodes` | 管理会话 | 预览归一化节点与账号信息（`?refresh=1` 跳过缓存） |

## 开发与部署

```bash
# 前端（webui/dist 随仓库跟踪以支持无 Node 环境下直接 go build）
cd webui
npm ci
npm run dev          # http://localhost:20137，代理到 127.0.0.1:${SR_PORT:-3000}
npm run typecheck && npm run test && npm run build

# 后端（需先确保 webui/dist 已构建）
go build ./... && go test -race ./...
```

systemd 参考单元（建议置于 HTTPS 反向代理之后）：

```ini
[Service]
Environment=CYRENE_DATA_DIR=/var/lib/cyrene-subrefine
# Environment=CYRENE_TEMPLATES=/etc/cyrene-subrefine/templates
ExecStart=/usr/local/bin/cyrene-subrefine -host 127.0.0.1 -port 3000
Restart=always
```
