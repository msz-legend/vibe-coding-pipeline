# Task Service（仅后端）— 冻结规格 v1

来源：用户原始需求（2026-12-12）+ Gate 1 交互式澄清卡片（用户逐项确认）。本文件是需求的唯一来源；验收标准逐条可测试。

## 1. 一句话需求

支持普通 task 和循环 task；task 有可选结束时间、无开始时间；多个参与人各自配置提醒（最早提前 14 天）；只有创建人能编辑/删除，参与人只能完成，任一参与人完成即整体完成；未完成/已完成双列表按各自规则排序；完成/删除/提醒三类通知只推送 MQ（本模块不发送）。

## 2. 硬决策（用户确认，不可擅自更改）

| 编号 | 决策 | 选择 | 理由 |
|---|---|---|---|
| D-1 | 技术栈 | Go 1.26+ 标准库 `net/http`，无 Web 框架 | 用户选择 Go；单二进制、依赖少、易启动；`modernc.org/sqlite v1.64.0` 要求 Go ≥1.26，本机为 1.27 |
| D-2 | 存储 | SQLite（纯 Go 驱动 `modernc.org/sqlite`） | 用户选择真实数据库；零外部进程、可落盘验证 |
| D-3 | 循环定义 | Cron 表达式（标准 5 段，支持 `MON-FRI`），UTC 计算 | 用户选择；无第三方 cron 库则用自研最小解析器或允许 `robfig/cron/v3`（见 Gate 2） |
| D-4 | 身份 | 写操作请求头 `X-User-Id`；`user_name = userId` | 用户选择；认证不在需求内 |
| D-5 | 循环首期 | 创建时即计算 cron 下一次时间作为首期 `endTime` | 用户选择；创建后立即可排序/提醒 |
| D-6 | 循环完成 | task 保持未完成并推进下一期（`endTime = cron.next(当前期 endTime)`），同时写一条完成记录 | 用户选择；未完成列表恒 1 条，已完成列表每完成一次 1 条；用 `cron.next(now)` 会在提前完成时停在同一期，导致同一期重复完成 |
| D-7 | 提醒触发 | 固定偏移：`now >= endTime - N 分钟`，按 `(taskId, userId, 期 endTime, N)` 去重 | 用户选择 |
| D-8 | 提醒配置 | 每个参与人独立 0..N 个提前分钟数，值域 `[0, 20160]`（14 天） | 用户选择 |
| D-9 | 创建人参与人 | 自动加入并去重 | 用户选择 |
| D-10 | MQ | `NotificationPublisher` 接口 + 内存实现（可查询），本模块只推送 | 用户选择；发送模块假设已存在 |
| D-11 | 已完成列表 | 按完成记录的参与人快照过滤（编辑移除后历史仍在） | 用户选择 |
| D-12 | 时区 | 全部 UTC，时间字段 RFC3339（`Z`） | 用户选择 |
| D-13 | 分页 | 列表支持 `limit`/`offset`，默认 limit=50 | 用户选择 |
| D-14 | 自通知 | 完成通知发创建人（哪怕完成者就是自己）；删除通知排除操作者本人 | 用户选择 |
| D-15 | 无结束时间 | 不允许配置任何提醒（创建/编辑时 400）；永不触发提醒 | 需求明确 |

## 3. 数据形状（Gate 2 引用，不再重新定义）

```
Task {
  id, title, creator_id, cron? (string), end_time? (UTC RFC3339),
  status: ACTIVE | COMPLETED, created_at, completed_at?,
  period_end_time: 当前期 endTime 快照（提醒去重键的一部分，落库）
  participants: [{ user_id, reminders: [minutesBefore...] }]
}
CompletionRecord {
  id, task_id, task_title, completed_by, completed_at,
  participant_ids: [...]  (完成时刻参与人快照)
}
NotificationMessage {
  type: TASK_COMPLETED | TASK_DELETED | TASK_REMINDER,
  to_user_id, text, task_id, sent_at
}
ReminderFired { task_id, user_id, period_end_time, minutes_before }  -- 唯一键，防重复
```
循环 task 完成：`period_end_time` 与 `end_time` 推进到 `cron.next(当前期 endTime)`，task 仍 ACTIVE（提前完成不会停在同一期）。

## 4. 用户故事与验收标准

### US-1 创建 / 编辑 / 删除
- **AC-1.1** `POST /api/tasks` 合法体 → 201 返回含 id；创建人自动加入 participants（去重）；普通 task 的 `endTime` 可省略。
- **AC-1.2** 非创建人 `PUT` / `DELETE` → 403；创建人 `PUT` → 200；创建人 `DELETE` → 204。
- **AC-1.3** 校验失败 → 400：title 空白 / endTime 非未来 / cron 非法 / minutesBefore 越界 / 无 endTime 配提醒 / 显式 participants 为空数组 / 缺 X-User-Id。
- **AC-1.4** 删除通知：每个参与人（排除操作者本人）收到逐字文案 `task {title} 已删除`。

### US-2 完成
- **AC-2.1** 参与人 `POST /api/tasks/{id}/completion` → 200；创建人收到 MQ `「{user_name} 完成了 task {title}」`（逐字，无额外引号）。
- **AC-2.2** 非参与人完成 → 403；普通 task 已完成后任何人再完成 → 409；task 不存在 → 404。
- **AC-2.3** 循环 task 完成 → 已完成列表新增 1 条、未完成列表仍恒 1 条、`endTime` 推进到 `cron.next(当前期 endTime)`（下一期，提前完成不会停在本期）、该期提醒去重键重置（新一期可重新提醒）。
- **AC-2.4** 普通 task 完成 → task 标记 COMPLETED，不再出现在未完成列表。

### US-3 双列表
- **AC-3.1** `GET /api/users/{userId}/tasks?status=pending&limit=&offset=`：我参与的未完成 task；有 endTime 按 endTime 升序在前，无 endTime 组在后（组内按 createdAt 升序）；循环 task 恒 1 条。
- **AC-3.2** `GET /api/users/{userId}/tasks?status=completed&limit=&offset=`：按完成时间升序（越早越前）；循环 task 每次完成 1 条；默认 limit=50；返回 total 便于分页。
- **AC-3.3** 路径 userId 与身份无关（读列表无需 X-User-Id；任何人都可查某用户的列表）。

### US-4 提醒
- **AC-4.1** `tick(now)`：ACTIVE 且有 endTime 的 task，now ≥ endTime − minutesBefore 且该键未发 → 每个参与人按各自配置收到 MQ `task {title} 即将结束`。
- **AC-4.2** 键 `(taskId, userId, 期 endTime, minutesBefore)` 只发一次；task 已完成后不再发；循环 task 换期后可重新发。
- **AC-4.3** 无 endTime 的 task 永不产生提醒；提醒最早支持提前 14 天（20160 分钟）。
- **AC-4.4** 后台 poller 周期调用 tick（默认 10 秒，可配置），同时提供开发端点 `POST /api/dev/reminders/tick` 支持确定性测试。

### US-5 通知推送
- **AC-5.1** 三类通知文本逐字：完成 `「{user_name} 完成了 task {title}」`、删除 `「task {title} 已删除」`、提醒 `「task {title} 即将结束」`。
- **AC-5.2** 本模块只推送到 `NotificationPublisher`（内存实现留痕），GET `/api/dev/notifications` 可查；不负责实际发送。

## 5. 错误码

| HTTP | code | 触发 |
|---|---|---|
| 400 | E400_VALIDATION | 字段非法 / 提醒越界 / 无 endTime 配提醒 / cron 非法 / 缺 X-User-Id |
| 403 | E403_FORBIDDEN | 非创建人改删 / 非参与人完成 |
| 404 | E404_NOT_FOUND | task 不存在 |
| 409 | E409_CONFLICT | 普通 task 已完成后再完成 |
| 429 | E429_RATE_LIMIT | 变更接口按用户限流（可选生产化，默认关闭） |

## 6. 线上规模假设与不做

- DAU 30w、每人每天创建+完成 10 条 ≈ 300 万写/天 ≈ 35 写/s 峰值；本实现以正确性优先，生产化路径写入 README/设计文档（索引分区、MQ 真实化、限流等）。
- 不做：真实 MQ 发送、用户认证体系、前端、多实例分布式调度。

## 7. 开放问题（不阻塞实现）

- `user_name` 是否接昵称服务：当前 = userId；如需真实昵称，替换 `NotificationTexts` 的入参来源即可。
