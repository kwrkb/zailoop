// MCP のプロトコル越し（Streamable HTTP の POST /mcp）に、Worker と同じ handler で確かめる。
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import { createMcpHandler } from "agents/mcp/server";
import { Cache, type Store } from "../src/data.ts";
import { createServer } from "../src/server.ts";

const dir = join(import.meta.dirname, "fixtures", "data", "v1");
const store: Store = {
  async get<T>(p: string): Promise<T | null> {
    try {
      return JSON.parse(await readFile(join(dir, p), "utf8")) as T;
    } catch {
      return null;
    }
  },
};
const cache = new Cache(store);
const handler = createMcpHandler(() => createServer(cache));
let nextId = 1;

async function rpc(method: string, params?: unknown, h: { fetch(req: Request): Promise<Response> } = handler): Promise<any> {
  const res = await h.fetch(
    new Request("http://localhost/mcp", {
      method: "POST",
      headers: { host: "localhost", "content-type": "application/json", accept: "application/json, text/event-stream", "mcp-protocol-version": "2025-06-18" },
      body: JSON.stringify({ jsonrpc: "2.0", id: nextId++, method, params }),
    }),
  );
  assert.equal(res.status, 200);
  const body = await res.text();
  const data = body.split("\n").find((l) => l.startsWith("data: "));
  return JSON.parse(data ? data.slice(6) : body);
}

const call = (name: string, args: unknown) => rpc("tools/call", { name, arguments: args });

test("lists three read-only tools", async () => {
  const r = await rpc("tools/list");
  const tools = r.result.tools as any[];
  assert.deepEqual(tools.map((t) => t.name).sort(), ["get_lifecycle", "get_project", "search_projects"]);
  for (const t of tools) {
    assert.equal(t.annotations.readOnlyHint, true);
    assert.equal(t.annotations.destructiveHint, false);
    assert.equal(t.annotations.openWorldHint, false);
  }
});

test("initialize carries instructions that say the marks are not verdicts", async () => {
  const r = await rpc("initialize", { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "test", version: "0" } });
  assert.match(r.result.instructions, /不正・無駄・府省庁の評価を表すものではありません/);
  assert.match(r.result.instructions, /attribution/);
  assert.match(r.result.instructions, /ループ判定 needs_review（反映要確認）/);
  assert.match(r.result.instructions, /値の状態 unconfirmed（未確定）/);
  assert.match(r.result.instructions, /disclaimer は言い換えたり省いたりせず全文をそのまま/);
});

test("initialize and tools/list work when meta.json fails to load", async () => {
  const broken: Store = {
    async get<T>(p: string): Promise<T | null> {
      if (p === "meta.json") throw new Error("data/v1/meta.json: HTTP 500");
      return store.get<T>(p);
    },
  };
  const h = createMcpHandler(() => createServer(new Cache(broken)));
  const init = await rpc("initialize", { protocolVersion: "2025-06-18", capabilities: {}, clientInfo: { name: "test", version: "0" } }, h);
  assert.match(init.result.instructions, /不正・無駄・府省庁の評価を表すものではありません/);
  const list = await rpc("tools/list", undefined, h);
  assert.equal(list.result.tools.length, 3);
});

test("tool results carry attribution, disclaimer and the detail URL", async () => {
  const s = await call("search_projects", { query: "法教育" });
  assert.notEqual(s.result.isError, true);
  const v = s.result.structuredContent;
  assert.match(v.attribution, /加工して作成/);
  assert.match(v.disclaimer, /非公式/);
  assert.match(v.howToCite, /国や府省庁が作成したものではない/);
  assert.ok(v.results.some((h: any) => h.id === "884"));
  assert.deepEqual(v.data.sheetYears, [2024, 2025, 2026]);
  assert.match(v.data.source, /レビューシート CSV/);
  const text = JSON.parse(s.result.content[0].text);
  assert.deepEqual(text, v);
  const p = await call("get_project", { id: "884" });
  assert.equal(p.result.structuredContent.url, "https://zailoop.kwrkb.com/p/884.html");
  assert.ok(p.result.structuredContent.sources[0].tables.includes("1-2"));
  assert.equal(p.result.structuredContent.readingNotes, undefined);
  const l = await call("get_lifecycle", { id: "884" });
  assert.match(l.result.structuredContent.attribution, /加工して作成/);
  assert.equal(l.result.structuredContent.sources.length, 3);
  assert.equal(l.result.structuredContent.verdicts, undefined);
  const original = JSON.parse(await readFile(join(dir, "p/884.json"), "utf8"));
  for (const tool of ["get_project", "get_lifecycle"]) {
    const full = await call(tool, { id: "884", includeSources: true });
    assert.deepEqual(full.result.structuredContent.sources, original.sources);
  }
});

test("search paginates the projects matching the query, ministry and indexed loop", async () => {
  const args = { query: "事業", ministry: "省", verdict: "neutral", loopSheetYear: 2025, limit: 1 };
  const first = (await call("search_projects", args)).result.structuredContent;
  assert.equal(first.total, 2);
  assert.deepEqual(first.results.map((h: any) => h.id), ["1319"]);
  assert.equal(first.nextOffset, 1);
  const second = (await call("search_projects", { ...args, offset: first.nextOffset })).result.structuredContent;
  assert.equal(second.total, 2);
  assert.deepEqual(second.results.map((h: any) => h.id), ["21625"]);
  assert.equal(second.nextOffset, null);
  assert.equal(second.results[0].prevLoop.verdict.code, args.verdict);
  assert.equal(second.results[0].prevLoop.sheetYear, args.loopSheetYear);

  const otherYear = await call("search_projects", { ...args, loopSheetYear: 2024 });
  assert.equal(otherYear.result.structuredContent.total, 0);
  const signal = { query: "事業", signal: "low_execution", verdict: "neutral" };
  const matching = await call("search_projects", signal);
  assert.deepEqual(matching.result.structuredContent.results.map((h: any) => h.id), ["18556"]);
  const otherVerdict = await call("search_projects", { ...signal, verdict: "needs_review" });
  assert.equal(otherVerdict.result.structuredContent.total, 0);
});

test("invalid input, unknown id and out-of-range limit are errors", async () => {
  for (const [name, args] of [
    ["get_project", { id: "abc" }],
    ["get_project", { id: "../meta" }],
    ["get_lifecycle", { id: "1".repeat(11) }],
    ["search_projects", { query: "" }],
    ["search_projects", {}],
    ["search_projects", { law: "" }],
    ["search_projects", { query: "法教育", limit: 21 }],
    ["search_projects", { query: "法教育", signal: "invalid" }],
    ["search_projects", { query: "法教育", verdict: "invalid" }],
    ["search_projects", { query: "法教育", loopSheetYear: 2025.5 }],
    ["search_projects", { query: "x".repeat(101) }],
  ] as const) {
    const r = await call(name, args);
    assert.equal(r.result.isError, true, `${name} ${JSON.stringify(args)}`);
  }
  const r = await call("get_project", { id: "999999" });
  assert.equal(r.result.isError, true);
  assert.match(r.result.content[0].text, /データにありません/);
});
