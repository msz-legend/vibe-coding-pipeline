# Task Service 整体技术方案（实现现状 + 优化路线）

> 定位：本文是**当前实现**的整体技术方案，覆盖技术选择、选择依据、取舍与后续优化。
> 需求唯一来源：[spec.md](../spec.md)（冻结 v1，D-1~D-15）；历史 Gate 2 设计见 [solution-design.md](../solution-design.md)，其中 Go 版本、测试命令等早期假设已被实现取代，以本文为准。
> 验证证据：[功能用例](functional-test-cases.md)（38/38 PASS）、[容量验证](capacity.md)、[运行手册](run.md)。

---

## 0. 阶段化产出机制（本文如何被阶段性落地）

> 本文按阶段化规则产出：每个 Gate / 阶段结束时只落地当前阶段能证明的内容，后续阶段以“回填 + 证据链接”方式增量吸收。完整执行手册见 [technical-solution-staged-production.md](technical-solution-staged-production.md)。

| 阶段 | 本文档落地的章节 | 状态判据 | 证据锚点 |
| --- | --- | --- | --- |
| S0 基线阅读 | 文档定位、旧文档指针 | 旧文档已标“现行方案以本文为准” | [solution-design.md:1-6](../solution-design.md) |
| Gate 1 边界与验收 | §1 目标/边界/非目标/容量口径 | `spec.md` 冻结、AC 可测 | [spec.md](../spec.md)、[decision-log.tsv:2-5](../decision-log.tsv) |
| Gate 2 方案与切片 | §2 架构、§3 选型初稿、§3.1 数据形状、§6.5 被拒方案 | 每个选择写出被拒备选；数据形状只命名一次 | [solution-design.md](../solution-design.md)、[decision-log.tsv](../decision-log.tsv) |
| Build 首切与迭代 | §3 选型依据回填（单连接/WAL）、§4 已知边界、§6.1 已落地优化 | 红→绿、每刀读 diff、决策日志有 Build 行 | [internal/store/db.go](../internal/store/db.go)、[decision-log.tsv:6-11](../decision-log.tsv) |
| Gate 3 冻结 | §6.2–6.5 优化 backlog、§7 落地顺序 | 只修不加；新想法进 backlog | [decision-log.tsv:12](../decision-log.tsv) |
| Verify 验证 | §5 验证现状、§6.2 O0/O2 等实测缺陷 | 手点 + `smoke`/`loadtest` + 功能用例证据 | [functional-test-cases.md](functional-test-cases.md)、[capacity.md](capacity.md)、[decision-log.tsv:13,16](../decision-log.tsv) |
| Handoff 移交 | §8 维护规则、阶段状态表 | 移交包 + 已知限制 + 持续更新规则 | [run.md](run.md) |

维护规则：章节标题后的方括号标记为本阶段状态（`已落地 / 回填 / 假设 / 冻结`）；任何实测数字必须带证据链接，不能只写结论；新决策先写 [decision-log.tsv](../decision-log.tsv) 一行，再回填本文对应章节。

执行约定：章节标题的阶段标签在写入当时即标记；未实测项写 `[to verify @ <stage>]` 并在该阶段回填；回填顺序固定为“证据 → 本文 → 决策日志”，禁止先写总结再找证据。

---

## 1. 目标、边界与容量口径（Gate 1 · 已落地）

一句话：仅后端实现普通 task 与 cron 循环 task、多参与人独立提醒、未完成/已完成双列表、三类通知**只入队不发送**。

| 维度 | 口径 | 依据 |
| --- | --- | --- |
| DAU | 30 万 | 用户原始需求 |
| 写量 | 每人每天创建+完成 10 条 → 300 万写/天 ≈ **34.7 写/秒** | 用户原始需求 |
| 峰值目标 | 10 倍系数 → **350 写/秒**，p99 < 500ms，零错误 | [capacity.md](capacity.md) |
| 实测能力 | 945.2 写/秒（30s，16 worker），0 错误 | [capacity.md](capacity.md) |
| 非目标 | 真实 MQ 发送、认证体系、前端、多实例分布式调度、通知持久化 | spec.md §6 |

冻结决策摘要（完整表见 spec.md §2）：Go 标准库 net/http、SQLite、cron 5 段 UTC、创建人自动参与、循环完成推进下一期、提醒键 `(taskId,userId,期 endTime,N)`、最多提前 14 天、`user_name=userId`、只推送 MQ、全部 UTC、分页默认 50、自通知规则。

---

## 2. 架构总览（Gate 2 · 已落地）

### 2.1 分层与依赖方向

```mermaid
flowchart LR
  C[Client] --> R[net/http ServeMux 路由]
  R --> H[httpapi: 解码/字段校验/错误映射]
  H --> S[service: 业务规则 + 事务边界]
  S --> DB[(SQLite: tasks/participants/completions/reminder_fired)]
  S --> P[notify.Publisher 接口]
  P --> M[InMemoryPublisher: 留痕 + dev 查询]
  CRON[robfig/cron 纯函数] --> S
  POLL[goroutine ticker 10s] --> S
  DEV[POST /api/dev/reminders/tick] --> S
```

依赖单向：`httpapi → service → {store, notify, cron} → domain`；`cmd/taskservice/main.go` 是唯一组合根。

| 层 | 目录 | 职责 | 明确不做 |
| --- | --- | --- | --- |
| 入口/组合根 | `cmd/taskservice/main.go` | 读配置、开库、注入依赖、起 HTTP 与 poller、优雅关闭 | 业务逻辑 |
| 传输层 | `internal/httpapi` | JSON 编解码、AC-1.3 字段校验、路径参数、统一错误码 | 业务判断、SQL |
| 业务层 | `internal/service` | 创建/编辑/删除/完成/列表/提醒，事务编排，UTF 文案调用 | 直接写 SQL 细节、真实发送 |
| 存储层 | `internal/store` | `schema.sql`、Repo 的 SQL 与索引、去重原子写 | 业务规则 |
| 通知层 | `internal/notify` | `Publisher` 接口、内存实现、`NotificationTexts` 三类文案 | 决定“该不该发”、真实 MQ 客户端 |
| 调度计算 | `internal/cron` | `ParseStandard` + `Next` 纯计算 | 自研解析器、库调度器 |
| 配置/领域 | `internal/config`、`internal/domain` | 环境变量、Task/Completion/错误类型 | 外部依赖 |

### 2.2 关键链路

1. **创建**：`POST /api/tasks` → handler 取 `X-User-Id`、解码 → service 校验 → cron task 计算首期 `endTime=cron.Next(now)` → 事务写 `tasks` + `participants`（创建人去重置首）→ 201。
2. **完成**：`POST /api/tasks/{id}/completion` → 参与者/状态校验 → 事务内写 `completion_records` + `completion_participants` 快照 → 普通 task 置 COMPLETED；循环 task `endTime/period_end_time = cron.Next(当期 period_end_time)` → 提交后推送完成文案给创建人。
3. **提醒**：poller（默认 10s）或 dev tick 注入 `now` → `service.Tick(now)` → 遍历 ACTIVE 且有 endTime 的 task → 对每个参与人每个 N 判断 `now >= periodEnd - N` → `INSERT OR IGNORE reminder_fired`，成功才推送提醒文案。
4. **列表**：`GET /api/users/{userId}/tasks?status=&limit=&offset=` → pending 按“有 endTime 在前并按 endTime 升序 / 无 endTime 在后按 createdAt 升序”；completed 按 `completed_at` 升序；均返回 `items/total/limit/offset`，无需身份头。

---

## 3. 技术选型与依据（Gate 2 初稿 · Build/Verify 回填）

每项均为“已实现”的选择；`代码锚点` 指向当前仓库文件。

| # | 领域 | 选择 | 选择依据 | 拒绝的备选 / 取舍 | 代码锚点 |
| --- | --- | --- | --- | --- | --- |
| 1 | 语言与运行时 | **Go 1.26+，仅标准库 + 2 个直接依赖** | D-1；单二进制、启动快、goroutine 天然适合后台 poller；无框架降低依赖与攻击面 | 拒绝 Spring Boot / gin / echo：违反“无 Web 框架”且带来额外运行时/依赖 | `go.mod:3-8` |
| 2 | HTTP 路由 | **`http.ServeMux` method pattern**（`POST /api/tasks` 等） | Go 1.22+ 原生支持方法与 `{id}` 路径参数，用 `r.PathValue` 取值；零第三方 router | 拒绝手写 `strings.Split` 路由：尾斜杠、转义、method 匹配易错 | `internal/httpapi/router.go:5-18` |
| 3 | 存储引擎 | **SQLite + `modernc.org/sqlite`（纯 Go）** | D-2；零外部进程、文件可落盘验证、ACID 事务；纯 Go 免 cgo，本机构建简单 | 拒绝 Postgres/MySQL：运维成本与“零外部依赖”不符；拒绝内存存储：重启即丢；拒绝单表 JSON blob：无法建索引、无法用 DB 约束去重 | `internal/store/db.go:9-33` |
| 4 | 并发与一致性 | **单连接 `SetMaxOpenConns(1)` + WAL + `synchronous=NORMAL` + `busy_timeout=5000`** | 读改写序列进程内天然串行，消灭 TOCTOU；实测 WAL 使写吞吐从 156.8/s 提升到 945.2/s，远超需求 | 拒绝连接池：单连接下嵌套查询曾死锁，池化会重新引入 SQLITE_BUSY/死锁风险；拒绝进程内 Mutex：poller 与 HTTP 两条路径边界易漏 | `internal/store/db.go:19-33`；[capacity.md](capacity.md) |
| 5 | 时间表示 | **全程 UTC，落库 RFC3339Nano 文本** | D-12；可读、跨语言；同格式日期时间便于排序与审计 | 拒绝本地时区/Unix 整数：违反 D-12 且不可读。**注意**：当前可变小数位格式存在排序陷阱，见 §7.2 O0 | `internal/store/repo.go:17-33`；`store.TimeLayout` |
| 6 | 循环计算 | **`robfig/cron/v3` 的 `ParseStandard` + `Next`，只借纯函数** | D-3；标准 5 段、`MON-FRI` 是一等公民；`Next(t)` 基于传入时刻，便于按“当前期 endTime”推进；省去自研解析器边界 bug | 拒绝自研 cron 解析器：月末/步长/跨天易错；拒绝库自带调度器驱动 task：我们要的是“下一期时间”计算，不是定时回调 | `internal/cron/schedule.go:9-21` |
| 7 | 循环推进语义 | **单行 task 保持 ACTIVE，`period_end_time=cron.Next(当期 period_end_time)`** | D-6；未完成列表恒 1 条、已完成每次追加 1 条；避免“提前完成时 `cron.Next(now)` 停在同一期”导致重复完成 | 拒绝“每期新建 task 行”：id 语义断裂、未完成列表出现 2 条、通知/去重键跨 task 断裂 | `internal/service/task_service.go:271-287` |
| 8 | 提醒去重 | **`reminder_fired` 复合主键 + `INSERT OR IGNORE`，键 `(taskID,userID,period_end_time,minutesBefore)`** | D-7；去重从业务约定变成 DB 约束，天然幂等；重启后仍有效；poller 与 dev tick 并发也只发一次 | 拒绝进程内 map：重启丢失、需另加锁；拒绝先 SELECT 再 INSERT：TOCTOU 双推 | `internal/store/repo.go:39-46,309-318` |
| 9 | 提醒触发入口 | **同一 `Tick(now)` 由 poller 与 dev tick 共用，dev 可注入 `now`** | AC-4.4；生产路径与测试路径同一实现，14 天阈值可用注入时间秒级验证 | 拒绝两套扫描逻辑：必然漂移；拒绝 dev 固定真实 now：测试脆弱且慢 | `cmd/taskservice/main.go:34-47`；`internal/service/task_service.go:332-371` |
| 10 | 通知出口 | **`NotificationPublisher` 接口 + `InMemoryPublisher` + `NotificationTexts` 三类文案唯一出处** | D-10 / AC-5.1 / AC-5.2；发送模块假设已存在，本模块只推送；接口是替换真实 MQ 的唯一缝；文案集中避免漂移 | 拒绝到处传具体内存实现：无法换 MQ；拒绝 handler 内写通知：poller 不经过 handler；拒绝 channel 异步扇出：无持久化、测试不确定 | `internal/notify/publisher.go:10-34`；`internal/notify/texts.go` |
| 11 | 身份与权限 | **`X-User-Id` 头；仅创建人可编辑/删除，仅参与人可完成；列表不校验身份** | D-4 / AC-3.3；认证不在范围内，读列表按路径 userId 查任意用户 | 拒绝把列表也绑到身份头：违反 AC-3.3。**安全边界**：头可自报，不可直接暴露公网（见 [run.md](run.md) §6） | `internal/httpapi/handler.go:82-133` |
| 12 | 错误模型 | **`domain` 哨兵错误 → `writeErr` 统一映射 `{code,message}`；DTO 用指针区分 participants 省略与 `[]`** | spec §5；错误码稳定、客户端可分支；AC-1.3 要求显式空数组 400 | 拒绝 `http.Error` 裸字符串：无 code；拒绝 SQL 约束直接报错：难映射到 400/403/409 | `internal/httpapi/handler.go:34-56`；`internal/domain/errors.go` |
| 13 | 分页 | **`limit/offset`，默认 50、上限 200，`offset<0` 钳 0，返回 `total`** | D-13 / AC-3.2；防滥用且客户端可翻页 | 拒绝 keyset 游标：需求只要 offset 且要 total；拒绝客户端全量分页：30w DAU 下不可接受 | `internal/httpapi/handler.go:143-153`；`internal/service/task_service.go:305-329` |
| 14 | 验证手段 | **Go `httptest` 集成测试（13 个 TestAC* 函数）+ Node 零依赖 smoke（48 断言）+ 零依赖压测脚本** | 先失败测试后实现；每条 AC 映射到 HTTP→service→store→notify 全通路；无需额外安装依赖 | 拒绝只写单元测试：覆盖不到路由与事务边界；拒绝引入 Vitest/Jest：与 Go 服务不同栈 | `internal/httpapi/ac_test.go`；`scripts/smoke.mjs`；`scripts/loadtest.mjs` |

### 3.1 数据模型（6 张表）

| 表 | 作用 | 关键约束 / 索引 | 备注 |
| --- | --- | --- | --- |
| `tasks` | task 主表 | `status IN (ACTIVE,COMPLETED)`；`idx_tasks_pending(status,end_time,created_at)` | `version` 列存在但当前未用于 CAS |
| `participants` | 参与人 + 各自提醒偏移 | `PRIMARY KEY(task_id,user_id)`；`idx_participants_user(user_id,task_id)` | `reminders` 为 JSON 数组，省一张子表 |
| `completion_records` | 每次完成一条 | `idx_completion_task(task_id,completed_at)` | 无 FK 级联，删 task 后历史保留 |
| `completion_participants` | 完成时刻参与人快照 | `PRIMARY KEY(record_id,user_id)`；`idx_cp_user(user_id,record_id)` | 编辑移除参与人后历史仍可查（D-11） |
| `reminder_fired` | 提醒去重 | 复合 PK = 去重键 | `INSERT OR IGNORE` 幂等 |
| `notifications` | 通知留痕表 | `idx_notifications_to(to_user_id,id)` | **运行时未使用**：默认 Publisher 是内存实现 |

DDL 见 `internal/store/schema.sql:1-56`。

---

## 4. 一致性与已知边界（Build/Verify · 已落地）

| 主题 | 当前行为 | 影响 / 后续 |
| --- | --- | --- |
| 写事务 | Create/Update/Delete/Complete/Tick 的 DB 变更均在事务内提交 | 单连接串行化并发完成，重复完成返回 409 |
| 通知投递 | 在 DB 提交**之后**调用 `Publish` | 进程在“提交后、入队前”崩溃会丢通知；§7.2 O3 用 Outbox 解决 |
| 列表快照 | `total` 与 `items` 是两条独立查询（顺序执行、未包在同一只读事务） | 极高并发下可能出现 total 与当页轻微不一致；如需严格快照可包只读事务 |
| 编辑语义 | 改 cron 不重置当期；改 `endTime` 同步更新 `period_end_time`，视同换期并重置去重键 | 与早期设计假设 A-4/A-5 一致 |
| 提醒修剪 | `reminder_fired` 旧期行**未清理** | 长期运行行数单调增长；§7.2 O2 给定期修剪方案 |
| 限流/鉴权 | spec §5 的 429 为可选项，当前未实现；`X-User-Id` 自报 | 上线前必须置于可信网关之后（§7.2 O4） |
| 时间排序 | 使用 `RFC3339Nano` 可变小数位文本排序 | **存在字典序陷阱**，见 §7.2 O0（P0 修复） |

---

## 5. 验证现状（Verify · 已回填）

| 验证项 | 结果 | 证据 |
| --- | --- | --- |
| Go 全量测试 | `go test ./... -count=1` 全绿，13 个 TestAC* 函数覆盖 AC-1.1~5.2 | `internal/httpapi/ac_test.go` |
| 端到端 smoke | 48/48 断言 PASS | `scripts/smoke.mjs` |
| 功能用例 | 38/38 PASS（含循环推进、14 天提醒、poller 实跑、分页钳制） | [functional-test-cases.md](functional-test-cases.md) |
| 容量 | 945.2 写/秒、0 错误；create p99 30.6ms，complete p99 56.6ms，completed p99 201.9ms | [capacity.md](capacity.md) |
| 已修复缺陷 | 分页 `limit>200` 未钳制：先加失败断言（修复前 `limit:1000`），再修 `paging`，复测全绿 | `internal/httpapi/handler.go:143-155` |

---

## 6. 优化方案（Gate 3 冻结清单 + Verify 回填）

> 阶段来源：P0/P1/P2 骨架在 Gate 3 冻结；§6.1 各条在 Build 每刀绿后追加；O0 时间排序缺陷、O2 N+1 瓶颈在 Verify 阶段由实测发现后回填并重排优先级。每次回填先在 [decision-log.tsv](../decision-log.tsv) 留一行，再改本节。

分层原则：**先修正确性 → 再降延迟 → 再谈水平扩展**。每一项给出触发条件、做法、收益与风险。

### 6.1 已落地优化（无需再做）

| 优化 | 收益 | 证据 |
| --- | --- | --- |
| WAL + `synchronous=NORMAL` | 写吞吐 156.8/s → 945.2/s（约 6 倍） | [capacity.md](capacity.md) |
| 单连接串行化 | 消除嵌套查询死锁与 SQLITE_BUSY；并发完成不重复 | `internal/store/db.go:24` |
| 复合索引 + PK 去重 | 列表与提醒去重走索引，不依赖全表扫描 | `internal/store/schema.sql` |
| `reminders` 存 JSON 数组 | 省一张子表与 JOIN，整组读写 | `internal/store/repo.go:56-63` |
| `limit` 钳制 200 | 防止单页拉全表，保持接口稳定 | `internal/httpapi/handler.go:143-153` |
| 单一 Tick 实现 | 生产/测试路径不漂移 | `internal/service/task_service.go:332` |

### 6.2 P0：正确性修复（建议优先）

#### O0 — 时间字符串排序陷阱（必做）

- **问题**：`store.TimeLayout = RFC3339Nano`，小数位被尾部去零，字典序不再等价于时间序。实测 CompareOrdinal：`2026-01-01T00:00:05Z` > `2026-01-01T00:00:05.1Z`（+44），`.1Z` > `.12Z`（+40），但真实时间应为 `05Z < 05.1Z < 05.12Z`。
- **影响**：AC-3.1 pending 排序、AC-3.2 completed 排序在“整秒 vs 带小数”或不同小数位数时可能出错；同样影响去重键一致性边界。
- **方案**：
  1. 把 `TimeLayout` 改为固定宽度 `2006-01-02T15:04:05.000000000Z07:00`，所有写入恒 9 位小数；
  2. 一次性迁移：用旧 `RFC3339Nano` 解析所有现存时间列，再按新格式回写（`tasks.end_time/period_end_time/created_at/completed_at`、`completion_records.completed_at`、`reminder_fired.period_end_time/fired_at`、`notifications.sent_at`）；
  3. 新增回归测试：构造整秒 / `.1` / `.12` 三条 task 与三条完成记录，断言列表顺序；
  4. 索引无需改变（仍按文本排序，只是变成定宽）。
- **验收**：新增测试在旧格式下失败、新格式下通过；`go test ./... + smoke + loadtest` 全绿。
- **风险**：迁移需停机或有双写过渡；当前库量小，低风险。

#### O1 — 提醒扫描从“全表 ACTIVE”改为“到期窗口”

- **现状**：`ActiveTasksWithEndTime` 每次 tick 扫描全部 ACTIVE task 并逐条加载参与人（`internal/store/repo.go:320-349`）。随着历史 task 累积，10s 一次的 tick 会做大量无效扫描。
- **方案**：
  - 新增索引 `CREATE INDEX idx_tasks_due ON tasks(status, period_end_time)`；
  - 查询改为 `WHERE status='ACTIVE' AND period_end_time IS NOT NULL AND period_end_time <= ?`，上界取 `now + 20160min`（最大提醒偏移），并保留 `end_time IS NOT NULL` 语义；
  - 加载参与人仍在 rows 关闭后进行（单连接约束）。
- **收益**：扫描复杂度从 O(全部 ACTIVE) 降到 O(未来 14 天内到期的 task)；tick 延迟与 task 总量解耦。
- **风险**：编辑 `endTime` 或循环推进时必须同步 `period_end_time`（当前已经同步）；新增索引占少量写开销。

### 6.3 P1：性能与可靠性

| 编号 | 优化 | 触发条件 | 做法 | 预期收益 / 风险 |
| --- | --- | --- | --- | --- |
| O2 | `completed` 消除 N+1 查询 | completed p99 > 200ms（当前 1.4 万条时 201.9ms） | `ListCompleted` 现为 1 次 count + 1 次主查询 + 每条 1 次参与者查询（`repo.go:241-283`）。改为单条 `LEFT JOIN` + `GROUP_CONCAT` 或 JSON 聚合，一次取出参与人快照 | 延迟与条数解耦；注意 `GROUP_CONCAT` 长度上限，单 task 参与人数需设上限 |
| O3 | 旧提醒键定期修剪 | `reminder_fired` 行数持续增长 | 每日低峰执行 `DELETE FROM reminder_fired WHERE period_end_time < now - 14d`，限制单次删除行数 | 控表大小；不能删“当前期”键，否则重复提醒 |
| O4 | 通知 Outbox | 不允许“提交后入队前崩溃丢通知” | 新增 `outbox(id,type,to_user_id,text,task_id,created_at,sent_at)`；Create/Complete/Delete/Tick 把通知与业务变更放同一事务写 outbox；后台 dispatcher 推送到 `Publisher` 并标记 sent，失败重试 | at-least-once；需去重 id 与重试上限；契合“已有 MQ、本模块只推送”的假设 |
| O5 | 提醒批量提交 | tick 内键数 > 500 或 commit 成为瓶颈 | 当前每个键一个事务（`task_service.go:349-360`）。收集本轮全部 winner 后一次事务内 `INSERT OR IGNORE`，提交后统一 Publish；按 500 键分批 | commit 次数 K→1；单事务持有连接变长会阻塞写，需压测后再定 |
| O6 | 鉴权 + 限流 + dev 端点隔离 | 准备上生产 | 网关验证 token 后注入 `X-User-Id`；启用 spec §5 的 `E429_RATE_LIMIT` 按用户限流；`/api/dev/*` 仅非生产环境开放 | 安全边界；429 在 spec 中为可选项，当前未实现 |

### 6.4 P2：水平扩展（仅在触发阈值时做）

| 触发阈值 | 演进动作 | 代价 |
| --- | --- | --- |
| 持续 > 900 写/秒，或单库文件过大 | 按 `user_id` 分片（路由层哈希）或迁移 Postgres；保留现有 Repo 接口 | 跨片查询、事务语义变化；不再是“零外部进程” |
| 需要多实例 | 给 `version` 列加真正 CAS：`UPDATE ... WHERE id=? AND version=?`，冲突重试；poller 改 leader 选举或按分片分配 | 当前 version 只递增不校验，多实例会丢更新 |
| 通知必须持久化/可回放 | O4 Outbox + 真实 MQ Publisher 实现同一个 `Publisher` 接口 | 多一张表与 dispatcher；不改动业务层 |
| `user_name` 需要真实昵称 | 替换 `NotificationTexts` 的入参来源为昵称服务 | spec §7 开放问题，当前 = userId |

### 6.5 明确不建议做的“优化”

- ❌ 现在就迁 Postgres/分库：实测 945 写/秒是目标 350 的 2.7 倍，收益不抵运维成本。
- ❌ 改 keyset 游标分页：AC 只要 `limit/offset` 与 `total`，游标会引入编码复杂度且不好返回 total。
- ❌ 用 channel/goroutine 异步发通知：无持久化、顺序与测试确定性差；应用 Outbox。
- ❌ 用进程内 map 做提醒去重：重启丢失，违反 DB 约束带来的幂等性。
- ❌ 循环 task 每期新建一行：会破坏“pending 恒 1 条”和去重键语义。
- ❌ 过早拆微服务：当前分层已隔开业务/存储/通知，接口替换点清晰。

---

## 7. 落地顺序与验收闸（Handoff · 已落地）

| 顺序 | 动作 | 验收命令 / 判据 | 回滚点 |
| --- | --- | --- | --- |
| 1 | O0 定宽时间格式 + 迁移 + 回归测试 | 新排序测试通过；`go test ./... -count=1`；`node scripts/smoke.mjs` | 备份 DB，迁移脚本可逆 |
| 2 | O1 到期索引 + 查询收窄 | 提醒相关 AC 测试全绿；压测 tick 耗时下降 | 保留旧查询作为配置开关一版 |
| 3 | O2 完成列表 JOIN 化 | completed p99 复测；功能用例 FT-27/28 通过 | 旧 Repo 方法保留 |
| 4 | O3/O4 修剪与 Outbox | 崩溃演练：提交后杀进程，重启后通知仍送达 | Publisher 可切回内存实现 |
| 5 | O6 鉴权/限流/dev 隔离（上线前） | 429/403 用例；dev 端点生产不可达 | 网关侧开关 |

每次变更后的统一回归：`go test ./... -count=1` → `node scripts/smoke.mjs` → `BASE_URL=http://127.0.0.1:18080 WORKERS=16 DURATION_MS=30000 node scripts/loadtest.mjs`，三项全绿才算通过。

---

## 8. 文档维护与决策追溯（持续机制）

| 文档 | 状态 | 说明 |
| --- | --- | --- |
| [spec.md](../spec.md) | 冻结需求源 | D-1~D-15、AC-1.1~5.2、非目标 |
| [solution-design.md](../solution-design.md) | 历史 Gate 2 设计 | 分层/取舍仍可参考；其中 Go 1.23、`make verify`、`smoke.ps1/sh`、“字典序==时间序”等已被本文取代 |
| [docs/run.md](run.md) | 现行运行手册 | 环境变量、API、curl 示例、已知限制 |
| [docs/capacity.md](capacity.md) | 现行容量报告 | 压测口径、结果、WAL 结论 |
| [docs/functional-test-cases.md](functional-test-cases.md) | 现行功能用例 | 38 条用例与执行证据 |
| [technical-solution-staged-production.md](technical-solution-staged-production.md) | 阶段化执行手册 | 本轮按阶段写什么/何时写/写不出的替代做法；§0 是其在本文上的状态表 |
| [decision-log.tsv](../decision-log.tsv) | 决策日志 | Gate 1 确认记录与后续技术决策；回填顺序：证据 → 本文 → 日志 |

维护规则：新增依赖、改时间格式、改去重键、改事务边界时必须同步更新本文与 [docs/run.md](run.md)；容量或 schema 变更后重跑压测并更新 [docs/capacity.md](capacity.md)；任何阶段回填都遵循 [阶段化产出方案](technical-solution-staged-production.md) §5 的“证据 → 文档 → 决策日志”顺序，禁止只在结尾总结。
