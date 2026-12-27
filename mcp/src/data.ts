// zailoop build --json-out で出した data/v1/ の型（docs/json-v1.md）。MCP が読む項目だけを書く。
// 値はここで計算し直さない（判定は Go の internal/lifecycle の結果をそのまま返す。VISION 設計判断 9・15）。

export interface Head {
  schema: string;
  generated: string;
  attribution: string;
  disclaimer: string;
}

export interface Code {
  code: string;
  label: string;
  description: string;
}

export interface Meta extends Head {
  sheetYears: number[];
  latestSheetYear: number;
  count: number;
  siteURL: string;
  detailURL: string;
  signals: Code[];
  verdicts: Code[];
  states: Code[];
  cautions: string[];
}

export interface Verdict {
  code: string;
  label: string;
}

export interface PrevLoop {
  sheetYear: number;
  reflection: string;
  initial: number | null;
  nextInitial: number | null;
  verdict: Verdict;
}

export interface IndexRow {
  id: string;
  name: string;
  ministry: string;
  bureau: string;
  category: string;
  sheetYear: number;
  sheetYears: number[];
  actualFY: number;
  initial: number | null;
  current: number | null;
  executed: number | null;
  execRate: number | null;
  execState: string;
  unused: number | null;
  reflection: string;
  initialByFY: { fy: number; amount: number | null }[];
  prevLoop: PrevLoop | null;
  signals: string[];
  url: string;
}

export interface Index extends Head {
  rows: IndexRow[];
}

export interface SearchRow {
  id: string;
  names: string[];
  ministry: string;
  bureau: string;
  purpose: string;
  summary: string;
  /** 根拠法令の記載。この欄が入る前の JSON にはない */
  laws?: { name: string; lawId: string }[];
}

export interface Search extends Head {
  rows: SearchRow[];
}

export interface Loop {
  sheetYear: number;
  verdict: Verdict;
  signals: string[];
  [k: string]: unknown;
}

export interface Project extends Head {
  id: string;
  url: string;
  sources: { sheetYear: number; files: { table: string; name: string }[] }[];
  sourceSummary: string;
  sheetYears: number[];
  names: { sheetYear: number; name: string }[];
  project: Record<string, unknown> & { name: string; ministry: string };
  years: Record<string, unknown>[];
  loops: Loop[];
  latest: Record<string, unknown> & {
    sheetYear: number;
    actualFY: number;
    /** 5-1 の一者応札・随意契約の理由と改善策の原文。この欄が入る前の JSON にはない */
    contractReasons?: { text: string; contracts: Record<string, unknown>[] }[];
    /** 1-3 の根拠法令。この欄が入る前の JSON にはない */
    laws?: (Record<string, unknown> & { provisions: Record<string, unknown>[] })[];
    /** 1-3 の関係する計画・通知等。この欄が入る前の JSON にはない */
    plans?: Record<string, unknown>[];
  };
  /** 古いシートにだけ親事業として記載があるもの（sheetYear つき。VISION 設計判断 14） */
  pastParents: { sheetYear: number; id: string; name: string; kind: string; hasPage: boolean }[];
  splitRelations?: { sheetYear: number; recordedId: string; id: string; name: string; kind: string; hasPage: boolean }[];
  prevLoop: PrevLoop | null;
  signals: string[];
  notes: string[];
}

/** data/v1/ を読む口。Worker では静的アセット、テストではファイルから読む。 */
export interface Store {
  /** 相対パス（例: "meta.json", "p/884.json"）の JSON。ファイルがなければ null。 */
  get<T>(path: string): Promise<T | null>;
}

/** データが配置されていない（build --json-out の出力を置いていない）。 */
export class DataMissingError extends Error {
  constructor(path: string) {
    super(`データが配置されていません（data/v1/${path}）。zailoop build --json-out の出力を置いてから deploy してください。`);
  }
}

/** 何度も読む大きなファイル（meta / index / search）は isolate の中で使い回す。 */
export class Cache {
  private store: Store;
  private memo = new Map<string, Promise<unknown>>();
  constructor(store: Store) {
    this.store = store;
  }
  async must<T>(path: string): Promise<T> {
    let p = this.memo.get(path) as Promise<T | null> | undefined;
    if (!p) {
      p = this.store.get<T>(path);
      this.memo.set(path, p);
      p.catch(() => this.memo.delete(path));
    }
    const v = await p;
    if (v === null) {
      this.memo.delete(path);
      throw new DataMissingError(path);
    }
    return v;
  }
  /** 事業ごとの JSON は使い回さない（6,700 件をメモリに溜めない）。 */
  project(id: string): Promise<Project | null> {
    return this.store.get<Project>(`p/${id}.json`);
  }
}

/** 検索用の正規化: NFKC + 小文字 + 空白除去（web/src/filter.ts の normalize と同じ）。 */
export function normalize(s: string): string {
  return s.normalize("NFKC").toLowerCase().replace(/\s+/g, "");
}
