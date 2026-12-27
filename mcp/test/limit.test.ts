// 呼び出し回数の上限を、Worker の入口（src/index.ts）ごと確かめる。
import { test } from "node:test";
import assert from "node:assert/strict";
import { readFile } from "node:fs/promises";
import { join } from "node:path";
import worker from "../src/index.ts";
import { PERIOD_SECONDS } from "../src/limit.ts";

const fixtures = join(import.meta.dirname, "fixtures");

/** key ごとに max 回まで通す、数えるだけの RateLimit。 */
function limiter(max: number) {
  const counts = new Map<string, number>();
  return {
    counts,
    async limit({ key }: { key: string }) {
      const n = counts.get(key) ?? 0;
      if (n >= max) return { success: false };
      counts.set(key, n + 1);
      return { success: true };
    },
  };
}

function setup(perClient: number, total: number) {
  const reads: string[] = [];
  const env = {
    CLIENT_LIMIT: limiter(perClient),
    TOTAL_LIMIT: limiter(total),
    ASSETS: {
      async fetch(req: Request) {
        const path = new URL(req.url).pathname;
        reads.push(path);
        return new Response(await readFile(join(fixtures, path)));
      },
    },
  };
  const send = (ip: string, path = "/mcp") =>
    worker.fetch(
      new Request(`http://localhost${path}`, {
        method: "POST",
        headers: { host: "localhost", "cf-connecting-ip": ip, "content-type": "application/json", accept: "application/json, text/event-stream" },
        body: JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "get_project", arguments: { id: "884" } } }),
      }),
      env as any,
      { waitUntil() {}, passThroughOnException() {} } as any,
    );
  return { env, reads, send };
}

test("a client over its limit gets 429 before any data is read, without using up the total", async () => {
  const { env, reads, send } = setup(2, 100);
  for (let i = 0; i < 2; i++) assert.equal((await send("192.0.2.1")).status, 200);
  const before = reads.length;
  const res = await send("192.0.2.1");
  assert.equal(res.status, 429);
  assert.equal(res.headers.get("retry-after"), String(PERIOD_SECONDS));
  const body = (await res.json()) as any;
  assert.equal(body.jsonrpc, "2.0");
  assert.match(body.error.message, /上限を超えました/);
  assert.equal(reads.length, before);
  assert.equal(env.TOTAL_LIMIT.counts.get("total"), 2);
  assert.equal((await send("192.0.2.2")).status, 200);
});

test("the total limit applies across clients", async () => {
  const { send } = setup(100, 2);
  assert.equal((await send("192.0.2.1")).status, 200);
  assert.equal((await send("192.0.2.2")).status, 200);
  assert.equal((await send("192.0.2.3")).status, 429);
});

test("paths other than /mcp stay 404 and are not counted", async () => {
  const { env, send } = setup(1, 1);
  assert.equal((await send("192.0.2.1", "/data/v1/meta.json")).status, 404);
  assert.equal(env.CLIENT_LIMIT.counts.size, 0);
});

test("wrangler.jsonc binds both limiters with the period told to clients", async () => {
  const text = await readFile(join(import.meta.dirname, "..", "wrangler.jsonc"), "utf8");
  const config = JSON.parse(text.replace(/^\s*\/\/.*$/gm, ""));
  const byName = new Map<string, any>(config.ratelimits.map((r: any) => [r.name, r]));
  assert.deepEqual([...byName.keys()].sort(), ["CLIENT_LIMIT", "TOTAL_LIMIT"]);
  for (const r of byName.values()) assert.equal(r.simple.period, PERIOD_SECONDS);
  assert.notEqual(byName.get("CLIENT_LIMIT").namespace_id, byName.get("TOTAL_LIMIT").namespace_id);
  assert.ok(byName.get("CLIENT_LIMIT").simple.limit < byName.get("TOTAL_LIMIT").simple.limit);
});
