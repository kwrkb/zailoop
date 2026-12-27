# zailoop

予算事業レビューシートの公開 CSV から、1 つの予算事業の「要求 → 成立 → 執行 → 決算 → 評価 → 翌年度反映」を 1 画面で表示する Go CLI です。

公開中のサイト: https://zailoop.kwrkb.com

## インストール

```sh
go install github.com/kwrkb/zailoop/cmd/zailoop@latest
```

Go がない場合は [Releases](https://github.com/kwrkb/zailoop/releases) から OS に合ったバイナリを取ってください（`zailoop version` で版を確認できます）。

## 使い方

```sh
go build ./cmd/zailoop
./zailoop fetch --year 2024          # data/ に配布 ZIP を取得・展開（各ファイル 1 回だけ）
./zailoop show 884 --year 2024       # 予算事業ID 884 のライフサイクルを表示
./zailoop build --out site           # 全事業の静的サイトを生成（index.html / list.html / p/<ID>.html）
./zailoop fetch --year 2025
./zailoop fetch --year 2026
./zailoop show 884 --years 2024,2025,2026 # 複数年度を結合し、推移とループ検証（評価・反映 → 翌年の成立）を表示
./zailoop show 884 --sources         # 元にした CSV のファイル名も一覧する
./zailoop build --years 2024,2025,2026 --out site
./zailoop build --years 2024,2025,2026 --out site --json-out mcp/public # 機械可読 JSON（mcp/public/data/v1/）も書く。仕様は docs/json-v1.md
./zailoop fetch --year 2026 --refresh # 配布元が CSV を更新したときだけ。15 ファイルを取り直し、変わったものを差し替える
```

`fetch` は取得した ZIP と展開した CSV の SHA-256、取得日を `data/raw/fetch-<年度>.json` に記録します（記録より前に取得した ZIP は取得日が空になります）。`--refresh` は 15 ファイルをすべて取得・展開できてから差し替え、途中で失敗したら既存の ZIP・CSV と記録を元のまま残します（差し替えの途中で失敗したときは、差し替えた分を元に戻します）。差し替えた旧版は `data/raw/old/` に残ります。取得の最後に、前年度の CSV が手元にあれば 15 表のヘッダを比べて追加・削除された列を出し、zailoop が読む列（旧名・新名の別名を含む）が欠けていれば終了コード 1 で知らせます（取得したファイルは残ります）。

`site/index.html` はブラウザで直接開けます（file:// 可）。一覧・「ループの断絶」・成果指標・「ループ検証」（複数年度のとき）の 4 ビューがあり、各事業の詳細ページ（JS なし）に飛べます。詳細ページにはシートの関連事業（親事業・子事業・統合・分割など）へのリンクと、金額がすべて 0 の事業ではシートの特記事項・増減理由の原文を出します。フッターの「データ出典」には、その事業を組み立てた年度と CSV の表番号を出し、展開するとファイル名が見られます（`show` も同じ内容を出典表記の下に 1 行出し、`--sources` でファイル名を一覧します）。断絶判定の閾値は `build` の引数（`--gap-ratio`, `--min-exec-rate`, `--min-unused`, `--unused-ratio`, `--outcome-low`, `--outcome-high`, `--spending-gap-ratio`, 複数年度の `--revision-ratio`）で変えられます。

## フロント（web/）の開発

一覧ページのフロントは TypeScript です。Go のビルドには Node は不要で、成果物 `internal/site/assets/app.js` をコミットしています。変更したときは次で再生成してください。

```sh
cd web && npm install && npm run verify   # 型検査・テスト・バンドル
```

## 公開（Cloudflare Workers）

生成した `site/` を Workers の静的アセットとしてそのまま配信します（Worker スクリプトはありません）。`wrangler.jsonc` が `site/` を指しているので、ビルド後に deploy するだけです。`_redirects` は `/` を `index.html` に 200 でリライトするためのもので、`html_handling: none`（相対リンクの `.html` をリダイレクトさせない）では `/` が自動では解決されません。

```sh
./zailoop build --years 2024,2025,2026 --out site
printf '/ /index.html 200\n' > site/_redirects   # build は既存ファイルを消さないので初回だけ
npx wrangler login                                # 初回だけ
npx wrangler deploy                               # https://zailoop.kwrkb.com
```

## 読み取り専用 MCP（試作）

LLM のクライアント（ChatGPT・Claude など）から、予算事業を探し、年度ごとの推移と出典を確かめるための MCP サーバです（`mcp/`）。静的サイトとは別の Worker で、同じ build で書き出した JSON を静的アセットとして持ち、それを返すだけです。CSV の読み込み・再計算・判定のやり直しはせず、配布サイトにもアクセスしません。試作として、認証なしのまま動かしています。1 リクエストの CPU 時間と、1 分あたりの呼び出し回数（接続元ごとに 120 回、全体で 600 回が目安）には上限があり、回数を超えると HTTP 429 を返します。

| ツール | 入力 | 返すもの |
|---|---|---|
| `search_projects` | 語（空白で区切ると AND）か根拠法令 `law`（法令名の一部、または法令ID）の少なくとも一方、任意の絞り込み（府省庁・兆候コード `signal`・ループ判定コード `verdict`・比較元のシート年度 `loopSheetYear`）、件数（最大 20）・何件目から | 事業名・府省庁・局・目的・概要の文字列一致で見つけた事業の ID・事業名・府省庁、執行が確定した最新の予算年度の当初・現額・執行・執行率・不用、兆候、直近のシート間のループ検証（`prevLoop`）、詳細ページの URL |
| `get_project` | 予算事業ID | 最新のシートの ①要求〜⑥反映、目的・概要、支出先の上位、一者応札・随意契約などの理由と改善策の原文、根拠法令と関係する計画・通知等、関連事業、兆候、元にした CSV |
| `get_lifecycle` | 予算事業ID、シートの年度（任意） | 予算年度ごとの推移と、各シートの評価・反映が翌年度の当初予算にどうつながったか（ループ検証） |

たとえば `{"query":"医療","verdict":"needs_review","loopSheetYear":2025}` は、「医療」に一致し、直近のループ検証が 2025→2026 年度の「反映要確認」だった事業を返します。比較元のシート年度は事業によって異なるため、同じ年度を比べるときは `loopSheetYear` を指定してください。

`get_project` と `get_lifecycle` は出典をシート年度と CSV の表番号で返します。ファイル名が必要なときは `includeSources: true` を指定してください。データの読み方と状態・ループ判定の定義は MCP 接続時の instructions に含まれます。

```sh
./zailoop build --years 2024,2025,2026 --out site --json-out mcp/public   # JSON は静的サイトの外に書く
cd mcp && npm install && npm run verify   # 型検査・テスト（テストは testdata の抜粋だけを読む）
npx wrangler dev                          # http://localhost:8787/mcp を MCP Inspector などでつなぐ
npx wrangler deploy                       # 別名の Worker（zailoop-mcp）として。静的サイトの deploy とは別
```

- データの鮮度: 応答の `generated` が JSON を書き出した時刻です。データは人が `fetch` → `build` → deploy したときだけ新しくなります。静的サイトと MCP を別々に deploy すると、古いほうのデータを返すことがあります。
- 制約: 検索は文字列の一致だけで、意味の近さは見ません。全件の集計や金額の合算はしません。応答の大きさには上限があり、長い一覧は先頭だけを返します（残りは詳細ページ）。
- 非公式: すべての応答に出典と注記を入れています。兆候とループ検証は調べる事業を絞り込む入口で、不正や無駄の判定ではありません。LLM が回答で言い換えることは防げないので、引用するときは応答の出典と詳細ページの URL を添えてください。

## データ出典

行政事業レビュー見える化サイト（https://rssystem.go.jp/ ）のデータを zailoop（kwrkb）が加工して作成しています。
配布データは[公共データ利用規約 第1.0版（PDL1.0）](https://www.digital.go.jp/resources/open_data/public_data_license_v1.0)に基づいて利用しています。
本リポジトリと生成したサイトは非公式で、国や府省庁が作成したものではありません。兆候とループ検証は zailoop 独自の目印で、不正や無駄を判定するものではありません。人が調べるべき事業を絞り込むためのものです。

取得した CSV・ZIP はリポジトリに含めません（`data/` は `.gitignore`）。`testdata/` にはテスト用に数事業分（2024 年度 5 事業、2025 年度 7 事業、2026 年度 8 事業）だけ抜粋しています。

## ライセンス

コードは [MIT](LICENSE)。`testdata/` の抜粋 CSV は配布元の条件（PDL1.0）に従います。

## ドキュメント

- `VISION.md` 目的・スコープ・設計判断
- `docs/data-survey.md` CSV の構造調査と列の対応表
