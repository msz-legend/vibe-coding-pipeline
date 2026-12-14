# 容量验证（DAU 30w）

## 目标与口径

- 线上预估：DAU 30 万，每人每天创建 + 完成 task 10 条 → 约 300 万次写操作/天 ≈ **34.7 次写/秒**（日均）。
- 本次验收目标：按 **10 倍峰值系数**取 **350 次写/秒**，持续 30 秒、零错误、写操作 p99 < 500ms。
- 测量脚本：`scripts/loadtest.mjs`（Node 18+ 内置 fetch，零依赖）。每个 worker 循环「创建 task（带 endTime，创建人单参与人）→ 完成 task」，每 10 轮各查一次 pending / completed 列表；stats 统计每次 HTTP 调用的延迟分位数。
- 运行方式：启动服务后 `BASE_URL=http://127.0.0.1:18080 WORKERS=16 DURATION_MS=30000 node scripts/loadtest.mjs`。

## 测量结果

| 配置 | 并发 | 时长 | 写/秒 | 错误 | 备注 |
| --- | --- | --- | --- | --- | --- |
| 默认回滚日志（baseline） | 16 | 15s | 156.8 | 0 | 未达 350 目标 |
| WAL + `synchronous=NORMAL` | 16 | 15s | 1261.7 | 0 | 达标（约 8x baseline） |
| WAL + `synchronous=NORMAL`（最终） | 16 | 30s | **945.2** | 0 | 达标，约 27x 日均、2.7x 目标 |

最终 30 秒的分位数（毫秒）：

| 操作 | 样本 | p50 | p95 | p99 |
| --- | --- | --- | --- | --- |
| create | 14198 | 3.6 | 19.0 | 30.6 |
| complete | 14198 | 12.4 | 39.2 | 56.6 |
| pending 列表 | 1417 | 15.1 | 36.4 | 49.4 |
| completed 列表 | 1417 | 102.5 | 175.1 | 201.9 |

`completed` 列表延迟较高是因为测试中同一用户 30 秒内累积了约 1.4 万条完成记录，且按 `completed_at` 排序；线上每人每天 10 条，实际排名规模小得多。

## 结论与建议

- **单进程 SQLite 足够**：在 WAL + `synchronous=NORMAL` 下实测 945 次写/秒，远高于 34.7 次/秒的日均需求和 350 次/秒的峰值目标；无需迁移 Postgres 或分库分表。
- **WAL 是必需项**：默认回滚日志下仅 156.8 次写/秒，达不到 10 倍峰值目标；已在 `internal/store/db.go` 的 `Open` 中固定开启 WAL 与 `synchronous=NORMAL`。
- **保持单连接**：`SetMaxOpenConns(1)` 不变。之前修复的嵌套查询死锁依赖单连接下不并发持有 rows；单连接下所有读改写序列天然串行，压力测试也证明吞吐足够，不必引入连接池带来的 SQLITE_BUSY/死锁风险。
- **扩展边界**：若未来持续超过 ~900 次写/秒，或需要多实例部署，再按用户分片或迁移 Postgres；当前架构（进程内 poller、内存通知队列）本身也是单进程前提。
- **复测**：配置或 schema 变更后重跑 `go test ./... -count=1`、`node scripts/smoke.mjs` 与上面的 loadtest；三项全绿才算回归通过。
