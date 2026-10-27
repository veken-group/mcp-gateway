import { test } from "node:test";
import assert from "node:assert/strict";
import {
  formatTestArguments,
  parseTestArguments,
  testFields,
} from "../app/utils/toolTestSchema.ts";

const schema = {
  type: "object",
  required: ["query"],
  properties: {
    query: { type: "string" },
    tags: { type: "array" },
    enabled: { type: "boolean" },
    count: { type: "integer" },
    note: { type: "string" },
  },
};
test("optional examples are visible but omitted until uncommented", () => {
  const text = formatTestArguments({ query: "docs" }, schema);
  assert.match(text, /\/\/ "tags": \[\], \/\/ 可选/);
  assert.deepEqual(parseTestArguments(text), { query: "docs" });
  const edited = text.replace('// "tags": [],', '"tags": ["ui"],');
  assert.deepEqual(parseTestArguments(edited), { query: "docs", tags: ["ui"] });
});
test("roundtrip preserves explicit false, zero, empty string, null and unknown fields", () => {
  const value = {
    query: "",
    tags: null,
    enabled: false,
    count: 0,
    note: "",
    extra: { nested: [null, false] },
  };
  assert.deepEqual(
    parseTestArguments(formatTestArguments(value, schema)),
    value,
  );
});
test("comments and trailing commas do not corrupt string content", () => {
  assert.deepEqual(
    parseTestArguments(`{
    // optional URL
    "url": "https://example.test/a//b/*c*/",
    "quoted": "a\\\"//b",
    /* multiline
       comment */
    "list": [1,2,],
  }`),
    { url: "https://example.test/a//b/*c*/", quoted: 'a"//b', list: [1, 2] },
  );
  assert.deepEqual(parseTestArguments('{"value": ",] ,}",}'), {
    value: ",] ,}",
  });
});
test("invalid JSON and non-object arguments are still rejected", () => {
  for (const value of [
    "[]",
    "null",
    "1",
    '{"x":1/* unfinished',
    '{"x":1 2}',
    '{"x":"bad}',
  ])
    assert.throws(() => parseTestArguments(value));
});

test("JSON fields follow form order with interleaved optional examples", () => {
  const orderedSchema = {
    type: "object",
    required: ["query"],
    properties: {
      tags: { type: "array" },
      query: { type: "string" },
      enabled: { type: "boolean" },
      count: { type: "integer" },
    },
  };
  const value = { count: 0, query: "docs", extra: false, enabled: false };
  const text = formatTestArguments(value, orderedSchema);
  const names = [...text.matchAll(/^  (?:\/\/ )?"([^"\n]+)":/gm)].map(
    (match) => match[1],
  );
  assert.deepEqual(names, [
    ...testFields(orderedSchema)!.map((field) => field.name),
    "extra",
  ]);
  assert.deepEqual(parseTestArguments(text), value);
});

test("comment support does not allow empty items or comma-only containers", () => {
  for (const text of [
    "{,}",
    '{"value":,}',
    '{"value":[,]}',
    '{"value":[1,,]}',
    '{"value":1,,}',
  ]) {
    assert.throws(() => parseTestArguments(text));
  }
});
