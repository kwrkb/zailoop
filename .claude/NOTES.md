# NOTES（内部構造の索引。鮮度は保証しない）

## パッケージ

| パス | 役割 | I/O |
|---|---|---|
| `cmd/zailoop` | サブコマンド `fetch` / `show` / `build` | あり |
| `internal/fetch` | 配布 ZIP の取得（1 ファイル 1 回）、検証、展開 | HTTP / ファイル |
| `internal/rs` | CSV 読み取りと `Sheet` の組み立て。列名を知る唯一の場所。`schema.go` はヘッダの年度間比較（`CompareHeaders`）と必須列の不足（`MissingColumns`）で、`fetch` の最後に `cmd/zailoop` の `checkHeaders` が出す | ファイル |
| `internal/lifecycle` | `Sheet` → 6 段階 `Lifecycle`。年度の対応、欠測・算出不能の状態判定 | なし |
| `internal/render` | `Lifecycle` → テキスト。出典表記と金額整形関数（site からも使う） | `io.Writer` |
| `internal/site` | 全事業を静的サイトに書き出す。`Build(src, out, opt)`。テンプレートとアセットは `embed` | ファイル |
| `web/` | index.html 用フロント（TypeScript）。`npm run build` で `internal/site/assets/app.js` を更新 | ブラウザ |

## site の出力

- `site/index.html` 一覧・断絶・成果・ループ検証の 4 ビュー。データは `<script id="zailoop-data" type="application/json">` に埋め込み（`template.JS` で素通し）
- `site/list.html` JS なしの府省庁別リンク一覧
- `site/p/<ID>.html` 事業詳細（JS なし、相対パスで `../assets/`）
- `site/terms.html` 用語の説明（`internal/site/terms.go`）
- `site/` は出力先を消さずに上書きする（`_redirects` を残すため）。公開手順は README と `wrangler.jsonc` のコメント
- 一覧 JSON のキーは `internal/site/index.go` の `Row`、デコードは `web/src/data.ts`
- 一覧の根拠法令の絞り込みは `#list?law=<法令名か法令ID>`（`matchLaws`）。`meta.laws` の [法令名, 法令ID] を `Row.lw` が番号で参照する。詳細ページの「この法令の事業一覧」もこの URL。合わせ方は MCP の `lawMatcher` と揃える
- `build --json-out mcp/public` で `mcp/public/data/v1/`（meta / index / search / p/<ID>.json）も書く（`--out` の中は不可）。外部向けの型と詰め替えは `internal/site/export.go`、仕様は `docs/json-v1.md`。公開サイトの URL は `render.SiteURL`（HTML の `canonical` もテンプレート関数 `canonical` でここから作る）。既定では書かない（3 年結合で約 6,700 ファイル・約 100MB）
- 当初予算が 0 で補正予算がある事業は、JSON の `sp`（補正、0 以外のときだけ）を一覧の当初セルに「補正 ○円」と添え、詳細の要点にも 1 文足す
- 分割関係（1-5 の分割先・分割元）は 2 段階で書く。`site.go` が事業ごとに `jsonExporter.collectSplits` で逆引きも含めて集め、全事業の `p/<ID>.json` を書いた後に `writeSplitRelations` が該当する事業の JSON だけを読み直して `splitRelations` と `loops[].splitNote` を足す（後から読んだシートが先の事業を指すため）。HTML・CLI には出さない

## MCP（mcp/、試作）

- 別 Worker `zailoop-mcp`（`mcp/wrangler.jsonc`）。`public/data/v1/` を静的アセット（binding `ASSETS`、`run_worker_first`）として持ち、`/mcp` 以外は 404
- `src/index.ts` 入口（`agents/mcp/server` の `createMcpHandler`、リクエストごとにサーバを作る stateless 方式）、`src/server.ts` ツールの登録と入力の検証（zod）。`createServer` は meta.json の cautions・verdicts・states を接続時の instructions に足す（読めなければ固定の文だけで接続し、データの問題はツールが返す）。応答には出現した状態のラベルだけを返す、`src/tools.ts` ツールの中身（SDK に依存しない）、`src/data.ts` JSON の型と読み込み（meta / index / search は isolate 内で使い回す）
- 呼び出し回数の上限は `src/limit.ts`（`/mcp` だけ。接続元の IP ごと（IPv6 は /64 ごと）→ 全体の順に数え、超えたら 429 と `Retry-After`。JSON-RPC のバッチは 400）。回数は `wrangler.jsonc` の `ratelimits`。Cloudflare の拠点ごとの概数。`period` を変えたら `PERIOD_SECONDS` も揃える（テストで照合）。止めた呼び出しもリクエスト数としては課金される
- 出典の `sources` は既定で `{sheetYear, tables}`（表番号だけ）、`includeSources: true` で JSON の `files`（ファイル名）をそのまま返す（`tools.ts` の `sourcesFor`）
- `search_projects` の `law` は search.json の `laws[]` だけを見る（`lawMatcher`。15 文字の法令ID なら完全一致、ほかは法令名の部分一致）。`query` は根拠法令を見ない
- `search_projects` の絞り込み: `ministry`・`signal`・`verdict`・`loopSheetYear`（後の 2 つは index の `prevLoop`）。一致した欄の原文抜粋 `matches` は `matchingPassages`（欄ごとに最初に見つかった語の 1 件、正規化前の原文に位置を戻す）。長い配列は `cap()` で先頭 `MAX_ITEMS` 件
- テストは `node --test`。`test/tools.test.ts` は中身、`test/protocol.test.ts` は同じ handler に JSON-RPC を投げる。読むのは `test/fixtures/data/v1/`（testdata から Go の `TestMCPFixture` で作り、古ければ Go のテストが落ちる）
- `mcp/package.json` の `allowScripts` は `workerd@<版>` と版まで指定する。`wrangler` を上げると lock の `workerd` も変わるので、キーを同じ版に直す（ずれると `npm ci` が install-scripts の警告を出す）
- 3 年結合の実データ（Node で計測）: 検索は初回 約 340ms（JSON の読み込みと前処理）、2 回目から 13〜28ms、詳細・推移は数 ms、ヒープ 約 86MB
- Workers で実測（2026-12-13、`wrangler tail` の cpuTime）: isolate で最初の検索は 152〜261ms、2 回目からの検索は 8〜25ms、詳細・推移は 4〜31ms。29 回すべて outcome ok（CPU 上限の超過で止められたものは 0）。Worker の起動は 122ms

## 複数年度（rs.Multi / lifecycle.Track）

- `rs.Multi{Dirs}` は各年度の `Dir` のイテレータを並走させ、同じ ID のシートを年度順に `[]*Sheet` で渡す。`Dir.Year` と CSV の事業年度が違えばエラー
- `lifecycle.Track(sheets)` → `Timeline{Years, Loops, Names, Notes}`。`Years` は予算年度ごとに最新シートの値、`Loops` はシート S の反映 → S+1 の当初・執行
- `YearRow.Revised` は古いシートとの差異（`Revision`、`String()` が注記の文言）。兆候「シート間の改訂」に数えるのは `QualifyingRevisions` で絞ったものだけ（注記はすべての差異）
- `SummarizeTimeline` は最新シートの `Summary` に `PrevReflection / PrevInitial / LoopVerdict / Renamed` を足す。JSON キーは `pr, pi, lv, rn`。「前年」は `Timeline.PrevLoop`（最新シートの 1 年前のシートの閉じたループ）だけ
- それより前の閉じたループは `Summary.PastLoops` → JSON `pl`（`[シート年度, 反映の添字+1, FY S 当初, FY S+1 当初, 判定, S+1 の反映の添字+1]` の配列。3 年結合で 4,807 事業・約 180KB）。S+1 の反映は S+1 のループが閉じていない事業（S+2 のシートがない）でも `#loops` の「S+1 反映」に出すため。兆候・入口・一覧の列には使わない
- フロントの「ループ検証」ビュー（`web/src/views/loops.ts`）は `loopFor(r, S)` で選んだ年度のループを取り、FY S+1 当初 − FY S 当初で増減を出す（判定自体は Go の Verdict）。URL の `y` で年度の組を選ぶ（既定は最新の組で、基準シート年度の行だけ。基準シート年度の前年のシートがない結合では `defaultLoopSheet` の比べられる最新の組）

## 全事業の読み取り（rs.Each）

10 ファイル（1-2, 1-3, 1-5, 2-1, 2-2, 3-1, 4-1, 5-1, 5-2, 5-4）を `groupReader` で同時に開き、各ファイルの「同一 ID の連続行」を ID 昇順にマージして 1 事業ずつ `Sheet` を組み立てる。ID が昇順でなければ `ErrUnordered`。`LoadSheet` も同じ `builder`/`table` を使う。

## データ出典（rs.Source）

- `rs.Sheet.Source{Year, Files[]{Table, Name}}` は読んだ時点で記録する（`LoadSheet` は `scan` の戻り値、`Each` は `sheetIter.source` を Sheet ごとに複製）。ファイル名だけでディレクトリは持たない
- `lifecycle.Lifecycle.Source`、`lifecycle.Timeline.Sources`（事業年度の昇順、手元にあるシートの分だけ）
- 要約の文言は `render.SourceSummary`（CLI の出典表記の下と、詳細ページのフッター `<details class="data-source">` で共用）。`show --sources` は `render.Options.SourceFiles` で要約の下にファイル名を並べる
- `render.Timeline` は本文（`text`）→ 推移・ループ検証 → `footer`（出典表記・要約・ファイル名・注記）の順。出典表記は末尾に 1 回

## 関連事業（1-5）

- `rs.Sheet.Related` → `lifecycle.Lifecycle.Related`。`Parents()` は関連性が「親事業」のもの、`AllZero` は全予算年度の金額がすべて 0
- `lifecycle.Timeline.PastParents` は古いシートにだけある親事業（年度つき）
- `site.BuildMulti` は先に `rs.Multi.IDs()`（1-2 だけ読む）でページのある ID を集め、関連事業はその ID だけリンクにする
- 詳細ページ: `AllZero` なら要点の下に「金額がすべて 0 の事業」（全年度の特記事項・増減理由を重複除去、基本情報の備考、5-4 の契約があればその旨）、各段階の後に「国庫債務負担行為等による契約」「関連事業」、② 成立に FY N の「その他特記事項」
- `rs.Project.Remarks`（1-2 備考）・`URL`（事業概要URL）は「事業の目的」などと同じ欄に出す（`AllZero` の事業は備考を上の注記に出す）。`rs.Sheet.Obligations`（5-4）→ `lifecycle.Lifecycle.Obligations`。金額の集計・判定には使わない

## 執行額と支出先の照合（5-1・5-2）

- `rs.Sheet.Flows`・`IndirectCosts`（`internal/rs/flow.go`）→ `lifecycle.Lifecycle.Spending`（`internal/lifecycle/spending.go`）。支出の計は、担当組織からの流れがあり支出元のブロックがないブロックの計＋間接経費
- 1% 以内で合わなければ、次の段への置き換え（`ReadingNextTier`）、支出元がはっきりしないブロックの加算（`ReadingUnplaced`）の順に試す。どれでも合わず閾値を超えると `SignalSpendingGap`
- 文言は `render.SpendingNote`・`render.PayeeFrom`（CLI と HTML で共通）、JSON は `latest.spending` と `latest.payees[].fromMinistry`・`from`

## 一者応札等の理由（5-1）

- `rs.Contract.Reason` → `lifecycle.Lifecycle.ContractReasons`（`internal/lifecycle/reasons.go`。同じ文を 1 つにまとめ、ダッシュだけの記載を除く）。最新シートだけ。兆候・集計には使わない
- 注記と契約の書き方は `render/reasons.go`（CLI と HTML で共通）。CLI は記載ごとに契約 3 件、HTML と JSON は全件、MCP は 5 件と `contractCount`

## 根拠法令と計画・通知等（1-3）

- `rs.Sheet.Laws`・`Plans`（`internal/rs/basis.go`。政策・施策の列は読まない）→ `lifecycle.Lifecycle.Laws`・`Plans`（`internal/lifecycle/basis.go`。法令名・番号・ID が同じ行を 1 つにまとめる）。最新シートだけ。兆候・集計には使わない
- リンクの判定は `render/basis.go`: `LawURL`（15 文字の法令ID だけ e-Gov へ）、`SheetURL`（http(s) の URL 1 つと読める値だけ）。JSON の `laws[].url` も `LawURL`
- CLI は法令ごとに条・項・号 5 件、HTML と JSON は全件、MCP はどの配列も 30 件と `provisionCount`

## データの置き場

- `data/raw/<name>.zip` 取得した ZIP（不正なものは `.bad` に退避）
- `data/raw/fetch-<year>.json` 取得記録（ZIP・CSV の SHA-256、`fetched_at`、`checked_at`）。`internal/fetch/manifest.go`
- `data/raw/old/<name>.<SHA-256 先頭 12 桁>.zip` `fetch --refresh` で差し替えた旧版。2024・2025 年度の 2-1・5-1・5-3（旧形式。2026-12-23 に差し替え）がある
- `data/csv/<name>.csv` 展開した CSV
- `testdata/2024/` 5 事業分の抜粋（ID 11, 884, 1319, 3522, 18556）、`testdata/2025/` 同 7 事業（+1937〔親事業 1936 の子、金額がすべて 0〕, 21625）、`testdata/2026/` 同 7 事業 + 21437（予算のない事業）。用途は `testdata/README.md`

## 年度による形式の違い（rs）

- 列名の新旧は `internal/rs/csv.go` の `columnAliases`（キーは 2025 年度までの列名）。ヘッダにキーの列がなければ別名を探す
- 2-1 の読み方は「`翌年度への繰越し(合計）` 列（`carriedOutColumn`）があるか」で切り替える（`internal/rs/budget.go`）。ない形式（2026〜）では、行がある予算年度の空欄を 0、執行率を 100 で割る、翌年度繰越は翌予算年度の前年度から繰越し
- 5-1 は新旧どちらの行構造も上位（ブロック → 支出先 → 契約）から順に読む（`internal/rs/payee.go`）
- 4-1 の `予定通り終了` はループ検証で `終了予定` と同じに扱う
- 2026 形式のテストは `internal/rs/sheet2026_test.go`。変更点の一覧は `docs/data-survey.md` §9

## 年度の対応（lifecycle）

事業年度 S のシートで N = S − 1 を軸にする。① 要求は予算年度 N−1 行の翌年度要求額、②③④ は予算年度 N 行、⑥ の次年度要求は予算年度 N+1 行の翌年度要求額（= FY N+2）。

- 参考値（判定には使わない）: `Enacted.RequestCoveredWithSupplementary`（当初は要求未満で、補正を足すと要求以上）、`Execution.RateExCarried`（執行額 ÷（現額 − 翌年度繰越）。繰越が欠ける・負・現額以上、執行額が負・分母を超えるときは無効）。JSON は `requestCoveredWithSupplementary`・`execRateExCarried`
- 終了を表す反映状況（廃止・終了予定・予定通り終了）は `lifecycle.EndsProject`。ループ判定と JSON の分割の案内が共用する

## 開発用の補助（`.claude/`、`//go:build ignore`）

- `remarks-match.go` 備考の過年度執行額と 5-1 の照合（確認記録の `sheet_ref` 候補）
- `id-candidates.go` ID が変わった継続事業の前身の候補（`旧事業番号`・1-5・名称）。サイトには出さない
- `loop-items.go` 反映要確認のループを 2-2 の目ごとに分ける（当初・要求・翌年度の当初とレコード番号、2-1 との照合、反映額と同額の減）。確認記録の `sheet_ref` 候補
- `spending-gap.go` 執行額と支出先の差がある事業の、ブロックごとの額・資金の流れ・手がかりを並べる。除外前の照合なので、件数は兆候より多い。定義は `internal/lifecycle/spending.go` と別に書いてあり、突き合わせに使える
- `revision-items.go` 兆候「シート間の改訂」の改訂ごとに、新旧シートの 2-1 会計別（空欄と 0 を分けて原文のまま）・2-2 の予算種別と目の差・1-2 備考（間のシートの備考も）をレコード番号つきで並べる。確認記録の `sheet_ref` 候補

## 参照

- 列の仕様と品質問題: `docs/data-survey.md`
