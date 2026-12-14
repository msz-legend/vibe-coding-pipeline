# Task Service — 方案设计（Gate 2 产出）

> 状态：历史 Gate 2 设计方案，不含实现代码。
> 来源：`spec.md`（冻结 v1，D-1~D-15 不可更改）、`decision-log.tsv`（Gate 1 全部 confirmed）。
> 本文件只做设计与切片规划；实现由后续 Gate 按 `tasks.md` 逐刀进行。
> 阶段产出规则：本文为 Gate 2 v0，Build/Verify 只回填证据与阶段标签，不改已冻结结构。**现行方案请以 [docs/technical-solution.md](docs/technical-solution.md) 为准**：本文中的 Go 1.23、`make verify`、`scripts/smoke.ps1|sh`、§2.11“字典序==时间序”等早期假设已被实现/容量验证取代。

---

## 0. 依据与环境证据（Evidence）

| 项 | 结论 | 证据 |
|---|---|---|
| 需求唯一来源 | `spec.md` 冻结 v1；D-1~D-15 为用户确认决策，不可改 | `spec.md:9-27`、`decision-log.tsv:2-5` |
| 工作区现状 | 仅 `spec.md` + `decision-log.tsv`，无任何旧实现 → **全新实现，不复用旧代码** | `glob **/*` 结果 |
| Go 版本 | `go version go1.27.0 windows/amd64`，满足 Go 1.23+；`go.mod` 写 `go 1.23` | 实测 |
| GOPROXY | `https://goproxy.cn,direct` | `go env GOPROXY` |
| `robfig/cron/v3` | 可联网获取，最新 `v3.0.1`（`proxy.golang.org` 返回 200） | 实测 HTTP 200 |
| `modernc.org/sqlite` | 可联网获取，已发布到 `v1.64.0`（`goproxy.cn` 返回 200） | 实测 HTTP 200 |
| D-3 门禁结论 | **采用 `robfig/cron/v3`**，不自研 cron 解析器 | 上两行 + `spec.md:15` 允许 |

---

## 1. 总体设计

### 1.1 分层与包结构

```
vibe-coding-test/
├── cmd/taskservice/main.go        # 组合根：config → DB+migrate → repo → service → publisher → HTTP + poller；优雅关闭
├── internal/
│   ├── config/config.go            # ADDR、DB_PATH、TICK_INTERVAL(默认10s)、RATE_LIMIT_ENABLED(默认false)
│   ├── domain/
│   │   ├── task.go                 # Task / Participant / Status 枚举 / CompletionRecord
│   │   ├── notification.go         # NotificationMessage / Type 枚举
│   │   └── errors.go               # 哨兵错误 ErrValidation/ErrForbidden/ErrNotFound/ErrConflict → HTTP code
│   ├── cron/schedule.go            # robfig/cron/v3 包装：Parse(expr) (Schedule,error)、Next(t UTC) time.Time
│   ├── store/
│   │   ├── db.go                   # 打开 SQLite、Pub PRAGMA、 migration 入口、单连接策略
│   │   ├── schema.sql              # 6 张表 DDL + 索引（见 §2.1）
│   │   ├── task_repo.go            # tasks 增删改查 + 乐观并发更新
│   │   ├── participant_repo.go     # participants 读写
│   │   ├── completion_repo.go      # completion_records / completion_participants
│   │   ├── reminder_repo.go        # reminder_fired 的 INSERT OR IGNORE 去重写入
│   │   └── notification_repo.go    # notifications 表（可选 SQLitePublisher 用）
│   ├── notify/
│   │   ├── publisher.go            # NotificationPublisher 接口（D-10）
│   │   ├── memory.go               # InMemoryPublisher：mutex + slice，可查询
│   │   ├── sqlite.go               # SQLitePublisher（可选，落盘留痕，同接口可替换）
│   │   └── texts.go                # NotificationTexts：三类文案唯一出处（AC-5.1）
│   ├── service/
│   │   ├── task_service.go         # Create/Update/Delete/Complete/List 业务规则与事务编排
│   │   └── tick.go                 # Tick(now) 提醒扫描 + 去重 + 推送
│   ├── httpapi/
│   │   ├── router.go               # Go 1.22+ ServeMux method pattern 路由
│   │   ├── dto.go                  # 请求/响应结构体（Participants 用 *[] 区分省略与 []）
│   │   ├── task_handler.go         # POST/PUT/DELETE /api/tasks、POST completion
│   │   ├── list_handler.go         # GET /api/users/{userId}/tasks
│   │   ├── dev_handler.go          # POST /api/dev/reminders/tick、GET /api/dev/notifications
│   │   └── error.go                # 错误 → HTTP code/code 字段统一映射
│   └── testutil/testutil.go        # 临时 SQLite 文件、migrate、固定 now、recording publisher
├── scripts/smoke.ps1 / smoke.sh    # E2E 冒烟（Windows / POSIX 各一份，见 §4.3）
├── Makefile                        # make verify = fmt + vet + test + build + smoke
├── go.mod / go.sum
├── spec.md（冻结，不改）
├── decision-log.tsv
├── solution-design.md（本文件）
├── tasks.md（三刀切片）
└── README.md / demo.md
```

**分层职责边界**：`httpapi` 只做解码/校验/编码/错误映射，**不含业务规则**；`service` 持有所有规则与事务边界；`store` 只做 SQL，不含"If-This-Then-That"业务判断；`notify` 只负责"推送 + 留痕 + 文案"，不决定"该不该推"。`domain` 无依赖，可被各层引用。

依赖方向单向：`httpapi → service → store / notify / cron → domain`；`cmd` 组装全部。

### 1.2 请求流

```mermaid
flowchart LR
  C[Client] --> H[httpapi handler]
  H -->|decode + validate| S[service TaskService]
  S -->|tx| R[store SQL / SQLite]
  S -->|Push| P[NotificationPublisher]
  H -->|JSON| C
  T[poller ticker 10s] --> S
  D[POST /api/dev/reminders/tick] --> S
```

**关键流程逐步**：

1. **创建**：`POST /api/tasks` → handler 解析 `X-User-Id`（缺→400）→ DTO 校验（§2.8）→ `service.Create` → 事务内写 `tasks` + `participants`（创建人自动加入并去重）→ 201 `{id}`。
2. **编辑/删除**：创建人校验 → 重跑全部校验 → 事务内更新/删除（删除只删 task，历史 `completion_records` 保留）→ 删除时向除操作者外每个参与人推送删除文案。
3. **完成**：`POST /api/tasks/{id}/completion` → 事务内：读 task → 参与者 & ACTIVE 校验 → 写 `completion_records` + `completion_participants` 快照 → 推送完成文案给创建人 → 普通 task 置 COMPLETED / 循环 task 推进 `end_time`+`period_end_time` → 200。
4. **列表**：`GET /api/users/{userId}/tasks?status=&limit=&offset=` → 同事务内 `COUNT(*)` + 分页 `SELECT` → 200 `{items,total,limit,offset}`；路径 userId 与身份头无关。
5. **提醒**：poller 或 dev tick → `service.Tick(now.UTC())` → 查 ACTIVE 且有 endTime 的 task → 对每个参与人的每个 N：`INSERT OR IGNORE INTO reminder_fired` → `RowsAffected==1` 才推送提醒文案 → 提交。
6. **查询留痕**：`GET /api/dev/notifications` → publisher 的 `List()` → 返回推送过的消息数组。

### 1.3 启动与运维

- `main.go`：读 config → 打开 DB（`DB_PATH`，默认 `./tasks.db`）→ 幂等 migrate → 构造 `InMemoryPublisher`（默认）→ `service.New` → `httpapi.NewRouter` → 启 goroutine `poller` → `ListenAndServe`；`SIGINT/SIGTERM` 取消 poller 并 `Shutdown` HTTP。
- 单进程、单实例；多实例分布式调度不做（spec §6）。
- 一条命令验收：`make verify` = `gofmt -l` + `go vet` + `go test ./...` + `go build` + `scripts/smoke.ps1`。

---

## 2. 关键选择（每项含理由 + 明确拒绝的备选方案）

### 2.1 表结构（6 张表，规范化）

```sql
-- 任务主表
CREATE TABLE tasks (
  id              INTEGER PRIMARY KEY AUTOINCREMENT,
  title           TEXT NOT NULL,
  creator_id      TEXT NOT NULL,
  cron            TEXT,                       -- NULL=普通 task；否则标准 5 段 cron（D-3）
  end_time        TEXT,                       -- NULL=无结束时间；UTC RFC3339（D-12）
  period_end_time TEXT,                       -- 期 endTime 快照，提醒去重键一部分（spec §3），写入时恒等于 end_time
  status          TEXT NOT NULL CHECK(status IN ('ACTIVE','COMPLETED')),
  created_at      TEXT NOT NULL,
  completed_at    TEXT,
  version         INTEGER NOT NULL DEFAULT 0  -- 并发保护/审计；当前单连接下亦记录
);
CREATE INDEX idx_tasks_pending ON tasks(status, end_time, created_at);

-- 参与人 + 各自提醒配置（0..N 个提前分钟）
CREATE TABLE participants (
  task_id   INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  user_id   TEXT NOT NULL,
  reminders TEXT NOT NULL DEFAULT '[]',       -- JSON array[int]，值域 [0,20160]（D-8）
  PRIMARY KEY (task_id, user_id)              -- 强制去重（D-9）
);
CREATE INDEX idx_participants_user ON participants(user_id, task_id);

-- 完成记录（每次完成一条；循环 task 每次完成都新增）
CREATE TABLE completion_records (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id      INTEGER NOT NULL,              -- 不设 FK 级联：删除 task 后历史仍可查（D-11）
  task_title   TEXT NOT NULL,
  completed_by TEXT NOT NULL,
  completed_at TEXT NOT NULL
);
CREATE INDEX idx_completion_task ON completion_records(task_id, completed_at);

-- 完成时刻参与人快照（D-11：编辑移除后历史仍在）
CREATE TABLE completion_participants (
  record_id INTEGER NOT NULL REFERENCES completion_records(id) ON DELETE CASCADE,
  user_id   TEXT NOT NULL,
  PRIMARY KEY (record_id, user_id)
);
CREATE INDEX idx_cp_user ON completion_participants(user_id, record_id);

-- 提醒去重（复合主键即去重键，D-7）
CREATE TABLE reminder_fired (
  task_id         INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
  user_id         TEXT NOT NULL,
  period_end_time TEXT NOT NULL,
  minutes_before  INTEGER NOT NULL,
  fired_at        TEXT NOT NULL,
  PRIMARY KEY (task_id, user_id, period_end_time, minutes_before)
);

-- 通知留痕（可选 SQLitePublisher；默认演示用内存实现）
CREATE TABLE notifications (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  type       TEXT NOT NULL CHECK(type IN ('TASK_COMPLETED','TASK_DELETED','TASK_REMINDER')),
  to_user_id TEXT NOT NULL,
  text       TEXT NOT NULL,
  task_id    INTEGER NOT NULL,
  sent_at    TEXT NOT NULL
);
CREATE INDEX idx_notifications_to ON notifications(to_user_id, id);
```

**理由**：
- 6 表与 `spec.md:32-47` 的数据形状一一对应，字段无歧义；`participants` 用复合主键直接落实 D-9 的去重约束，不需要在代码里判重。
- `completion_participants` 是 `CompletionRecord.participant_ids` 的规范化表示；D-11 的历史快照靠它实现——编辑移除参与人只改 `participants`，不改快照表。
- 提醒去重键用 **复合主键** 表达，去重从"业务约定"变成"数据库约束"，`INSERT OR IGNORE` 天然幂等。
- `reminders` 用 JSON 数组而非子表：本系统从不按"某个偏移值"反查，只需整组读写；避免多一张表 + 多行 JOIN。
- `end_time` 与 `period_end_time` 两列虽恒等，但按 spec §3 保留两列（业务字段 vs 去重键快照显式化），由同一事务写入，避免漂移；去重键因此可独立建索引。

**拒绝的备选方案**：
- ❌ **单表 + JSON blob**（把 participants/completions/notifications 全部塞进 `tasks` 一列）：无法按 userId 建索引，`GET /api/users/{userId}/tasks`（AC-3.1/3.2）退化为全表扫描 + JSON 解析，且无法用 DB 约束表达去重；违反 D-11 快照可查。
- ❌ **独立 `reminders` 表**（task_id,user_id,minutes_before 每行一个偏移）：没有按偏移反查的需求，徒增行数与 JOIN；0 提醒的参与人还要处理空行语义。
- ❌ **把 `participant_ids` 存成 `completion_records` 的 JSON**：无法高效支撑"某用户已完成列表"过滤（AC-3.2），必须全表解析。
- ❌ **提醒去重只用 `(task_id,user_id,minutes_before)`（去掉期 endTime）**：循环 task 换期后同键会被永久抑制，违反 AC-2.3 / AC-4.2"新一期可重新提醒"。

### 2.2 提醒去重键

**决定**：`(task_id, user_id, period_end_time, minutes_before)` = `reminder_fired` 复合主键（与 D-7 字面一致）。触发条件 `now >= period_end_time - N`，N ∈ `participants.reminders`。

**理由**：
- 四个维度缺一不可：换 user 要各推一次（AC-4.1）、换 N 要各推一次、换期要能重推（AC-2.3）、同键重入（poller 与 dev tick 并发 / 重启后重扫）不能重复推（AC-4.2）。
- 用 `INSERT OR IGNORE ... ; if RowsAffected==1 { Publish }` 实现"先占位再推送"，去重与推送在同一事务内完成；崩溃回滚时占位与推送一起回滚，最多"少推一次"，不会重复推。
- 去重状态落 SQLite，重启后仍有效；不依赖进程内内存。

**拒绝的备选方案**：
- ❌ **进程内 `map[key]bool`**：重启丢失（重启后重复推）、poller goroutine 与 HTTP dev tick 并发需另加锁、无法审计；违反"可落盘验证"的 D-2 精神。
- ❌ **先 `SELECT` 判空再 `INSERT`**：TOCTOU 竞态，两个并发 tick 可双推；must use 原子 `INSERT OR IGNORE`。
- ❌ **去重键加入 `now` 或 `fired_at`**：同一期的重复扫描会生成不同键，去重失效。
- ❌ **只按 `(task_id,user_id)` 去重**：一个参与人的多个提醒偏移只剩一个能发，违反 D-8。

### 2.3 循环推进

**决定**：完成循环 task 时，**保持同一行 task 且 status 恒为 ACTIVE**，事务内：
1. 校验参与者身份 + `status==ACTIVE`；
2. `nextEnd = cron.Next(t.PeriodEndTime)`（D-6；首期在 create 时用 `cron.Next(now.UTC())` 计算）；
3. 写 `completion_records` + `completion_participants`（当前参与者快照）；
4. 推送完成文案给创建人（D-14，自完成也发）；
5. `UPDATE tasks SET end_time=?, period_end_time=?, version=version+1 WHERE id=? AND version=?`；
6. 旧期 `reminder_fired` 行保留（键含旧 `period_end_time`，天然不冲突），可选按 `period_end_time < nextEnd` 清理以控制行数。

未完成列表因此恒 1 条（表中只有一行），已完成列表每完成一次 1 条（记录表追加）——精确满足 D-6。

**理由**：单行推进避免"新建 task 替代旧 task"造成 id 漂移与未完成列表出现 2 条；`period_end_time` 与 `end_time` 同事务更新，去重键随新期自动重置（AC-2.3）；当前期 `endTime` 作为 `cron.Next` 的入参，与 D-6 一致；用完成时刻会在提前完成时停在同一期，导致该期可重复完成。

**拒绝的备选方案**：
- ❌ **完成后新建一条 task 并把旧的标 COMPLETED**：未完成列表会出现 2 条（旧 COMPLETED 虽不在 pending，但 id 语义断裂）、创建人/参与人关系需复制、通知与提醒键跨 task 断裂；违反 D-6"task 保持未完成并推进下一期"。
- ❌ **读取时动态计算下一期（不落库）**：`endTime` 与去重键不稳定，排序（AC-3.1）和去重（AC-4.2）都不可重现。
- ❌ **只存 `end_time`，去重时现算 `period_end_time`**：spec §3 明确要求 `period_end_time` 落库；且编辑/推进的历史期无法追溯。
- ❌ **用 `time.Ticker` 按固定周期推进**：无法表达 `MON-FRI` 等 cron 语义，且会漂移；违反 D-3。

### 2.4 分页

**决定**：`limit`/`offset` query 参数，`limit` 默认 50、上限钳制 200，`offset` 默认 0、负数钳 0；响应恒为 `{items, total, limit, offset}`。列表在**一个只读事务**内先 `COUNT(*)` 再 `SELECT ... LIMIT ? OFFSET ?`。

排序：
- pending：`ORDER BY CASE WHEN end_time IS NULL THEN 1 ELSE 0 END ASC, end_time ASC, created_at ASC, id ASC`（有 endTime 的在前按 endTime 升序；无 endTime 组在后按 createdAt 升序；id 兜底保证稳定）—— AC-3.1。
- completed：`ORDER BY completed_at ASC, id ASC` —— AC-3.2。

**理由**：spec D-13 明确 limit/offset 且 AC-3.2 要求返回 total；count 与数据同事务保证 total 与 items 一致；稳定的 `id` 兜底让翻页不抖动。上限 200 只防滥用，不改变默认语义（见假设 A-9）。

**拒绝的备选方案**：
- ❌ **cursor/keyset 分页**：AC 只要求 limit/offset 与 total，keyset 需要额外游标编码、且不好返回 total；超出需求。
- ❌ **只返回 items 不返回 total**：违反 AC-3.2"返回 total 便于分页"。
- ❌ **客户端分页（一次查全量再切）**：30w DAU 规模下全表拉取不可接受（spec §6），且 count 语义靠 `len(items)` 会错。
- ❌ **两次独立查询不加事务**：count 与 items 之间若有写入会不一致。

### 2.5 通知 Publisher 接口

**决定**（D-10）：
```go
type NotificationPublisher interface {
    Publish(ctx context.Context, msg domain.NotificationMessage) error
}

type NotificationQuerier interface {
    List(ctx context.Context) []domain.NotificationMessage   // 供 GET /api/dev/notifications
}

// 默认实现：InMemoryPublisher（sync.Mutex + []NotificationMessage），同时实现两个接口
// 可选实现：SQLitePublisher，写入 notifications 表，同样实现两个接口，配置切换
```

- 三类文案由 `notify/texts.go` 的 `NotificationTexts` 唯一生成；service 只传 `userName/title/taskID`，不拼字符串。
- 默认注入 `InMemoryPublisher`；`GET /api/dev/notifications` 读同一实例。
- 完成通知 `to = creator_id`（**自完成也发**，D-14）；删除通知 `to = 每个参与人，排除操作者本人`（D-14）；提醒通知 `to = 每个参与人`（AC-4.1）。
- 本模块**只推送**，不实际发送（spec §6 不做真实 MQ）。

**理由**：接口是唯一的可替换缝（seam），service 依赖抽象而非实现；内存实现零外部依赖、可查询、测试确定性高，满足 AC-5.2；SQLite 实现提供"落盘留痕"的生产化路径但不成为首刀负担。文案集中管理保证 AC-5.1 逐字一致，避免三处手写字符串漂移。

**拒绝的备选方案**：
- ❌ **到处直接传 concrete `*InMemoryPublisher`**：无法替换为真实 MQ，违反 D-10；提醒与完成两条路径的推送逻辑会复制。
- ❌ **在 handler 里直接写通知代码**：提醒由 poller 触发，不经过 handler，必须复制推送逻辑 → 文案与去重不一致风险。
- ❌ **channel + goroutine 异步扇出**：无持久化、顺序不确定、无法被 `GET /api/dev/notifications` 稳定查询，测试难断言。
- ❌ **首刀就接真实 MQ 客户端（Kafka/RabbitMQ）**：spec §6 明确不做，且引入 broker 会让测试与 demo 不可自洽。

### 2.6 Cron 库选择（D-3 的 Gate 2 决策）

**决定**：用 `robfig/cron/v3 v3.0.1`，`cron.ParseStandard(expr)`（标准 5 段，支持 `MON-FRI`、范围、步长），`Schedule.Next(t)` 传入 UTC 时间得到 UTC 结果。

**理由**：Gate 2 联网检查确认可取（§0 证据）；标准 5 段与"MON-FRI"是 robfig 的一等公民；Next 基于传入时间计算，配合全程 UTC 无时区歧义；省去自研解析器的边界 bug（月末、闰年、步长、`?`/`L` 等）。

**拒绝的备选方案**：
- ❌ **自研最小 cron 解析器**：要正确支持 `MON-FRI`、范围、步长、跨天进位，测试面大且易错；网络可达时没有理由自研。
- ❌ **`cron.New().AddFunc` 用库自带调度器驱动 task**：我们需要的是"某时刻的下一期 endTime"这个纯计算，且要随当前期 endTime 推进；库调度器反而与事务/去重耦合。只借 `ParseStandard/Next` 纯函数。
- ❌ **固定周期 `time.Duration`**：无法表达 `0 9 * * MON-FRI`，违反 D-3。

### 2.7 并发与事务策略

**决定**：打开 DB 后 `db.SetMaxOpenConns(1)`，所有写操作在 `service` 的事务中完成；配合 `PRAGMA foreign_keys=ON; PRAGMA busy_timeout=5000`（防御性）。单连接使"读-改-写"序列在进程内天然串行；`INSERT OR IGNORE` 与条件 `UPDATE ... WHERE version=?` 作为额外护栏。

**理由**：spec §6 明示"正确性优先"，峰值 ~35 写/s 远低于 SQLite 单连接能力；单连接消灭 TOCTOU 与双重完成竞态，且实现最短。完成/删除/推进均为事务（多语句原子提交）。

**拒绝的备选方案**：
- ❌ **进程内 `sync.Mutex` 按 taskId 加锁**：poller goroutine 与 HTTP handler 走不同调用路径，锁边界易漏；且不能保护多语句事务的原子性；重启后无意义。
- ❌ **version 乐观锁 + 重试循环作为主方案**：单进程 demo 里引入重试与版本冲突分支，复杂度换不来收益（保留 version 列仅作审计/未来生产化）。
- ❌ **分布式锁（Redis/etcd）**：spec §6 明确不做多实例；引入外部服务违反"零外部进程"的 D-2 精神。

### 2.8 校验与错误映射

**决定**：handler 层做纯字段校验（AC-1.3 全表），service 层做状态校验；`domain/errors.go` 定义哨兵错误，`httpapi/error.go` 统一映射到 `{code,message}`：

| 触发 | HTTP | code |
|---|---|---|
| 字段非法/提醒越界/无 endTime 配提醒/cron 非法/缺 X-User-Id | 400 | `E400_VALIDATION` |
| 非创建人改删/非参与人完成 | 403 | `E403_FORBIDDEN` |
| task 不存在 | 404 | `E404_NOT_FOUND` |
| 普通 task 已完成后再完成 | 409 | `E409_CONFLICT` |
| 变更接口按用户限流（默认关闭） | 429 | `E429_RATE_LIMIT` |

DTO 中 `Participants *[]ParticipantInput` 用指针区分"省略"(nil→自动只加创建人) 与"显式空数组"(非 nil 且 len==0→400，AC-1.3)。时间统一 `time.Parse(time.RFC3339, s)` 后 `.UTC()`；`!t.After(now.UTC())` 视为非未来 → 400。

**理由**：校验前置让错误码稳定、service 只处理合法输入；集中映射避免每个 handler 手写 `http.Error`，保证 code 字段与 spec §5 逐字一致。

**拒绝的备选方案**：
- ❌ **`http.Error(w, "bad", 400)` 裸字符串**：无 `code`，违反 §5 错误码表，客户端无法分支处理。
- ❌ **在 SQL 层做业务校验（触发器/CONSTRAINT 报 DB 错误）**：错误码难映射到 400/403/409，且与业务规则分散两处。
- ❌ **把 `participants: []` 当作"省略"**：直接违反 AC-1.3"显式 participants 为空数组 → 400"。

### 2.9 编辑（PUT）语义

**决定**：仅创建人可编辑（AC-1.2）；可改 `title/cron/end_time/participants`，status 不可改。重跑全部 AC-1.3 校验。
- 改 `cron`：保留当前 `period_end_time`，新 cron 从下次完成生效。
- 改 `end_time`：`end_time` 与 `period_end_time` **同步更新**，因此该 task 的旧去重键失效，可按新截止时间重新提醒；可选清理旧 `reminder_fired` 行。
- 改 `participants`：按 user_id 去重，提醒偏移取并集并排序；不影响 `completion_participants` 历史快照（D-11）。

**理由**：改 cron 不重置当前期，避免已发提醒被重新触发、也避免截止时间无故前移；改 endTime 视同换期，与新截止时间对应的提醒应能重新发。这些是 spec 未明确的细节，按"最小惊讶 + 不破坏已去重"原则定，列为假设 A-4/A-5。

**拒绝的备选方案**：
- ❌ **改 cron 立即用 `cron.Next(now)` 重算当期 endTime**：会让正在等待的提醒突然跳变、已去重键与展示的 endTime 不一致。
- ❌ **编辑时清空该 task 全部 `reminder_fired`**：改个 title 也会导致重复提醒，违反 AC-4.2。
- ❌ **编辑可改 status**：绕过完成/循环推进规则，破坏 D-6/D-7 不变量。

### 2.10 后台 poller 与 dev tick

**决定**：同一 `service.Tick(now time.Time)` 被两个入口调用：① `main` 中 `time.NewTicker(TICK_INTERVAL)`（默认 10s，可配置，AC-4.4）goroutine 用 `time.Now().UTC()` 调用；② `POST /api/dev/reminders/tick` 用请求体可选 `{"now":"<RFC3339>"}` 覆盖（缺省为 `time.Now().UTC()`），供 E2E 确定性测试。错误只记日志、不中断后续 tick。

**理由**：单一实现消除"生产路径与测试路径漂移"；dev 端点可注入 now，使"提前 14 天"等场景能在秒级测试里精确命中阈值（AC-4.1/4.3/4.4）。

**拒绝的备选方案**：
- ❌ **poller 与 dev 端点各写一套扫描逻辑**：两处代码必然漂移，AC-4.x 测试覆盖不到真实路径。
- ❌ **dev 端点固定用真实 now、不可注入**：E2E 只能靠 `sleep` 或构造极小偏移，脆弱且慢。
- ❌ **用 cron 表达式调度 poller 本身**：AC-4.4 要求固定周期（可配置），cron 反而增加配置负担。

### 2.11 路由与时间表示

**决定**：Go 1.22+ `http.ServeMux` 的 method pattern（`mux.HandleFunc("POST /api/tasks", ...)`、`"GET /api/users/{userId}/tasks"`、`"POST /api/tasks/{id}/completion"`）；时间字段一律 RFC3339 `Z` 字符串 stored as TEXT，内部 `time.Time` 全部 UTC（`time.Now().UTC()`）。

**理由**：D-1 要求标准库无框架；1.22+ 原生 method/pattern 路由省去第三方 router，路径参数用 `r.PathValue("id")`；TEXT + RFC3339 让落库可读、跨平台、AC-3.1 排序可直接用字符串（同格式 UTC Z 字典序 == 时间序）。

**拒绝的备选方案**：
- ❌ **gin/echo/chi**：违反 D-1"无 Web 框架"。
- ❌ **手写 `strings.Split(r.URL.Path, "/")` 路由**：易出边界错误（尾斜杠、转义），且无 method 匹配。
- ❌ **本地时区 / Unix 整数存储**：违反 D-12（全 UTC + RFC3339 Z），且人类不可读、难验收。

---

## 3. 假设（Assumptions）

| 编号 | 假设 | 依据 / 说明 |
|---|---|---|
| A-1 | AC-5.1 中的 `「」` 是引用分隔符，**不是文案字面的一部分**；三类实际文本为 `{userName} 完成了 task {title}` / `task {title} 已删除` / `task {title} 即将结束`，无引号。 | AC-1.4 删除文案明确无 `「」`；AC-2.1 注明"逐字，无额外引号"。文案集中于 `NotificationTexts`，若 lead 判定需带 `「」`，一处改常量即可。 |
| A-2 | `user_name = userId`，不接昵称服务。 | D-4 + `spec.md:96-97` §7 开放问题。 |
| A-3 | 请求中重复的 participant user_id 去重；同一 user 的多个提醒偏移取并集、升序、再去重。 | spec 只规定创建人自动去重（D-9），未规定显式重复；取并集最不丢数据。 |
| A-4 | 编辑循环 task 的 cron 不重置当前期，新 cron 从下次完成生效。 | spec 未明确；避免已发提醒被重推。 |
| A-5 | 编辑 endTime 视为换期：`end_time`/`period_end_time` 同步更新，旧去重键失效。 | 与 D-5/D-7"期 endDate 是去重键一部分"一致。 |
| A-6 | endTime 必须**严格晚于**当前 UTC（等于 now 视为非法）。 | AC-1.3"endTime 非未来 → 400"。 |
| A-7 | 输入时间接受带偏移的 RFC3339，统一归一化为 UTC `Z` 后存储与比较。 | D-12 全 UTC。 |
| A-8 | dev tick 端点支持可选 body `{"now":"<RFC3339>"}`；缺席用真实 now。 | AC-4.4"支持确定性测试"的实现细节扩展。 |
| A-9 | `limit` 上限钳制 200（默认仍 50），`offset<0` 钳 0。 | spec 只给默认值；上限为防滥用，不改变 AC。 |
| A-10 | 限流默认关闭，仅当 `RATE_LIMIT_ENABLED=true` 时对变更接口按用户生效。 | spec §5 标注"可选生产化，默认关闭"。 |
| A-11 | 单进程单实例，无多实例分布式调度。 | spec §6"不做"。 |
| A-12 | `period_end_time` 恒等于 `end_time`，保留两列是因 spec §3 显式列名 + 去重键需独立成列。 | spec §3 / D-5。 |
| A-13 | Go 测试用 `t.TempDir()` 下的**临时 SQLite 文件**（非共享 `:memory:`），每个测试独立库；测试不并行共享同一 DB。 | SQLite 连接语义（单连接策略下 `:memory:` 生命周期问题）。 |
| A-14 | `go.mod` 声明 `go 1.23`（实测工具链 1.27.0 满足）。 | D-1。 |
| A-15 | 循环 task 的并发完成由单 DB 连接串行化；每次完成各写一条记录、各推进一期。 | 正确性优先（§6）+ D-6。 |

> 假设不阻塞实现；若 lead/用户否定某条，改一处（文案常量 / 配置项 / 校验分支）即可，不需重构数据模型。

---

## 4. 测试策略

### 4.1 分层

- **集成测试为主**（`internal/httpapi` 包内用 `httptest.NewServer` + `testutil.NewDB(t)` 临时 SQLite + 真实 service/publisher）：每条 AC 至少一条 `TestACxx...` 命名测试，覆盖 HTTP→service→store→notify 全通路。
- **单元测试为辅**：`cron`（`Next`、`MON-FRI`）、`notify/texts`（逐字文案）、`notify/memory`（Publish/List）、`domain/errors`（映射）用纯 unit test。
- 固定时间用 `testutil.FixedNow`，提醒测试走 service.Tick(fixedNow) 或 dev tick 注入 `now`。
- 每个测试用 `t.TempDir()` 独立 DB（A-13）；`make verify` 一键跑全。

### 4.2 AC → Go 测试映射（名字带 AC 编号）

| AC | Go 测试名（要点） |
|---|---|
| AC-1.1 | `TestAC1_1_CreateReturns201AndCreatorAutoParticipant`（id 非空；participants 恰含创建人一次）<br>`TestAC1_1_CreateNormalTaskWithoutEndTime` |
| AC-1.2 | `TestAC1_2_NonCreatorUpdate403`、`TestAC1_2_NonCreatorDelete403`、`TestAC1_2_CreatorUpdate200`、`TestAC1_2_CreatorDelete204` |
| AC-1.3 | `TestAC1_3_Validation400_TableDriven`（case：空白 title / endTime 非未来 / 非法 cron / minutesBefore=20161 / minutesBefore=-1 / 无 endTime 配提醒 / participants=[] / 缺 X-User-Id）<br>`TestAC1_3_UpdateValidation400` |
| AC-1.4 | `TestAC1_4_DeleteNotifiesParticipantsExceptOperator`（逐字 `task {title} 已删除`；操作者本人无通知） |
| AC-2.1 | `TestAC2_1_CreatorGetsExactCompletionText`（`{userName} 完成了 task {title}`，无引号）<br>`TestAC2_1_SelfCompletionStillNotifiesCreator` |
| AC-2.2 | `TestAC2_2_NonParticipantComplete403`、`TestAC2_2_NormalAlreadyCompleted409`、`TestAC2_2_TaskNotFound404` |
| AC-2.3 | `TestAC2_3_CyclicCompleteAddsRecordKeepsOnePending`、`TestAC2_3_CyclicEndTimeAdvancesToCronNext`、`TestAC2_3_CyclicNewPeriodResetsReminderDedup` |
| AC-2.4 | `TestAC2_4_NormalCompleteMarksCompletedAndLeavesPending` |
| AC-3.1 | `TestAC3_1_PendingOrdering_EndTimeFirstThenCreatedAt`、`TestAC3_1_CyclicAlwaysSinglePendingRow` |
| AC-3.2 | `TestAC3_2_CompletedOrderByCompletedAtAsc`、`TestAC3_2_DefaultLimit50AndTotal`、`TestAC3_2_ParticipantSnapshotSurvivesEdit`（编辑移除参与人后历史仍在） |
| AC-3.3 | `TestAC3_3_ListNeedsNoUserHeader`（无 X-User-Id 也能查任意 userId 列表） |
| AC-4.1 | `TestAC4_1_TickFiresAtThreshold`、`TestAC4_1_PerParticipantOwnReminders`（不同 user 不同 N 各推一次） |
| AC-4.2 | `TestAC4_2_SameKeyFiresOnce`、`TestAC4_2_NoFireAfterCompleted`、`TestAC4_2_CyclicNewPeriodCanFireAgain` |
| AC-4.3 | `TestAC4_3_NoEndTimeNeverFires`、`TestAC4_3_14DaysAllowed`、`TestAC4_3_Beyond14DaysRejected`（20161→400） |
| AC-4.4 | `TestAC4_4_DevTickDeterministicNow`（注入 now 命中阈值）、`TestAC4_4_PollerCallsTick`（可控 ticker/短 interval） |
| AC-5.1 | `TestAC5_1_NotificationTextsExact_TableDriven`（三类逐字；含 A-1 无引号断言） |
| AC-5.2 | `TestAC5_2_DevNotificationsQueryable`、`TestAC5_2_PublisherSwappable`（注入 recording fake，验证 service 只依赖接口） |

补充（非 AC 但必要）：`TestDB_MigrateIdempotent`、`TestCronNext_MonFriUTC`（周五 09:00 后 → 下周一 09:00 UTC）、`TestErrorMapping_AllCodes`。

### 4.3 E2E smoke 脚本场景

脚本：`scripts/smoke.ps1`（Windows 主用，PowerShell `Invoke-RestMethod`）+ `scripts/smoke.sh`（POSIX `curl` 版）。前置：以临时 DB 启动服务（脚本内 `Start-Process` 或在已运行的 `ADDR` 上执行），所有断言用精确字符串。场景按序：

1. **健康 + 创建**：`POST /api/tasks`（X-User-Id=`alice`, title=`demo`, endTime=now+60s, participants=[{user_id:`bob`,reminders:[120]},{user_id:`carol`,reminders:[0]}]）→ 201 且有 id；`GET pending` 能看到 1 条。
2. **校验错误**：空白 title→400 `E400_VALIDATION`；`participants:[]`→400；无 endTime 配提醒→400；缺 X-User-Id→400；非创建人 PUT/DELETE→403。
3. **双列表 + 排序**：创建"无 endTime"task 与"有 endTime"task → pending 中有 endTime 的在前；`GET .../tasks?status=completed&limit=1&offset=0` 返回 `total`≥1 且 items 长度≤1。
4. **完成 + 通知**：以 `bob` POST completion → 200；`GET /api/dev/notifications` 含创建人 alice 的 `{bob 完成了 task demo}`（无引号，A-1）；普通 task 再完成 → 409；`GET pending` 不再含该 task。
5. **删除通知**：以 alice DELETE（参与人 bob/carol）→ 204；notifications 中 bob/carol 各一条 `task demo 已删除`，**无 alice 的删除通知**。
6. **循环 task**：创建 cron=`0 9 * * MON-FRI` 的循环 task（首期 endTime = 下周一 09:00Z）；以参与人完成 → pending 仍 1 条、endTime 前进到再下一期、completed 增 1 条。
7. **提醒去重**：创建 endTime=now+60s、reminders=[120]，`POST /api/dev/reminders/tick {"now":"<endTime-119min 的 RFC3339>"}` → notifications 出现 `task X 即将结束`；同 now 再 tick → 不新增（去重）；循环换期后同偏移 tick → 可再发一次。
8. **重启留痕**：停服重启（同一 DB 文件）→ `GET /api/dev/notifications` 历史仍在；无 endTime 的 task 反复 tick → 无提醒。

脚本结尾打印 `SMOKE OK` 或非 0 退出；`make verify` 将其作为最后一步。

### 4.4 验收闸对齐

- **闸1 规格闸**：上表证明每条 AC 可译为一测试；`spec.md:92` 有明确 non-goal；AC-1.3/2.2 有失败路径。
- **闸2 首切闸**：切片 1 在 ~30% 预算时可 curl 演示（见 §5）。
- **闸3 验收闸**：`make verify` 全绿 + 手动/脚本点击 happy + 空/超长/重复/错误输入 + 重启；按 verified/partial/failed 记录。

---

## 5. 切片顺序（thinnest demoable path first，30% 内可跑）

> 90 分钟基准：切片 1 于 20–27 分钟（约 30%）可演示；第 30 分钟做闸2 判定；第 105 分钟（120′ 档）起不加新功能。

| 刀 | 时间 | must（本刀必须） | nice（可后置） | 覆盖 AC | 演示动作（闸判据） |
|---|---|---|---|---|---|
| **刀 1：创建 + pending 列表（竖切）** | 0–27′ | go.mod（`modernc.org/sqlite`）、`tasks`+`participants` 表、domain Task、`POST /api/tasks`（创建人自动参与、去重、endTime 可省略、基础校验）、`GET pending`（limit/offset、排序）、错误映射骨架、一条 `TestAC1_1` + 一条 `TestAC3_1` | 完整 AC-1.3 表驱动用例 | AC-1.1、AC-3.1、AC-3.3 | `curl POST` 建 1 条 → `curl GET pending` 看到 id/title；**30% 前可演示** |
| **刀 2：完成 + 双列表 + 通知 + 改删** | 27–65′ | `completion_records`+`completion_participants`、`POST completion`（普通 task）、`status=completed` 列表+total、`notify` 接口+内存实现+`texts.go`、`GET /api/dev/notifications`、PUT/DELETE（创建人校验、删除通知排除操作者）、AC-1.2/1.3/1.4/2.1/2.2/2.4/3.2/5.x 的测试；`make verify` 成型 | SQLitePublisher、rate limit | AC-1.2、AC-1.3、AC-1.4、AC-2.1、AC-2.2、AC-2.4、AC-3.2、AC-5.1、AC-5.2 | 建→完成→completed 多一条 + notification 精确文案；再完成→409 |
| **刀 3：循环 + 提醒 + poller** | 65–87′ | `robfig/cron/v3` + `cron.Next`、循环首期（D-5）、循环完成推进（D-6）、`reminder_fired`（D-7）+ `Tick`、dev tick（可注入 now）、poller goroutine、AC-2.3/4.1~4.4 测试 | 旧期 `reminder_fired` 清理 | AC-2.3、AC-4.1、AC-4.2、AC-4.3、AC-4.4 | 循环 task 完成后 pending 恒 1 条；dev tick 注入 now → 精确文案；重复 tick 不重复推 |

**87% 冻结**：刀 3 完成后不再加功能；最后做 `make verify` + smoke + README/demo + 手动点击（含重启、空、超长、重复、错误输入）。

**止损**：同一 bug 两轮没修好 → 回退上一个绿点，砍范围只保当前刀 demo 通路。

---

## 6. 生产化路径（记录但本轮不做）

依据 spec §6"以正确性优先，生产化路径写入 README/设计文档"：

- 索引分区 / 按 userId 分库以应对 300 万写/天；本设计已预留 `(status,end_time,created_at)`、`(user_id,task_id)`、`(user_id,record_id)` 复合索引。
- 将 `InMemoryPublisher` 换成真实 MQ 实现的 `NotificationPublisher`（接口已留缝）；`notifications` 表可作投递审计。
- 多实例分布式调度（若打破 A-11）：把去重改为 SQL 原子 `INSERT OR IGNORE` + 条件 `UPDATE ... WHERE version=?`，去掉单连接假设。
- 启用 `E429_RATE_LIMIT`（A-10）、接入真实昵称服务替换 A-2 的来源。

---

## 7. 交付物清单（供后续 Gate 使用）

`go.mod`/`go.sum`、`cmd/taskservice/main.go`、`internal/{config,domain,cron,store,notify,service,httpapi,testutil}`、`scripts/smoke.ps1|sh`、`Makefile`、`tasks.md`（三刀）、`README.md`、`demo.md`。`spec.md` 与 `decision-log.tsv` 保持冻结不改。
