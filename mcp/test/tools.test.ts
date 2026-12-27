import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { Cache, DataMissingError, type Store } from "../src/data.ts";
import { MAX_ITEMS, MAX_LIMIT, MAX_REASON_CONTRACTS, NotFoundError, getLifecycle, getProject, searchProjects, terms } from "../src/tools.ts";

// testdata（2024・2025・2026）を zailoop build --json-out で書き出したもの（Go の TestMCPFixture が最新かを確かめる）
const FIXTURE = join(import.meta.dirname, "fixtures", "data", "v1");

function fileStore(dir: string): Store {
  return {
    async get<T>(path: string): Promise<T | null> {
      try {
        return JSON.parse(await readFile(join(dir, path), "utf8")) as T;
      } catch (e) {
        if ((e as NodeJS.ErrnoException).code === "ENOENT") return null;
        throw e;
      }
    },
  };
}

const cache = () => new Cache(fileStore(FIXTURE));

function assertProvenance(v: { attribution: string; disclaimer: string; generated: string }) {
  assert.match(v.attribution, /行政事業レビュー見える化サイトのデータを加工して作成/);
  assert.match(v.disclaimer, /非公式/);
  assert.ok(v.generated);
}

test("terms splits on spaces, normalizes width and case, and drops duplicates", () => {
  assert.deepEqual(terms("  医療ＤＸ　法教育 医療dx "), ["医療dx", "法教育"]);
  assert.deepEqual(terms("a b c d e f g"), ["a", "b", "c", "d", "e"]);
  assert.deepEqual(terms("   "), []);
});

test("search finds by name and by purpose, name matches first", async () => {
  const r = await searchProjects(cache(), { query: "法教育" });
  assertProvenance(r);
  assert.ok(r.total >= 1);
  const hit = r.results.find((h) => h.id === "884");
  assert.ok(hit, "884 法教育の推進 should be found");
  assert.ok(hit.matchedIn.includes("name"));
  assert.equal(hit.url, "https://zailoop.kwrkb.com/p/884.html");
  // 一覧と同じ値（index.json）を返す。計算し直さない
  const index = JSON.parse(await readFile(join(FIXTURE, "index.json"), "utf8"));
  const row = index.rows.find((x: any) => x.id === "884");
  assert.equal(hit.current, row.current);
  assert.equal(hit.executed, row.executed);
  assert.equal(hit.execRate, row.execRate);
  assert.equal(hit.unused, row.unused);
  assert.deepEqual(hit.signals.map((s) => s.code), row.signals);
  for (const s of hit.signals) assert.ok(s.label && s.label !== s.code);
  assert.equal(r.results[0].matchedIn.includes("name"), true);
});

test("search with no hits returns an empty list, not an error", async () => {
  const r = await searchProjects(cache(), { query: "存在しない語ｘｙｚ" });
  assert.equal(r.total, 0);
  assert.deepEqual(r.results, []);
  assert.equal(r.nextOffset, null);
  assertProvenance(r);
});

test("search excerpts preserve the original match in each field, including late normalized terms", async () => {
  const summary = "概要".repeat(200) + "医療ＤＸとﾊﾟｲﾛｯﾄ事業";
  const base = fileStore(FIXTURE);
  const c = new Cache({ async get<T>(path: string) {
    if (path !== "search.json") return base.get<T>(path);
    return { rows: [{ id: "884", names: ["法教育"], purpose: "別の目的", ministry: "", bureau: "", summary }] } as T;
  } });
  for (const term of ["医療dx", "パイロット"]) {
    const page = await searchProjects(c, { query: "法教育 " + term });
    const hit = page.results[0];
    assert.deepEqual(hit.matchedIn, ["name", "summary"]);
    assert.equal(hit.matches[0].excerpt, "法教育");
    const m = hit.matches[1];
    assert.equal(m.field, "summary");
    assert.equal(m.term, term);
    assert.ok(m.excerpt.includes(term === "医療dx" ? "医療ＤＸ" : "ﾊﾟｲﾛｯﾄ"));
    assert.ok(summary.includes(m.excerpt) && m.excerpt.length <= 160);
  }
  const only = await searchProjects(c, { query: "医療dx" });
  assert.deepEqual(only.results[0].matches.map((m) => m.field), ["summary"]);
});

test("search requires every term (AND) and filters by ministry", async () => {
  const all = await searchProjects(cache(), { query: "事業", limit: MAX_LIMIT });
  assert.ok(all.total > 1);
  const ministry = all.results[0].ministry;
  const r = await searchProjects(cache(), { query: "事業", ministry, limit: MAX_LIMIT });
  assert.ok(r.total >= 1 && r.total <= all.total);
  assert.ok(r.results.every((h) => h.ministry.includes(ministry)));
  const none = await searchProjects(cache(), { query: "法教育 存在しない語ｘｙｚ" });
  assert.equal(none.total, 0);
});

test("search pages with limit and offset, and clamps the limit", async () => {
  const first = await searchProjects(cache(), { query: "事業", limit: 2 });
  if (first.total > 2) {
    assert.equal(first.results.length, 2);
    assert.equal(first.nextOffset, 2);
    const second = await searchProjects(cache(), { query: "事業", limit: 2, offset: 2 });
    assert.notEqual(second.results[0].id, first.results[0].id);
  }
  const big = await searchProjects(cache(), { query: "事業", limit: 1000 });
  assert.equal(big.limit, MAX_LIMIT);
});

test("get_project returns the latest stages, sources and provenance", async () => {
  const p = await getProject(cache(), "884");
  assertProvenance(p);
  assert.equal(p.id, "884");
  assert.equal(p.url, "https://zailoop.kwrkb.com/p/884.html");
  assert.match(p.sourceSummary, /2024年度・2025年度・2026年度の配布 CSV/);
  assert.equal(p.sources.length, 3);
  assert.ok("tables" in p.sources[0] && p.sources[0].tables.includes("1-2"));
  assert.equal((p.latest as { sheetYear: number }).sheetYear, 2026);
  assert.ok(p.states.some((s) => s.code === "ok" && s.label === "値あり"));
  for (const s of p.signals) assert.ok(s.label && s.code && !s.code.includes("contradict"));
});

test("get_lifecycle returns years and loops with verdicts", async () => {
  const l = await getLifecycle(cache(), "884");
  assertProvenance(l);
  assert.equal(l.loops.length, 3);
  assert.equal(l.loops[0].sheetYear, 2024);
  assert.equal(l.loops[0].verdict.label, "反映要確認");
  assert.equal(l.loops[0].verdict.code, "needs_review");
  assert.ok(l.years.some((y) => y.execState === "unconfirmed" && y.executed === null), "the current year should be unconfirmed, not 0");
  assert.ok(l.prevLoop && l.prevLoop.sheetYear === 2025);
  const one = await getLifecycle(cache(), "884", 2025);
  assert.deepEqual(one.loops.map((x) => x.sheetYear), [2025]);
});

test("unknown id and missing sheet year are reported as not found", async () => {
  await assert.rejects(getProject(cache(), "999999"), NotFoundError);
  await assert.rejects(getLifecycle(cache(), "999999"), NotFoundError);
  await assert.rejects(getLifecycle(cache(), "884", 2020), NotFoundError);
});

test("missing data is reported, not guessed", async () => {
  const empty = new Cache(fileStore(join(import.meta.dirname, "no-such-dir")));
  await assert.rejects(searchProjects(empty, { query: "法教育" }), DataMissingError);
  await assert.rejects(getProject(empty, "884"), DataMissingError);
});

test("get_project keeps parents recorded only in older sheets, with the sheet year", async () => {
  // testdata には該当する事業がないので、1937（金額がすべて 0）の JSON に古いシートの親事業を足して読む
  const base = fileStore(FIXTURE);
  const store: Store = {
    async get<T>(path: string): Promise<T | null> {
      const v = await base.get<any>(path);
      if (path === "p/1937.json" && v) v.pastParents = [{ sheetYear: 2024, id: "1936", name: "医療提供体制推進事業", kind: "親事業", hasPage: false }];
      return v as T | null;
    },
  };
  const p = await getProject(new Cache(store), "1937");
  assert.deepEqual(p.pastParents, [{ sheetYear: 2024, id: "1936", name: "医療提供体制推進事業", kind: "親事業", hasPage: false }]);
  const none = await getProject(cache(), "884");
  assert.deepEqual(none.pastParents, []);
});

test("amounts keep null apart from 0", async () => {
  const l = await getLifecycle(cache(), "1937"); // 金額欄がすべて 0 の事業
  assert.ok(l.years.some((y) => y.initial === 0));
});

test("both detail tools expose recorded splits and accept older JSON without them", async () => {
  const base = fileStore(FIXTURE);
  const split = { recordedId: "2246", sheetYear: 2024, id: "2246", kind: "分割元", name: "元の事業", hasPage: true };
  const c = new Cache({ async get<T>(path: string) {
    const p = await base.get<T>(path);
    return path === "p/884.json" ? { ...p, splitRelations: [split] } as T : p;
  } });
  assert.deepEqual((await getProject(c, "884")).splitRelations, [split]);
  assert.deepEqual((await getLifecycle(c, "884")).splitRelations, [split]);
  assert.deepEqual((await getProject(cache(), "884")).splitRelations, []);
});

test("get_project keeps contract reasons verbatim, caps contracts per reason and tolerates JSON without the field", async () => {
  const store = (reasons: unknown): Store => {
    const base = fileStore(FIXTURE);
    return {
      async get<T>(path: string): Promise<T | null> {
        const v = await base.get<any>(path);
        if (path === "p/884.json") v.latest.contractReasons = reasons;
        return v as T;
      },
    };
  };
  const contracts = Array.from({ length: MAX_REASON_CONTRACTS + 1 }, (_, i) => ({ block: "A", summary: `契約${i}`, amount: i }));
  const text = "理由\n" + "長い記載".repeat(250);
  const r = await getProject(new Cache(store([{ text, contracts }, { text: "短い記載", contracts: contracts.slice(0, 1) }])), "884");
  const got = r.latest.contractReasons as { text: string; contractCount: number; contracts: unknown[] }[];
  assert.equal(got[0].text, text);
  assert.equal(got[0].contractCount, MAX_REASON_CONTRACTS + 1);
  assert.deepEqual(got[0].contracts, contracts.slice(0, MAX_REASON_CONTRACTS));
  assert.deepEqual([got[1].contractCount, got[1].contracts.length], [1, 1]);
  assert.equal(r.omitted.filter((o) => o.startsWith("latest.contractReasons[].contracts")).length, 1);

  const many = Array.from({ length: MAX_ITEMS + 1 }, (_, i) => ({ text: `記載${i}`, contracts: contracts.slice(0, 1) }));
  const capped = await getProject(new Cache(store(many)), "884");
  assert.equal((capped.latest.contractReasons as unknown[]).length, MAX_ITEMS);
  assert.ok(capped.omitted.some((o) => o.startsWith("latest.contractReasons:")));

  const old = await getProject(new Cache(store(undefined)), "884");
  assert.deepEqual(old.latest.contractReasons, []);
  assert.deepEqual(old.omitted, []);
});

test("get_project returns the recorded legal basis, caps long lists and tolerates JSON without the fields", async () => {
  const real = await getProject(cache(), "11");
  const laws = real.latest.laws as { lawId: string; url: string; provisionCount: number; provisions: unknown[] }[];
  assert.equal(laws[0].url, `https://laws.e-gov.go.jp/law/${laws[0].lawId}`);
  assert.deepEqual([laws[0].provisionCount, laws[0].provisions.length], [1, 1]);
  assert.equal((real.latest.plans as unknown[]).length, 1);

  const store = (laws: unknown, plans: unknown): Store => {
    const base = fileStore(FIXTURE);
    return {
      async get<T>(path: string): Promise<T | null> {
        const v = await base.get<any>(path);
        if (path === "p/884.json") Object.assign(v.latest, { laws, plans });
        return v as T;
      },
    };
  };
  const many = Array.from({ length: MAX_ITEMS + 1 }, (_, i) => ({ article: `第${i}条` }));
  const r = await getProject(new Cache(store([{ name: "甲法", provisions: many }], many)), "884");
  const law = (r.latest.laws as typeof laws)[0];
  assert.deepEqual([law.provisionCount, law.provisions.length, (r.latest.plans as unknown[]).length], [MAX_ITEMS + 1, MAX_ITEMS, MAX_ITEMS]);
  assert.equal(r.omitted.length, 2);

  const old = await getProject(new Cache(store(undefined, undefined)), "884");
  assert.deepEqual([old.latest.laws, old.latest.plans, old.omitted], [[], [], []]);
});

test("search by law matches an id exactly and a name partially, alone or with other conditions", async () => {
  const base = fileStore(FIXTURE);
  const laws: Record<string, { name: string; lawId: string }[]> = {
    "884": [{ name: "雇用保険法", lawId: "349AC0000000116" }, { name: "別の法律", lawId: "" }],
    "11": [{ name: "雇用保険法施行規則", lawId: "IDなし" }],
  };
  const c = new Cache({ async get<T>(path: string) {
    const v = await base.get<any>(path);
    if (path === "search.json") for (const r of v.rows) r.laws = laws[r.id] ?? [];
    return v as T;
  } });
  const byId = await searchProjects(c, { law: "３４９ac0000000116" });
  assertProvenance(byId);
  assert.deepEqual(byId.results.map((h) => h.id), ["884"]);
  assert.deepEqual(byId.results[0].matchedLaws, [laws["884"][0]]);
  assert.deepEqual([byId.query, byId.law, byId.terms], [null, "３４９ac0000000116", []]);
  assert.deepEqual((await searchProjects(c, { law: "雇用保険法" })).results.map((h) => h.id), ["11", "884"]);
  assert.deepEqual((await searchProjects(c, { law: "雇用保険法", query: "法教育" })).results.map((h) => h.id), ["884"]);
  assert.equal((await searchProjects(c, { law: "349AC" })).total, 0);
  const plain = await searchProjects(c, { query: "法教育" });
  assert.deepEqual([plain.law, plain.results[0].matchedLaws], [null, []]);
});

test("search by law works on the exported data and refuses missing conditions or old data", async () => {
  assert.deepEqual((await searchProjects(cache(), { law: "503AC0000000036" })).results.map((h) => h.id), ["11"]);
  await assert.rejects(searchProjects(cache(), {}), NotFoundError);
  const base = fileStore(FIXTURE);
  const old = new Cache({ async get<T>(path: string) {
    const v = await base.get<any>(path);
    if (path === "search.json") for (const r of v.rows) delete r.laws;
    return v as T;
  } });
  await assert.rejects(searchProjects(old, { law: "雇用保険法" }), NotFoundError);
  assert.ok((await searchProjects(old, { query: "法教育" })).total > 0);
});
