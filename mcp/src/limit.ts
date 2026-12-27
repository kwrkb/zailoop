// 呼び出し回数の上限。有料プランの CPU 時間は従量課金なので、大量の呼び出しを検索の前に止める（VISION 設計判断 15）。
// 回数と期間は wrangler.jsonc の ratelimits に書く。数え方は Cloudflare の拠点ごとの概数で、厳密な上限ではない。

export interface Limiters {
  /** 接続元の IP アドレスごと（clientKey）。1 つの接続元が全体の枠を使い切るのを防ぐ。 */
  CLIENT_LIMIT: RateLimit;
  /** 接続元を問わない全体。多数の接続元からの呼び出しでも費用が膨らまないようにする。 */
  TOTAL_LIMIT: RateLimit;
}

/** wrangler.jsonc の simple.period と同じ秒数（test/limit.test.ts で照合する）。 */
export const PERIOD_SECONDS = 60;

/**
 * 接続元を数える単位。IPv6 は 1 つの契約に /64 以上がまとめて割り当てられ、下位のアドレスは自由に変えられるので、先頭 64 ビットで数える。
 */
export function clientKey(ip: string): string {
  if (!ip.includes(":")) return ip;
  if (ip.includes(".")) return ip.slice(ip.lastIndexOf(":") + 1); // ::ffff:192.0.2.1
  const [head = "", tail] = ip.toLowerCase().split("::");
  const groups = head ? head.split(":") : [];
  if (tail !== undefined) {
    const rest = tail ? tail.split(":") : [];
    while (groups.length + rest.length < 8) groups.push("0");
    groups.push(...rest);
  }
  return `${groups.slice(0, 4).map((g) => g.replace(/^0+(?=.)/, "")).join(":")}::/64`;
}

/** 本文が JSON の配列（JSON-RPC のバッチ）か。最初の文字だけを見る。元の request は読まずに残す。 */
async function isBatch(request: Request): Promise<boolean> {
  const reader = request.clone().body?.getReader();
  if (!reader) return false;
  const decoder = new TextDecoder(); // 先頭の BOM は取り除かれる
  try {
    for (;;) {
      const { done, value } = await reader.read();
      const text = decoder.decode(value, { stream: !done }).trimStart();
      if (text) return text.startsWith("[");
      if (done) return false;
    }
  } finally {
    // 待たない: clone の片方の cancel は、もう片方を読み終えるまで解決しない
    reader.cancel().catch(() => {});
  }
}

function refuse(status: number, code: number, message: string, headers?: Record<string, string>): Response {
  return Response.json({ jsonrpc: "2.0", error: { code, message }, id: null }, { status, headers });
}

/** 上限を超えていれば 429、1 回に複数の呼び出しを詰めたバッチなら 400 の応答を返す。通してよければ null。 */
export async function overLimit(request: Request, env: Limiters): Promise<Response | null> {
  // 接続元の上限で止めた呼び出しは、全体の回数に数えない
  const client = clientKey(request.headers.get("cf-connecting-ip") ?? "unknown");
  const ok = (await env.CLIENT_LIMIT.limit({ key: client })).success && (await env.TOTAL_LIMIT.limit({ key: "total" })).success;
  if (!ok) {
    return refuse(429, -32000, `呼び出し回数の上限を超えました。${PERIOD_SECONDS} 秒ほど待ってから、もう一度試してください。`, {
      "retry-after": String(PERIOD_SECONDS),
    });
  }
  // バッチは MCP の 2025-06-18 版で廃止された。通すと 1 回分の回数で多数の検索ができてしまう
  if (await isBatch(request)) return refuse(400, -32600, "JSON-RPC のバッチには対応していません。1 件ずつ送ってください。");
  return null;
}
