import assert from 'node:assert/strict';
import test from 'node:test';

// 纯函数放在 workbench.meeting.ts：api/workbench.ts 静态依赖 axios 与 i18n，
// 在 `tsx --test` 下（无 DOM、无 vite 别名）加载不起来，见该文件顶部说明。
import { meetingRecordingPath, meetingStatusKey, meetingStatusLabel } from './workbench.meeting';

const ALL_STATUSES = [
  'uploading', 'queued', 'preprocessing', 'transcribing',
  'summarizing', 'ready', 'partial', 'failed', 'cancelled',
] as const;

test('meetingRecordingPath 拼接不重复前缀', () => {
  assert.equal(meetingRecordingPath('r1'), '/api/v1/workbench/meeting-recordings/r1');
  assert.equal(meetingRecordingPath(), '/api/v1/workbench/meeting-recordings');
});

test('meetingStatusKey 覆盖全部状态且落在统一命名空间', () => {
  for (const status of ALL_STATUSES) {
    // 断言「键」而不是译文：译文随语言变化，键必须稳定且完整。
    assert.equal(meetingStatusKey(status), `workbench.meeting.status.${status}`);
  }
});

test('meetingStatusLabel 走注入的 translate，不硬编码中文', () => {
  for (const status of ALL_STATUSES) {
    const calls: string[] = [];
    // 假的 translate：回显键名，这样能验证「调用方决定的译文」被如实返回。
    const label = meetingStatusLabel(status, (key) => {
      calls.push(key);
      return `<${key}>`;
    });
    assert.deepEqual(calls, [`workbench.meeting.status.${status}`]);
    assert.equal(label, `<workbench.meeting.status.${status}>`);
  }
});

test('partial 是终态而不是错误，标签键单独存在', () => {
  assert.equal(meetingStatusKey('partial'), 'workbench.meeting.status.partial');
  assert.notEqual(meetingStatusKey('partial'), meetingStatusKey('failed'));
  assert.equal(meetingStatusLabel('partial', (key) => key), 'workbench.meeting.status.partial');
});
