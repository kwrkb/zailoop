# テスト用の JSON

`data/v1/` は `testdata/`（2024・2025・2026 年度の抜粋）を `zailoop build --json-out` と同じ処理で書き出したものです。Go のテスト `TestMCPFixture`（`internal/site/export_test.go`）が、いまのコードの出力と一致するかを確かめます。書き直すには:

```sh
go test ./internal/site -run TestMCPFixture -update-mcp-fixture
```

元データは行政事業レビュー見える化サイトの配布 CSV で、公共データ利用規約 第1.0版（PDL1.0）に従います（`testdata/README.md`）。
