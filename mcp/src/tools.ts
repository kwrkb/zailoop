// 3 つのツールの中身。MCP の SDK に依存しない純粋な関数にして、node --test で確かめる。
// 返すのは data/v1/ の値の抜き出しと並べ替えだけで、金額の計算や判定はしない。

import { Cache, normalize, type Code, type Index, type IndexRow, type Meta, type Project, type Search, type SearchRow } from "./data.ts";

export const MAX_LIMIT = 20;
export const DEFAULT_LIMIT = 10;
export const MAX_TERMS = 5;
const EXCERPT = 160;

/** すべての応答に付ける出典と注記（VISION 設計判断 15）。 */
export interface Provenance {
  attribution: string;
  disclaimer: string;
  generated: string;
  /** データの範囲（結合したレビューシートの年度と元の CSV）。事業ごとの CSV のファイル名は get_project / get_lifecycle の sources */
  data: { sheetYears: number[]; source: string };
  howToCite: string;
}

export function provenance(meta: Meta): Provenance {
  return {
    attribution: meta.attribution,
    disclaimer: meta.disclaimer,
    generated: meta.generated,
    data: {
      sheetYears: meta.sheetYears,
      source: `行政事業レビュー見える化サイトが配布するレビューシート CSV（${meta.sheetYears.join("・")} 年度）。事業ごとの年度と表番号は get_project / get_lifecycle の sources にある。ファイル名は includeSources: true で取得できる`,
    },
    howToCite:
      "引用するときは attribution（出典）と事業の url（詳細ページ）を添え、disclaimer は言い換えたり省いたりせず全文をそのまま添えてください（「非公式」と「国や府省庁が作成したものではない」を含む）。兆候・ループ検証は調べる入口で、不正や無駄の判定ではありません。",
  };
}

function labels(codes: string[], defs: Code[]): { code: string; label: string }[] {
  return codes.map((c) => ({ code: c, label: defs.find((d) => d.code === c)?.label ?? c }));
}

// ---- search_projects ----

export interface SearchArgs {
  /** query と law の少なくとも一方 */
  query?: string;
  law?: string;
  ministry?: string;
  signal?: string;
  verdict?: string;
  loopSheetYear?: number;
  limit?: number;
  offset?: number;
}

export interface SearchHit {
  id: string;
  name: string;
  ministry: string;
  bureau: string;
  sheetYear: number;
  actualFY: number;
  initial: number | null;
  current: number | null;
  executed: number | null;
  execRate: number | null;
  execState: string;
  unused: number | null;
  signals: { code: string; label: string }[];
  prevLoop: IndexRow["prevLoop"];
  matchedIn: string[];
  matches: { field: string; term: string; excerpt: string }[];
  purposeExcerpt: string;
  /** law に一致した根拠法令の記載（law を指定しなければ空） */
  matchedLaws: { name: string; lawId: string }[];
  url: string;
}

export interface SearchResult extends Provenance {
  query: string | null;
  law: string | null;
  terms: string[];
  ministry: string | null;
  signal: string | null;
  verdict: string | null;
  loopSheetYear: number | null;
  total: number;
  offset: number;
  limit: number;
  nextOffset: number | null;
  results: SearchHit[];
  note: string;
}

interface Prepared {
  row: SearchRow;
  fields: [string, string][]; // [欄の名前, 正規化した文字列]
}

const prepared = new WeakMap<Search, Prepared[]>();

// 正規化した文字列の位置を原文の書記素境界に戻す（半角カナ＋濁点や合字は長さが変わる）。
const graphemes = new Intl.Segmenter("ja", { granularity: "grapheme" });

function matchExcerpt(raw: string, term: string): string | undefined {
  const literal = raw.indexOf(term);
  if (literal >= 0) return passage(raw, literal, literal + term.length);
  const pos = normalize(raw).indexOf(term);
  if (pos < 0) return;
  let normalizedOffset = 0;
  let start = -1;
  let end = 0;
  for (const { segment, index } of graphemes.segment(raw)) {
    normalizedOffset += normalize(segment).length;
    if (start < 0 && normalizedOffset > pos) start = index;
    if (normalizedOffset >= pos + term.length) {
      end = index + segment.length;
      break;
    }
  }
  if (start < 0 || end <= start) return;
  return passage(raw, start, end);
}

function passage(raw: string, start: number, end: number): string {
  // 全角半角の混在や長い空白を含んでも、抜粋自体は原文の連続した部分にする。
  const left = Math.max(0, start - 32, Math.min(start, end - EXCERPT));
  const right = Math.min(raw.length, Math.max(start + 64, end + 24), left + EXCERPT);
  return raw.slice(left, right).replace(/^[\uDC00-\uDFFF]|[\uD800-\uDBFF]$/gu, "");
}

function matchingPassages(row: SearchRow, fields: string[], ts: string[]): SearchHit["matches"] {
  const originals: Record<string, string[]> = {
    name: row.names, ministry: [row.ministry], bureau: [row.bureau], purpose: [row.purpose], summary: [row.summary],
  };
  const matches: SearchHit["matches"] = [];
  for (const field of fields) {
    fieldMatch: for (const raw of originals[field]) {
      for (const term of ts) {
        const excerpt = matchExcerpt(raw, term);
        if (excerpt !== undefined) {
          matches.push({ field, term, excerpt });
          break fieldMatch;
        }
      }
    }
  }
  return matches;
}

function prepare(search: Search): Prepared[] {
  let p = prepared.get(search);
  if (!p) {
    p = search.rows.map((row) => ({
      row,
      fields: [
        ["name", normalize(row.names.join(" "))],
        ["ministry", normalize(row.ministry)],
        ["bureau", normalize(row.bureau)],
        ["purpose", normalize(row.purpose)],
        ["summary", normalize(row.summary)],
      ],
    }));
    prepared.set(search, p);
  }
  return p;
}

/** 検索語を空白で区切り、正規化する。重複と空は除き、最大 MAX_TERMS 語。 */
export function terms(query: string): string[] {
  const out: string[] = [];
  for (const t of query.normalize("NFKC").split(/\s+/)) {
    const n = normalize(t);
    if (n && !out.includes(n)) out.push(n);
  }
  return out.slice(0, MAX_TERMS);
}

const normalizedLaws = new WeakMap<{ name: string }, string>();

/** 根拠法令の記載のうち law に合うもの。法令ID の形なら完全一致、ほかは法令名の部分一致（一覧の絞り込みと同じ）。 */
function lawMatcher(law: string): (row: SearchRow) => { name: string; lawId: string }[] {
  const id = law.normalize("NFKC").trim().toUpperCase();
  if (/^[0-9]{3}[0-9A-Z]{12}$/.test(id)) return (row) => (row.laws ?? []).filter((l) => l.lawId === id);
  const name = normalize(law);
  return (row) =>
    (row.laws ?? []).filter((l) => {
      let n = normalizedLaws.get(l);
      if (n === undefined) normalizedLaws.set(l, (n = normalize(l.name)));
      return name !== "" && n.includes(name);
    });
}

export async function searchProjects(cache: Cache, args: SearchArgs): Promise<SearchResult> {
  const [meta, index, search] = await Promise.all([cache.must<Meta>("meta.json"), cache.must<Index>("index.json"), cache.must<Search>("search.json")]);
  for (const [value, defs, name] of [[args.signal, meta.signals, "signal"], [args.verdict, meta.verdicts, "verdict"]] as const) {
    if (value !== undefined && !defs.some((d) => d.code === value)) {
      throw new NotFoundError(`${name} のコード「${value}」はありません。指定できるコード: ${defs.map((d) => d.code).join(", ")}`);
    }
  }
  if (!args.query && !args.law) throw new NotFoundError("query（探す語）か law（根拠法令の法令名・法令ID）のどちらかを指定してください。");
  if (args.law && !search.rows.some((r) => r.laws)) throw new NotFoundError("このデータには根拠法令が入っていないので、law では探せません。");
  const matchLaws = args.law ? lawMatcher(args.law) : null;
  const ts = terms(args.query ?? "");
  const ministry = args.ministry ? normalize(args.ministry) : "";
  const limit = Math.min(Math.max(args.limit ?? DEFAULT_LIMIT, 1), MAX_LIMIT);
  const offset = Math.max(args.offset ?? 0, 0);
  const rows = new Map<string, IndexRow>(index.rows.map((r) => [r.id, r]));
  const hits: { p: Prepared; rank: number; matched: string[]; laws: { name: string; lawId: string }[] }[] = [];
  for (const p of prepare(search)) {
    if (ministry && !p.fields[1][1].includes(ministry)) continue;
    const row = rows.get(p.row.id);
    if (args.signal !== undefined && !row?.signals.includes(args.signal)) continue;
    if (args.verdict !== undefined && row?.prevLoop?.verdict.code !== args.verdict) continue;
    if (args.loopSheetYear !== undefined && row?.prevLoop?.sheetYear !== args.loopSheetYear) continue;
    const laws = matchLaws ? matchLaws(p.row) : [];
    if (matchLaws && laws.length === 0) continue;
    const matched = new Set<string>();
    let all = true;
    let inName = 0;
    for (const t of ts) {
      let found = false;
      for (const [name, text] of p.fields) {
        if (text.includes(t)) {
          matched.add(name);
          found = true;
          if (name === "name") inName++;
        }
      }
      if (!found) {
        all = false;
        break;
      }
    }
    if (!all || (args.query && ts.length === 0)) continue;
    // 事業名にすべての語がある事業を先に、次に事業名に一部の語がある事業、残りは目的・概要などだけで一致
    const rank = inName === ts.length ? 0 : inName > 0 ? 1 : 2;
    hits.push({ p, rank, matched: [...matched], laws });
  }
  hits.sort((a, b) => a.rank - b.rank || Number(a.p.row.id) - Number(b.p.row.id));
  const page = hits.slice(offset, offset + limit);
  return {
    ...provenance(meta),
    query: args.query ?? null,
    law: args.law ?? null,
    terms: ts,
    ministry: args.ministry ?? null,
    signal: args.signal ?? null,
    verdict: args.verdict ?? null,
    loopSheetYear: args.loopSheetYear ?? null,
    total: hits.length,
    offset,
    limit,
    nextOffset: offset + limit < hits.length ? offset + limit : null,
    results: page.map(({ p, matched, laws }) => {
      const r = rows.get(p.row.id);
      return {
        id: p.row.id,
        name: r?.name ?? p.row.names[0] ?? "",
        ministry: p.row.ministry,
        bureau: p.row.bureau,
        sheetYear: r?.sheetYear ?? 0,
        actualFY: r?.actualFY ?? 0,
        initial: r?.initial ?? null,
        current: r?.current ?? null,
        executed: r?.executed ?? null,
        execRate: r?.execRate ?? null,
        execState: r?.execState ?? "missing",
        unused: r?.unused ?? null,
        signals: labels(r?.signals ?? [], meta.signals),
        prevLoop: r?.prevLoop ?? null,
        matchedIn: matched,
        matches: matchingPassages(p.row, matched, ts),
        purposeExcerpt: p.row.purpose.length > EXCERPT ? p.row.purpose.slice(0, EXCERPT) + "…" : p.row.purpose,
        matchedLaws: laws.map(({ name, lawId }) => ({ name, lawId })),
        url: r?.url ?? meta.detailURL.replace("{id}", p.row.id),
      };
    }),
    note:
      "語はすべて含む事業だけを返す（AND）。事業名・府省庁・局・目的・概要の文字列一致で、意味の近さは見ない。law は最新シートの根拠法令の欄だけを見て、法令ID なら完全一致、ほかは法令名の部分一致。法令ID で探すと、法令ID の記載がない・形式の崩れた事業は含まれないので、法令名でも探す。略称や書き方の違いは補わない。initial・current・executed・execRate・unused は actualFY（執行が確定した最新の予算年度）の当初予算・歳出予算現額・執行額・執行率（小数）・不用相当額（円）。actualFY は事業ごとに違うことがあるので、比べるときは揃える。signals は zailoop 独自の兆候で、調べる入口。詳しくは get_project / get_lifecycle を使う。",
  };
}

// ---- get_project / get_lifecycle ----

export class NotFoundError extends Error {}

async function loadProject(cache: Cache, id: string): Promise<{ meta: Meta; p: Project }> {
  const meta = await cache.must<Meta>("meta.json");
  const p = await cache.project(id);
  if (!p) {
    const ys = meta.sheetYears;
    throw new NotFoundError(`予算事業ID ${id} はデータにありません（対象: ${ys[0]}〜${ys[ys.length - 1]} 年度のレビューシート）。search_projects で探してください。`);
  }
  return { meta, p };
}

/** 長い配列は先頭だけ返し、省いた件数を書く（応答の大きさの上限）。 */
export const MAX_ITEMS = 30;
/** 同じ理由の記載（contractReasons の 1 件）につき返す契約の数。 */
export const MAX_REASON_CONTRACTS = 5;
/** 分割関係（逆引きを含む）は詳細ページに一覧がないので、詳細ページへは案内しない。 */
const SPLIT_REST = "残りは返していない。詳細ページにも逆引きの分を含む一覧はない";
function cap<T>(xs: T[] | undefined, what: string, omitted: string[], rest = "残りは詳細ページ"): T[] {
  const a = xs ?? [];
  if (a.length > MAX_ITEMS) {
    omitted.push(`${what}: 先頭 ${MAX_ITEMS} 件だけ（全 ${a.length} 件。${rest}）`);
    return a.slice(0, MAX_ITEMS);
  }
  return a;
}

function sourcesFor(p: Project, includeSources: boolean) {
  return includeSources ? p.sources : p.sources.map(({ sheetYear, files }) => ({ sheetYear, tables: files.map((f) => f.table) }));
}

function stateLabels(codes: unknown[], meta: Meta) {
  return meta.states.filter((s) => codes.includes(s.code)).map(({ code, label }) => ({ code, label }));
}

export async function getProject(cache: Cache, id: string, includeSources = false) {
  const { meta, p } = await loadProject(cache, id);
  const omitted: string[] = [];
  const latest = { ...p.latest } as Record<string, unknown>;
  for (const k of ["payees", "related", "obligations", "plans"]) {
    latest[k] = cap(latest[k] as unknown[] | undefined, `latest.${k}`, omitted);
  }
  // 1 つの記載に契約が 100 件を超えることがある。文は全文のまま、契約だけを絞って件数を添える。
  latest.contractReasons = cap(p.latest.contractReasons, "latest.contractReasons", omitted).map((r) => ({
    text: r.text,
    contractCount: r.contracts.length,
    contracts: r.contracts.slice(0, MAX_REASON_CONTRACTS),
  }));
  if (p.latest.contractReasons?.some((r) => r.contracts.length > MAX_REASON_CONTRACTS)) {
    omitted.push(`latest.contractReasons[].contracts: 記載ごとに先頭 ${MAX_REASON_CONTRACTS} 件だけ（全件数は contractCount。残りは詳細ページ）`);
  }
  latest.laws = cap(p.latest.laws, "latest.laws", omitted).map((l) => ({
    ...l,
    provisionCount: l.provisions.length,
    provisions: cap(l.provisions, `latest.laws[].provisions（${l.name}）`, omitted),
  }));
  const ev = latest.evaluation as Record<string, unknown> | undefined;
  if (ev) latest.evaluation = { ...ev, outcomes: cap(ev.outcomes as unknown[] | undefined, "latest.evaluation.outcomes", omitted) };
  return {
    ...provenance(meta),
    id: p.id,
    url: p.url,
    sourceSummary: p.sourceSummary,
    sources: sourcesFor(p, includeSources),
    sheetYears: p.sheetYears,
    names: p.names,
    project: p.project,
    latest,
    // 金額がすべて 0 の事業で、古いシートにだけ書かれた親事業（どの年度のシートの記載かを添える。推定はしない）
    pastParents: cap(p.pastParents, "pastParents", omitted),
    splitRelations: cap(p.splitRelations, "splitRelations", omitted, SPLIT_REST),
    prevLoop: p.prevLoop,
    signals: labels(p.signals, meta.signals),
    notes: p.notes,
    omitted,
    states: stateLabels(Object.values(latest).flatMap((stage) =>
      stage && typeof stage === "object" && !Array.isArray(stage)
        ? Object.entries(stage).filter(([key]) => key === "state" || key.endsWith("State")).map(([, value]) => value)
        : []), meta),
  };
}

export async function getLifecycle(cache: Cache, id: string, sheetYear?: number, includeSources = false) {
  const { meta, p } = await loadProject(cache, id);
  const loops = sheetYear === undefined ? p.loops : p.loops.filter((l) => l.sheetYear === sheetYear);
  if (sheetYear !== undefined && loops.length === 0) {
    throw new NotFoundError(`予算事業ID ${id} には ${sheetYear} 年度のシートがありません（ある年度: ${p.sheetYears.join(", ")}）。`);
  }
  const omitted: string[] = [];
  return {
    ...provenance(meta),
    id: p.id,
    url: p.url,
    name: p.project.name,
    ministry: p.project.ministry,
    sourceSummary: p.sourceSummary,
    sources: sourcesFor(p, includeSources),
    sheetYears: p.sheetYears,
    names: p.names,
    years: p.years,
    loops: loops.map((l) => ({ ...l, signals: labels(l.signals, meta.signals) })),
    splitRelations: cap(p.splitRelations, "splitRelations", omitted, SPLIT_REST),
    omitted,
    prevLoop: p.prevLoop,
    states: stateLabels(p.years.flatMap((year) => [year.execState, year.unusedState]), meta),
    notes: p.notes,
  };
}
