import { test } from "node:test";
import assert from "node:assert/strict";
import {
  createTestDrafts,
  readTestDrafts,
} from "../app/utils/toolTestArguments.ts";
import {
  testFields,
  formatTestArguments,
} from "../app/utils/toolTestSchema.ts";

const schema = {
  type: "object",
  required: ["query"],
  properties: {
    query: { type: "string" },
    flag: { type: "boolean" },
    count: { type: "integer" },
    tags: { type: "array" },
    note: { type: "string" },
    mode: { type: "string", enum: ["fast", "safe"] },
  },
};
const fields = testFields(schema)!;
function form(value: Record<string, unknown>) {
  const state = createTestDrafts(value, fields);
  const raw = formatTestArguments(value, schema);
  return {
    ...state,
    raw,
    read: (edited = {}) =>
      readTestDrafts(raw, fields, state.drafts, state.present, edited),
  };
}
test("form roundtrip preserves zero, false, null, empty text and extra properties", () => {
  const value = {
    query: "",
    flag: false,
    count: 0,
    tags: null,
    note: "",
    mode: "fast",
    extra: { nested: [false] },
  };
  const state = form(value);
  assert.equal(state.needsJson, false);
  assert.deepEqual(state.read(), value);
});
test("optional fields are submitted on input and omitted when cleared", () => {
  const state = form({ query: "docs" });
  state.drafts.flag = "false";
  state.drafts.count = 0;
  state.drafts.tags = '["ui"]';
  assert.deepEqual(state.read(), {
    query: "docs",
    flag: false,
    count: 0,
    tags: ["ui"],
  });
  state.drafts.tags = "  ";
  assert.deepEqual(state.read({ tags: true }), {
    query: "docs",
    flag: false,
    count: 0,
  });
  const empty = form({ query: "docs", note: "" });
  assert.deepEqual(empty.read(), { query: "docs", note: "" });
  assert.deepEqual(empty.read({ note: true }), { query: "docs" });
});
test("enum values keep their original types and invalid drafts do not execute", () => {
  const state = form({ query: "docs", mode: "safe" });
  assert.equal(state.drafts.mode, "1");
  assert.deepEqual(state.read(), { query: "docs", mode: "safe" });
  state.drafts.mode = "1.5";
  assert.throws(() => state.read(), /mode/);
  state.drafts.mode = "1";
  state.drafts.count = "1.5";
  assert.throws(() => state.read(), /count/);
  state.drafts.count = "";
  state.drafts.flag = "null";
  assert.throws(() => state.read(), /flag/);
});
test("non-representable values stay in JSON instead of being coerced", () => {
  assert.equal(form({ query: null }).needsJson, true);
  assert.equal(form({ query: "docs", flag: 0 }).needsJson, true);
  assert.equal(form({ query: "docs", count: "3" }).needsJson, true);
  assert.equal(form({ query: "docs", mode: "unknown" }).needsJson, true);
});
test("special field names remain plain data without changing object prototypes", () => {
  const special = {
    type: "object",
    properties: JSON.parse(
      '{"__proto__":{"type":"string"},"constructor":{"type":"string"}}',
    ),
  };
  const specialFields = testFields(special)!;
  const value = JSON.parse('{"__proto__":"safe","constructor":"value"}');
  const state = createTestDrafts(value, specialFields);
  const result = readTestDrafts(
    "{}",
    specialFields,
    state.drafts,
    state.present,
    {},
  );
  assert.equal(Object.getPrototypeOf(result), Object.prototype);
  assert.deepEqual(result, value);
});
