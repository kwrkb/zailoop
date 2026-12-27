// index.html に埋め込まれた JSON を読み、URL ハッシュでビューを切り替える。
import { decode, type Payload } from "./data.ts";
import { h } from "./dom.ts";
import { buildHash, parseHash } from "./state.ts";
import { renderGaps } from "./views/gaps.ts";
import { renderList } from "./views/list.ts";
import { renderLoops } from "./views/loops.ts";
import { renderOutcomes } from "./views/outcomes.ts";

function main() {
  const root = document.getElementById("app");
  const dataEl = document.getElementById("zailoop-data");
  if (!root || !dataEl) return;
  let payload: Payload;
  try {
    payload = JSON.parse(dataEl.textContent ?? "") as Payload;
  } catch (e) {
    root.replaceChildren(h("p", { class: "error" }, `データを読めません: ${String(e)}`));
    return;
  }
  const { meta, rows } = decode(payload);

  const render = () => {
    // ハッシュなしは入口（index.html の #entry）。一覧などは描かず、タブを開いたら入口を隠す。
    // 入口がない（単年度の生成や反映要確認が 0 件）ときは、これまでどおり一覧を出す
    const entry = (location.hash === "" || location.hash === "#") && document.getElementById("entry") !== null;
    document.body.classList.toggle("has-view", !entry);
    if (entry) {
      for (const a of document.querySelectorAll<HTMLAnchorElement>("#nav a")) a.classList.toggle("on", a.getAttribute("href") === "#");
      root.replaceChildren();
      return;
    }
    const { view, params } = parseHash(location.hash);
    const update = (p: URLSearchParams) => {
      const next = buildHash(view, p);
      if (next !== location.hash) history.replaceState(null, "", next);
      render();
    };
    for (const a of document.querySelectorAll<HTMLAnchorElement>("#nav a")) {
      a.classList.toggle("on", a.getAttribute("href") === `#${view}`);
    }
    // 検索欄のフォーカスを保つため、入力中は全体を描き直さず値だけ反映する
    switch (view) {
      case "gaps":
        renderGaps(root, rows, meta, params, update);
        break;
      case "outcomes":
        renderOutcomes(root, rows, meta, params, update);
        break;
      case "loops":
        renderLoops(root, rows, meta, params, update);
        break;
      default:
        renderList(root, rows, meta, params, update);
    }
    restoreFocus(root);
  };

  let focusedName: string | null = null;
  let focusedPos = 0;
  // 捕捉段階で覚える。検索欄自身の oninput が先に描き直すと、バブリングでは間に合わずフォーカスが外れる
  root.addEventListener(
    "input",
    (e) => {
      const t = e.target as HTMLInputElement;
      if (t.type === "search") {
        focusedName = t.name;
        focusedPos = t.selectionStart ?? t.value.length;
      }
    },
    true,
  );
  function restoreFocus(el: HTMLElement) {
    if (focusedName === null) return;
    const input = [...el.querySelectorAll<HTMLInputElement>('input[type="search"]')].find((x) => x.name === focusedName);
    if (input) {
      input.focus();
      input.setSelectionRange(focusedPos, focusedPos);
    }
    focusedName = null;
  }

  // 入口の検索欄: 打ち始めたら一覧に移り、一覧の検索欄で続きを打てるようにする
  const entrySearch = document.querySelector<HTMLFormElement>(".db form");
  entrySearch?.addEventListener("submit", (e) => e.preventDefault());
  // hashchange を待つと、描き直すまでの間に打った文字が入口の欄に残るので、その場で移って描く（戻るは popstate で描く）
  const toList = (t: HTMLInputElement) => {
    // 変換確定の後に input が続くブラウザでは、移った後の空の欄で二度目が来るので何もしない
    if (t.value === "") return;
    focusedName = "q";
    focusedPos = t.value.length;
    history.pushState(null, "", buildHash("list", new URLSearchParams({ q: t.value })));
    t.value = "";
    render();
  };
  // IME の変換中に移ると変換が切れるので、確定（compositionend）まで待つ
  entrySearch?.addEventListener("input", (e) => {
    if ((e as InputEvent).isComposing) return;
    toList(e.target as HTMLInputElement);
  });
  entrySearch?.addEventListener("compositionend", (e) => toList(e.target as HTMLInputElement));

  window.addEventListener("hashchange", render);
  window.addEventListener("popstate", render);
  render();
  // 詳細ページの「この法令の事業一覧」から開いたときは、概要の下にある結果まで送る
  if (parseHash(location.hash).params.has("law")) document.getElementById("list-h")?.scrollIntoView();
}

main();
