// zailoop は行政事業レビュー見える化サイトの CSV から、1 事業の予算ライフサイクルを表示する。
//
//	zailoop fetch [--year 2024] [--data data] [--refresh]
//	zailoop show <予算事業ID> [--year 2024] [--data data] [--sources]
//	zailoop version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/kwrkb/zailoop/internal/fetch"
	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
	"github.com/kwrkb/zailoop/internal/rs"
	"github.com/kwrkb/zailoop/internal/site"
)

const usage = `zailoop: 予算事業のライフサイクル（要求→成立→執行→決算→評価→翌年度反映）を表示する

使い方:
  zailoop fetch [--year 2024] [--data data] [--refresh]
                                                  配布 ZIP を取得して展開する（既存はスキップ）
                                                  --refresh で既存も取り直し、変わったものだけ差し替える
                                                  SHA-256 と取得日を data/raw/fetch-<年度>.json に記録する
  zailoop show <予算事業ID> [--year 2024 | --years 2024,2025] [--data data] [--sources]
                                                  1 事業のライフサイクルを表示する
                                                  --years で複数年度を結合し、推移とループ検証を加える
                                                  --sources で元にした CSV のファイル名も一覧する
  zailoop build [--out site] [--year 2024 | --years 2024,2025] [--data data] [--json-out mcp/public] [閾値オプション]
                                                  全事業の静的サイトを生成する
  zailoop version                                 バージョンを表示する
    閾値: --gap-ratio 0.5 --min-exec-rate 0.5 --min-unused 1000000000
          --unused-ratio 0.2 --outcome-low 80 --outcome-high 200
          --spending-gap-ratio 0.1 --revision-ratio 0.01（複数年度）

データは <data>/raw/ に ZIP、<data>/csv/ に CSV として置く。
` + render.Attribution + `
` + render.Disclaimer + `
ソースコード: ` + render.Repo + `（MIT）
`

// version はリリースのビルドで -ldflags "-X main.version=vX.Y.Z" から入れる。
// 空なら go install で入ったモジュールのバージョン（手元のビルドは "(devel)"）を使う。
var version = ""

func versionString() string {
	if version != "" {
		return version
	}
	if bi, ok := debug.ReadBuildInfo(); ok && bi.Main.Version != "" {
		return bi.Main.Version
	}
	return "(devel)"
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "zailoop:", err)
		if errors.Is(err, errUsage) {
			os.Exit(2)
		}
		os.Exit(1)
	}
}

var errUsage = errors.New("usage")

func run(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, usage)
		return errUsage
	}
	switch args[0] {
	case "fetch":
		return runFetch(args[1:])
	case "show":
		return runShow(args[1:])
	case "build":
		return runBuild(args[1:])
	case "version", "--version", "-v":
		fmt.Println("zailoop", versionString())
		return nil
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	}
	fmt.Fprint(os.Stderr, usage)
	return fmt.Errorf("%w: 不明なサブコマンド %q", errUsage, args[0])
}

func commonFlags(fs *flag.FlagSet) (*int, *string) {
	year := fs.Int("year", 2024, "事業年度")
	data := fs.String("data", "data", "データディレクトリ")
	return year, data
}

// yearsFlag は --years 2024,2025 を解析する。未指定なら --year 1 つ。
func yearsFlag(fs *flag.FlagSet) *string {
	return fs.String("years", "", "結合する事業年度をカンマ区切りで（例: 2024,2025）。未指定なら --year のみ")
}

func parseYears(years string, year int) ([]int, error) {
	if strings.TrimSpace(years) == "" {
		return []int{year}, nil
	}
	var out []int
	seen := map[int]bool{}
	for _, p := range strings.Split(years, ",") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		y, err := strconv.Atoi(p)
		if err != nil || y < 2000 || y > 2100 {
			return nil, fmt.Errorf("%w: --years の値 %q が年度ではありません", errUsage, p)
		}
		if seen[y] {
			return nil, fmt.Errorf("%w: --years に %d が重複しています", errUsage, y)
		}
		seen[y] = true
		out = append(out, y)
	}
	if len(out) == 0 {
		return nil, fmt.Errorf("%w: --years が空です", errUsage)
	}
	sort.Ints(out)
	return out, nil
}

func dirsFor(data string, years []int) []rs.Dir {
	var dirs []rs.Dir
	for _, y := range years {
		dirs = append(dirs, rs.Dir{Path: filepath.Join(data, "csv"), Year: y})
	}
	return dirs
}

// parseInterspersed はフラグと位置引数の順序を問わずに解析し、位置引数を返す。
// 標準の flag は最初の位置引数で解析を止めるため、`show 884 --year 2024` のような
// README の書き方を受け付けるにはこれが必要。トークンを 1 つずつ見て、
// フラグなら（値を取るフラグは次のトークンも含めて）fs.Parse に渡し、それ以外は位置引数に積む。
// 単独の "--" はそこで終端し、以降はすべて位置引数。フラグの値として現れた "--" は終端にしない。
func parseInterspersed(fs *flag.FlagSet, args []string) ([]string, error) {
	var positional []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			return append(positional, args[i+1:]...), nil
		}
		if len(a) < 2 || a[0] != '-' || a == "-" {
			positional = append(positional, a)
			continue
		}
		name := strings.TrimLeft(a, "-")
		if eq := strings.IndexByte(name, '='); eq >= 0 {
			name = name[:eq]
		}
		f := fs.Lookup(name)
		if f == nil {
			// 未定義フラグは fs.Parse にエラーを出させる（-h も同様）
			return nil, fs.Parse([]string{a})
		}
		toks := []string{a}
		if !strings.Contains(a, "=") && !isBoolFlag(f) && i+1 < len(args) {
			i++
			toks = append(toks, args[i])
		}
		if err := fs.Parse(toks); err != nil {
			return nil, err
		}
	}
	return positional, nil
}

func isBoolFlag(f *flag.Flag) bool {
	b, ok := f.Value.(interface{ IsBoolFlag() bool })
	return ok && b.IsBoolFlag()
}

func runFetch(args []string) error {
	fs := flag.NewFlagSet("fetch", flag.ContinueOnError)
	year, data := commonFlags(fs)
	refresh := fs.Bool("refresh", false, "既存の ZIP も配布元から取り直し、内容が変わったものだけ差し替える（旧版は data/raw/old/ に残す）")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return errUsage
	}
	if len(pos) != 0 {
		return fmt.Errorf("%w: fetch は位置引数を取りません: %v", errUsage, pos)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	csvDir := filepath.Join(*data, "csv")
	if _, err := fetch.Fetch(ctx, *year, filepath.Join(*data, "raw"), csvDir, fetch.Options{Log: os.Stderr, Refresh: *refresh}); err != nil {
		return err
	}
	return checkHeaders(os.Stderr, csvDir, *year)
}

// checkHeaders は取得した年度のヘッダを前年度（手元にあれば）と比べて w に出し、
// zailoop が読む列が欠けていればエラーを返す（取得したファイルはそのまま残る）。
func checkHeaders(w io.Writer, csvDir string, year int) error {
	cur := rs.Dir{Path: csvDir, Year: year}
	prev := rs.Dir{Path: csvDir, Year: year - 1}
	if ph, err := prev.Headers(); err != nil {
		return err
	} else if len(ph) > 0 {
		diffs, err := rs.CompareHeaders(prev, cur)
		if err != nil {
			return err
		}
		ch, err := cur.Headers()
		if err != nil {
			return err
		}
		fmt.Fprintf(w, "ヘッダの比較（%d → %d）: %d 表中 %d 表に差\n", year-1, year, max(len(ph), len(ch)), len(diffs))
		for _, d := range diffs {
			switch {
			case d.OnlyPrev:
				fmt.Fprintf(w, "  %-4s %d 年度にだけある表\n", d.Table, year-1)
			case d.OnlyCur:
				fmt.Fprintf(w, "  %-4s %d 年度にだけある表\n", d.Table, year)
			default:
				fmt.Fprintf(w, "  %-4s 追加 %s\n", d.Table, columnList(d.Added))
				fmt.Fprintf(w, "       削除 %s\n", columnList(d.Removed))
			}
		}
	}
	missing, err := cur.MissingColumns()
	if err != nil {
		return err
	}
	if len(missing) == 0 {
		fmt.Fprintln(w, "zailoop が読む列: 10 表すべてそろっている")
		return nil
	}
	tables := make([]string, 0, len(missing))
	for t := range missing {
		tables = append(tables, t)
	}
	sort.Strings(tables)
	var parts []string
	for _, t := range tables {
		parts = append(parts, t+" "+strings.Join(missing[t], "、"))
	}
	return fmt.Errorf("取得は完了。zailoop が読む列が不足: %s（docs/data-survey.md と internal/rs の columnAliases を見直す）", strings.Join(parts, " / "))
}

func columnList(cols []string) string {
	if len(cols) == 0 {
		return "なし"
	}
	return strings.Join(cols, "、")
}

func runShow(args []string) error {
	fs := flag.NewFlagSet("show", flag.ContinueOnError)
	year, data := commonFlags(fs)
	years := yearsFlag(fs)
	sources := fs.Bool("sources", false, "元データの要約の下に CSV ファイル名を一覧する")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return errUsage
	}
	if len(pos) != 1 {
		return fmt.Errorf("%w: show には予算事業ID を 1 つ指定する", errUsage)
	}
	id := pos[0]
	ys, err := parseYears(*years, *year)
	if err != nil {
		return err
	}
	var sheets []*rs.Sheet
	for _, dir := range dirsFor(*data, ys) {
		sheet, err := dir.LoadSheet(id)
		if errors.Is(err, rs.ErrNotFound) {
			continue
		}
		if err != nil {
			return err
		}
		sheets = append(sheets, sheet)
	}
	if len(sheets) == 0 {
		return fmt.Errorf("予算事業ID %s は %v 年度のデータにありません", id, ys)
	}
	opt := render.Options{SourceFiles: *sources}
	if len(ys) == 1 {
		return render.Text(os.Stdout, lifecycle.Build(sheets[0], lifecycle.Options{}), opt)
	}
	return render.Timeline(os.Stdout, lifecycle.Track(sheets, lifecycle.Thresholds{}), opt)
}

func runBuild(args []string) error {
	fs := flag.NewFlagSet("build", flag.ContinueOnError)
	year, data := commonFlags(fs)
	years := yearsFlag(fs)
	out := fs.String("out", "site", "出力ディレクトリ")
	jsonOut := fs.String("json-out", "", "機械可読 JSON を <dir>/data/v1/ にも書く（--out の外。例: mcp/public）。仕様は docs/json-v1.md")
	d := lifecycle.DefaultThresholds()
	var th lifecycle.Thresholds
	fs.Float64Var(&th.RequestGapRatio, "gap-ratio", d.RequestGapRatio, "当初/要求 がこれ未満で「要求と成立の乖離」")
	fs.Float64Var(&th.LowExecRate, "min-exec-rate", d.LowExecRate, "執行率がこれ未満で「低執行」")
	fs.Int64Var(&th.LargeUnusedYen, "min-unused", d.LargeUnusedYen, "不用相当額（円）がこれ以上で「大きな不用」")
	fs.Float64Var(&th.LargeUnusedRatio, "unused-ratio", d.LargeUnusedRatio, "不用相当額/現額 がこれ以上で「大きな不用」")
	fs.Float64Var(&th.OutcomeShortfall, "outcome-low", d.OutcomeShortfall, "アウトカム達成率（%）がこれ未満で「成果未達」")
	fs.Float64Var(&th.OutcomeOvershoot, "outcome-high", d.OutcomeOvershoot, "アウトカム達成率（%）がこれ超で「成果超過」")
	fs.Float64Var(&th.SpendingGapRatio, "spending-gap-ratio", d.SpendingGapRatio, "執行額と支出の計の差/執行額 がこれを超えると「執行額と支出先の差」")
	fs.Float64Var(&th.RevisionRatio, "revision-ratio", d.RevisionRatio, "シート間で同じ予算年度の金額の変化率がこれ以上で「シート間の改訂」（複数年度）")
	pos, err := parseInterspersed(fs, args)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return errUsage
	}
	if len(pos) != 0 {
		return fmt.Errorf("%w: build は位置引数を取りません: %v", errUsage, pos)
	}
	ys, err := parseYears(*years, *year)
	if err != nil {
		return err
	}
	st, err := site.BuildMulti(rs.Multi{Dirs: dirsFor(*data, ys)}, *out, site.Options{Year: ys[len(ys)-1], Thresholds: th, Log: os.Stderr, JSONRoot: *jsonOut})
	if err != nil {
		return err
	}
	fmt.Fprintf(os.Stderr, "%d 事業, %.1f MB, %s → %s\n", st.Projects, float64(st.Bytes)/1e6, st.Elapsed.Round(time.Millisecond), *out)
	return nil
}
