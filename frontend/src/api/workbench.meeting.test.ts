import assert from 'node:assert/strict';
import test from 'node:test';

// 纯函数放在 workbench.meeting.ts：api/workbench.ts 静态依赖 axios 与 i18n，
// 在 `tsx --test` 下（无 DOM、无 vite 别名）加载不起来，见该文件顶部说明。
import { meetingRecordingPath, meetingStatusLabel } from './workbench.meeting';

test('meetingRecordingPath 拼接不重复前缀', () => {
  assert.equal(meetingRecordingPath('r1'), '/api/v1/workbench/meeting-recordings/r1');
  assert.equal(meetingRecordingPath(), '/api/v1/workbench/meeting-recordings');
});

test('meetingStatusLabel 覆盖全部状态', () => {
  for (const status of ['uploading', 'queued', 'preprocessing', 'transcribing',
    'summarizing', 'ready', 'partial', 'failed', 'cancelled'] as const) {
    assert.ok(meetingStatusLabel(status).length > 0, status);
  }
});

test('partial 不是错误而是终态', () => {
  assert.equal(meetingStatusLabel('partial'), '部分完成');
});
