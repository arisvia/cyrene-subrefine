# cyrene-subrefine

单二进制、低内存的代理订阅聚合与分发服务：用 Go 重写 [Sub-Store](https://github.com/sub-store-org/Sub-Store) 的核心能力，并补上它缺失的管理鉴权。

- 解析并归一化 SS / SS2022 / VMess / VLESS (Reality·Vision·gRPC·WS) / Trojan / Hysteria2 / AnyTLS / WireGuard
- 按客户端下发对应格式：sing-box JSON、Clash.Meta (Mihomo) YAML、Base64 URI
- 完整配置分发：以官方 schema 模板为骨架、节点原地注入（`@cyrene-subrefine` 标记 + 正则分组，兼容旧 `@subrefine` 写法），官方 sing-box / mihomo 客户端可直接加载订阅 URL；入站组合（mixed / tun / tproxy 多选）与 IPv6 开关在输出弹窗按需选择并烘焙进链接（`&full=1&inbounds=…&ipv6=…`），不在订阅上绑死
- WireGuard 说明：sing-box 1.13.0 起移除了 wireguard 出站（新式 `endpoints` 是启动隧道，非按节点可选代理），因此 **sing-box 格式不携带 WG 节点**，并在响应头 `X-Cyrene-Subrefine-Skipped: wireguard=N` 与服务日志中显式声明；Clash.Meta 与 URI 格式仍完整下发 WG。产物均以 sing-box 1.14.4 / Mihomo v1.19.33 的官方解析器实测通过。
- 管线算子：过滤、正则重命名、特征去重、属性修饰（uTLS 指纹 / detour）、排序、国旗标记（add / remove / normalize，内置中英文国家词典）
- 内嵌 Web 控制台（SolidJS + Tailwind，`//go:embed` 打进同一个二进制）
- 双层鉴权：管理端密码登录 + HMAC 会话（argon2id 哈希存储，改密即吊销全部会话）+ 全局下发密钥池；凭据比较均为恒定时间
- 账号状态透传：抓取上游 `subscription-userinfo` / `profile-update-interval` 响应头（默认 User-Agent `v2rayN/6.23 cyrene-subrefine/1.0`，订阅可自定义），下发时原样回吐，客户端即可显示到期时间与剩余流量；多账号合并时用量累加、到期取最早、刷新间隔取最短，控制台同时按源展示各自数字（与节点管线解耦，过滤节点不影响用量显示）
- 全局密钥下发：密钥独立管理（「密钥」页新建/重命名/轮换/删除），订阅只挂接引用；同一密钥可服务多个订阅（每人/每设备一条凭据），屏蔽节点按「订阅 × 密钥」对独立生效（按连接指纹的稳定 ID，重命名不掉、上游真变了自动失效）；旧版内嵌密钥与单 token 数据启动时自动迁移为全局密钥，token 原样保留、已发出的链接不失效

| | cyrene-subrefine | Node.js Sub-Store |
|---|---|---|
| 交付物 | 单个静态二进制 | Node 运行时 + 包目录 |
| 常驻内存 | ~15MB（活跃堆 ~1MB） | ~140MB |
| 管理接口鉴权 | 有 | 无 |

## 快速开始

```bash
./cyrene-subrefine -host 0.0.0.0 -port 3000
# 或显式指定管理密码（每次启动都会重置为该密码并吊销已登录会话）：
CYRENE_ADMIN_PASSWORD=change-me ./cyrene-subrefine -host 0.0.0.0 -port 3000
```

首次启动且未设置 `CYRENE_ADMIN_PASSWORD` 时，进程会生成 `cs-admin-<16 位十六进制>` 初始密码并在启动日志中显著打印（仅此一次）。打开 `http://<host>:3000/`，用该密码（或环境变量指定的密码）登录控制台，建议随即在「设置」页修改密码——改密后所有已登录会话立即失效，需重新登录。然后新建订阅：填入机场订阅地址（或直接粘贴节点 URI / Base64 / Clash / sing-box 内容），配置管线算子，保存即可。

客户端链接形如：

```
http://<host>:3000/s/<id>?token=<订阅 token>            # 按 User-Agent 自动协商
http://<host>:3000/s/<id>?token=<订阅 token>&target=sing-box
http://<host>:3000/s/<id>?token=<订阅 token>&target=sing-box&full=1&inbounds=mixed,tun   # 完整配置
```

`target` 可取 `sing-box` / `clash` / `uri`；未显式指定时按 User-Agent 识别 sing-box 与 Clash/Mihomo，其余回落到 Base64 URI。

下发凭据是全局密钥：在控制台「密钥」页新建（token 由服务器 `crypto/rand` 生成），再到订阅编辑器里挂接；一个密钥挂到几个订阅，就有几条能用它的链接。轮换在「密钥」页一键完成（所有引用它的订阅同步换新）；删除被引用的密钥需级联确认，失去唯一密钥的订阅会自动补发新的默认密钥。节点屏蔽在订阅编辑器的「节点开关」里勾选，仅作用于该订阅中该密钥的下发结果，其余密钥与订阅不受影响。

### 完整配置模板（官方客户端直连订阅 URL）

官方 sing-box 没有订阅/provider 概念，客户端加载 URL 必须拿到**整套可运行配置**。配置 `CYRENE_TEMPLATES=<目录>` 后，完整模式与入站组合通过 URL 选择（`&full=1`，可选 `&inbounds=mixed,tun,tproxy` 子集、`&ipv6=1|0`；无 `&full=1` 回退片段）——控制台订阅卡片的「订阅链接」弹窗按所选平台列出模板声明的入站供勾选，并把结果烘焙进链接，选择不存储在订阅上：

- 目录内命名即注册：`singbox.json`、`clash.yaml`（示例见 `templates.example/`）；
- 模板是纯官方 schema 骨架（log/dns/inbounds/route/分组），注入标记同时接受 `@cyrene-subrefine`（新规范，示例模板所用）与 `@subrefine`（兼容保留）：`outbounds`/`proxies` 里 `{"tag":"@cyrene-subrefine"}` 处原地替换为节点出站；分组引用 `@cyrene-subrefine` 展开为全部节点，`@cyrene-subrefine:(?i)(HK|港)` 按正则挑选（无匹配回退模板直连标签，避免空分组被客户端拒载）；
- 入站筛选按类型整体保留/丢弃：sing-box 看 inbound `type`（mixed / tun / tproxy），Clash 看对应顶层键（mixed-port / tproxy / tun）；未列出的自管入站被丢弃，模板里的自定义入站原样保留；端口与监听地址始终由模板决定；
- 渲染产物不含任何标记、经 sing-box 1.14.4 `check` 与 mihomo `-t` 实测加载；WG 在 sing-box 目标仍按 1.13.0 规则剔除并声明，Clash 目标完整保留；
- 模板损坏拒绝启动；未配置模板/节点为空时回退片段并带 `X-Cyrene-Subrefine-Full: no-template|empty-nodes` 响应头，绝不静默半生效。

### 配置

命令行参数优先于环境变量，环境变量优先于默认值。

| 环境变量 | 参数 | 默认值 | 说明 |
|---|---|---|---|
| `CYRENE_HOST` | `-host` | `0.0.0.0` | 监听地址 |
| `CYRENE_PORT` | `-port` | `3000` | 监听端口 |
| `CYRENE_ADMIN_PASSWORD` | | 空（可选） | 设置则**每次启动**重置管理密码并吊销所有会话；未设置且无已存凭据时生成 `cs-admin-<16 hex>` 初始密码并在启动日志打印 |
| `CYRENE_DATA_DIR` | `-data` | `./data` | 订阅定义与凭据持久化目录 |
| `CYRENE_DASHBOARD` | | 空 | 用磁盘目录替换内嵌控制台（前端开发用） |
| `CYRENE_TRUST_PROXY` | | `false` | 仅在可信反代之后开启：以 `X-Forwarded-For` 识别限流客户端地址 |
| `CYRENE_TEMPLATES` | | 空 | 完整配置模板目录（`singbox.json` / `clash.yaml`）；未设置则完整模式不可用 |

运行时默认 `GOGC=50`、`GOMEMLIMIT=12MiB`；若已设置同名环境变量则不覆盖。

### 管理鉴权与会话

管理端不再使用静态 Bearer 令牌，改为密码登录换取 HMAC 会话：

- 密码以 argon2id（m=64MiB, t=3, p=2）哈希持久化于 `<data>/admin.json`（0600）；会话签名密钥存于 `<data>/auth-secret`（0600，首次启动 `crypto/rand` 生成，独占创建防多实例互踩），重启不掉线。数据目录与 `subscriptions.json` / `keys.json` 同样按 0700/0600 落盘（Windows 上权限位不生效，请依赖目录 ACL 保护数据目录）。
- `POST /api/auth/login` 校验密码后签发 24 小时会话，写入 `cyrene_auth` Cookie（`Path=/; HttpOnly; SameSite=Lax; Max-Age=86400`，HTTPS 或**可信反代**（`CYRENE_TRUST_PROXY=true`）声明 `X-Forwarded-Proto: https` 时加 `Secure`）。管理 API 同时接受 `Authorization: Bearer <会话 token>`，便于脚本调用；密码本身不是会话凭据。argon2id 校验全进程串行（单槽信号量），并发登录不会放大内存占用。
- 「设置」页可修改密码（需当前密码，新密码最短 6 个字符，前后端均按码点计数）。会话与密码哈希绑定：改密即吊销所有旧会话，当前操作者自动换发新会话，其他设备需重新登录。当前密码校验与登录共用限流预算，持会话也无法无限试错；当前密码错误返回 `403`（会话本身仍有效，不会把操作者踢下线），与会话失效的 `401` 明确区分。
- `POST /api/auth/logout` 清除 Cookie 并清空前端凭据态；`GET /api/auth/status` 供前端探测登录态，不计入限流。注销不吊销已泄露的会话 token（24h 自然过期）；需要立即吊销时改密即可。

安全行为：

- **管理接口限流**：同一客户端地址 5 分钟内失败 20 次触发 `429 + Retry-After`；登录与管理接口**共用**同一预算，密码错误、无效会话与改密时当前密码错误同样计数，且尝试在哈希校验**之前**入账（并发突发无法绕过）。限流期间即使凭据正确也会被拒绝，窗口结束自动恢复；仅一次成功**登录**清零计数，普通管理请求不清零。`CYRENE_TRUST_PROXY=true` 时取 `X-Forwarded-For` **最右**一跳分桶（追加式反代的真实客户端在末位；最左条目客户端可伪造，不采信）。`/s/{id}` 客户端分发不参与限流，避免误伤机场用户。
- **变更请求同源校验**：所有 POST/PUT/DELETE 管理端点拒绝跨站 `Origin`/`Sec-Fetch-Site`，带体端点强制 `Content-Type: application/json`（杜绝同站兄弟子域以 `text/plain` 表单搭 Cookie 便车的 CSRF 向量）；无这两个头的脚本调用（curl / Bearer）不受影响。
- **控制台安全头**：响应带 CSP（脚本仅同源）、`X-Content-Type-Options: nosniff`、`Referrer-Policy: same-origin`。会话在 HttpOnly Cookie 中，`localStorage` 不存任何凭据，注入脚本读不到它；但仍可能以同源身份带着 Cookie 调管理 API，故 CSP 必须收紧、杜绝注入脚本运行。
- **保存即校验**：未知算子、非法正则、无法识别的协议白名单在保存时被 `400` 拒绝，不会静默放行错误配置。

## HTTP API

| 方法 | 路径 | 鉴权 | 用途 |
|---|---|---|---|
| `GET` | `/healthz` | 无 | 存活检查 |
| `POST` | `/api/auth/login` | 无（限流） | 密码登录，签发会话 Cookie |
| `POST` | `/api/auth/logout` | 无 | 退出登录，清除会话 Cookie |
| `GET` | `/api/auth/status` | 无 | 探测当前会话是否有效 |
| `POST` | `/api/auth/password` | 管理会话 | 修改密码（校验当前密码，最短 6 字符；当前密码错误 403），换发新会话 |
| `GET` | `/s/{id}` | 订阅 token | 分发订阅（`Authorization: Bearer` 或 `?token=`） |
| `GET` | `/api/admin/info` | 管理会话 | 名称、版本、监听地址、订阅统计 |
| `GET` | `/api/admin/templates` | 管理会话 | 已加载的完整配置模板与可勾选入站列表（供控制台选择器） |
| `GET` | `/api/admin/keys` | 管理会话 | 全局密钥列表（含每个密钥被哪些订阅挂接） |
| `POST` | `/api/admin/keys` | 管理会话 | 新建密钥（token 留空则自动生成） |
| `PUT` | `/api/admin/keys/{id}` | 管理会话 | 重命名 / 轮换 token（令牌冲突返回 409） |
| `DELETE` | `/api/admin/keys/{id}` | 管理会话 | 删除密钥（被挂接时 409；`?cascade=1` 强制解除挂接） |
| `GET` | `/api/admin/subscriptions` | 管理会话 | 订阅列表 |
| `POST` | `/api/admin/subscriptions` | 管理会话 | 新建或覆盖订阅 |
| `DELETE` | `/api/admin/subscriptions/{id}` | 管理会话 | 删除订阅 |
| `GET` | `/api/admin/subscriptions/{id}/nodes` | 管理会话 | 拉取并执行管线，返回归一化节点与对应分享 URI |
| `GET` | `/` | 无（前端自行登录） | 内嵌控制台 |

管理会话凭据经 `cyrene_auth` Cookie 或 `Authorization: Bearer <会话 token>` 携带；未认证统一返回 `401 {"error":"unauthorized"}`。

## 开发

```bash
go build ./... && go test -race ./...

cd webui
npm ci
npm run dev        # http://localhost:20137，代理到 SR_PORT 指向的后端
npm run typecheck && npm run test && npm run build
```

`webui/dist` 随仓库跟踪，因此只做后端改动时无需 Node 环境；前端有改动请重新 `npm run build`，CI 会重建并嵌入。

## 部署

```ini
[Service]
Environment=CYRENE_DATA_DIR=/var/lib/cyrene-subrefine
# Environment=CYRENE_ADMIN_PASSWORD=change-me   # 可选；设置则每次启动重置密码并吊销会话
ExecStart=/usr/local/bin/cyrene-subrefine -host 127.0.0.1 -port 3000
Restart=always
```

建议置于反向代理之后并强制 HTTPS：订阅 token 随 URL/Bearer 传输，管理会话走 HttpOnly Cookie（HTTPS 下自动加 `Secure`），两者都不应在明文链路上裸奔。
