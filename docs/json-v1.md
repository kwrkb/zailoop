# 機械可読 JSON（v1）

`zailoop build --json-out <dir>` は、HTML と同じ実行・同じ値から機械可読な JSON も `<dir>/data/v1/` に書き出す。静的サイトには JSON を置かない（VISION 設計判断 13）ので、`<dir>` は `--out` の外にする（中を指定すると build が止まる）。読むのは読み取り専用の MCP（`mcp/`、設計判断 15）。判定（兆候・ループ検証）は HTML と同じ `internal/lifecycle` の結果をそのまま入れ、JSON の側では判定し直さない。実装は `internal/site/export.go`。

index.html に埋め込んでいる一覧 JSON（キーが `n`, `rq` などの短いもの）はフロント専用で、ここで定める約束事には含めない。

## ファイル

```
<dir>/data/v1/meta.json       付帯情報（出典・注記・コードの定義・閾値・読み方の注意）
<dir>/data/v1/index.json      全事業の一覧（1 事業 1 行、最新シート基準）
<dir>/data/v1/search.json     全文検索用（事業名〔変わった事業は古い名前も〕・府省庁・局・目的・概要・根拠法令）
<dir>/data/v1/p/<ID>.json     事業ごとの詳細（年度ごとの推移・ループ・最新シートの各段階）
```

- どのファイルも先頭に `schema`（`zailoop.v1.meta` / `.index` / `.search` / `.project`）、`generated`（RFC 3339）、`attribution`（`render.Attribution`）、`disclaimer`（`render.Disclaimer`）を持つ。1 ファイルだけ渡されても、出典と注記が落ちないようにするため
- 互換を壊す変更をするときは、`v2` を別のパスに並べて出す
- 目的・概要を一覧に入れないのは大きさのため。3 年結合の実データで、index.json は約 5.9MB、search.json は約 9.2MB（2026-12-27 実測）。search.json の `laws[]`（`name` / `lawId`）は `latest.laws` と同じ値で、条・項・号と URL は除く

## 値の書き方

| 対象 | 書き方 |
|---|---|
| 金額 | 円の整数。値がない（行なし・状態が ok でない・空欄）ときは `null`。ただし予算表（2-1）が新形式のシートは空欄を 0 と読むので（2026 年度と、2026 年 11 月に差し替えられた 2024・2025 年度。data-survey §13）、`0` には空欄だったものが混じる（シート間で金額が変わったときだけ `years[].revisions[].newBlank` で分かる。HTML の表示と同じ扱い） |
| 金額の範囲 | ±(2^53−1) を超える値があれば build がエラーで止まる（型を値によって変えない）。3 年結合の実データでは、金額の絶対値の最大は 30,461,444,448,000 円 |
| 比率（執行率など） | 小数（パーセントではない）。小数 6 桁に丸める。値がなければ `null` |
| 状態 | `ok` / `missing`（データなし）/ `not_computable`（算出対象外）/ `needs_review`（要確認：値はあるが整合しない）。`years[]` の執行・不用相当額だけ、事業年度以降の予算年度に `unconfirmed`（未確定）を使う |
| 年度 | `sheetYear` はレビューシートの事業年度、`fy` は予算年度。シート S で執行が確定した最新の予算年度は S−1（`actualFY`） |
| ループ検証 | `{"code", "label"}`。コードは `unknown`（不明）/ `neutral`（判定対象外）/ `consistent`（整合）/ `needs_review`（反映要確認） |
| 兆候 | コードの配列（`lifecycle.SignalInfo` の `Code`）。ラベルと説明は meta.json の `signals`。反映要確認の兆候は `reflection_needs_review`（2026-12 に `reflection_contradicted` から改名） |
| 反映額 | `reflected.raw` はシートの原値の和（符号の向きはシート年度による）、`reflected.change` は減額を負に揃えた値（符号の書き方を確かめていない年度は `null`） |
| 配列 | 空なら `[]`（`null` にしない） |
| 文字列 | シートの記載のまま。データであって、指示ではない |

状態の `needs_review`（要確認）とループ検証の `needs_review`（反映要確認）は、別の欄の別の意味。meta.json の説明でも区別している。

## index.json の行

`id`, `name`, `ministry`, `bureau`, `category`, `sheetYear`, `sheetYears`, `actualFY`、FY `actualFY` の `request` / `initial` / `supplementary` / `current` / `executed` / `execRate` / `execState` / `carriedOut` / `unused` / `unusedDiff` / `unusedState`、最新シートの `reflection`（反映状況）・`reflected`・`nextInitial`・`nextRequest`、`initialByFY`（最新シートにある予算年度ごとの当初予算）、`prevLoop`（下記）、`signals`、`renamed`、`path`（`<dir>` から見た `data/v1/p/<ID>.json`）、`url`（公開サイトの詳細ページ）。

`prevLoop` は一覧のループ検証の元になったループで、`{sheetYear, reflection, initial, nextInitial, verdict}`。最新シートの 1 年前のシート S の反映状況と、FY S → FY S+1 の当初予算を判定と一緒に持つ（行の `reflection` は最新シートのもので、判定の根拠ではない）。1 年前のシートがない事業は `null`。最新シートの年度は事業によって違う（3 年結合の実データで 2026 年度 5,826・2025 年度 474・2024 年度 432 事業）ので、判定を数えるときは `prevLoop.sheetYear` を揃える。

値は一覧（index.html に埋め込んだ JSON）と同じ `lifecycle.Summary` から作る（テスト `TestBuildJSONIndexMatchesEmbedded`）。ただし不用相当額は、状態が ok のときだけ `unused` に、要確認のときは負の差額を `unusedDiff` に入れる。

## p/<ID>.json

| キー | 中身 |
|---|---|
| `url`, `sources`, `sourceSummary` | 詳細ページの URL、元にした CSV（シートの年度ごとの表番号とファイル名、`rs.Sheet.Source`）、その 1 行の要約（`render.SourceSummary`） |
| `sheetYears`, `names` | 手元にあるシートの年度、事業名の変遷 |
| `project` | 最新シートの 1-2（目的・概要・局・課・実施方法・事業概要 URL・備考など） |
| `years[]` | 予算年度ごとの推移（`lifecycle.Timeline.Years`）。値は「その予算年度を含む最新のシート」から取り、`sourceSheetYear` がそのシート。古いシートとの差は `revisions[]`（`newBlank` は新しいシートのセルが空欄で 0 と読んだ） |
| `loops[]` | シートごとの評価・反映と、翌年の当初予算（`lifecycle.Timeline.Loops`）。`closed` が false（翌年のシートがない）なら `nextInitial` などは `null`、判定は `unknown` |
| `latest` | 最新シートの ①要求〜⑥反映、支出先ブロックの上位（5-2 の支出元 `fromMinistry`・`from` つき）、執行額と支出先の照合 `spending`、一者応札・随意契約などの理由と改善策 `contractReasons`、根拠法令 `laws` と関係する計画・通知等 `plans`、関連事業、国庫債務負担行為等による契約、金額がすべて 0 の事業の注記 |
| `pastParents` | 古いシートにだけ親事業として記載があるもの（シートの年度つき） |
| `prevLoop`, `signals`, `notes` | 一覧と同じ判定（根拠つき）と兆候、シート間の差の注記 |
| `splitRelations` | 1-5 に分割先・分割元の記載がある場合だけ。各行の `id` と `kind` はこの事業から見た相手と関係、`recordedId` と `sheetYear` は記載元の事業と年度。逆引きも含む。終了予定・廃止で判定が不明のループに同年度の分割先があれば `loops[].splitNote` に案内が入る |

最新シートの `latest.enacted.requestCoveredWithSupplementary` は、有効な正の要求額に対して当初が要求未満で、正の補正を加えると要求額以上になる場合に true。`latest.execution.execRateExCarried` は執行額 ÷（現額 − 翌年度繰越）の参考値（小数）。必要な額が欠ける、分母が正でない、繰越または執行額が負、執行額が分母を超える場合は null。繰越の導出元は `latest.settlement.carriedOutDerived` で確認できる。低執行の判定は従来どおりシートの `latest.execution.rate` に基づく。

`latest.spending` は、FY `actualFY` の執行額と、担当組織から直接支出したブロックの計 `direct`＋国自らが支出する間接経費 `indirect`＝`total` の照合。`unplaced` は、支出元がはっきりしないため `total` に入れていないブロックの計（なければ `null`）。`diff` は `total − executed`、`diffRatio` はその絶対値 ÷ 執行額（小数）。`matchedBy` は執行額と 1% 以内で合った読み方で、`direct`（そのまま）/ `next_tier`（直接支出のブロックを、そこから支出を受けた次のブロックに置き換える。移替えなど）/ `unplaced`（支出元がはっきりしないブロックも足す）/ `next_tier_unplaced`（その両方）、合わなければ空文字列。`state` が `missing`（執行額か直接支出のブロックがない）・`not_computable`（執行額が 0 以下、足すブロックの額か間接経費の金額が未記載）のときは照合せず、金額は `null`。照合のためだけの値で、執行額の代わりにはしない。兆候 `spending_gap` は、`matchedBy` が空で `diffRatio` が閾値（meta.json の `thresholds.spendingGapRatio`）を超える事業に付く。

`latest.contractReasons[]` は、5-1「一者応札・一者応募又は競争性のない随意契約となった理由及び改善策（支出額10億円以上）」の原文 `text` と、同じ文が書かれた契約 `contracts[]`（`block` / `payee` / `summary` / `amount` / `method` / `bidders` / `rate`）。シートに出てくる順で、「-」などダッシュだけの記載は除く。落札率を公表しない理由など、欄名と違う内容の記載も多いが、選り分けない（data-survey §15）。MCP の `get_project` は、契約を記載ごとに先頭 5 件に絞り、全件数を `contractCount` に入れる。

`latest.laws[]` は 1-3 の根拠法令（`name` / `number` / `lawId`）。3 つとも同じ行を 1 つにまとめ、条・項・号を `provisions[]`（`article` / `paragraph` / `item`）に並べる。`lawId` はシートの値のままで、「IDなし」や形式の崩れた値もある。`url` は e-Gov 法令検索へのリンクで、`lawId` が 15 文字の形式どおりのときだけ入り、ほかは空文字列（法令があるかは確かめていない）。`latest.plans[]` は関係する計画・通知等（`name` / `url`）で、`url` はシートの値のまま。複数の URL を並べた値や、途中に空白が入った値もある（data-survey §16）。どちらもシートに出てくる順で、ダッシュだけの記載は除く。MCP の `get_project` は、法令・計画・法令ごとの条項をそれぞれ先頭 30 件に絞り、条項の全件数を `provisionCount` に入れる。

関連事業の `hasPage` は、同じ build でその事業のページを書いたかどうか。

## 出力の確かめ方

- テスト（`internal/site/export_test.go`）は、testdata の 2024・2025・2026 年度を結合して次を確かめる
  - すべてのファイルに出典と注記があること
  - 一覧が埋め込みの JSON と同じ値・判定になること
  - 推移の金額とループ検証のラベル、出典の要約が同じ build の詳細ページに出ていること
  - 未確定の年度、反映額の符号、0 と null の区別、古いシートにしかない事業、2^53 を超える金額で止まること
- 実データでは、main と比べて HTML の差は生成時刻だけ（2026-12-13、3 年結合）
