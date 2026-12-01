// index.html に埋め込まれた JSON の型と、添字を文字列に戻すデコード。
// キーの意味は internal/site/index.go の Row/Meta と一致させる。

export interface SignalMeta {
  bit: number;
  code: string;
  label: string;
  description: string;
  count: number;
}

export interface Thresholds {
  RequestGapRatio: number;
  LowExecRate: number;
  LargeUnusedYen: number;
  LargeUnusedRatio: number;
  OutcomeShortfall: number;
  OutcomeOvershoot: number;
  RevisionRatio: number;
}

export interface Term {
  id: string;
  name: string;
  desc: string;
}

export interface Meta {
  sheetYear: number;
  actualYear: number;
  years: number[];
  ministries: string[];
  categories: string[];
  reflections: string[];
  signals: SignalMeta[];
  thresholds: Thresholds;
  sheetYears: number[];
  count: number;
  attribution: string;
  generated: string;
  /** 用語の説明（terms.html と同じ） */
  terms: Term[];
}

export interface RawRow {
  id: string;
  n: string;
  m: number;
  c: number;
  rf: number;
  rq?: number;
  in?: number;
  /** FY N 補正（0 以外のときだけ） */
  sp?: number;
  cu?: number;
  ex?: number;
  er?: number;
  xs?: string;
  co?: number;
  un?: number;
  ud?: number;
  us?: string;
  /** 反映額（シートの原値の和。符号の向きはシート年度による） */
  ra?: number;
  /** 反映額を「減額を負」に揃えた値（符号の書き方が未確認の年度は省略） */
  rd?: number;
  ni?: number;
  nr?: number;
  yr: (number | null)[];
  oc?: number;
  or?: number[];
  sg?: number;
  pr?: number;
  pi?: number;
  lv?: number;
  /** 過去の閉じたループ [シート年度, 反映状況の添字+1, FY S 当初, FY S+1 当初, 判定] */
  pl?: [number, number, number | null, number | null, number][];
  rn?: boolean;
  sy?: number;
}

export interface Payload {
  meta: Meta;
  rows: RawRow[];
}

/** デコード済みの 1 事業。数値は円、無効は null。 */
export interface Row {
  id: string;
  name: string;
  ministry: string;
  category: string;
  reflection: string;
  request: number | null;
  initial: number | null;
  /** FY N 補正予算（0 または空欄なら null） */
  supplementary: number | null;
  current: number | null;
  executed: number | null;
  execRate: number | null;
  execState: string;
  carriedOut: number | null;
  unused: number | null;
  unusedDiff: number | null;
  unusedState: string;
  /** 反映額（シートの原値の和。2024 年度シートは減額が負、2025・2026 年度シートは正） */
  reflected: number | null;
  /** 反映額を「減額を負」に揃えた値。年度をまたいで比べるときはこちらを使う */
  reflectedChange: number | null;
  nextInitial: number | null;
  nextRequest: number | null;
  byYear: (number | null)[];
  outcomes: number;
  rates: number[];
  signals: number;
  signalCodes: string[];
  /** 前年シートの反映状況（複数年度のときだけ） */
  prevReflection: string;
  prevInitial: number | null;
  /** 0 不明 / 1 対象外 / 2 整合 / 3 反映要確認 */
  verdict: number;
  /** prevReflection などより前の閉じたループ（シート年度の昇順） */
  pastLoops: LoopRec[];
  renamed: boolean;
  /** この行の最新シートの事業年度。meta.sheetYear より古ければ実績年度もずれる */
  sheetYear: number;
  /** この行の実績年度（sheetYear − 1） */
  actualYear: number;
}

/** シート S のループ 1 つ。S シートの反映状況と、FY S 当初 → FY S+1 当初（S+1 シート）。判定は Go 側のもの。 */
export interface LoopRec {
  sheet: number;
  reflection: string;
  initial: number | null;
  nextInitial: number | null;
  verdict: number;
}

/**
 * 行の、シート S のループ。最新シートの 1 年前のループは prevReflection などから、それより前は pastLoops から取る。
 * なければ null（S+1 のシートがない、または最新シートが S より前）。
 */
export function loopFor(r: Row, sheet: number): LoopRec | null {
  if (sheet === r.sheetYear - 1) {
    if (!r.prevReflection && r.prevInitial === null && r.verdict === 0) return null;
    return { sheet, reflection: r.prevReflection, initial: r.prevInitial, nextInitial: r.nextInitial, verdict: r.verdict };
  }
  return r.pastLoops.find((l) => l.sheet === sheet) ?? null;
}

/** シート S の反映状況（その年度のシートがなければ空）。 */
export function reflectionIn(r: Row, sheet: number): string {
  if (sheet === r.sheetYear) return r.reflection;
  return loopFor(r, sheet)?.reflection ?? "";
}

/** 結合したシートのうち、翌年のシートもある年度（ループが閉じうる S）。昇順。 */
export function loopSheets(meta: Meta): number[] {
  return meta.sheetYears.filter((y) => meta.sheetYears.includes(y + 1));
}

export const VERDICT_LABEL: Record<number, string> = { 0: "不明", 1: "判定対象外", 2: "整合", 3: "反映要確認" };

const n = (v: number | undefined): number | null => (v === undefined ? null : v);

export function decodeRow(r: RawRow, meta: Meta): Row {
  const sg = r.sg ?? 0;
  return {
    id: r.id,
    name: r.n,
    ministry: meta.ministries[r.m] ?? "",
    category: meta.categories[r.c] ?? "",
    reflection: r.rf >= 0 ? (meta.reflections[r.rf] ?? "") : "",
    request: n(r.rq),
    initial: n(r.in),
    supplementary: n(r.sp),
    current: n(r.cu),
    executed: n(r.ex),
    execRate: n(r.er),
    execState: r.xs ?? "",
    carriedOut: n(r.co),
    unused: n(r.un),
    unusedDiff: n(r.ud),
    unusedState: r.us ?? "",
    reflected: n(r.ra),
    reflectedChange: n(r.rd),
    nextInitial: n(r.ni),
    nextRequest: n(r.nr),
    byYear: r.yr ?? [],
    outcomes: r.oc ?? 0,
    rates: r.or ?? [],
    signals: sg,
    signalCodes: meta.signals.filter((s) => (sg & s.bit) !== 0).map((s) => s.code),
    prevReflection: r.pr && r.pr > 0 ? (meta.reflections[r.pr - 1] ?? "") : "",
    prevInitial: n(r.pi),
    verdict: r.lv ?? 0,
    pastLoops: (r.pl ?? []).map(([sheet, refl, initial, nextInitial, verdict]) => ({
      sheet,
      reflection: refl > 0 ? (meta.reflections[refl - 1] ?? "") : "",
      initial,
      nextInitial,
      verdict,
    })),
    renamed: r.rn ?? false,
    sheetYear: r.sy ?? meta.sheetYear,
    actualYear: (r.sy ?? meta.sheetYear) - 1,
  };
}

export function decode(p: Payload): { meta: Meta; rows: Row[] } {
  return { meta: p.meta, rows: p.rows.map((r) => decodeRow(r, p.meta)) };
}
