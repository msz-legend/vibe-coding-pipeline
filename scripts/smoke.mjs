#!/usr/bin/env node
// Task Service 端到端冒烟测试：零第三方依赖，只使用 Node 内置 fetch。
// 用法：先启动服务，再运行 `node scripts/smoke.mjs`（可用 BASE_URL 覆盖地址）。

const BASE_URL = (process.env.BASE_URL || 'http://127.0.0.1:18080').replace(/\/$/, '');

let passed = 0;
const failures = [];

function ok(name) {
  passed++;
  console.log(`  ok  ${name}`);
}
function assert(condition, name, detail) {
  if (condition) {
    ok(name);
  } else {
    const msg = `${name}${detail ? ' — ' + detail : ''}`;
    failures.push(msg);
    console.error(`  FAIL ${msg}`);
  }
}

async function api(method, path, { user, body } = {}) {
  const headers = {};
  if (user) headers['X-User-Id'] = user;
  if (body !== undefined) headers['Content-Type'] = 'application/json';
  let resp;
  try {
    resp = await fetch(`${BASE_URL}${path}`, {
      method,
      headers,
      body: body === undefined ? undefined : JSON.stringify(body),
    });
  } catch (err) {
    throw new Error(`${method} ${path} 网络请求失败: ${err.message}`);
  }
  let data = null;
  const text = await resp.text();
  if (text) {
    try {
      data = JSON.parse(text);
    } catch {
      data = null;
    }
  }
  return { status: resp.status, data, text };
}

async function expectStatus(method, path, opts, want, name) {
  const res = await api(method, path, opts);
  assert(res.status === want, name, `期望 HTTP ${want}，实际 ${res.status}，body=${res.text}`);
  return res;
}

// 短前缀让每次运行产生的标题唯一，避免历史 DB 干扰断言（如 notification 文案）。
const RUN = Date.now().toString(36);
const title = (s) => `smoke-${RUN}-${s}`;
const future = (minutes) => new Date(Date.now() + minutes * 60_000).toISOString();

async function notifications() {
  const res = await expectStatus('GET', '/api/dev/notifications', {}, 200, '查询通知列表返回 200');
  const items = res.data?.items;
  if (!Array.isArray(items)) throw new Error('/api/dev/notifications 返回缺少 items 数组');
  return items;
}
function findNotice(items, text, toUserId) {
  return items.find((m) => m.text === text && m.toUserId === toUserId);
}

async function main() {
  console.log(`BASE_URL=${BASE_URL}`);

  // 1. 健康检查
  console.log('\n[1] 健康检查');
  const health = await expectStatus('GET', '/api/health', {}, 200, 'GET /api/health 返回 200');
  assert(health.data?.status === 'ok', 'health 返回 status=ok', JSON.stringify(health.data));

  // 2. 创建普通 task：2 个参与人（alice 创建人 + bob），bob 配 10 分钟提醒
  console.log('\n[2] 创建普通 task（创建人自动入参与人）');
  const normalTitle = title('normal');
  const created = await expectStatus(
    'POST',
    '/api/tasks',
    {
      user: 'alice',
      body: {
        title: normalTitle,
        endTime: future(60),
        participants: [{ userId: 'bob', reminders: [10] }],
      },
    },
    201,
    '创建普通 task 返回 201',
  );
  const id = created.data?.id;
  assert(Boolean(id), '创建返回 task id', JSON.stringify(created.data));
  const participants = created.data?.participants || [];
  assert(participants.length === 2, '参与人共 2 人（含创建人）', JSON.stringify(participants));
  assert(participants[0]?.userId === 'alice', '创建人 alice 自动入参与人且排首位', JSON.stringify(participants));
  assert(
    participants.some((p) => p.userId === 'bob' && Array.isArray(p.reminders) && p.reminders.includes(10)),
    'bob 的提醒配置为 10 分钟',
    JSON.stringify(participants),
  );

  // 再创建两条用于排序验证：early（endTime 更早）、noend（无 endTime）
  const early = await expectStatus(
    'POST',
    '/api/tasks',
    { user: 'alice', body: { title: title('early'), endTime: future(20) } },
    201,
    '创建 early task 返回 201',
  );
  await expectStatus(
    'POST',
    '/api/tasks',
    { user: 'alice', body: { title: title('noend') } },
    201,
    '创建无 endTime 的 task 返回 201',
  );

  // 3. pending 列表：条数与排序（有 endTime 按 endTime 升序在前，无 endTime 在后）
  console.log('\n[3] pending 列表与排序');
  const pending = await expectStatus(
    'GET',
    '/api/users/alice/tasks?status=pending&limit=50&offset=0',
    {},
    200,
    'GET pending 列表返回 200',
  );
  const mine = (pending.data?.items || []).filter((t) => (t.title || '').startsWith(`smoke-${RUN}-`));
  assert(mine.length === 3, 'pending 含本次创建的 3 条 task', JSON.stringify(mine.map((t) => t.title)));
  assert(mine[0]?.title === early.data?.title, 'pending 第一条是 endTime 最早的 early', JSON.stringify(mine.map((t) => t.title)));
  assert(
    mine[1]?.title === normalTitle && mine[2]?.title === title('noend'),
    'pending 顺序为 early → normal → noend',
    JSON.stringify(mine.map((t) => t.title)),
  );
  assert(pending.data?.total >= 3, 'pending 返回 total 字段且不少于 3', JSON.stringify(pending.data?.total));

  // 4. bob 完成任务 → 5. 完成通知文案与接收人 → 6. completed 列表新增一条
  console.log('\n[4] bob 完成 task、校验通知与 completed 列表');
  await expectStatus(
    'POST',
    `/api/tasks/${id}/completion`,
    { user: 'bob', body: {} },
    200,
    'bob 完成普通 task 返回 200',
  );
  const afterCompleteNotices = await notifications();
  assert(
    Boolean(findNotice(afterCompleteNotices, `bob 完成了 task ${normalTitle}`, 'alice')),
    '完成通知文案为「bob 完成了 task <title>」且 toUserId=alice',
    JSON.stringify(afterCompleteNotices),
  );
  const completed = await expectStatus(
    'GET',
    '/api/users/bob/tasks?status=completed&limit=50&offset=0',
    {},
    200,
    'GET completed 列表返回 200',
  );
  const completedMine = (completed.data?.items || []).filter((r) => r.taskTitle === normalTitle);
  assert(completedMine.length === 1, 'completed 列表出现 1 条完成记录', JSON.stringify(completed.data?.items));
  assert(completedMine[0]?.completedBy === 'bob', '完成记录的 completedBy=bob', JSON.stringify(completedMine[0]));
  const pendingAfterComplete = await expectStatus(
    'GET',
    '/api/users/alice/tasks?status=pending',
    {},
    200,
    '完成后 pending 列表返回 200',
  );
  assert(
    !(pendingAfterComplete.data?.items || []).some((t) => t.id === id),
    '普通 task 完成后不再出现在 pending',
    id,
  );

  // 7. 删除 task：通知参与人且排除操作人
  console.log('\n[5] 删除 task 并校验通知排除操作人');
  const delTitle = title('delete');
  const toDelete = await expectStatus(
    'POST',
    '/api/tasks',
    {
      user: 'alice',
      body: {
        title: delTitle,
        endTime: future(90),
        participants: [{ userId: 'bob' }, { userId: 'carol' }],
      },
    },
    201,
    '创建待删除 task 返回 201',
  );
  const delId = toDelete.data?.id;
  await expectStatus('DELETE', `/api/tasks/${delId}`, { user: 'alice' }, 204, '创建人删除 task 返回 204');
  const deleteNotices = (await notifications()).filter((m) => m.text === `task ${delTitle} 已删除`);
  assert(deleteNotices.length === 2, '删除通知发给 2 名参与人', JSON.stringify(deleteNotices));
  assert(
    deleteNotices.some((m) => m.toUserId === 'bob') && deleteNotices.some((m) => m.toUserId === 'carol'),
    '删除通知的接收人为 bob 与 carol',
    JSON.stringify(deleteNotices),
  );
  assert(!deleteNotices.some((m) => m.toUserId === 'alice'), '删除通知不含操作人 alice', JSON.stringify(deleteNotices));

  // 8. cron task：创建时有 endTime；完成后仍在 pending 且 completed 加一条
  console.log('\n[6] cron 循环 task');
  const cronTitle = title('cron');
  const cronTask = await expectStatus(
    'POST',
    '/api/tasks',
    {
      user: 'alice',
      body: {
        title: cronTitle,
        cron: '0 9 * * MON-FRI',
        participants: [{ userId: 'bob' }],
      },
    },
    201,
    '创建 cron task 返回 201',
  );
  const cronId = cronTask.data?.id;
  const firstEnd = cronTask.data?.endTime;
  assert(Boolean(firstEnd), 'cron task 创建时即带 endTime（首期）', JSON.stringify(cronTask.data));
  assert(cronTask.data?.cron === '0 9 * * MON-FRI', 'cron 表达式原样保存', JSON.stringify(cronTask.data));
  const comp = await expectStatus(
    'POST',
    `/api/tasks/${cronId}/completion`,
    { user: 'bob', body: {} },
    200,
    '完成 cron task 返回 200',
  );
  assert(Boolean(comp.data?.nextEndTime), '完成响应含 nextEndTime', JSON.stringify(comp.data));
  assert(comp.data?.nextEndTime !== firstEnd, 'nextEndTime 已推进到下一期', `${firstEnd} -> ${comp.data?.nextEndTime}`);
  const pendingCron = await expectStatus('GET', '/api/users/alice/tasks?status=pending', {}, 200, 'cron 完成后 pending 列表返回 200');
  const cronInPending = (pendingCron.data?.items || []).filter((t) => t.id === cronId);
  assert(cronInPending.length === 1, 'cron task 完成后仍留在 pending 且仅 1 条', JSON.stringify(cronInPending));
  assert(cronInPending[0]?.endTime !== firstEnd, 'pending 中 cron 的 endTime 已推进', JSON.stringify(cronInPending[0]));
  const completedCron = await expectStatus('GET', '/api/users/bob/tasks?status=completed', {}, 200, 'cron 完成后 completed 列表返回 200');
  const cronCompleted = (completedCron.data?.items || []).filter((r) => r.taskTitle === cronTitle);
  assert(cronCompleted.length === 1, 'cron 完成一次后 completed 新增 1 条', JSON.stringify(completedCron.data?.items));

  // 9. 手动 tick 触发提醒：注入未来 now，满足 now >= endTime - 10 分钟
  console.log('\n[7] 手动 tick 触发提醒');
  const reminderTitle = title('reminder');
  const end = new Date(Date.now() + 60 * 60_000); // 1 小时后结束
  const reminderTask = await expectStatus(
    'POST',
    '/api/tasks',
    {
      user: 'alice',
      body: {
        title: reminderTitle,
        endTime: end.toISOString(),
        participants: [{ userId: 'bob', reminders: [10] }],
      },
    },
    201,
    '创建带提醒的 task 返回 201',
  );
  const beforeTick = await notifications();
  assert(
    !findNotice(beforeTick, `task ${reminderTitle} 即将结束`, 'bob'),
    'tick 前尚无提醒通知',
    JSON.stringify(beforeTick),
  );
  const at = new Date(end.getTime() - 10 * 60_000 + 1000); // 阈值后 1 秒
  await expectStatus(
    'POST',
    '/api/dev/reminders/tick',
    { body: { now: at.toISOString() } },
    200,
    '手动 tick 返回 200',
  );
  const afterTick = await notifications();
  assert(
    Boolean(findNotice(afterTick, `task ${reminderTitle} 即将结束`, 'bob')),
    '手动 tick 触发「task <title> 即将结束」提醒给 bob',
    JSON.stringify(afterTick),
  );
  // 幂等：同一 now 再 tick 不重复推送
  await expectStatus('POST', '/api/dev/reminders/tick', { body: { now: at.toISOString() } }, 200, '重复 tick 返回 200');
  const afterTickTwice = await notifications();
  const reminderCount = afterTickTwice.filter(
    (m) => m.text === `task ${reminderTitle} 即将结束` && m.toUserId === 'bob' && m.taskId === reminderTask.data?.id,
  ).length;
  assert(reminderCount === 1, '同一去重键重复 tick 不重复推送', `count=${reminderCount}`);
}

main()
  .then(() => {
    console.log('\n================ PASS ================');
    console.log(`PASS: ${passed} 项断言全部通过（BASE_URL=${BASE_URL}）`);
  })
  .catch((err) => {
    const msg = err instanceof Error ? err.message : String(err);
    console.error(`\nFAIL: 冒烟脚本异常终止: ${msg}`);
    process.exitCode = 1;
  })
  .finally(() => {
    if (failures.length > 0) {
      console.error(`FAIL: ${failures.length} 项断言失败：`);
      for (const f of failures) console.error(`  - ${f}`);
      process.exitCode = 1;
    }
  });
