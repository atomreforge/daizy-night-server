# Daizy Night

[English](../README.md) | [中文](README.zh-CN.md)

**Daizy Night** 是 ATOM Reforge 社区的账号、认证与通知后端服务。

项目名 _Daizy Night_ 是 _The Hazy Night_ 的谐音。

> 说明：服务端处于早期阶段，API 仍在演进。当前版本请查看仓库的 tags / releases。完整 API 规范见 [docs/api.v1.md](../docs/api.v1.md)。

## 功能特性

### 账号与认证

- **注册码注册** — 每次注册均需提供*注册码*（registercode）：由 Ed25519 签名、带过期校验的令牌，首次使用即被原子占用；每次占用均记录在案以供审计。
- **账号密码登录（legacy）** — 密码经 **argon2id** 哈希处理，不存储明文。
- **双 JWT** — 登录同时签发 *access token* 与 *refresh token*，均以 Ed25519（EdDSA）签名。refresh token 仅以摘要形式持久化于服务端，并支持吊销。
- **令牌轮换** — `POST /api/v1/refresh-access-token` 以 refresh token 换发全新的令牌对。刷新成功后，被使用的 refresh token 随即吊销，重放将得到 `401`。每台设备持有独立的 refresh token，一台设备刷新不影响其他设备的会话。
- **单设备登出** — `POST /api/v1/user/signout` 吊销当前会话的 refresh token，该操作幂等。access token 没有黑名单机制，在自身过期前（≤15 分钟）仍然有效。
- **认证与授权** — `echo-jwt` 中间件负责认证；角色控制区分 `user` 与 `admin`。`/api/v1/user/{username}/...` 下的自我访问路由校验路径段与认证身份一致（不一致返回 `403`）；实际生效的 `uid` 始终取自 JWT claims。
- **管理员账号（业务设计：手动创建）** — 所有注册用户默认角色为 `user`；服务端不提供创建或提权 `admin` 的 API。管理员账号需以运维方式手动创建/提权（例如直接操作数据库），之后才能调用 `/api/v1/admin/*`。

### 资料与课表

- **自我资料** — `GET /api/v1/user/{username}/info` 返回当前认证用户的完整资料。
- **公共只读域** — 任何已认证用户均可读取任意用户在 `/api/v1/public/user/{username}/...` 下的*脱敏*资料（不含 `email`、`github_id`、`github_login`）与课表。属主校验仅适用于自我访问路由。
- **课表** — 面向单用户的周课表（`0` = 周日，时间以距当天 00:00 的分钟数表示），采用整体替换语义，通过 `/api/v1/user/{username}/calendar` 上的 `GET`、`PUT`、`DELETE` 访问。`PUT` 首次调用即创建且幂等；`DELETE` 幂等，删除后再次 `PUT` 会使用新的 `calendar_id` 重新创建课表。
- **健康检查** — `GET /api/v1/public/health/db` 报告数据库连通性（需要认证）。
- **Ping / 心跳** — `GET /api/v1/ping`（需要认证，任意角色）返回 `server ok version <Version>`；版本号来自 `consts.Version`，可在构建时通过 `-ldflags "-X github.com/atomreforge/daizy-night-server/internal/consts.Version=vX.Y.Z"` 覆盖。

### 通知系统

- **服务端分配 `nid`** — 严格正整数且单调递增（`1, 2, 3, ...`），永不为零、删除后亦不回收复用；软删除的 nid 永久失效。
- **草稿 / 发布生命周期** — 管理员创建草稿（`POST /api/v1/admin/notif/create`，返回分配的 `nid`），随后发布（`post`），可替换内容（`update`）、取消发布（`withdraw`）或软删除（`delete`）。
- **仅已发布可读** — `/api/v1/public/notif/get/{single,batch,update}` 下的读取端点只返回**已发布**的通知。草稿、已撤回与已删除通知对客户端不可见：批量与增量接口直接省略它们（结果可能因此出现 nid 空洞），单条读取返回 `404`。
- **增量同步** — `GET /api/v1/public/notif/get/update` 返回严格大于 `client_latest_nid` 的已发布通知，上界为服务端最新*已发布* `nid`；客户端已是最新时返回 `400`（`unnecessary business; details::nid already latest`）。
- **API 边界 DTO** — 响应使用专用 DTO：`md_title` / `md_content` 在通知对象顶层内联，同时包含 `nid`、`title_preview`、`post_by`、`post_at` 与 `levels`（`Emergence` A–D、`Importance` 0–9、`Postfix`）。不会暴露任何 GORM 内部字段。
- **GET + JSON Body** — 通知读取端点在 JSON 请求体中传参（`Content-Type: application/json`），而不是放在查询字符串里。

### 平台与安全

- **速率限制** — 按客户端 IP 维度的内存令牌桶；`enabled`、`rate`、`burst`、`expiresIn` 均可配置。超限返回 `429`。默认仅使用 TCP 对端地址作为客户端 IP（忽略 `X-Forwarded-For` / `X-Real-IP`，防止客户端伪造请求头绕过限流）；仅当部署在可信反向代理之后时才可设置 `http.trustProxyHeaders: true`。
- **安全响应头** — 所有响应均携带 `X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer` 与 `Cache-Control: no-store`。
- **请求体上限** — 请求体上限为 1 MiB，超限返回 `413`。
- **HTTPS / TLS** — 服务端可直接提供 HTTPS（`security.tlsEnabled` 加证书/私钥文件）；关闭时提供明文 HTTP。
- **预留 / 未实现** — GitHub OAuth（常量已定义，请求返回 `FeatureUnsupported`）、按会话登出（`session` 占位字段）、`POST /api/v1/admin/sudo` 占位实现、事件子系统（`model.Event` / `consts.EventType`，尚无持久化与路由）。

## 技术栈

- [Go](https://go.dev) 1.26
- [Echo](https://echo.labstack.com) v5 — HTTP 框架
- [GORM](https://gorm.io) + SQLite — ORM 与存储；`mattn/go-sqlite3` 驱动依赖 CGO
- [confx](https://github.com/atomreforge/confx)（基于 viper）— 配置加载
- [argon2id](https://github.com/alexedwards/argon2id) — 密码哈希
- [golang-jwt v5](https://github.com/golang-jwt/jwt) + [echo-jwt v5](https://github.com/labstack/echo-jwt) — JWT 签名与校验
- `crypto/ed25519` — JWT 与注册码使用的密钥对

## 相关仓库

- **服务端**（本仓库）：<https://github.com/atomreforge/daizy-night-server>
- **Android 客户端**：<https://github.com/atomreforge/nilset>
- **测试用 CLI 客户端**：<https://github.com/Syerain/dnappcli>

## 快速开始

### 1. 前置条件

- Go 1.26 或更高版本
- C 工具链（`gcc` 或 `clang`）；SQLite 驱动 `mattn/go-sqlite3` 依赖 CGO

### 2. 获取代码

```bash
git clone https://github.com/atomreforge/daizy-night-server.git
cd daizy-night-server
```

### 3. 配置

```bash
cp config.example.yaml config.yaml
```

`security` 段为**必填**，任一密钥缺失服务端将拒绝启动。所有密钥均为十六进制编码的 Ed25519 密钥：

| 密钥 | 用途 |
| --- | --- |
| `registercodeEnckey` / `registercodeDeckey` | 签发 / 校验注册码 |
| `passwordEnckey` / `passwordDeckey` | 预留的密码层密钥（校验必填，当前运行时未使用） |
| `jwtAccessTokenEnckey` / `jwtAccessTokenDeckey` | 签发 / 校验 access token |
| `jwtRefreshTokenEnckey` / `jwtRefreshTokenDeckey` | 签发 / 校验 refresh token |

可用如下方式生成 Ed25519 密钥对：

```go
package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"fmt"
)

func main() {
	pub, priv, _ := ed25519.GenerateKey(nil)
	fmt.Println("private (seed):", hex.EncodeToString(priv.Seed()))
	fmt.Println("private (full):", hex.EncodeToString(priv))
	fmt.Println("public:         ", hex.EncodeToString(pub))
}
```

**TLS** — `config.example.yaml` 默认启用 HTTPS（`security.tlsEnabled: true`），需要 `cert.pem` / `key.pem`（路径由 `tlsCertFile` / `tlsKeyFile` 指定）。本地开发可提供自签证书：

```bash
openssl req -x509 -newkey rsa:2048 -nodes -keyout key.pem -out cert.pem \
  -days 365 -subj "/CN=localhost" -addext "subjectAltName=IP:127.0.0.1"
```

或将 `security.tlsEnabled` 设为 `false` 以使用明文 HTTP。

> **测试配置档** — 若工作目录或可执行文件旁存在 `config.test.yaml`，其优先于 `config.yaml` 生效，用于本地开发。

### 4. 运行

```bash
go mod tidy
go run ./cmd/main.go
```

默认监听 `127.0.0.1:4703`（`tlsEnabled` 为 true 时提供 HTTPS，否则提供 HTTP）。SQLite 数据库文件在首次启动时自动创建并迁移。

### 5. 测试

```bash
# 单元与仓储层测试
go test ./...

# 针对涉及存储与并发的包运行竞态检测
go test -race ./internal/dbware ./internal/service
```

测试使用独立的内存 SQLite（`mode=memory&cache=shared`）；通知测试覆盖发布/可见性生命周期、DTO 字段与 JSON 契约及 nid 分配，课表测试覆盖全量替换与“删除后重建”。

### 6. 辅助脚本

`run`、`setup`、`build` 为面向 Windows / Git Bash 环境编写的脚本：

| 脚本 | 用途 |
| --- | --- |
| `run` | 通过 `go run` 启动服务端 |
| `setup` | 释放 4703 端口、删除 `./data.db` 后启动服务端 |
| `build` | 交叉编译脚本；CGO 限制见脚本内注释及下文说明 |

## SQLite 驱动与 CGO

存储层使用 GORM + `gorm.io/driver/sqlite`，其底层是 **依赖 CGO 的 `mattn/go-sqlite3` 驱动**。这对构建与部署有实际影响，有两种处理方式：

| | 保留 `mattn/go-sqlite3`（CGO，当前方案） | 切换到纯 Go 驱动（如 `glebarez/sqlite` / `modernc.org/sqlite`） |
| --- | --- | --- |
| 构建工具链 | 构建机需要 C 编译器（`gcc`/`clang`） | 无需 C 编译器，`CGO_ENABLED=0` 可直接工作 |
| 交叉编译 | 需要目标 OS/架构对应的 CGO 工具链（在目标平台/容器内构建，或使用交叉编译工具链） | 直接按 `GOOS`/`GOARCH` 交叉编译，产出单个静态二进制 |
| 二进制/运行 | 依赖 C 运行时；`CGO_ENABLED=0` 虽可编译，但链接的是 **stub 驱动**，运行期打开数据库会直接报错 | 纯 Go，无 libc 依赖 |
| 行为 | 成熟、广泛使用、SQLite 功能完整、性能好 | SQLite 引擎/版本不同，二进制更大，性能与 DSN/pragma/错误语义略有差异；需重新验证迁移、pragma 与 GORM 错误转换 |
| 代码改动 | 无（当前方案） | 需替换 dialector 导入，并重跑完整测试与预发验证 |

当前仓库使用 CGO 驱动。因此 `build` 中 `CGO_ENABLED=0` 的 Linux/Darwin 目标仅可用于编译检查——**不要发布这些产物**。上线需为目标平台启用 CGO 构建（例如在带 `gcc` 的 Linux 容器内构建），或在交叉编译前切换到纯 Go 驱动。

服务启动时针对并发 API 流量配置 SQLite：`journal_mode=WAL`、`busy_timeout=5000`、`foreign_keys=ON`、`synchronous=NORMAL`、`_txlock=immediate`。写入与事务使用独立的**单连接写句柄**（SQLite 只有一个写者，在 Go 层串行化可避免锁竞争空转），只读查询走独立的 **16 连接读连接池**，SELECT 在 WAL 下可并发执行。

## 配置参考

| 段 | 字段 | 默认值 | 必填 | 说明 |
| --- | --- | --- | --- | --- |
| `main` | `isDebugMode` | `true` | 否 | 调试日志与行为 |
| `http` | `port` | `4703` | 否 | 监听端口 |
| `http` | `address` | `127.0.0.1` | 否 | 绑定地址 |
| `http` | `trustProxyHeaders` | `false` | 否 | 使用 `X-Forwarded-For` 解析客户端 IP（仅限可信反代之后）；默认使用 TCP 对端地址 |
| `http.rateLimit` | `enabled` | `true` | 否 | 是否启用限流 |
| `http.rateLimit` | `rate` | `2` | 否 | 每秒补充令牌数 |
| `http.rateLimit` | `burst` | `7` | 否 | 桶容量 |
| `http.rateLimit` | `expiresIn` | `3m` | 否 | 条目过期时间 |
| `database` | `isDebugMode` | `false` | 否 | 详细 GORM 日志 |
| `database` | `DSN` | `./data.db` | **是** | SQLite 文件路径 |
| `log` | `isColored` | `false` | 否 | 彩色日志输出 |
| `security` | `*Enckey` / `*Deckey` | — | **是** | 十六进制 Ed25519 密钥对（见上文） |
| `security` | `jwtAccessTokenExpireTime` | `15m` | **是** | access token 有效期 |
| `security` | `jwtRefreshTokenExpireTime` | `168h` | **是** | refresh token 有效期 |
| `security` | `jwtRevokedTokensRetainTime` | `72h` | **是** | 已吊销令牌记录保留时间 |
| `security` | `tlsEnabled` | `false`（`config.example.yaml` 中为 `true`） | 否 | 是否提供 HTTPS |
| `security` | `tlsCertFile` | `cert.pem` | 启用 TLS 时必填 | 证书文件路径 |
| `security` | `tlsKeyFile` | `key.pem` | 启用 TLS 时必填 | 私钥文件路径 |

支持的时间单位：`h`、`m`、`s`、`ms`、`us`、`ns`。

## API

所有路由前缀 `/api/v1`，请求与响应体均为 JSON（`Content-Type: application/json`）。完整规范（含字段约束与错误语义）见 [docs/api.v1.md](../docs/api.v1.md)。

### 认证模型

- 公开端点（`register`、`login`、`refresh-access-token`）无需认证。
- 其余所有端点需要请求头 `Authorization: Bearer <access_token>`。
- `/api/v1/user/{username}/...` 下的自我访问路由执行属主校验：`{username}` 路径段必须与 JWT claims 中的认证身份完全一致，否则返回 `403`。实际生效的 `uid` 始终取自 JWT claims，绝不从请求体接收。
- `/api/v1/public/user/{username}/...` 与 `/api/v1/public/notif/get/...` 构成已认证的公共域：任何已认证用户均可读取，不做属主校验；相应响应在适用处做脱敏处理。
- `/api/v1/admin` 下的路由要求 `admin` 角色。

### 端点

| 方法 | 路径 | 访问级别 | 说明 |
| --- | --- | --- | --- |
| `POST` | `/api/v1/register` | 公开 | 注册新账号；需要有效注册码 |
| `POST` | `/api/v1/login` | 公开 | 以凭据换取令牌对 |
| `POST` | `/api/v1/refresh-access-token` | 公开 | 以 refresh token 换发全新令牌对（轮换） |
| `POST` | `/api/v1/user/signout` | 已认证 | 吊销当前会话的 refresh token；幂等 |
| `GET` | `/api/v1/user/{username}/info` | 已认证（本人） | 当前认证用户的完整资料 |
| `GET` | `/api/v1/user/{username}/calendar` | 已认证（本人） | 用户课表（含全部条目） |
| `PUT` | `/api/v1/user/{username}/calendar` | 已认证（本人） | 全量替换；首次创建、删除后可重建；幂等 |
| `DELETE` | `/api/v1/user/{username}/calendar` | 已认证（本人） | 删除课表及全部条目；幂等 |
| `GET` | `/api/v1/public/user/{username}/info` | 已认证 | 任意用户的脱敏资料 |
| `GET` | `/api/v1/public/user/{username}/calendar` | 已认证 | 任意用户的课表（剥离 `roaming` 字段） |
| `GET` | `/api/v1/ping` | 已认证 | 心跳（`server ok version <Version>`），任意角色 |
| `GET` | `/api/v1/public/health/db` | 已认证 | 数据库连通性检查 |
| `GET` | `/api/v1/public/notif/get/single` | 已认证 | 按 `nid` 获取单条已发布通知（JSON body） |
| `GET` | `/api/v1/public/notif/get/batch` | 已认证 | 按闭区间 `[nid_begin, nid_end]` 获取已发布通知，升序（JSON body） |
| `GET` | `/api/v1/public/notif/get/update` | 已认证 | 严格大于 `client_latest_nid` 的已发布通知增量（JSON body） |
| `POST` | `/api/v1/admin/notif/create` | `admin` | 创建未发布草稿并返回分配的 `nid` |
| `POST` | `/api/v1/admin/notif/post` | `admin` | 发布通知（`post_by` 记为操作管理员 uid，`post_at` 为发布时间） |
| `POST` | `/api/v1/admin/notif/update` | `admin` | 替换内容字段；保留 `post_by` / `post_at` |
| `DELETE` | `/api/v1/admin/notif/delete` | `admin` | 软删除通知（JSON body）；其 `nid` 不再复用 |
| `POST` | `/api/v1/admin/notif/withdraw` | `admin` | 取消发布（清除发布戳） |
| `POST` | `/api/v1/admin/sudo` | `admin` | 管理端占位操作（空 200） |

### 通知语义（摘要）

1. `create` 创建未发布草稿（`post_by = post_at = 0`），返回 `{"message":"ok","nid":N}`；草稿对客户端不可读。
2. `post` 写入 `post_by`（管理员 uid）与 `post_at`（unix 秒）；发布后所有已认证用户可见。
3. `update` 替换 `md_title`、`md_content`、`title_preview` 与 `levels`；发布戳与时间戳保持不变，因此已发布通知更新后仍保持发布状态。
4. `withdraw` 清除发布戳并对客户端隐藏；记录仍保留在库中，之后可用同一 `nid` 再次发布。已同步过该通知的客户端不会收到撤回通知。
5. `delete` 为软删除；`nid` 永不复用，读取返回 `404`（或从区间结果中省略）。

### 错误响应

所有错误响应统一为 `{"message": string}`。业务错误携带可读描述；非业务失败回退为通用文本 `internal server error`（中间件拒绝的 `401`/`403` 也包括在内，此时请以 HTTP 状态码为准）。限流超限返回 `429`；请求体超过 1 MiB 返回 `413`。

### 示例

注册（`POST /api/v1/register`）：

```json
{
  "registerway": "legacy",
  "username": "alice",
  "nickname": "Alice",
  "password": "secret123",
  "registercode": "<payload_hex>.<sig_hex>"
}
```

登录（`POST /api/v1/login`）：

```json
{
  "loginway": "legacy",
  "username": "alice",
  "password": "secret123"
}
```

`200 OK`：

```json
{
  "access_token": "<jwt>",
  "refresh_token": "<jwt>"
}
```

通知读取（`GET /api/v1/public/notif/get/single`，JSON body）：

```json
{ "nid": 1 }
```

`200 OK`：

```json
{
  "payload": {
    "md_title": "维护通知",
    "md_content": "周日 02:00-04:00 进行服务维护",
    "nid": 1,
    "title_preview": "维护通知",
    "post_by": 1527277,
    "post_at": 1797652122,
    "levels": { "Emergence": "B", "Importance": 5, "Postfix": "" }
  },
  "message": "ok"
}
```

通知创建（`POST /api/v1/admin/notif/create`）：

```json
{
  "Md": { "md_title": "维护通知", "md_content": "周日 02:00-04:00 进行服务维护" },
  "TitlePreview": "维护通知",
  "Levels": { "Emergence": "B", "Importance": 5, "Postfix": "" }
}
```

`200 OK`：

```json
{ "message": "ok", "nid": 1 }
```

> 管理端 `create` / `update` 请求结构未加 JSON 标签：外层键按 Go 字段名（`Md`、`TitlePreview`、`Levels`、`Nid`）大小写不敏感匹配，而内层 `Md` 对象使用其自身的 JSON 标签 `md_title` / `md_content`。

## 项目结构

```
cmd/                     入口与服务装配
config.example.yaml      配置模板
docs/                    API 规范（api.v1.md）
internal/
  abstract/interface/    提供者契约（crypto、db、repo、service）
  api/v1/                请求 / 响应 DTO（用户、公共用户与通知）
  config/                配置结构与加载器（confx）
  consts/                角色、注册/登录方式、域、级别、日志表达式
  crypto/                Ed25519、JWT 与注册码提供者
  dbware/                GORM 连接与仓储实现
  errs/                  集中式错误系统
  handler/               HTTP 处理层（薄层）
  middleware/            injector、限流、JWT 认证、角色控制、域标记
  model/                 GORM 模型与共享 DTO（NotificationDTO 转换位于 model/markdown.go）
  router/                Echo 路由装配
  service/               业务逻辑
  utils/                 hash、hex、logger、rand、trace
etc/                     内部笔记
i18n/                    多语言 README
```

分层：`router` → `handler` → `service` → `dbware` → `model`，`middleware`、`crypto`、`errs`、`utils` 为横切包。单元测试与被测包放在同一目录（`*_test.go`）。

## 许可证

本项目采用 **Server Side Public License v1（SSPL-1.0）** 许可证，完整文本见 [LICENSE](../LICENSE)。

## 更新日志

- **未发布（dev）** — 新增 `GET /api/v1/ping` 认证心跳端点（返回 `consts.Version`）；通知 API 边界加固：引入专用 `NotificationDTO`（`md_title` / `md_content` 顶层内联、数字 `nid`、不暴露 GORM 内部字段）；`POST /api/v1/admin/notif/create` 现在返回分配的 `nid`；`update` 保留 `post_by`/`post_at`；修复课表删除后重建（创建前清理残留软删除课表）；限流客户端 IP 加固（默认仅 TCP 对端，可选可信反代 XFF）与安全响应头；SQLite 启用 WAL/busy_timeout 等 pragma，采用单写连接 + 多连接读池（令牌清理合并为单条 DELETE 并放入同一事务）；回归与竞态测试
- **v0.8.3** — 新增通知创建端点；读取仅返回已发布通知（草稿/撤回以 404 隐藏或从区间省略，增量上界为最新已发布 nid）；采用 SSPL-1.0 许可证
- **v0.8.2** — 恢复通知子系统并补测试；修正 HTTP 状态码；文档
- **v0.8.1** — 通知子系统重构
- **v0.8.0** — 支持 HTTPS/TLS；README 更新
- **v0.7.2** — 课表模型与 PUT 逻辑修复
- **v0.7.1** — 维护；通知端点暂时从路由撤下
- **v0.7.0** — 通知与事件子系统（初始）；严重级别；API 与路由重构；公共只读域
- **v0.6.3** — 自动创建 `calendar_items`；AutoMigrate 子表修复
- **v0.6.2** — 数据库健康检查服务；请求体上限；令牌清理与错误码修复
- **v0.6.1** — API 文档；目录结构调整；配置字段迁移
- **v0.6.0** — 路由重组；课表 CRUD
- **v0.5.6** — refresh-access-token 端点（轮换、多设备支持）；单设备登出；session 占位字段；独立 API 文档
- **v0.5.5** — 注册码占用修复；UID 生成；错误消息重构；默认限流值；启动脚本
- **v0.5.4** — 随机 `UserID` 标识；原子注册码占用；杂项调整
- **v0.5.3** — 注册码逻辑修复
- **v0.5.2** — 配置依赖注入热修复
- **v0.5.0** — 异常系统；追踪系统
- **v0.4.1** — 认证中间件与 `echo-jwt`
- **v0.4.0** — 迁移到 Echo v5；错误处理重构
- **v0.3.x** — 登录流程
- **v0.1.0** — 初始结构
