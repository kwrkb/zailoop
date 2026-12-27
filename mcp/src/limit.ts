// 呼び出し回数の上限。有料プランの CPU 時間は従量課金なので、大量の呼び出しを検索の前に止める（VISION 設計判断 15）。
// 回数と期間は wrangler.jsonc の ratelimits に書く。数え方は Cloudflare の拠点ごとの概数で、厳密な上限ではない。

export interface Limiters {
  /** 接続元の IP アドレスごと。1 つの接続元が全体の枠を使い切るのを防ぐ。 */
  CLIENT_LIMIT: RateLimit;
  /** 接続元を問わない全体。多数の接続元からの呼び出しでも費用が膨らまないようにする。 */
  TOTAL_LIMIT: RateLimit;
}

/** wrangler.jsonc の simple.period と同じ秒数（test/limit.test.ts で照合する）。 */
export const PERIOD_SECONDS = 60;

/** 上限を超えていれば 429 の応答を、超えていなければ null を返す。 */
export async function overLimit(request: Request, env: Limiters): Promise<Response | null> {
  // 接続元の上限で止めた呼び出しは、全体の回数に数えない
  const client = request.headers.get("cf-connecting-ip") ?? "unknown";
  const ok = (await env.CLIENT_LIMIT.limit({ key: client })).success && (await env.TOTAL_LIMIT.limit({ key: "total" })).success;
  if (ok) return null;
  const message = `呼び出し回数の上限を超えました。${PERIOD_SECONDS} 秒ほど待ってから、もう一度試してください。`;
  return Response.json(
    { jsonrpc: "2.0", error: { code: -32000, message }, id: null },
    { status: 429, headers: { "retry-after": String(PERIOD_SECONDS) } },
  );
}
