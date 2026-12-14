# 整体技术方案的阶段化产出方案

> 目的：让 [docs/technical-solution.md](technical-solution.md) 作为方案唯一载体，按阶段增量落地、后续阶段持续回填。
> 本文是**本轮执行手册**：规定每阶段写什么、何时写、写不出来的怎么办；方案正文不另起终稿。
> 依据：vibe-dev-pipeline（Gate 1/2/3 + Verify + Handoff 时间线，含 "Staged document production"）、vibe-coding-delivery（澄清→规格→切片→红绿→验收→留痕，三闸）、technical-documentation（brownfield build + evergreen 维护信号）。

---

## 1. 先看整体 skill：各阶段的产物盘点

| 阶段 | 对应 skill 步骤 | 标准产物 | 当前仓库载体 | 阶段末可否落地 | 判断 |
| --- | --- | --- | --- | --- | --- |
| 0 基线阅读 | vibe-dev-pipeline `[requirement] → READ FIRST` | 既有 spec / README / AGENTS / docs 清单，不新建设计 | [spec.md](../spec.md)、[solution-design.md](../solution-design.md)、[decision-log.tsv](../decision-log.tsv)、[docs/run.md](run.md) | ✅ 可 | 只读盘点，产出“基线清单 + 旧文档漂移标记”，无需代码 |
| Gate 1 澄清 | grill-me（默认）/ clarifying-requirements（trivial 回退） | 5 条假设 + 1 条 non-goal + 1 条失败路径（ synthesis 即 spec block） | [spec.md:1-96](../spec.md)、[decision-log.tsv:2-5](../decision-log.tsv) | ✅ 可 | 用户卡片已逐项确认；`README.md` 未建，用 `docs/run.md` 的“已知限制”代替 Assumptions 段落 |
| Gate 1 规格 | vibe-coding-delivery ②（闸1） | 一页 `spec.md`：3 story、可测 AC、数据形状、错误码 | [spec.md](../spec.md) | ✅ 可 | AC 可逐条翻译成测试；数据形状只命名一次（spec.md §3） |
| Gate 2 方案 | vibe-coding-delivery ③（闸2）+ pipeline Gate 2 | `solution-design.md` 四段：总体设计 / 关键选择 / 理由与被拒备选 / 假设；`tasks.md` 三刀切片；决策日志一行 | [solution-design.md](../solution-design.md)、[decision-log.tsv](../decision-log.tsv)；`tasks.md` 缺失 | ✅ 设计可；切片以替代物落地 | 设计文档可阶段落地；`tasks.md` 三刀表未单独落盘，改由 [decision-log.tsv](../decision-log.tsv) 的 Build 行 + [docs/run.md](run.md) 的 API/curl 通路承担，见 §4 |
| Build 首切 30% | vibe-coding-delivery ④ 第 1 刀（闸2） | 一条命令可启动的可演示通路 + 首个失败测试转绿 | 入口 `cmd/taskservice/main.go`、测试 [internal/httpapi/ac_test.go](../internal/httpapi/ac_test.go) | ✅ 可 | 标准产物是“能跑的代码”，文档只需回填“已落地优化”一行 |
| Build 迭代到 87% | ④ 红绿循环 + 每 25 分钟阶段小结 + 重复 workaround 记 TSV | 每刀 commit、测试与 AC 一一对应、阶段小结、Build 决策行 | [decision-log.tsv:6-11](../decision-log.tsv)、[internal/store/repo.go](../internal/store/repo.go) | ✅ 可（持续，而非末期） | 每次红→绿后立刻回填，不攒到最后 |
| Gate 3 冻结 87% | pipeline Gate 3（fix-only）+ vibe-coding-delivery ⑤ | 冻结状态 `verified/partial/failed`、新想法进“with 30 more minutes”清单、决策日志一行 | [decision-log.tsv:12](../decision-log.tsv) | ✅ 可 | 冻结的是范围，不是信息；“优化 backlog”在此阶段正式成形 |
| Verify | pipeline Verify + 闸3 手点 | 手点 P0、可复用点击脚本、P1–P3 agent 点击测试、证据绝对路径 | [functional-test-cases.md](functional-test-cases.md)、[scripts/smoke.mjs](../scripts/smoke.mjs)、[scripts/loadtest.mjs](../scripts/loadtest.mjs)、[capacity.md](capacity.md)、[decision-log.tsv:13,16](../decision-log.tsv) | ✅ 可 | 实测数字、缺陷发现、p99 都在此阶段落盘并回填方案文档 |
| Handoff | pipeline Hand off + vibe-coding-delivery ⑥ 留痕移交 | commit 粒度记录、PR 描述、README known limits、跨会话 handoff；评审场加 rejected-decision log / TL;DR / 导出自查 | [docs/run.md](run.md) 已知限制、[decision-log.tsv](../decision-log.tsv)、[technical-solution.md](technical-solution.md) §8 | ⚠️ 部分可 | 移交包可阶段落地；**最终 TL;DR / 会话导出**只能在收尾做（见 §4） |

结论：**绝大多数产物都能在对应阶段结束时落地**；真正“只能末期形成”的只有依赖实测或全量上下文的少数产物。本仓库按本手册执行，不另起终稿总结。

---

## 2. 可阶段落地的产物与落点

| 阶段产出 | 落到技术文档的哪一节 | 落地方式 | 不可推迟到最后的理由 |
| --- | --- | --- | --- |
| 边界、非目标、容量口径 | §1 | Gate 1 写完即冻结；后续只引用不改写 | 范围一变，后面所有选型依据都失效 |
| 数据形状（Task / Completion / Notification / ReminderFired） | §3.1 + 回指 [spec.md §3](../spec.md) | 只命名一次，后续章节一律“引用” | 重复定义必然漂移（本项目已发生过 cron 口径漂移，见 [decision-log.tsv:16](../decision-log.tsv)） |
| 架构分层与依赖方向 | §2 | Gate 2 画一次，Build 只补代码锚点 | 架构是后续切片的分工边界 |
| 关键选型 + 被拒备选 | §3 表格 | Gate 2 写初稿，Build/Verify 用实测回填“为什么” | 选型理由若在末期补写，会变成事后合理化 |
| 已落地优化（WAL、单连接、PK 去重、limit 钳制） | §6.1 | 每刀绿了就追加一行 + 证据 | 错过当前刀，决策日志会缺 Build 证据 |
| 已知边界 / 失败路径 | §4 | Gate 2 写假设，Build/Verify 标成“已确认/已修复” | 失败路径是闸门检查项，不能等验收时现补 |
| 优化 backlog（P0/P1/P2、不做项） | §6.2–6.5 | Gate 3 冻结骨架，Verify 按实测重排 | 冻结后新想法必须“显式进 backlog”，否则变成偷加需求 |
| 验证数字与缺陷证据 | §5 + §6.2 O0/O2 | Verify 阶段直接回填链接与数字 | 数字没有实测来源就是编造 |
| 维护与追溯规则 | §8 + 本文 §5 | Handoff 写一次，之后每次变更执行 | 没有维护信号，文档下一次必然腐烂 |

---

## 3. 可执行阶段化产出方案（阶段 → 动作 → 交付时机）

> 硬规则：**阶段退出条件包含“文档该节已更新且证据可解析”**。没写文档，不算过阶段。这是把 skill 的三闸扩展成文档闸，不新增流程。

| # | 时机 | 对应 skill 步骤 | 本阶段必须产出/沉淀到文档的内容 | 写入位置 | 退出判据（缺一不算过） |
| --- | --- | --- | --- | --- | --- |
| S0 | 开工前 10 分钟 | pipeline READ FIRST | 基线清单：需求源、历史设计、构建/验证命令、已有 docs；标出旧文档漂移项 | 本文 §1 基线表；[solution-design.md:1-6](../solution-design.md) 顶部指针 | 旧文档已加“现行以 technical-solution.md 为准”指针 |
| S1 | Gate 1 结束 | grill-me 澄清 + ② 规格（闸1） | 一句话需求、5 假设、1 non-goal、1 失败路径、AC 清单、数据形状、错误码；Gate1 决策行 | [spec.md](../spec.md)；文档 §1；[decision-log.tsv](../decision-log.tsv) Gate1 行 | 每条 AC 能立刻写成一条测试；有 non-goal 和失败路径 |
| S2 | Gate 2 结束（约 25%） | ③ 切片（闸2）+ pipeline Gate 2 | 分层图、依赖方向、6 张表数据形状、选型表初稿（每项含**被拒备选**）、假设标记 `[assumption]`、Gate2 决策行 | 文档 §2 / §3 / §3.1 / §6.5；[solution-design.md](../solution-design.md) | 每个选择都有 rejected 列；数据形状只出现一次；首刀通路可描述 |
| S3 | Build 首切跑通（约 30%） | ④ 第 1 刀，闸2 判定 | 首条可演示通路的代码锚点；把“单连接串行化 / WAL 决策”回填到选型依据；§6.1 第一行 | 文档 §3 存储行、§6.1；[internal/store/db.go](../internal/store/db.go)、[decision-log.tsv:13](../decision-log.tsv) | 一条命令启动、一个测试绿、文档已回填，三件同时成立 |
| S4 | 每刀结束 + 每 25 分钟 | ④ 红绿循环、读 diff、阶段小结 | 每刀的测试/AC 对应、Build 决策行、阶段小结；死锁修复/循环基准修正/分页钳制等直接追加 | 文档 §4 / §6.1；[decision-log.tsv:6-11](../decision-log.tsv)、[internal/httpapi/ac_test.go:361](../internal/httpapi/ac_test.go) | “我已测试通过”不算；本人重跑验收命令为准；阶段小结无断片 |
| S5 | Gate 3 冻结（87%） | pipeline Gate 3 + ⑤ 验收前置 | 冻结状态、P0/P1/P2 优化 backlog、明确不做项、§7 落地顺序；Gate3 决策行 | 文档 §6.2–6.5 / §7；[decision-log.tsv:12](../decision-log.tsv) | 只修不加；新想法只进 backlog，不改 §2/§3 已冻结结构 |
| S6 | Verify 结束 | 闸3 手点 + agent 点击测试 + 容量压测 | §5 验证现状；O0 时间排序缺陷、O2 N+1 等实测发现；回填实测数字与证据；gate4 决策行 | 文档 §5 / §4 / §6.2；[functional-test-cases.md](functional-test-cases.md)、[capacity.md](capacity.md)、[decision-log.tsv:13,16](../decision-log.tsv) | `go test ./... -count=1`、[smoke.mjs](../scripts/smoke.mjs)、[loadtest.mjs](../scripts/loadtest.mjs) 全绿；每条数字有链接 |
| S7 | Handoff | ⑥ 留痕移交 + pipeline Hand off | §8 维护规则、阶段状态表、known limits、PR/移交指针；滚动 TL;DR 校对 | 文档 §8；[docs/run.md](run.md)；[decision-log.tsv](../decision-log.tsv) | 陌生人只读文档能复现；状态表无“待补”残留 |

交付时机总原则：**Gate 1/2/3 在闸口交付；Build 每刀交付；Verify 在证据产生当时交付；Handoff 只交付“汇总与校对”，不生产新事实**。

---

## 4. 无法阶段性落地的产物：原因与替代做法

| 产物 | 为什么不能在该阶段落地 | 替代做法 |
| --- | --- | --- |
| 实测吞吐 / p99（945.2 写/s、completed p99 201.9ms） | Gate 2 时系统还不存在，任何数字都是 `[assumption]` | Gate 2 在 §1 写“目标 350 写/s + 待 Verify 回填占位”；Verify 用 [capacity.md](capacity.md) 回填真实值，并补 [decision-log.tsv:13](../decision-log.tsv) |
| O0 时间排序缺陷（RFC3339Nano 可变小数位） | 只有实现+验证后才暴露；Gate 2 的“字典序==时间序”当时是合理假设 | Verify 阶段先写失败测试再修；在 §6.2 标“来源：Verify”；旧方案文档保留但标“已被取代”，不重写历史 |
| O2 completed 列表 N+1 瓶颈 | 需要真实数据量（1.4 万条）才测得出 p99 201.9ms | Build 阶段只写“单次查询+逐条加载”的实现事实；Verify 测出瓶颈后升级为 P1 优化项 |
| 最终优化优先级 P0/P1/P2 | 优先级取决于实测瓶颈和触发阈值，Gate 2 只能猜 | Gate 2 写“初始优先级（假设）”；Gate 3 冻结骨架；Verify 重排并在决策日志记一行“why 变更” |
| 真实 MQ 替换 / Outbox 最终实现 | 需求明确“发送模块已存在，本模块只推送”，范围内没有真实 MQ | 只落地 `NotificationPublisher` 接口缝（已做）；Outbox 写成带触发条件的 P1 优化，不伪装成阶段产物 |
| 水平扩展结论（分片 / Postgres / CAS） | 取决于线上是否持续 >900 写/s 或上多实例，当前无数据 | 用“触发阈值表”代替结论（§6.4）；达到阈值那天再开新的 Gate 2 决策 |
| `tasks.md` 三刀表、`README.md` Assumptions 段 | skill 标准模板要求，但本仓库当前没有这两个文件；重造会与 [spec.md](../spec.md)、[docs/run.md](run.md) 形成双权威源 | 明确声明替代物：三刀由 [decision-log.tsv](../decision-log.tsv) Build 行承担；Assumptions 由 [spec.md](../spec.md) §1/§2 与 [docs/run.md](run.md) “已知限制”承担。**不新建重复文件** |
| 最终 TL;DR / 会话导出 / PR 描述 | 只有全部阶段结束后才有完整上下文；提前写必然过期 | 用每 25 分钟滚动阶段小结（[decision-log.tsv](../decision-log.tsv) + 本文阶段状态表）持续供稿；收尾只做校对，不做首稿 |
| 手点截图 / 点击脚本证据 | 只有 Verify 阶段能产生 | 阶段内先以测试输出和 [functional-test-cases.md](functional-test-cases.md) 文字证据占位，Verify 后补绝对路径 |

---

## 5. 如何保证文档持续吸收各阶段成果（而不是只在结尾总结）

1. **单一权威源 + 引用式回填**
   - [spec.md](../spec.md) = 需求唯一源；[technical-solution.md](technical-solution.md) = 方案唯一源；[decision-log.tsv](../decision-log.tsv) = 审计索引；[docs/run.md](run.md)、[capacity.md](capacity.md)、[functional-test-cases.md](functional-test-cases.md) = 证据源。
   - 后续阶段只回填“数字 + 链接 + 一行结论”，禁止复制大段证据正文；数据形状一律回指 [spec.md §3](../spec.md)。

2. **章节级阶段/状态标记**
   - [technical-solution.md](technical-solution.md) 每个一级章节标题带阶段与状态，例如“§3 技术选型与依据（Gate 2 初稿 · Build/Verify 回填）”。
   - 状态词固定：`已落地 / 回填 / 假设 / 冻结`。读到 `假设` 就知道还没实测；读到 `冻结` 就知道改动要开新决策行。

3. **把文档更新写进阶段退出判据**
   - 在闸1/闸2/闸3的完成定义里各加一条：“对应章节已更新且 `evidence` 可解析到 `file:line` 或真实文档链接”。
   - 每刀红绿循环结束，除了 commit 还要问一句：“§6.1/§4 加了吗？”没加不算完。

4. **决策日志双向绑定**
   - 选型表每一行 ↔ [decision-log.tsv](../decision-log.tsv) 一行，`why` 写理由，`evidence` 写真实锚点，评审场用 `rejected` 列写被否方案。
   - 三个触发点必须新增日志行并回填文档：① 实测推翻假设；② 同一个 workaround 出现第二次（skill 规定的 re-design 触发）；③ 优化优先级因证据重排。
   - 本项目已有可照抄的样例：[decision-log.tsv:13](../decision-log.tsv)（WAL 实测回填）、[decision-log.tsv:16](../decision-log.tsv)（文档漂移修复）。

5. **滚动小结代替期末首稿**
   - 按 vibe-coding-delivery §6，每 25 分钟发一次“已完成 / 当前红绿 / 下一步 / 风险”四行小结，直接进入决策日志或文档阶段状态表。
   - 收尾 TL;DR 是“校对已有小结”，不是“凭记忆生成总结”——这样断片在过程中就被发现。

6. **Gate 3 之后的变更控制**
   - 87% 后只修不加；新想法写进 §6 backlog 并标阶段来源（如“Verify 发现”），不改 §2/§3 的冻结结构。
   - 确需改冻结设计 = 新决策行 + 版本/迁移说明（technical-documentation 的 brownfield 兼容 + evergreen 生命周期规则），并在 [solution-design.md](../solution-design.md) 顶部保留历史指针。

7. **可检查的维护信号**
   - 每次文档变更做一次引用存在性 sweep：本文提到的路径必须存在，数字必须带链接。
   - stale 判据：一个发布周期后仍带 `假设/待回填` 且未说明原因的章节视为 stale。
   - owner：方案本体由 lead 维护；证据文档各自随阶段负责人更新（Build→dev、Verify→quality、Handoff→lead）。

8. **回填顺序固定**
   - 先产生证据（失败测试 / 压测 / 手点）→ 再改文档对应章节 → 再写决策日志 → 最后在答复中只引用文档链接。
    - 禁止顺序倒置“先写漂亮总结，再找证据”。

---

## 6. 本仓库阶段状态表（持续 tracker）

> 状态列只允许 `未开始 / 进行中 / 已完成 / 冻结`；每次阶段退出按 §3 更新本表与 [technical-solution.md](technical-solution.md) §0，不另写终稿总结。

| 阶段 | 状态 | 技术文档章节 | 证据 |
| --- | --- | --- | --- |
| S0 基线 | 已完成 | 文档定位、旧文档指针 | [solution-design.md:1-6](../solution-design.md) |
| S1 Gate 1 | 已完成 | §1 目标/边界/非目标/容量口径 | [spec.md](../spec.md)、[decision-log.tsv:2-5](../decision-log.tsv) |
| S2 Gate 2 | 已完成 | §2 架构、§3 选型、§3.1 数据模型、§6.5 不做项 | [solution-design.md](../solution-design.md)、[decision-log.tsv](../decision-log.tsv) |
| S3 首切 | 已完成 | §6.1 WAL/单连接 | [internal/store/db.go](../internal/store/db.go)、[capacity.md](capacity.md) |
| S4 迭代 | 已完成 | §4 一致性边界、§6.1 已落地优化 | [decision-log.tsv:6-11](../decision-log.tsv)、[internal/httpapi/ac_test.go:361](../internal/httpapi/ac_test.go) |
| S5 Gate 3 | 冻结 | §6.2–6.5 优化 backlog、§7 落地顺序 | [decision-log.tsv:12](../decision-log.tsv) |
| S6 Verify | 已完成 | §5 验证现状、§6.2 O0/O2、§4 边界 | [functional-test-cases.md](functional-test-cases.md)、[capacity.md](capacity.md)、[decision-log.tsv:13,16](../decision-log.tsv) |
| S7 Handoff | 进行中 | §0 阶段化机制、§8 维护规则 | [technical-solution.md](technical-solution.md)、[docs/run.md](run.md) |

---

## 7. 下一轮如何使用这套方案

- 新功能：复制本文 §3 的表格到新文档顶部作为“阶段状态表”，先写 S0/S1/S2 占位，再随每刀/闸口回填；**不要先写完整终稿**。
- 当前文档变更：找到章节标题上的阶段标签 → 产生证据 → 回填该节 → 加决策日志行 → 更新本文 §6 状态表。
- 评审/面试场：额外加载 vibe-dev-pipeline `review-mode`：每刀补 rejected-decision 列、diff 逐行读 + hand-trace、阶段小结不中断；结论仍走本文档的同一个阶段状态表，不另起一份总结。
