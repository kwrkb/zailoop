import type { LoopRec, Row } from "./data.ts";

/** 検索用の正規化: NFKC + 小文字 + 空白除去。全角英数や半角カナの揺れを吸収する。 */
export function normalize(s: string): string {
  return s.normalize("NFKC").toLowerCase().replace(/\s+/g, "");
}

/**
 * 名前を変えた signal code の旧名 → 新名。URL（#gaps?sig=…）に残った旧名を読み替え、古いリンクでも同じ一覧を開けるようにする。
 * 2026-12: reflection_contradicted → reflection_needs_review（「矛盾」と読まれる名前をやめた）
 */
const RENAMED_SIGNALS: Record<string, string> = { reflection_contradicted: "reflection_needs_review" };

/** URL の sig パラメータ（カンマ区切り）を signal code の配列にする。旧名は新名に読み替え、重複は除く。 */
export function parseSignalParam(v: string | null): string[] {
  const out: string[] = [];
  for (const c of (v ?? "").split(",").filter(Boolean)) {
    const code = RENAMED_SIGNALS[c] ?? c;
    if (!out.includes(code)) out.push(code);
  }
  return out;
}

/** 検索語が法令ID の形（数字 3 桁＋英大文字か数字 12 文字）なら、その ID。違えば空。 */
export function lawIdOf(q: string): string {
  const id = q.normalize("NFKC").trim().toUpperCase();
  return /^[0-9]{3}[0-9A-Z]{12}$/.test(id) ? id : "";
}

/** 検索語に合う根拠法令（meta.laws の添字）。法令ID なら完全一致、ほかは法令名の部分一致。 */
export function matchLaws(laws: [string, string][], q: string): Set<number> {
  const id = lawIdOf(q);
  const name = normalize(q);
  const out = new Set<number>();
  laws.forEach(([n, i], k) => {
    if (id ? i === id : name !== "" && normalize(n).includes(name)) out.add(k);
  });
  return out;
}

export interface Filter {
  q?: string;
  ministry?: string;
  category?: string;
  /** この根拠法令（meta.laws の添字）のどれかが書かれた行だけ */
  laws?: Set<number>;
  /** 指定した signal code のいずれか（mode=or）／すべて（mode=and）を持つ行だけ */
  signals?: string[];
  mode?: "or" | "and";
}

export function applyFilter(rows: Row[], f: Filter): Row[] {
  const q = f.q ? normalize(f.q) : "";
  const sigs = f.signals ?? [];
  return rows.filter((r) => {
    if (f.ministry && r.ministry !== f.ministry) return false;
    if (f.category && r.category !== f.category) return false;
    if (f.laws && !r.laws.some((i) => f.laws!.has(i))) return false;
    if (q && r.id !== q && !normalize(r.name).includes(q)) return false;
    if (sigs.length > 0) {
      const has = sigs.map((c) => r.signalCodes.includes(c));
      if (f.mode === "and" ? !has.every(Boolean) : !has.some(Boolean)) return false;
    }
    return true;
  });
}

export type SortKey =
  | "id"
  | "request"
  | "initial"
  | "current"
  | "executed"
  | "execRate"
  | "unused"
  | "nextRequest"
  | "signals"
  | "minRate"
  | "maxRate"
  | "verdict"
  | "delta";

export type SortDir = "asc" | "desc";

const SORT_KEYS: SortKey[] = ["id", "request", "initial", "current", "executed", "execRate", "unused", "nextRequest", "signals", "minRate", "maxRate", "verdict", "delta"];

/**
 * 前年シートの反映が翌年の当初予算にどう出たか: FY S+1 当初（当年シートの nextInitial）− FY S 当初（前年シートの prevInitial）。
 * どちらか無ければ null。
 */
export function initialDelta(r: Row): number | null {
  if (r.nextInitial === null || r.prevInitial === null) return null;
  return r.nextInitial - r.prevInitial;
}

/** ループ 1 つの FY S+1 当初 − FY S 当初。どちらか無ければ null。 */
export function loopDelta(l: LoopRec | null): number | null {
  if (!l || l.nextInitial === null || l.initial === null) return null;
  return l.nextInitial - l.initial;
}

/** ソートキーの値。null は常に末尾。 */
export function sortValue(r: Row, key: SortKey): number | null {
  switch (key) {
    case "id":
      return Number(r.id);
    case "request":
      return r.request;
    case "initial":
      return r.initial;
    case "current":
      return r.current;
    case "executed":
      return r.executed;
    case "execRate":
      return r.execRate;
    case "unused":
      return r.unused;
    case "nextRequest":
      return r.nextRequest;
    case "signals":
      return r.signalCodes.length;
    case "minRate":
      return r.rates.length ? Math.min(...r.rates) : null;
    case "maxRate":
      return r.rates.length ? Math.max(...r.rates) : null;
    case "verdict":
      return r.verdict;
    case "delta":
      return initialDelta(r);
  }
}

/** value を渡すと、その値で並べる（#loops で選んだ年度のループの判定・増減で並べるなど）。 */
export function sortRows(rows: Row[], key: SortKey, dir: SortDir, value: (r: Row, key: SortKey) => number | null = sortValue): Row[] {
  const sign = dir === "asc" ? 1 : -1;
  return rows
    .map((r, i) => ({ r, i, v: value(r, key) }))
    .sort((a, b) => {
      if (a.v === null && b.v === null) return a.i - b.i;
      if (a.v === null) return 1;
      if (b.v === null) return -1;
      return a.v === b.v ? a.i - b.i : (a.v - b.v) * sign;
    })
    .map((x) => x.r);
}

/** 並べ替え指定 "initial:desc" を解析する。不正なら既定。 */
export function parseSort(s: string | null | undefined, def: SortKey = "id", defDir: SortDir = "asc"): { key: SortKey; dir: SortDir } {
  if (!s) return { key: def, dir: defDir };
  const [k, d] = s.split(":");
  const key = SORT_KEYS.includes(k as SortKey) ? (k as SortKey) : def;
  const dir: SortDir = d === "asc" || d === "desc" ? d : defDir;
  return { key, dir };
}
