import { test } from "node:test";
import assert from "node:assert/strict";
import { decodeRow, loopFor, loopSheets, reflectionIn, type Meta, type RawRow } from "../src/data.ts";

const meta = { sheetYear: 2026, ministries: ["A省"], categories: [""], reflections: ["縮減", "現状通り", "廃止"], signals: [], sheetYears: [2024, 2025, 2026] } as unknown as Meta;
const raw = (o: Partial<RawRow>): RawRow => ({ id: "1", n: "x", m: 0, c: 0, rf: 1, yr: [], ...o });

test("decodeRow reads past loops", () => {
  const r = decodeRow(raw({ pr: 3, pi: 50, ni: 60, lv: 3, pl: [[2024, 1, 100, null, 0]] }), meta);
  assert.deepEqual(r.pastLoops, [{ sheet: 2024, reflection: "縮減", initial: 100, nextInitial: null, verdict: 0 }]);
});

test("loopFor picks the previous loop from pr/pi and older ones from pl", () => {
  const r = decodeRow(raw({ pr: 3, pi: 50, ni: 60, lv: 3, pl: [[2024, 1, 100, 120, 3]] }), meta);
  assert.deepEqual(loopFor(r, 2025), { sheet: 2025, reflection: "廃止", initial: 50, nextInitial: 60, verdict: 3 });
  assert.deepEqual(loopFor(r, 2024), { sheet: 2024, reflection: "縮減", initial: 100, nextInitial: 120, verdict: 3 });
  assert.equal(loopFor(r, 2023), null);
  assert.equal(reflectionIn(r, 2026), "現状通り");
  assert.equal(reflectionIn(r, 2025), "廃止");
  assert.equal(reflectionIn(r, 2024), "縮減");
});

test("loopFor on a row whose latest sheet is older", () => {
  // 2025 年度シートまでの事業: pr などは 2024→2025 のループ
  const r = decodeRow(raw({ sy: 2025, pr: 1, pi: 100, ni: 150, lv: 3 }), meta);
  assert.equal(loopFor(r, 2025), null);
  assert.deepEqual(loopFor(r, 2024), { sheet: 2024, reflection: "縮減", initial: 100, nextInitial: 150, verdict: 3 });
});

test("loopFor is null without a previous loop", () => {
  assert.equal(loopFor(decodeRow(raw({}), meta), 2025), null);
});

test("loopSheets lists years whose next sheet is also present", () => {
  assert.deepEqual(loopSheets(meta), [2024, 2025]);
  assert.deepEqual(loopSheets({ ...meta, sheetYears: [2024, 2026] }), []);
  assert.deepEqual(loopSheets({ ...meta, sheetYears: [2026] }), []);
});
