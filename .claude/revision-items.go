//go:build ignore

// 兆候「シート間の改訂」（amount_revised）に数える改訂について、新旧シートの 2-1 会計別の内訳・2-2 の予算種別と目・1-2 備考を並べる。
// 確認記録（checks/<ID>.md）の sheet_ref の候補を作るための補助で、兆候にもサイトにも使わない（LESSONS 2026-11-25）。
// 使い方: go run .claude/revision-items.go [-dir data/csv] [-years 2024,2025,2026] [-all] [-summary] [予算事業ID ...]
// 出力は TSV。先頭の「# 」の行は列の説明・出典と注記（grep -v '^#' で外せる）。
// ID を省くと「シート間の改訂」がある事業すべて。
//
// 行の種類（1 列目）:
//   - rev: 改訂 1 つ。lifecycle.QualifyingRevisions のまま
//   - acct: 改訂のあった予算年度の 2-1 会計別の行。旧シートと新シートを会計区分・会計・勘定で並べる
//   - item: 同じ予算年度の 2-2 を予算種別・会計・組織・項・目で足し、旧と新を並べる。既定は額が違う行だけ（-all で全部）
//   - note: 1-2 備考（旧シートと新シート。同じ文なら新は「同じ」）
//   - mid: 旧シートと新シートの間にあるシートの 1-2 備考（2024 → 2026 の組なら 2025 年度シート）。訂正の理由が間のシートにだけ書かれ、新しいシートで消えていることがある
//
// 決まり:
//   - 改訂かどうか・閾値は lifecycle.QualifyingRevisions（既定の Thresholds）をそのまま使い、ここでは判定し直さない
//   - 2-1 のセルは書かれたとおりに出す。空欄は「(空欄)」と出し、0 と区別する（新形式は 0 を空欄で書くことがある）
//   - 2-2 の空欄は 0 として足す。足した行がすべて空欄なら「(空欄)」
//   - レコード番号（rNNNN）は CSV の論理レコード番号で、ヘッダを 1 とする
//   - どちらのシートの値が正しいかは言わない
package main

import (
	"encoding/csv"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
	"github.com/kwrkb/zailoop/internal/rs"
)

// each は 1 ファイルを読み、列名で引ける行と論理レコード番号（ヘッダを 1）を渡す。
func each(dir, prefix string, year int, fn func(rec int, col func(string) string)) {
	paths, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%s_RS_%d_*.csv", prefix, year)))
	if len(paths) != 1 {
		fmt.Fprintf(os.Stderr, "%s の %d 年度 CSV が 1 つに定まらない: %v\n", prefix, year, paths)
		os.Exit(1)
	}
	f, err := os.Open(paths[0])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	idx := map[string]int{}
	for i, h := range head {
		idx[strings.TrimPrefix(h, "\xef\xbb\xbf")] = i
	}
	for rec := 2; ; rec++ {
		row, err := r.Read()
		if err == io.EOF {
			return
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		fn(rec, func(name string) string {
			i, ok := idx[name]
			if !ok {
				fmt.Fprintf(os.Stderr, "%s の %d 年度に列 %q がない\n", prefix, year, name)
				os.Exit(1)
			}
			if i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		})
	}
}

// yen は 2-2 の金額の欄を読む。空欄は 0。読めなければ ok が false。
func yen(s string) (int64, bool) {
	s = strings.ReplaceAll(s, ",", "")
	if s == "" {
		return 0, true
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, true
	}
	f, err := strconv.ParseFloat(s, 64)
	return int64(f), err == nil
}

// tsv は TSV のセルに入れられるようにタブと改行を空白にする。
func tsv(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

// raw は 2-1 のセルを書かれたとおりに出す。空欄は 0 と区別する。
func raw(s string) string {
	if s == "" {
		return "(空欄)"
	}
	return s
}

// joinNamed は複数の欄（補正の第1次〜第5次など）のうち 0 でも空欄でもないものを「名前=値」で並べる。
// そういう欄がなければ、0 と書かれた欄が 1 つでもあれば「0」、すべて空欄なら「(空欄)」。
func joinNamed(col func(string) string, names ...string) string {
	var out []string
	zero := false
	for _, n := range names {
		switch v := col(n); v {
		case "":
		case "0":
			zero = true
		default:
			out = append(out, n+"="+v)
		}
	}
	switch {
	case len(out) > 0:
		return strings.Join(out, "；")
	case zero:
		return "0"
	}
	return "(空欄)"
}

// pair は改訂 1 組の予算年度と新旧シート。
type pair struct{ fy, old, new int }

type project struct {
	name, ministry string
	revs           []lifecycle.Revision
}

type sheetFY struct {
	id        string
	sheet, fy int
}

// acctRow は 2-1 の会計別の行 1 つ（書かれたとおりの文字列）。
type acctRow struct {
	key                                                          string // 会計区分／会計／勘定
	initial, supp, carriedIn, reserve, current, executed, remark string
	rec                                                          int
}

// cell は 2-2 の 1 つの目の額（同じ目の行は足し合わせる）。
type cell struct {
	amount int64
	recs   []int
	blank  bool // 足した行がすべて空欄
	bad    bool
}

func (c *cell) add(s string, rec int) {
	v, ok := yen(s)
	if len(c.recs) == 0 {
		c.blank = true
	}
	c.blank = c.blank && s == ""
	c.amount += v
	c.recs = append(c.recs, rec)
	if !ok {
		c.bad = true
	}
}

func (c *cell) String() string {
	switch {
	case c == nil || len(c.recs) == 0:
		return "-"
	case c.bad:
		return "読めない"
	case c.blank:
		return "(空欄)"
	}
	return strconv.FormatInt(c.amount, 10)
}

func (c *cell) ref() string {
	if c == nil || len(c.recs) == 0 {
		return "-"
	}
	out := make([]string, len(c.recs))
	for i, r := range c.recs {
		out[i] = fmt.Sprintf("r%d", r)
	}
	return strings.Join(out, ",")
}

func refOf(sheet, rec int, file string) string {
	if rec == 0 {
		return "-"
	}
	return fmt.Sprintf("%d %s r%d", sheet, file, rec)
}

func main() {
	dir := flag.String("dir", "data/csv", "CSV のディレクトリ")
	yearsFlag := flag.String("years", "2024,2025,2026", "読むシートの事業年度（カンマ区切り）")
	all := flag.Bool("all", false, "2-2 の目を額が同じものも含めてすべて出す")
	summary := flag.Bool("summary", false, "rev の行だけ出す")
	flag.Parse()
	want := map[string]bool{}
	for _, a := range flag.Args() {
		want[a] = true
	}

	var dirs []rs.Dir
	for _, s := range strings.Split(*yearsFlag, ",") {
		y, err := strconv.Atoi(strings.TrimSpace(s))
		if err != nil {
			fmt.Fprintf(os.Stderr, "-years が読めない: %q\n", s)
			os.Exit(2)
		}
		dirs = append(dirs, rs.Dir{Path: *dir, Year: y})
	}

	projects := map[string]*project{}
	need := map[int]map[string]bool{} // シート年度 → 予算事業ID
	var sheetYears []int
	for _, d := range dirs {
		sheetYears = append(sheetYears, d.Year)
	}
	sort.Ints(sheetYears)
	err := rs.Multi{Dirs: dirs}.Each(func(sheets []*rs.Sheet) error {
		tl := lifecycle.Track(sheets, lifecycle.Thresholds{})
		if len(want) > 0 && !want[tl.ID] {
			return nil
		}
		revs := lifecycle.QualifyingRevisions(tl, lifecycle.Thresholds{})
		if len(revs) == 0 {
			return nil
		}
		projects[tl.ID] = &project{name: tsv(tl.Latest.Project.Name), ministry: tsv(tl.Latest.Project.Ministry), revs: revs}
		for _, r := range revs {
			for _, y := range sheetYears {
				if y < r.OldSheet || y > r.NewSheet {
					continue
				}
				if need[y] == nil {
					need[y] = map[string]bool{}
				}
				need[y][tl.ID] = true
			}
		}
		return nil
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	accts := map[sheetFY][]acctRow{}
	items := map[sheetFY]map[string]*cell{}
	remarks := map[sheetFY]acctRow{} // fy は 0。remark と rec だけ使う
	if !*summary {
		var years []int
		for y := range need {
			years = append(years, y)
		}
		sort.Ints(years)
		for _, sy := range years {
			ids := need[sy]
			each(*dir, "2-1", sy, func(rec int, col func(string) string) {
				id := col("予算事業ID")
				if !ids[id] || col("会計") == "" {
					return
				}
				fy, _ := strconv.Atoi(col("予算年度"))
				key := tsv(col("会計区分") + "／" + col("会計"))
				if s := col("勘定"); s != "" {
					key += "／" + tsv(s)
				}
				k := sheetFY{id, sy, fy}
				accts[k] = append(accts[k], acctRow{
					key:       key,
					initial:   raw(col("当初予算")),
					supp:      joinNamed(col, "第1次補正予算", "第2次補正予算", "第3次補正予算", "第4次補正予算", "第5次補正予算"),
					carriedIn: raw(col("前年度から繰越し")),
					reserve:   joinNamed(col, "予備費等1", "予備費等2", "予備費等3", "予備費等4"),
					current:   raw(col("歳出予算現額")),
					executed:  raw(col("執行額")),
					remark:    tsv(col("備考")),
					rec:       rec,
				})
			})
			each(*dir, "2-2", sy, func(rec int, col func(string) string) {
				id := col("予算事業ID")
				if !ids[id] {
					return
				}
				fy, _ := strconv.Atoi(col("予算年度"))
				acct := col("会計")
				if s := col("勘定"); s != "" {
					acct += "／" + s
				}
				name := strings.Join([]string{tsv(col("予算種別")), tsv(acct), tsv(col("組織・勘定")), tsv(col("項")), tsv(col("目"))}, "\t")
				k := sheetFY{id, sy, fy}
				if items[k] == nil {
					items[k] = map[string]*cell{}
				}
				if items[k][name] == nil {
					items[k][name] = &cell{}
				}
				items[k][name].add(col("予算額（歳出予算項目ごと）"), rec)
			})
			each(*dir, "1-2", sy, func(rec int, col func(string) string) {
				id := col("予算事業ID")
				if !ids[id] {
					return
				}
				remarks[sheetFY{id, sy, 0}] = acctRow{remark: tsv(col("備考")), rec: rec}
			})
		}
	}

	ids := make([]string, 0, len(projects))
	for id := range projects {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, _ := strconv.Atoi(ids[i])
		b, _ := strconv.Atoi(ids[j])
		return a < b
	})

	fmt.Println("# " + render.Attribution)
	fmt.Println("# " + render.Disclaimer)
	fmt.Println("# rev\t予算事業ID\t予算年度\t項目\t旧シート\t旧\t新シート\t新\t差（新−旧）\t変化率\t府省庁\t事業名")
	if !*summary {
		fmt.Println("# acct\t予算事業ID\t予算年度\t旧シート\t新シート\t会計区分／会計／勘定\t当初 旧\t当初 新\t補正 旧\t補正 新\t前年度から繰越し 旧\t前年度から繰越し 新\t予備費等 旧\t予備費等 新\t歳出予算現額 旧\t歳出予算現額 新\t執行額 旧\t執行額 新\t備考 旧\t備考 新\t場所 旧\t場所 新")
		fmt.Println("# item\t予算事業ID\t予算年度\t旧シート\t新シート\t予算種別\t会計\t組織・勘定\t項\t目\t旧\t場所 旧\t新\t場所 新\t差（新−旧）")
		fmt.Println("# note\t予算事業ID\t旧シート\t新シート\t1-2 備考 旧\t場所 旧\t1-2 備考 新\t場所 新")
		fmt.Println("# mid\t予算事業ID\t旧シート\t新シート\t間のシート\t1-2 備考\t場所")
	}
	count := map[string]int{}
	nrev := 0
	for _, id := range ids {
		p := projects[id]
		var pairs []pair
		seen := map[pair]bool{}
		for _, r := range p.revs {
			pr := pair{r.FY, r.OldSheet, r.NewSheet}
			if !seen[pr] {
				seen[pr] = true
				pairs = append(pairs, pr)
			}
		}
		sort.Slice(pairs, func(i, j int) bool {
			a, b := pairs[i], pairs[j]
			if a.fy != b.fy {
				return a.fy < b.fy
			}
			if a.old != b.old {
				return a.old < b.old
			}
			return a.new < b.new
		})
		for _, r := range p.revs {
			nrev++
			count[r.Item]++
			newText := strconv.FormatInt(r.New.Value, 10)
			if r.NewBlank {
				newText = "(空欄)"
			}
			ratio := "-"
			if r.Old.Value != 0 {
				ratio = fmt.Sprintf("%+.1f%%", float64(r.New.Value-r.Old.Value)/math.Abs(float64(r.Old.Value))*100)
			}
			fmt.Printf("rev\t%s\t%d\t%s\t%d\t%d\t%d\t%s\t%d\t%s\t%s\t%s\n",
				id, r.FY, r.Item, r.OldSheet, r.Old.Value, r.NewSheet, newText, r.New.Value-r.Old.Value, ratio, p.ministry, p.name)
		}
		if *summary {
			continue
		}
		notes := map[[2]int]bool{}
		for _, pr := range pairs {
			// 2-1 会計別: 会計区分・会計・勘定で旧と新を並べる
			oldRows, newRows := accts[sheetFY{id, pr.old, pr.fy}], accts[sheetFY{id, pr.new, pr.fy}]
			var keys []string
			byKey := map[string][2]*acctRow{}
			for i := range oldRows {
				r := &oldRows[i]
				v := byKey[r.key]
				if v[0] == nil && v[1] == nil {
					keys = append(keys, r.key)
				}
				v[0] = r
				byKey[r.key] = v
			}
			for i := range newRows {
				r := &newRows[i]
				v := byKey[r.key]
				if v[0] == nil && v[1] == nil {
					keys = append(keys, r.key)
				}
				v[1] = r
				byKey[r.key] = v
			}
			for _, k := range keys {
				v := byKey[k]
				get := func(r *acctRow, f func(*acctRow) string) string {
					if r == nil {
						return "-"
					}
					return f(r)
				}
				fields := []func(*acctRow) string{
					func(r *acctRow) string { return r.initial },
					func(r *acctRow) string { return r.supp },
					func(r *acctRow) string { return r.carriedIn },
					func(r *acctRow) string { return r.reserve },
					func(r *acctRow) string { return r.current },
					func(r *acctRow) string { return r.executed },
					func(r *acctRow) string { return r.remark },
				}
				cols := []string{"acct", id, strconv.Itoa(pr.fy), strconv.Itoa(pr.old), strconv.Itoa(pr.new), k}
				for _, f := range fields {
					cols = append(cols, get(v[0], f), get(v[1], f))
				}
				oldRef, newRef := "-", "-"
				if v[0] != nil {
					oldRef = refOf(pr.old, v[0].rec, "2-1")
				}
				if v[1] != nil {
					newRef = refOf(pr.new, v[1].rec, "2-1")
				}
				cols = append(cols, oldRef, newRef)
				fmt.Println(strings.Join(cols, "\t"))
			}

			// 2-2: 予算種別・会計・組織・項・目で旧と新を並べる
			oi, ni := items[sheetFY{id, pr.old, pr.fy}], items[sheetFY{id, pr.new, pr.fy}]
			var names []string
			for n := range oi {
				names = append(names, n)
			}
			for n := range ni {
				if oi[n] == nil {
					names = append(names, n)
				}
			}
			sort.Strings(names)
			for _, n := range names {
				o, nw := oi[n], ni[n]
				var ov, nv int64
				if o != nil {
					ov = o.amount
				}
				if nw != nil {
					nv = nw.amount
				}
				if !*all && o != nil && nw != nil && ov == nv && o.blank == nw.blank {
					continue
				}
				oldRef, newRef := "-", "-"
				if o != nil {
					oldRef = fmt.Sprintf("%d 2-2 %s", pr.old, o.ref())
				}
				if nw != nil {
					newRef = fmt.Sprintf("%d 2-2 %s", pr.new, nw.ref())
				}
				fmt.Printf("item\t%s\t%d\t%d\t%d\t%s\t%s\t%s\t%s\t%s\t%d\n",
					id, pr.fy, pr.old, pr.new, n, o.String(), oldRef, nw.String(), newRef, nv-ov)
			}

			// 1-2 備考: 新旧シートの組ごとに 1 回
			if nk := [2]int{pr.old, pr.new}; !notes[nk] {
				notes[nk] = true
				o, nw := remarks[sheetFY{id, pr.old, 0}], remarks[sheetFY{id, pr.new, 0}]
				newText := nw.remark
				if newText != "" && newText == o.remark {
					newText = "同じ"
				}
				fmt.Printf("note\t%s\t%d\t%d\t%s\t%s\t%s\t%s\n",
					id, pr.old, pr.new, raw(o.remark), refOf(pr.old, o.rec, "1-2"), raw(newText), refOf(pr.new, nw.rec, "1-2"))
				for _, y := range sheetYears {
					if m := remarks[sheetFY{id, y, 0}]; pr.old < y && y < pr.new && m.rec != 0 {
						fmt.Printf("mid\t%s\t%d\t%d\t%d\t%s\t%s\n", id, pr.old, pr.new, y, raw(m.remark), refOf(y, m.rec, "1-2"))
					}
				}
			}
		}
	}
	fmt.Fprintf(os.Stderr, "シート間の改訂がある事業 %d 件、改訂 %d 件\n", len(ids), nrev)
	for _, s := range []string{"当初予算", "歳出予算現額", "執行額"} {
		fmt.Fprintf(os.Stderr, "  %s: %d\n", s, count[s])
	}
	fmt.Fprintln(os.Stderr, render.Attribution)
	fmt.Fprintln(os.Stderr, render.Disclaimer)
}
