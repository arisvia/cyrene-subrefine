![Cyrene Subrefine](docs/assets/banner.jpg)

# Cyrene Subrefine

单二进制、低内存（~15MB）的代理订阅聚合与分发服务。Go 1.27 + 内嵌 SolidJS (`cyrene-ui`) 控制台。

## 核心特性

- **多协议解析**：支持 Shadowsocks（SS2022 / SIP003）、VMess、VLESS（Reality / Vision / gRPC / WS / HTTPUpgrade）、Trojan、Hysteria2、TUIC、AnyTLS、WireGuard；兼容 URL 与内联输入（URI / Base64 / Clash YAML / sing-box JSON）。
- **多目标输出**：按 `?target=`（`sing-box` / `clash` / `uri`）或 `User-Agent` 自动下发；支持 `CYRENE_TEMPLATES` 完整配置模板注入（`@cyrene-subrefine` 与 `@cyrene-subrefine:<regex>`）及入站/IPv6 按需开关。
- **处理管线**：`filter`、`rename`、`deduplicate`、`decorate`、`sort`、`flag` 算子与前后 Diff 预览。
- **安全与密钥池**：Argon2id 密码 + HMAC 会话鉴权、失败限流、同源校验、全局密钥池（支持轮换与按密钥屏蔽节点）以及上游流量头透传。

## 快速开始

```bash
./cyrene-subrefine -host 0.0.0.0 -port 3000
# 或显式指定管理密码（否则首次启动自动生成并打印在日志中）
CYRENE_ADMIN_PASSWORD=change-me ./cyrene-subrefine -host 0.0.0.0 -port 3000
```

订阅地址（支持 `?token=` 或 `Authorization: Bearer <token>`）：

```text
http://<host>:3000/s/<id>?token=<token>
http://<host>:3000/s/<id>?token=<token>&target=sing-box&full=1&inbounds=mixed,tun&ipv6=1
```

## 配置项

命令行参数优先于环境变量：

| 参数 | 环境变量 | 默认值 | 说明 |
|---|---|---|---|
| `-host` | `CYRENE_HOST` | `0.0.0.0` | 监听地址 |
| `-port` | `CYRENE_PORT` | `3000` | 监听端口 |
| `-data-dir` | `CYRENE_DATA_DIR` | `./data` | 数据目录（数据库与密钥） |
| `-admin-password` | `CYRENE_ADMIN_PASSWORD` | 空 | 每次启动重置管理密码并吊销旧会话 |
| `-trust-proxy` | `CYRENE_TRUST_PROXY` | `false` | 信任反代 `X-Forwarded-For` 与 HTTPS |
| `-templates` | `CYRENE_TEMPLATES` | 空 | 完整配置模板目录（见 [`templates.example/`](templates.example/)） |
| `-dashboard` | `CYRENE_DASHBOARD` | 空 | 本地控制台目录（前端调试用） |
| `-v`, `-version` | - | `false` | 打印版本并退出 |
| `-h`, `-help` | - | `false` | 显示帮助信息 |

## 开发

```bash
cd webui && npm ci && npm run typecheck && npm run test && npm run build && cd ..
go test -race ./... && go build ./...
```

## License

[MIT](LICENSE) © 2026 arisvia
