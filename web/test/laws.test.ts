import { test } from "node:test";
import assert from "node:assert/strict";
import { applyFilter, lawIdOf, matchLaws } from "../src/filter.ts";
import { lawNote } from "../src/laws.ts";
import type { Row } from "../src/data.ts";

const laws: [string, string][] = [["雇用保険法第62条", "349AC0000000116"], ["雇用保険法", "349AC0000000116"], ["雇用保険法施行規則", "350M50002000003"], ["雇用保険法", ""]];

test("lawIdOf accepts only a complete law id, in any width or case", () => {
  assert.equal(lawIdOf(" ３４９ac0000000116 "), "349AC0000000116");
  for (const q of ["349AC", "雇用保険法", "", "349AC0000000116_20240101"]) assert.equal(lawIdOf(q), "");
});

test("matchLaws matches a law id exactly and a name partially", () => {
  assert.deepEqual([...matchLaws(laws, "349AC0000000116")], [0, 1]);
  assert.deepEqual([...matchLaws(laws, "雇用 保険法")], [0, 1, 2, 3]);
  assert.deepEqual([...matchLaws(laws, "施行規則")], [2]);
  assert.equal(matchLaws(laws, "349AC").size, 0);
  assert.equal(matchLaws(laws, "　").size, 0);
});

test("applyFilter keeps rows with any of the matched laws and combines with other filters", () => {
  const rows = [{ id: "1", name: "甲", ministry: "A", laws: [1, 2] }, { id: "2", name: "乙", ministry: "B", laws: [3] }, { id: "3", name: "丙", ministry: "A", laws: [] }] as unknown as Row[];
  const ids = (q: string, ministry = "") => applyFilter(rows, { ministry, laws: q ? matchLaws(laws, q) : undefined }).map((r) => r.id);
  assert.deepEqual(ids("349AC0000000116"), ["1"]);
  assert.deepEqual(ids("雇用保険法"), ["1", "2"]);
  assert.deepEqual(ids("雇用保険法", "B"), ["2"]);
  assert.deepEqual(ids("存在しない法"), []);
  assert.deepEqual(ids(""), ["1", "2", "3"]);
});

test("lawNote names the law and says what an id search misses", () => {
  assert.match(lawNote(laws, "349AC0000000116"), /349AC0000000116（雇用保険法）.*含まれない/);
  assert.match(lawNote(laws, "999AC0000000001"), /999AC0000000001が書かれた/);
  assert.match(lawNote(laws, "雇用"), /補いません/);
});
