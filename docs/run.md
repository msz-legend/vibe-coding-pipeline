# Task Service 运行手册（仅后端）

Task Service 支持普通 task 与 cron 循环 task、多参与人各自配置提醒、未完成/已完成双列表，以及三类通知（完成/删除/提醒）的推送接口。实现基于 Go 标准库 `net/http` + SQLite（`modernc.org/sqlite`），无 Web 框架、无外部 MQ 进程。需求与验收标准见 `spec.md`。

## 1. 构建（使用本机 Go）

需要 Go 1.26+（`go.mod` 声明 `go 1.26.0`；`modernc.org/sqlite v1.64.0` 要求 Go ≥1.26，本机为 1.27）。在项目根目录执行：

```bash
go version                  # 确认本机 Go 可用
go build ./cmd/taskservice  # 生成二进制：Linux/macOS 为 taskservice，Windows 为 taskservice.exe
```

不需要下载第三方运行时：依赖（cron 解析与纯 Go SQLite 驱动）由 `go.mod` / `go.sum` 锁定。

## 2. 启动与配置

### 2.1 环境变量

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `ADDR` | `:18080` | HTTP 监听地址。`:18080` 表示所有网卡的 18080 端口；也可设为 `127.0.0.1:18080` |
| `DB_PATH` | `./tasks.db` | SQLite 数据库文件路径，相对服务进程的当前工作目录；启动时自动建表 |
| `TICK_INTERVAL_MS` | `10000` | 后台提醒 poller 的周期（毫秒）。只有大于 0 的整数才生效，未设置/非法/≤0 均回落到 10000（10 秒） |

### 2.2 启动

```bash
# Linux / macOS（全默认）
./taskservice

# Linux / macOS（显式配置）
ADDR=:18080 DB_PATH=./tasks.db TICK_INTERVAL_MS=10000 ./taskservice

# Windows PowerShell
$env:ADDR = ":18080"
$env:DB_PATH = "./tasks.db"
$env:TICK_INTERVAL_MS = "10000"
.\taskservice.exe
```

也可不预先构建，直接运行：`go run ./cmd/taskservice`（环境变量设置方式同上）。

启动成功后日志形如：`task-service listening on :18080 (db=./tasks.db)`。按 `Ctrl+C` / `SIGTERM` 可优雅关闭。

> 提示：Windows PowerShell 中 `curl` 可能是 `Invoke-WebRequest` 的别名；下面的 curl 示例在 PowerShell 里请把 `curl` 换成 `curl.exe`。

## 3. API 端点清单

所有请求/响应均为 JSON（`Content-Type: application/json; charset=utf-8`）。时间字段一律 UTC、RFC3339 格式（如 `2026-12-12T10:00:00Z`）。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/api/health` | 健康检查，返回 `{"status":"ok"}` |
| POST | `/api/tasks` | 创建 task（普通或循环），需 `X-User-Id` |
| PUT | `/api/tasks/{id}` | 编辑 task（仅创建人），需 `X-User-Id` |
| DELETE | `/api/tasks/{id}` | 删除 task（仅创建人），需 `X-User-Id`，成功 204 |
| POST | `/api/tasks/{id}/completion` | 完成 task（任一参与人），需 `X-User-Id` |
| GET | `/api/users/{userId}/tasks?status=pending&limit=&offset=` | 我参与的未完成 task 列表（无需身份头） |
| GET | `/api/users/{userId}/tasks?status=completed&limit=&offset=` | 我参与已完成记录列表（无需身份头） |
| GET | `/api/dev/notifications` | 查看内存队列中的全部通知（开发用） |
| POST | `/api/dev/reminders/tick` | 手动触发一次提醒扫描（开发/测试用，可注入 `now`） |

关键规则：

- 写操作（创建/编辑/删除/完成）必须带 `X-User-Id` 请求头；读列表不需要，路径中的 `userId` 与身份无关。
- 创建人自动成为参与人（去重并置于首位）；`participants` 省略时只有创建人；显式传空数组 `[]` 会报 400。
- 每个参与人的 `reminders` 是“提前多少分钟”的整数数组，取值 `[0, 20160]`（14 天）；没有 `endTime` 的 task 不允许配提醒。
- 循环 task 用标准 5 段 cron（分 时 日 月 周，UTC，支持 `MON-FRI`）。完成后保持未完成状态、推进下一期 `endTime`，每完成一次在已完成列表追加一条。
- 普通 task 完成后移出未完成列表；任何参与人完成即整体完成。
- `limit` 默认 50、上限 200；`offset` 默认 0。列表返回 `items`、`total`、`limit`、`offset`。

错误响应统一为 `{"code":"E400_VALIDATION","message":"..."}`：`400 E400_VALIDATION`（校验失败）、`403 E403_FORBIDDEN`（非创建人改删/非参与人完成）、`404 E404_NOT_FOUND`（task 不存在）、`409 E409_CONFLICT`（普通 task 重复完成）。

## 4. 可复制的 curl 示例

先设置地址与变量（以下示例假设 shell，PowerShell 见上文提示）：

```bash
BASE=http://127.0.0.1:18080
```

### 4.1 健康检查

```bash
curl -sS "$BASE/api/health"
# {"status":"ok"}
```

### 4.2 创建普通 task（含 2 名参与人，bob 配 10 分钟提醒）

创建人 alice 会自动加入参与人，所以最终参与人为 alice、bob、carol。

```bash
curl -sS -X POST "$BASE/api/tasks" \
  -H "Content-Type: application/json" \
  -H "X-User-Id: alice" \
  -d '{"title":"review docs","endTime":"2026-12-12T12:00:00Z","participants":[{"userId":"bob","reminders":[10]},{"userId":"carol"}]}'
# 201，返回 id、creatorId、participants（alice 在首位）、endTime、status=ACTIVE
```

> `endTime` 必须是未来时刻；把示例时间改成你本机当前时间之后。

无结束时间的普通 task（不能配提醒）：

```bash
curl -sS -X POST "$BASE/api/tasks" \
  -H "Content-Type: application/json" \
  -H "X-User-Id: alice" \
  -d '{"title":"no deadline"}'
```

### 4.3 创建循环 task（cron）

```bash
curl -sS -X POST "$BASE/api/tasks" \
  -H "Content-Type: application/json" \
  -H "X-User-Id: alice" \
  -d '{"title":"weekday standup","cron":"0 9 * * MON-FRI","participants":[{"userId":"bob"}]}'
# 201，cron 原样返回，endTime 为按 cron 计算出的首期结束时间（UTC）
```

### 4.4 编辑 task（仅创建人）

`PUT` 的 body 会整体替换 title / cron / endTime / participants。

```bash
curl -sS -X PUT "$BASE/api/tasks/1" \
  -H "Content-Type: application/json" \
  -H "X-User-Id: alice" \
  -d '{"title":"review docs v2","endTime":"2026-12-12T13:00:00Z","participants":[{"userId":"bob","reminders":[30]}]}'
# 200；非创建人调用返回 403 E403_FORBIDDEN
```

### 4.5 完成 task（任一参与人）

```bash
curl -sS -X POST "$BASE/api/tasks/1/completion" \
  -H "Content-Type: application/json" \
  -H "X-User-Id: bob" \
  -d '{}'
# 200，返回完成记录；循环 task 额外返回 nextEndTime
```

### 4.6 删除 task（仅创建人）

```bash
curl -sS -i -X DELETE "$BASE/api/tasks/1" -H "X-User-Id: alice"
# 204 No Content；非创建人调用返回 403
```

### 4.7 pending / completed 列表

```bash
# 未完成：有 endTime 的按 endTime 升序在前，无 endTime 的在后；循环 task 恒 1 条
curl -sS "$BASE/api/users/alice/tasks?status=pending&limit=50&offset=0"

# 已完成：按完成时间升序，循环 task 每完成一次一条
curl -sS "$BASE/api/users/bob/tasks?status=completed&limit=50&offset=0"
```

### 4.8 查看通知

```bash
curl -sS "$BASE/api/dev/notifications"
# {"items":[{"type":"TASK_COMPLETED","toUserId":"alice","text":"bob 完成了 task review docs","taskId":"1","sentAt":"..."}]}
```

三类通知文案（逐字，`「」` 只是需求里的引号，不是文本的一部分）：

- 完成：`bob 完成了 task <title>`，发给创建人（哪怕完成者本人就是创建人）。
- 删除：`task <title> 已删除`，发给每个参与人，排除操作人本人。
- 提醒：`task <title> 即将结束`，在 `now >= endTime - N 分钟` 时按参与人各自配置触发，同一 `(taskId, userId, 当期 endTime, N)` 只发一次。

### 4.9 手动触发提醒 tick

不传 `now` 时以服务端当前 UTC 时间扫描；传入 `now` 可做确定性测试。

```bash
curl -sS -X POST "$BASE/api/dev/reminders/tick" \
  -H "Content-Type: application/json" \
  -d '{}'
# {"status":"ok"}

curl -sS -X POST "$BASE/api/dev/reminders/tick" \
  -H "Content-Type: application/json" \
  -d '{"now":"2026-12-12T11:50:01Z"}'
# {"status":"ok"}
```

## 5. 端到端冒烟脚本

先启动服务，再运行（Node 18+ 内置 fetch 即可，无需安装依赖；Node 25 可用）：

```bash
node scripts/smoke.mjs
BASE_URL=http://127.0.0.1:18080 node scripts/smoke.mjs
```

脚本依次验证健康检查、创建普通 task 与自动参与人、pending 排序与条数、bob 完成、完成通知文案与接收人、completed 记录、删除通知排除操作人、cron task 首期 `endTime` 与完成后仍留在 pending、手动 tick 触发提醒；任一断言失败会打印明确错误并以非零退出码结束，全部通过打印 `PASS` 汇总。

容量压测脚本（零依赖，默认 16 worker / 30 秒，目标 350 次写/秒）：

```bash
BASE_URL=http://127.0.0.1:18080 WORKERS=16 DURATION_MS=30000 node scripts/loadtest.mjs
```

实测数据与单进程 SQLite 的容量结论见 `docs/capacity.md`。

## 6. 已知限制

- **通知只入内存队列，不真实发送**：`NotificationPublisher` 目前是内存实现，仅供 `GET /api/dev/notifications` 查询；没有真实 MQ/SMS/邮件发送，进程重启后通知记录即丢失。schema 中的 `notifications` 表并未被运行时使用。
- **单进程**：SQLite 只开一个连接（已启用 WAL + `synchronous=NORMAL`；容量验证见 `docs/capacity.md`），提醒 poller 在进程内 goroutine 定时运行；不支持多实例部署、分布式调度或跨实例共享通知队列。
- **无鉴权，仅靠 `X-User-Id` 头**：身份完全由调用方自报，任何人都能冒充任意用户；写操作只检查该头是否存在，列表读取连头都不需要。请勿直接暴露到公网。开发端点 `/api/dev/*` 同样没有鉴权。
- **时间语义**：全部按 UTC 处理；`endTime` 必须是未来时刻；提醒最早提前 14 天（20160 分钟）；无 `endTime` 的 task 永不触发提醒。
- **cron 语义**：标准 5 段、UTC 计算；编辑不会立即重算当期 `endTime`（只有改动 `endTime` 或完成循环 task 才会推进）。
