import { test } from 'node:test';
import assert from 'node:assert/strict';
import { formatBeijingShortTime } from '../app/utils/formatBeijingTime.ts';

test('compact timestamps use Beijing time and omit years and seconds', () => {
  assert.equal(formatBeijingShortTime('2026-10-28T09:17:39Z'), '10/28 17:17');
  assert.equal(formatBeijingShortTime('2026-10-28T18:30:01Z'), '10/29 02:30');
});

test('compact timestamps preserve missing and invalid fallbacks', () => {
  assert.equal(formatBeijingShortTime(null), '—');
  assert.equal(formatBeijingShortTime('invalid'), '—');
});
