import { test } from 'node:test';
import assert from 'node:assert/strict';
import { notificationPresentation } from '../app/utils/notificationPresentation.ts';

test('keeps initial, ongoing and recovered health events distinct', () => {
  assert.equal(notificationPresentation({ kind: 'health', phase: 'alert', subject: 'raw' }).title, '服务健康检查异常');
  assert.equal(notificationPresentation({ kind: 'health', phase: 'reminder', subject: 'raw' }).title, '服务仍未恢复');
  assert.equal(notificationPresentation({ kind: 'health', phase: 'recovery', subject: 'raw' }).title, '服务恢复正常');
});

test('only infers tool publication from explicit source markers', () => {
  assert.deepEqual(notificationPresentation({ kind: 'toolChange', phase: 'change', subject: '[MCP 工具新版本][待手动发布] test +1 ~2 -0' }), {
    title: '工具有更新，等待发布', changes: '新增 1 项 · 更新 2 项',
  });
  assert.equal(notificationPresentation({ kind: 'toolChange', phase: 'change', subject: '[MCP 工具新版本][已自动发布] test +0 ~1 -1' }).title, '工具更新已自动发布');
  assert.equal(notificationPresentation({ kind: 'toolChange', phase: 'change', subject: '[MCP 工具新版本] test' }).title, '发现工具新版本');
});

test('preserves unfamiliar events instead of guessing their meaning', () => {
  const source = { kind: 'future-event', phase: 'future-phase', subject: '原始标题' };
  assert.equal(notificationPresentation(source).title, source.subject);
  assert.equal(source.subject, '原始标题');
});
