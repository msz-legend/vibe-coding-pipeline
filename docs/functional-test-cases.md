# 功能性测试用例（供审阅）

范围：`spec.md` 的 AC-1.1 ~ AC-5.2 全部用户可见行为，黑盒 HTTP 接口为主。所有用例已执行，**38/38 PASS**。时间均为 UTC；身份用 `X-User-Id`。

## 执行概览

| 项 | 结果 | 证据 |
| --- | --- | --- |
| Go 验收测试（13 个 TestAC* 函数，含表驱动子用例） | PASS | `go test ./... -count=1`，exit 0 |
| 端到端冒烟 | PASS | `node scripts/smoke.mjs`，48/48 断言 |
| 手动补充用例 FT-26 / FT-30 / FT-36 | PASS | 本文件对应行；FT-36 见 `decision-log.tsv` 11:37 条目 |
| 容量压测（非功能，另见 `docs/capacity.md`） | PASS | 945.2 写/秒，零错误 |

## 用例清单

### US-1 创建 / 编辑 / 删除

| ID | AC | 场景 | 关键输入 / 步骤 | 预期结果 | 证据 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| FT-01 | 1.1 | 创建普通 task，带参与人 | POST `/api/tasks`，alice，title + 未来 endTime + participants=[bob,carol] | 201；返回 id；participants 含 alice/bob/carol，alice 在首位 | TestAC1_1；smoke | PASS |
| FT-02 | 1.1 | 创建无结束时间 task | POST，仅 title | 201；endTime 为空 | TestAC1_1 | PASS |
| FT-03 | 1.3 | 标题空白 | POST，title="  " | 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-04 | 1.3 | endTime 在过去 | POST，endTime=2020-01-01T00:00:00Z | 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-05 | 1.3 | cron 表达式非法 | POST，cron="not a cron" | 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-06 | 1.3 | 提醒分钟越界 | POST，reminders=[-1] 与 [20161] 各一次 | 两次均 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-07 | 1.3 / 1.5 | 无 endTime 却配提醒 | POST，无 endTime，reminders=[10] | 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-08 | 1.3 | participants 显式空数组 | POST，participants=[] | 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-09 | 1.3 | 缺身份头 | POST，不带 `X-User-Id` | 400 `E400_VALIDATION` | TestAC1_3 | PASS |
| FT-10 | 1.2 | 非创建人改 / 删 | bob 对 alice 的 task 发 PUT、DELETE | 两次均 403 `E403_FORBIDDEN` | TestAC1_2 | PASS |
| FT-11 | 1.2 | 创建人编辑 | alice PUT，改 title/endTime | 200；字段已更新 | TestAC1_2 | PASS |
| FT-12 | 1.2 | 创建人删除 | alice DELETE | 204 | TestAC1_2 | PASS |
| FT-13 | 1.4 / 5.1 | 删除通知 | 接 FT-01 的 task，alice 删除，查通知 | bob/carol 各收到 `task <title> 已删除`；alice 不收到 | TestAC1_4；smoke | PASS |

### US-2 完成

| ID | AC | 场景 | 关键输入 / 步骤 | 预期结果 | 证据 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| FT-14 | 2.1 | 参与人完成普通 task | bob POST `/api/tasks/{id}/completion`，查通知 | 200；alice 收到 `bob 完成了 task <title>` | TestAC2_1；smoke | PASS |
| FT-15 | 2.1 / 5.2 | 创建人自己完成 | alice 完成自己创建的 task | 200；通知仍发给 alice 本人 | TestAC2_1 | PASS |
| FT-16 | 2.4 | 普通 task 完成后列表变化 | 接 FT-14，查 bob 的 pending / completed | pending 0 条；completed 1 条 | TestAC2_1 | PASS |
| FT-17 | 2.2 | 非参与人完成 | stranger POST completion | 403 `E403_FORBIDDEN` | TestAC2_2 | PASS |
| FT-18 | 2.2 | 普通 task 重复完成 | 同 task 再完成一次 | 409 `E409_CONFLICT` | TestAC2_2 | PASS |
| FT-19 | 2.2 | task 不存在 | POST `/api/tasks/99999/completion` | 404 `E404_NOT_FOUND` | TestAC2_2 | PASS |
| FT-20 | 2.3 | 循环 task 首期 | POST，cron=`0 9 * * MON-FRI`，无 endTime | 201；endTime = cron 首期（UTC） | TestAC2_3；smoke | PASS |
| FT-21 | 2.3 | 循环完成推进 | bob 完成 FT-20 的 task，查 pending 与响应 | 200；响应含 nextEndTime；pending 恒 1 条且 endTime=nextEndTime | TestAC2_3；smoke | PASS |
| FT-22 | 2.3 | 循环完成记录累加 | 完成一次后查 bob completed | 新增 1 条记录 | TestAC2_3；smoke | PASS |
| FT-23 | 2.3 | 提前完成不重复本期 | 首期前完成，检查 nextEndTime | nextEndTime ≠ 首期 endTime，推进到下一期（D-6） | smoke 两项断言；代码审查 | PASS |
| FT-24 | 3.2 / D-11 | 参与人快照 | bob 完成后 alice 编辑 task 移除 bob，查 bob completed | 历史完成记录仍在（participantIds 快照） | TestAC3_2 | PASS |

### US-3 双列表

| ID | AC | 场景 | 关键输入 / 步骤 | 预期结果 | 证据 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| FT-25 | 3.1 | pending 排序 | 建早/晚到期 + 无 endTime 三条，查 alice pending | 顺序：早到期 → 晚到期 → 无 endTime | TestAC3_1；smoke | PASS |
| FT-26 | 3.1 | 无 endTime 组内顺序 | 相隔 30ms 建两条无 endTime task，查列表 | 按 createdAt 升序（先建的在前） | 本次手动 HTTP 验证 | PASS |
| FT-27 | 3.2 | completed 排序 | 间隔 2ms 完成两条，查 bob completed | 按完成时间升序（先完成的在前） | TestAC3_2 | PASS |
| FT-28 | 3.2 / 3.3 | 分页 | GET `?status=completed&limit=1&offset=0` | total 正确；items 1 条；limit/offset 回显 | TestAC3_2 | PASS |
| FT-29 | 3.3 | 读列表不校验身份 | GET 列表不带 `X-User-Id`，查他人 userId | 200；路径 userId 与请求头无关 | TestAC3_2 内断言 | PASS |
| FT-30 | D-13 | 分页边界钳制 | GET `?limit=1000&offset=-5` | 回显 limit=200、offset=0 | 新增回归断言（修复前失败：limit=1000）+ HTTP 复验 | PASS |

### US-4 提醒

| ID | AC | 场景 | 关键输入 / 步骤 | 预期结果 | 证据 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| FT-31 | 4.1 | 多参与人不同偏移 | endTime=15 天后，bob=[10]、carol=[20160]；分别在到期前 14 天、10 分钟 tick | 先 carol 收到 `task <title> 即将结束`，后 bob 收到；文本逐字 | TestAC4_1_4_2_4_3 | PASS |
| FT-32 | 4.2 | 同键去重 | 对 FT-31 的两个时刻重复 tick | 通知条数不增加 | TestAC4_1_4_2_4_3；smoke | PASS |
| FT-33 | 4.2 | 完成后不再提醒 | 普通 task 到期前 tick 一次 → 完成 → 再 tick | 完成后不再产生提醒（仅多一条完成通知） | TestAC4_2_NoFireAfterComplete | PASS |
| FT-34 | 4.2 | 循环新一期可重发 | 循环 task 第一周期 tick → 完成 → 第二周期 tick | bob 收到两条提醒（每期一条） | TestAC4_2_RecurringNewPeriodRefires | PASS |
| FT-35 | 4.3 | 无 endTime 永不提醒 | 建无 endTime task（带 reminders 会在创建时被拒），tick 到当前时刻 | 不产生提醒 | TestAC4_1_4_2_4_3 | PASS |
| FT-36 | 4.4 | 后台 poller 实跑 | `TICK_INTERVAL_MS=1000` 启动；建 3 秒后到期、reminders=[0] 的 task；等 6 秒查通知 | 自动收到 1 条提醒，无需调用 dev tick | 本次运行时验证（POLLER_RUNTIME_PASS） | PASS |

### US-5 通知推送

| ID | AC | 场景 | 关键输入 / 步骤 | 预期结果 | 证据 | 状态 |
| --- | --- | --- | --- | --- | --- | --- |
| FT-37 | 5.1 | 三类文案 | 调用完成 / 删除 / 提醒流程并查通知 | 分别为 `<user> 完成了 task <title>`、`task <title> 已删除`、`task <title> 即将结束`，无额外引号 | TestAC5_1_5_2；TestAC1_4；TestAC4_1... | PASS |
| FT-38 | 5.2 | 只入队不发送 | GET `/api/dev/notifications` | 200；可查到推送记录；模块未调用真实发送端（D-10） | TestAC5_1_5_2；smoke | PASS |

## 本轮功能性测试发现并修复的缺陷

- **分页 limit 未钳制 200**（FT-30）：`internal/httpapi/handler.go:143-155` 的 `paging` 原先只处理非正数和解析失败，`limit=1000` 会被原样透传，与 `docs/run.md` 和 `solution-design.md` 的“上限 200”契约不符。先新增 `TestAC3_2_CompletedOrderingTotalAndSnapshot` 断言并在修复前确认失败（`limit:1000`），再修 `paging`，复测全绿。

## 未纳入功能用例（明确不做）

真实 MQ 发送、用户认证、多实例部署、通知持久化、限流 429（可选）、昵称服务（开放问题）——详见 `spec.md` §6/§7 与上一轮遗漏项盘点。
