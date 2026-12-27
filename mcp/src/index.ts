// zailoop の読み取り専用 MCP（試作）。Worker の入口。
// data/v1/ は静的アセット（ASSETS）から読むだけで、配布元にも静的サイトにもアクセスしない（VISION 設計判断 15）。
// run_worker_first で静的アセットを直接は配らず、/mcp 以外は 404 にする。

import { createMcpHandler } from "agents/mcp/server";
import { Cache, type Store } from "./data.ts";
import { type Limiters, overLimit } from "./limit.ts";
import { createServer } from "./server.ts";

interface Env extends Limiters {
  ASSETS: Fetcher;
}

function assetStore(env: Env): Store {
  return {
    async get<T>(path: string): Promise<T | null> {
      const res = await env.ASSETS.fetch(new Request(`https://assets.invalid/data/v1/${path}`));
      if (res.status === 404) return null;
      if (!res.ok) throw new Error(`data/v1/${path}: HTTP ${res.status}`);
      return (await res.json()) as T;
    },
  };
}

// isolate の中で meta / index / search の読み込みを使い回す（ASSETS は isolate 内で同じ）。
let cache: Cache | undefined;

export default {
  async fetch(request: Request, env: Env, ctx: ExecutionContext): Promise<Response> {
    const url = new URL(request.url);
    if (url.pathname !== "/mcp") {
      return new Response("Not found. MCP endpoint: /mcp\n", { status: 404, headers: { "content-type": "text/plain; charset=utf-8" } });
    }
    const limited = await overLimit(request, env);
    if (limited) return limited;
    cache ??= new Cache(assetStore(env));
    const c = cache;
    return createMcpHandler(() => createServer(c))(request, env, ctx);
  },
} satisfies ExportedHandler<Env>;
