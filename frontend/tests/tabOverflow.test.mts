import assert from "node:assert/strict";
import test from "node:test";
import { visibleTabCount } from "../app/utils/tabOverflow.ts";

test("tabs that exactly fit do not reserve a redundant overflow menu", () => {
  assert.equal(visibleTabCount([90, 100, 110], 300, 40), 3);
  assert.equal(visibleTabCount([90, 100, 110], 299, 40), 2);
});

test("narrowing progressively moves trailing tabs into the menu", () => {
  assert.equal(visibleTabCount([90, 100, 110], 240, 40), 2);
  assert.equal(visibleTabCount([90, 100, 110], 200, 40), 1);
  assert.equal(visibleTabCount([90, 100, 110], 100, 40), 0);
});

test("gaps participate in measurement and empty catalogs remain empty", () => {
  assert.equal(visibleTabCount([90, 100, 110], 304, 40, 2), 3);
  assert.equal(visibleTabCount([90, 100, 110], 303, 40, 2), 2);
  assert.equal(visibleTabCount([90, 100, 110], 233, 40, 2), 1);
  assert.equal(visibleTabCount([], 100, 40), 0);
});
