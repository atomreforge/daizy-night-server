# Daizy Night API v1

## 概览

- Base URL：`http://127.0.0.1:4703`；当 `config.yaml` 的 `security.tlsEnabled: true` 时为 `https://127.0.0.1:4703`。地址与端口由 `http.address` / `http.port` 决定
- 所有路由前缀 `/api/v1`，请求与响应体均为 JSON（`Content-Type: application/json`）
- 认证方式：`Authorization: Bearer <access_token>`，JWT 签名算法 EdDSA（ed25519）
- Token 有效期默认：access token `15m`，refresh token `168h`（`security` 段可调）
- **通知读取端点使用 GET + JSON 请求体传参**（`/api/v1/public/notif/get/*`），客户端必须携带 `Content-Type: application/json` 与对应 JSON 请求体

## 通用行为

### 错误响应

所有错误响应统一为 `{"message": string}`：

| 场景 | 状态码 | message |
|---|---|---|
| 业务错误（校验失败、凭据错误、注册码无效、token 过期/验签失败等） | 400/401/404 | 可读描述，如 `failure in user login; details::...` |
| 非业务失败（参数解析失败、DB 错误、中间件拒绝等） | 视错误而定 | 固定回退为 `internal server error` |
| 未捕获的未知错误 | 500 | `internal server error` |

> 注意：`401`（缺少/无效/过期 token）、`403`（属主校验失败、非 admin 访问管理端点）由中间件返回，状态码可靠，但响应 message 为回退文本 `internal server error`，客户端应以 HTTP 状态码为准。

### 限流

按客户端 IP 全局限流，超限返回 `429` `{"message": "too many requests"}`。
默认：速率 `2 req/s`，突发 `7`，窗口 `3m`（`http.rateLimit` 可配置，`enabled: false` 可关闭）。

客户端 IP 默认取 TCP 对端地址，忽略 `X-Forwarded-For` / `X-Real-IP`（防止伪造请求头绕过限流）；仅当部署在可信反向代理之后时才将 `http.trustProxyHeaders` 设为 `true`，此时按 `X-Forwarded-For` 中最近的可信跳之外的地址识别客户端。

### 安全响应头

所有响应均携带：`X-Content-Type-Options: nosniff`、`X-Frame-Options: DENY`、`Referrer-Policy: no-referrer`、`Cache-Control: no-store`（认证与业务响应不应被缓存）。

### 请求体上限

所有端点的请求体上限为 1 MiB（同时依据 `Content-Length` 与实际读取长度判定）；超限返回 `413`，message 为固定回退文本 `internal server error`。

### 用户资源路由与属主校验

用户级端点（`info`、`calendar`）统一采用 `/api/v1/user/{username}/...` 路径形态：

- `{username}` 路径段仅用于**属主校验**：必须与 access token claims 中的 `username` 完全一致，否则返回 `403`
- 数据定位所用的 `uid` 永远取自 JWT claims；请求体不携带（也不接受）任何用户标识字段
- 通用错误码：`401` access token 缺失、无效或过期；`403` 属主校验失败
- 公共域例外：已认证后可读取**任意** `{username}` 的数据，不做属主校验；公共写操作已废弃
  - `GET /api/v1/public/user/{username}/calendar`：课表（剥离 `roaming` 描述字段）
  - `GET /api/v1/public/user/{username}/info`：**脱敏**资料（不含 `email`、`github_id`、`github_login`）
  - `GET /api/v1/public/notif/get/*`：通知读取（见下文）

### 通知通用约定

- **`nid` 分配**：由服务端在创建时分配，严格正整数且单调递增（`1, 2, 3, ...`）。分配值为全表（含软删除行）`MAX(nid) + 1`，因此永不为零、删除后不回收复用；请求体中的 `Nid`/`nid` 只用于定位已有通知，创建时忽略客户端提供的 nid。
- **发布状态**：`post_by` / `post_at` 均为 0 表示未发布（草稿）；管理员执行 `post` 后写入发布管理员 uid 与 unix 秒时间戳。`withdraw` 会把两个字段清零（回到未发布状态），通知本体保留，之后可用同一 `nid` 再次 `post`。
- **读取可见性**：读取端点**只返回已发布通知**。未发布草稿、已撤回通知与已删除通知对客户端不可见：批量与增量结果直接省略它们（可能因此出现 nid 空洞），单条读取返回 `404`。
- **读取响应外壳**：统一为 `{"payload": ..., "message": "ok"}`；`payload` 为通知对象（单条）或通知对象数组（批量/增量）。
- **通知对象（API 边界 DTO）** 字段：

| 字段 | 类型 | 说明 |
|---|---|---|
| `md_title` | string | Markdown 标题（由服务端 `model.Markdown` 内联到顶层） |
| `md_content` | string | Markdown 内容 |
| `nid` | uint | 服务端分配的通知编号 |
| `title_preview` | string | 列表预览标题 |
| `post_by` | uint | 发布管理员 uid（未发布为 0） |
| `post_at` | uint | 发布时间戳（unix 秒；未发布为 0） |
| `levels` | object | 通知级别：`Emergence`（string，`A`–`D`）、`Importance`（int，`0`–`9`）、`Postfix`（string，可为空） |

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

> 响应中不会出现 GORM 内部字段（`ID`、`CreatedAt`、`UpdatedAt`、`DeletedAt` 等）。

## 端点

### POST /api/v1/register

注册新用户。公开端点，无需认证。

请求体：

| 字段 | 类型 | 约束 |
|---|---|---|
| `registerway` | string | `legacy`（唯一支持，`oauth-github` 未实现） |
| `username` | string | 1-15 字符，仅允许 `a-zA-Z0-9` |
| `nickname` | string | 1-15 字符 |
| `password` | string | 6-128 字符 |
| `registercode` | string | 注册码原文，格式 `<hex载荷>.<hex签名>`；签名段恒为 128 个十六进制字符（Ed25519），载荷段非空且 ≤ 2048 个十六进制字符 |

```json
{
  "registerway": "legacy",
  "username": "alice",
  "nickname": "Alice",
  "password": "secret123",
  "registercode": "ab12....cd.ef34....89"
}
```

响应：

- `200` `{"message": "ok"}`
- `400` 参数校验失败、注册码无效/过期、用户名已被占用，或注册码已被使用（`failure in ...`）

### POST /api/v1/login

登录并签发 token 对。公开端点。

请求体：

| 字段 | 类型 | 说明 |
|---|---|---|
| `loginway` | string | `legacy`（唯一支持，`oauth-github` 返回 400） |
| `username` | string | 用户名 |
| `password` | string | 密码 |
| `entrycode` | string | 预留字段，legacy 方式不使用 |

```json
{
  "loginway": "legacy",
  "username": "alice",
  "password": "secret123"
}
```

响应：

- `200`

```json
{
  "access_token": "eyJ...",
  "refresh_token": "eyJ..."
}
```

- `400` 用户名或密码错误（`failure in user login; details::...`），或参数校验失败

### POST /api/v1/refresh-access-token

使用 refresh token 换发全新 token 对。公开端点，无需认证头。

请求体：

| 字段 | 类型 | 说明 |
|---|---|---|
| `refresh_token` | string | 登录或上次刷新获得的 refresh token |

```json
{
  "refresh_token": "eyJ..."
}
```

响应：

- `200`，返回全新 token 对

```json
{
  "access_token": "eyJ...",
  "refresh_token": "eyJ..."
}
```

- `401` refresh token 无效：过期、伪造/验签失败、格式非法、未在库中找到，或已被吊销（含已使用 token 的重放）。统一业务错误格式 `failure in user login; details::...`：过期为 `token expired`，伪造/格式非法为 `invalid token`，未在库中找到/已吊销为 `incorrect user login params`
- `400` 请求体不是合法 JSON，或 `refresh_token` 字段缺失
- `500` 未预期的服务端错误（正常分支不应出现）

轮换语义：

- 每次成功刷新都会吊销被使用的这一枚 refresh token，并签发全新 token 对；客户端必须整体覆盖保存，旧 refresh token 立即失效
- 吊销精确到单枚 token：多设备各自持有独立的 refresh token，一台设备刷新不影响其他设备的登录态

### POST /api/v1/user/signout

退出登录：吊销当前会话的 refresh token。需要认证。

语义约定：

- `session` 字段为未来会话标识符预留：`session` 未指明时，后端默认吊销"本会话"；当前尚无会话标识符，"本会话"由请求体中的 `refresh_token` 指称，因此该字段必填
- 幂等：token 未知、无效（含伪造/过期）或已被吊销时同样返回 `200`，重复退出不会失败
- 吊销后该 refresh token 立即无法再刷新（重放刷新得到 `401`）；已签发的 access token 存活至其自身过期（≤15m），期间无法吊销（无黑名单机制）
- 单设备退出：不影响该用户其他设备的登录态

请求头：`Authorization: Bearer <access_token>`

请求体：

| 字段 | 类型 | 说明 |
|---|---|---|
| `refresh_token` | string | 当前会话的 refresh token（"本会话"的指称，必填） |
| `session` | string[] | 预留字段，当前必须省略或为空数组；非空返回 400 |

```json
{
  "refresh_token": "eyJ...",
  "session": []
}
```

响应：

- `200` `{"message": "ok"}`（含幂等重入）
- `400` 请求体不是合法 JSON、`refresh_token` 缺失，或 `session` 非空（按会话退出暂未支持）
- `401` access token 缺失、无效或过期

注意 access token 在 15min 过期后，无法通过鉴权，此时应当自行用 refresh token 取得新的 access token 并重试。

### GET /api/v1/user/{username}/info

获取当前认证用户的信息。需要认证。路径中的 `{username}` 必须与认证身份（JWT claims）一致，否则 `403`。

请求头：`Authorization: Bearer <access_token>`

响应：

- `200`

```json
{
  "uid": 1527277,
  "username": "alice",
  "nickname": "Alice",
  "email": "",
  "register_time": "2026-08-31T12:00:00.000000Z",
  "role": "user",
  "github_id": null,
  "github_login": null
}
```

- `401` access token 缺失、无效或过期
- `403` 路径中的用户名与认证身份不一致
- `404` token 有效但用户记录不存在

### GET /api/v1/user/{username}/calendar

获取当前认证用户的课表（含全部课程条目，按 `weekday`、`start_min` 升序）。需要认证，属主校验同上。

请求头：`Authorization: Bearer <access_token>`

响应：

- `200`

```json
{
  "roaming": { "description": "", "annotation": "" },
  "uid": 1527277,
  "calendar_id": 7362514,
  "records": [
    { "roaming": { "description": "", "annotation": "" }, "calendar_id": 7362514, "weekday": 1, "start_min": 480, "end_min": 570, "title": "数学" }
  ]
}
```

`records` 按 `weekday`、`start_min` 升序返回；课表存在但无课程条目时返回 `[]`（不会是 `null`）。`roaming`（`description` / `annotation`）为预留的描述性字段，当前恒为空字符串。

- `401` access token 缺失、无效或过期
- `403` 路径中的用户名与认证身份不一致
- `404` 尚未创建课表

### PUT /api/v1/user/{username}/calendar

全量替换当前用户的课表；首次调用即创建，语义幂等。**DELETE 之后再次 PUT 会重新创建课表**（获得新的 `calendar_id`，旧的已删除数据会被清理）。需要认证，属主校验同上。`uid` 永不出现在请求体中，始终取自 JWT claims。

请求体（`records` 可为空数组，表示清空课表；上限 200 条；`roaming` 为可选预留字段）：

```json
{
  "roaming": { "description": "", "annotation": "" },
  "records": [
    { "roaming": { "description": "", "annotation": "" }, "weekday": 1, "start_min": 480, "end_min": 570, "title": "数学" }
  ]
}
```

| 字段 | 约束 |
| --- | --- |
| `records[].weekday` | 整数 `0`–`6`（`0` = 周日） |
| `records[].start_min` | 整数 `≥ 0`，距当天 00:00 的分钟数 |
| `records[].end_min` | 整数，满足 `start_min < end_min ≤ 1440` |
| `records[].title` | 非空，1–255 字符 |

> 注：`start_min` / `end_min` 在服务端为无符号整数，请求中出现负数字面量时会在 JSON 解析阶段直接拒绝（`400`，message 为固定回退文本 `internal server error`，而非业务错误文案）。

响应：

- `200` `{"message": "ok"}`
- `400` 参数校验失败
- `401` / `403` 同上

### DELETE /api/v1/user/{username}/calendar

删除当前用户的课表（连同全部课程条目）。需要认证，属主校验同上。幂等：课表不存在同样返回 `200`。删除采用软删除；之后再次调用 PUT 会清理残留软删除数据并重新创建课表（新的 `calendar_id`）。

响应：

- `200` `{"message": "ok"}`
- `401` / `403` 同上

### GET /api/v1/public/user/{username}/calendar

公共只读域：任何已认证用户可查看任意用户的课表，不做属主校验。需要认证。

请求头：`Authorization: Bearer <access_token>`

响应：`200`

```json
{
  "uid": 1527277,
  "calendar_id": 7362514,
  "records": [
    { "calendar_id": 7362514, "weekday": 1, "start_min": 480, "end_min": 570, "title": "数学" }
  ]
}
```

`records` 排序规则同自我访问端点（`weekday`、`start_min` 升序）。

- `401` access token 缺失、无效或过期
- `404` 用户不存在，或该用户尚未创建课表

### GET /api/v1/public/user/{username}/info

公共只读端点：任何已认证用户可查看任意用户的资料（**脱敏视图**），不做属主校验。需要认证。

请求头：`Authorization: Bearer <access_token>`

响应：`200`

```json
{
  "uid": 1527277,
  "username": "alice",
  "nickname": "Alice",
  "register_time": "2026-08-31T12:00:00.000000Z",
  "role": "user"
}
```

与自我访问端点（`GET /api/v1/user/{username}/info`）相比，本视图**不含** `email`、`github_id`、`github_login` 等账户私密字段。

- `401` access token 缺失、无效或过期
- `404` 用户不存在

### GET /api/v1/ping

心跳端点：任意已认证用户（`user` / `admin` 均可）可访问，用于客户端探活。

请求头：`Authorization: Bearer <access_token>`

响应：

- `200` `{"message": "server ok version <version>"}`（例如 `server ok version vX.Y.Z`；版本号取自 `internal/consts.Version`，可在构建时通过 `-ldflags "-X github.com/atomreforge/daizy-night-server/internal/consts.Version=vX.Y.Z"` 覆盖）
- `401` access token 缺失、无效或过期

### GET /api/v1/public/health/db

数据库健康检查。需要认证。

请求头：`Authorization: Bearer <access_token>`

响应：

- `200` `{"message": "ok"}`（数据库可正常连接）
- `401` access token 缺失、无效或过期
- `500` `{"message": "error with db."}`（数据库连接失败）

### 通知读取端点（`/api/v1/public/notif/get/*`）

通知读取端点，均需要认证。通用约定（`nid` 分配、发布可见性、DTO 字段与响应外壳）见上文「通知通用约定」。

> 这三个端点均为 **GET + JSON 请求体**：客户端需设置 `Content-Type: application/json` 并在请求体中发送参数，而不是使用查询参数。

#### GET /api/v1/public/notif/get/single

按 `nid` 获取单条**已发布**通知。

请求头：`Authorization: Bearer <access_token>`

请求体：

| 字段 | 类型 | 说明 |
|---|---|---|
| `nid` | uint | 必填正整数；缺失或为 0 返回 `400` |

```json
{ "nid": 1 }
```

响应：

- `200` `{"payload": { ... }, "message": "ok"}`（单条通知对象，字段见「通知通用约定」）
- `400` `nid` 缺失/为 0，或超过当前最新存活 `nid`（无效值）
- `404` `nid` 在存活范围内，但对应通知已被删除、未发布或已撤回（三者对客户端不可区分）
- `401` access token 缺失、无效或过期

> 说明：越界校验基于「最新存活 nid」（包含草稿、不包含软删除行）。若当前最大存活 nid 已被软删除，请求该 nid 会因超过最新存活 nid 而得到 `400` 而非 `404`（当前实现行为）。

#### GET /api/v1/public/notif/get/batch

按闭区间 `[nid_begin, nid_end]` 批量获取**已发布**通知，按 `nid` 升序。仅返回区间内已发布的通知；未发布、已撤回或已删除的 `nid` 不会出现在结果中（结果可能有空洞）。

请求头：`Authorization: Bearer <access_token>`

请求体：`nid_begin`、`nid_end`（uint）。任一为 0、或 `nid_begin >= nid_end` 返回 `400`。

```json
{ "nid_begin": 1, "nid_end": 10 }
```

响应：

- `200` `{"payload": [...], "message": "ok"}`（`payload` 恒为数组，空区间为 `[]`）
- `400` 区间非法
- `401` 同上

#### GET /api/v1/public/notif/get/update

增量同步：返回严格大于 `client_latest_nid` 的**已发布**通知（不含客户端已持有的那条）；上界为服务端最新已发布 `nid`，未发布/已撤回/已删除的通知不会出现（结果可能有 nid 空洞）。

请求头：`Authorization: Bearer <access_token>`

请求体：

| 字段 | 类型 | 说明 |
|---|---|---|
| `client_latest_nid` | uint | 客户端已持有的最新 nid；`0` 表示全量同步 |

```json
{ "client_latest_nid": 3 }
```

响应：

- `200` `{"payload": [...], "message": "ok"}`（增量批次，按 `nid` 升序）
- `400` 客户端已是最新（`{"message": "unnecessary business; details::nid already latest"}`）
- `401` 同上

> 撤回/删除不会通知客户端：已经同步过某条通知的客户端不会收到“该通知已撤回/删除”的推送，其本地 `client_latest_nid` 若已超过服务端最新已发布 nid，会直接得到 `400 already latest`。

### POST /api/v1/admin/sudo

管理端点，占位实现。需要认证，且要求 `admin` 角色。

响应：

- `200` 空响应体
- `401` 认证失败
- `403` 已认证但角色非 `admin`

### 通知管理端点（`/api/v1/admin/notif/*`）

通知管理端点，均需要认证且要求 `admin` 角色。

> 管理员账号为**手动创建/提权**（业务设计）：新注册用户角色恒为 `user`，服务端不提供创建或提权 `admin` 的 API；需由运维在库中直接创建/提权管理员后再访问 `/api/v1/admin/*`。

> 请求体绑定说明：`create` / `update` 的管理端请求结构未加 json 标签，外层键按 Go 字段名（`Md`、`TitlePreview`、`Levels`、`Nid`）大小写不敏感匹配；内层 `Md` 对象对应 `model.Markdown`，键为 `md_title` / `md_content`。`post` / `withdraw` / `delete` 的请求体使用小写 `{"nid": uint}`。

#### POST /api/v1/admin/notif/create

创建一条**未发布**的通知草稿：`nid` 由服务端分配并返回，`post_by`/`post_at` 恒为 0（请求中的发布戳与 nid 会被忽略）；创建后需调用 `post` 才会对客户端可见。

请求体：

```json
{
  "Md": { "md_title": "标题", "md_content": "内容" },
  "TitlePreview": "标题",
  "Levels": { "Emergence": "B", "Importance": 5, "Postfix": "" }
}
```

响应：

- `200` `{"message": "ok", "nid": 1}`（`nid` 为服务端分配的正整数，可直接用于后续 `post` / `update` / `withdraw` / `delete`）
- `401` 认证失败 / `403` 已认证但角色非 `admin`

#### POST /api/v1/admin/notif/post

将一条通知标记为已发布：`post_by` 记录操作管理员的 uid，`post_at` 记录发布时间戳（unix 秒）。发布后该通知对已认证用户可读；对已发布通知重复调用会刷新发布戳。

请求体：`{"nid": uint}`（必填正整数）。

- `200` `{"message": "ok"}`
- `400` `nid` 缺失或为 0
- `404` `nid` 不存在或已被删除
- `401` 认证失败 / `403` 已认证但角色非 `admin`

#### POST /api/v1/admin/notif/update

替换通知的内容字段（`md_title`、`md_content`、`title_preview`、`levels`）；`created_at`、`updated_at`、`post_by`、`post_at` 等服务端字段保持不变（已发布通知更新后仍保持发布状态）。草稿与已发布通知均可更新。

请求体：

```json
{
  "Nid": 1,
  "Md": { "md_title": "新标题", "md_content": "新内容" },
  "TitlePreview": "新标题",
  "Levels": { "Emergence": "A", "Importance": 9, "Postfix": "" }
}
```

- `200` `{"message": "ok"}`
- `400` `nid` 缺失或为 0
- `404` `nid` 不存在或已被删除
- `401` / `403` 同上

#### DELETE /api/v1/admin/notif/delete

软删除通知（其 `nid` 不再复用，读取返回 `404` 或从区间结果中省略）。

请求体（`DELETE` 请求同样需要携带 JSON 请求体与 `Content-Type: application/json`）：`{"nid": uint}`。

- `200` `{"message": "ok"}`（幂等：`nid` 未知同样成功）
- `400` `nid` 缺失或为 0
- `401` / `403` 同上

#### POST /api/v1/admin/notif/withdraw

取消发布：清除 `post_by`/`post_at` 发布戳，通知本体保留；对未发布通知同样成功（幂等）。撤回后该通知对客户端不可见（之后可用同一 `nid` 再次 `post`）；已经同步过该通知的客户端不会收到撤回通知。

请求体：`{"nid": uint}`。

- `200` `{"message": "ok"}`
- `400` `nid` 缺失或为 0
- `404` `nid` 不存在或已被删除
- `401` / `403` 同上

## Token 语义补充

- access token 载荷：`uid`、`username`、`role`、`iat`、`exp`；角色取值 `user` / `admin`
- refresh token 载荷另含随机 `jti`；服务端只存哈希，不存原文
- 已吊销的 token 记录保留 72h，超期由服务端自动清理；自然过期且超过「有效期 + 保留窗口」的记录同样会被自动清理
- 客户端保存的 refresh token 一旦被使用即作废，重放会得到 401，此时应引导用户重新登录
- access token 无黑名单机制：`signout` 之后已签发的 access token 仍存活至其自身过期（≤15m）

## 版本说明（含未发布改动）

- 新增 `GET /api/v1/ping` 认证心跳端点（返回 `server ok version <Version>`）
- 通知响应改为专用 DTO：`md_title` / `md_content` 顶层内联，`nid` 为数字（不再暴露 GORM 内部字段）
- 读取端点仅返回已发布通知；草稿/撤回不可见（单条 404，批量/增量省略）
- `POST /api/v1/admin/notif/create` 新增并返回分配的 `nid`
- 课表 `DELETE` 后可再次 `PUT` 重新创建（新的 `calendar_id`）
- 服务端支持 HTTPS（`security.tlsEnabled`）
- 限流客户端 IP 默认忽略可伪造的转发头（可选 `http.trustProxyHeaders`），并统一输出安全响应头
- SQLite 启动时启用 `journal_mode=WAL`、`busy_timeout=5000`、`foreign_keys=ON`、`synchronous=NORMAL`、`_txlock=immediate`；写入使用单连接写句柄、只读查询使用独立读连接池
