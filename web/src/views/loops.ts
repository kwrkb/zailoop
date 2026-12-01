import { VERDICT_LABEL, defaultLoopSheet, loopFor, loopSheets, reflectionIn, type LoopRec, type Meta, type Row } from "../data.ts";
import { h } from "../dom.ts";
import { applyFilter, loopDelta, parseSort, sortRows, sortValue, type SortKey } from "../filter.ts";
import { crosstab } from "../stats.ts";
import { withParams } from "../state.ts";
import { PAGE, badges, loopCellOf, ministryOptions, nameCell, paged, scroll, searchInput, select, sortOptions, summaryLine, th, yenCell } from "./common.ts";

const ORDER = ["縮減", "廃止", "終了予定", "予定通り終了", "執行等改善", "年度内に改善を検討", "現状通り", "(空)"];

export function renderLoops(root: HTMLElement, rows: Row[], meta: Meta, params: URLSearchParams, update: (p: URLSearchParams) => void) {
  const m = params.get("m") ?? "";
  const q = params.get("q") ?? "";
  const refl = params.get("r") ?? "";
  const dir = params.get("d") ?? ""; // down / same / up
  const verdict = params.get("v") ?? ""; // 3 = 反映要確認 など
  const sort = parseSort(params.get("sort"), "verdict", "desc");
  const shown = Number(params.get("n") ?? PAGE) || PAGE;
  const set = (k: string, v: string) => setAll({ [k]: v });
  const setAll = (changes: Record<string, string | null>) => update(withParams(params, { ...changes, n: null }));

  // 比べられるシート年度 S（S と S+1 の両方のシートがある）。既定は基準のシート年度の 1 年前（入口・一覧と同じループ）。
  // 基準のシート年度の前年のシートがない結合（例: 2024・2025・2027）では、比べられる最新の組を既定にする
  const sheets = loopSheets(meta);
  const latest = sheets.includes(meta.sheetYear - 1) ? meta.sheetYear - 1 : null;
  const fallback = defaultLoopSheet(meta);
  if (fallback === null) {
    const msg =
      meta.sheetYears.length <= 1
        ? "このサイトは 1 年度分のシートだけで生成されています。"
        : `このサイトのシート（${meta.sheetYears.join("・")} 年度）には、連続する年度の組がありません。`;
    root.replaceChildren(
      h("h2", {}, "ループ検証"),
      h("p", { class: "muted" }, `${msg}翌年のシートと突き合わせるには zailoop build --years 2024,2025 のように連続する複数年度を指定してください。`),
    );
    return;
  }
  const y = Number(params.get("y"));
  const S = sheets.includes(y) ? y : fallback;
  const isLatest = S === latest;

  // 既定（最新のループ）は基準のシート年度の行だけ。古いシートの行はもう 1 年前のループになり、見出しの年度と合わない。
  // 過去の年度を選んだときは、S と S+1 のシートがある事業すべて（最新のシートにない事業も含む）
  const base = isLatest ? rows.filter((r) => r.sheetYear === meta.sheetYear) : rows.filter((r) => loopFor(r, S) !== null);
  const scoped = applyFilter(base, { ministry: m, q });
  const loopOf = new Map<Row, LoopRec | null>(scoped.map((r) => [r, loopFor(r, S)]));
  const lp = (r: Row) => loopOf.get(r) ?? null;
  const cells = crosstab(
    scoped.map(lp).filter((l): l is LoopRec => l !== null),
    ORDER,
  );
  const value = (r: Row, key: SortKey): number | null => {
    if (key === "verdict") return lp(r)?.verdict ?? null;
    if (key === "delta") return loopDelta(lp(r));
    return sortValue(r, key);
  };
  const list = sortRows(
    scoped.filter((r) => {
      const l = lp(r);
      if (!l || l.nextInitial === null || l.initial === null) return false;
      if (refl && (l.reflection || "(空)") !== refl) return false;
      if (dir === "down" && !(l.nextInitial < l.initial)) return false;
      if (dir === "same" && l.nextInitial !== l.initial) return false;
      if (dir === "up" && !(l.nextInitial > l.initial)) return false;
      if (verdict && String(l.verdict) !== verdict) return false;
      return true;
    }),
    sort.key,
    sort.dir,
    value,
  );

  const table = h("table", { class: "cross" });
  table.appendChild(h("thead", {}, h("tr", {}, h("th", {}, `${S}年度シートの反映状況`), h("th", { class: "num" }, "減額"), h("th", { class: "num" }, "同額"), h("th", { class: "num" }, "増額"))));
  const tbody = h("tbody");
  for (const c of cells) {
    const cell = (d: "down" | "same" | "up", n: number) =>
      h("td", { class: `num ${refl === c.reflection && dir === d ? "on" : ""}` }, h("button", { type: "button", onclick: () => setAll({ r: c.reflection, d }) }, String(n)));
    const rowEl = h("tr", { class: refl === c.reflection ? "on" : "" }, h("th", {}, h("button", { type: "button", onclick: () => setAll({ r: c.reflection, d: null }) }, c.reflection)), cell("down", c.down), cell("same", c.same), cell("up", c.up));
    tbody.appendChild(rowEl);
  }
  table.appendChild(tbody);

  // 年度の組の切り替え（組が 2 つ以上のときだけ）。既定の組は URL に y を持たない
  const pairSelect =
    sheets.length > 1
      ? select(
          "y",
          [...sheets].reverse().map((s) => ({ value: String(s), label: `${s}→${s + 1} 年度シート${s === latest ? "（最新）" : ""}` })),
          String(S),
          (v) => setAll({ y: Number(v) === fallback ? null : v, r: null, d: null }),
        )
      : null;

  const controls = h(
    "div",
    { class: "controls" },
    pairSelect,
    searchInput(q, (v) => set("q", v)),
    select("m", ministryOptions(rows, meta), m, (v) => set("m", v)),
    select(
      "v",
      [
        { value: "", label: "判定: すべて" },
        { value: "3", label: "反映要確認（縮減・廃止・終了予定なのに増額）" },
        { value: "2", label: "整合" },
        { value: "1", label: "判定対象外" },
      ],
      verdict,
      (v) => set("v", v),
    ),
    select("sort", sortOptions([{ value: "verdict:desc", label: "反映要確認を上に" }, { value: "delta:desc", label: "増額が大きい順" }, { value: "delta:asc", label: "減額が大きい順" }]), `${sort.key}:${sort.dir}`, (v) => set("sort", v)),
    refl || dir || verdict ? h("button", { type: "button", onclick: () => setAll({ r: null, d: null, v: null }) }, "絞り込みを解除") : null,
  );

  const { tbody: listBody, more } = paged(
    list,
    (r) => {
      const l = lp(r);
      const v = l?.verdict ?? 0;
      return h(
        "tr",
        {},
        nameCell(r, meta),
        loopCellOf(l),
        yenCell(l?.initial ?? null),
        yenCell(l?.nextInitial ?? null),
        h("td", { class: `verdict ${v === 3 ? "attn" : v === 2 ? "good" : "muted"}` }, VERDICT_LABEL[v] ?? ""),
        h("td", { class: "refl" }, reflectionIn(r, S + 1)),
        badges(r, meta),
      );
    },
    shown,
    () => {
      const p = new URLSearchParams(params);
      p.set("n", String(shown + PAGE));
      update(p);
    },
  );

  const scope = isLatest
    ? `${meta.sheetYear}年度シートに載っていない事業は、比べる年度が 1 年ずれるため含みません。`
    : `${S}年度と${S + 1}年度の両方のシートがある事業を対象にし、${meta.sheetYear}年度シートに載っていない事業も含みます。兆候の列は各事業の最新のシートのものです。`;
  root.replaceChildren(
    h("h2", {}, "ループ検証", h("small", { class: "muted" }, ` ${S}年度シートの「概算要求への反映状況」が、${S + 1}年度シートの当初予算にどう現れたか`)),
    h("p", { class: "muted" }, `比較は FY${S} 当初（${S}年度シート）と FY${S + 1} 当初（${S + 1}年度シート）。縮減・廃止・終了予定だったのに翌年度の当初予算が増えた事業を「反映要確認」とします。事業の再編・移管などでも起こり、不正や無駄を示すものではありません。人が詳しく調べる候補を絞り込むための、このサイト独自の目印です。${scope}`),
    controls,
    table,
    summaryLine(list.length, scoped.length),
    scroll(
      "table",
      { class: "rows" },
      h(
        "thead",
        {},
        h(
          "tr",
          {},
          h("th", {}, "事業名"),
          h("th", {}, `${S} 反映 → 当初`),
          h("th", { class: "num" }, `FY${S} 当初`),
          h("th", { class: "num" }, `FY${S + 1} 当初`),
          th("判定", meta, "ループ検証"),
          h("th", {}, `${S + 1} 反映`),
          h("th", {}, "兆候"),
        ),
      ),
      listBody,
    ),
    ...(more ? [more] : []),
  );
}
