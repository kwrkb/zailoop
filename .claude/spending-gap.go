//go:build ignore

// 前年度の執行額（2-1）と、担当組織から直接支出したブロックの合計（5-1・5-2）＋国自らが支出する間接経費（5-2）を突き合わせ、
// 差のある事業について、ブロックごとの額・資金の流れ・予算表・シートの説明の記載を並べる。
// 確認記録（checks/<ID>.md）の sheet_ref の候補を作るための補助。
// 使い方: go run .claude/spending-gap.go [-dir data/csv] [-year 2026] [-ratio 0.1] [-summary] [予算事業ID ...]
// 出力は TSV。先頭の「# 」の行は出典・注記と列の説明（grep -v '^#' で外せる）。
// ID を省くと差が -ratio を超える事業すべて（差の絶対値の大きい順）。ID を指定すると差がなくても出す。
//
// 行の種類（1 列目）:
//   - gap: 照合 1 件。執行額・直接支出の計・間接経費・差・比・手がかり
//   - block: 5-1 のブロック 1 つ。5-2 から見た位置（直接／経由／直接と経由／流れの記載なし）と額
//   - flow: 5-2 の補足情報が書かれた流れ
//   - budget: 2-1 の予算年度ごとの合計（FY N-1・N・N+1。N はシート年度の前年度）
//   - text: 1-2 備考、2-1 の増減理由・特記事項（FY N-1・N・N+1）
//
// 決まり:
//   - 直接支出のブロックは、5-2 で「担当組織からの支出」が TRUE の流れがあり、支出元のブロックがある流れがないもの
//   - 執行額が空欄か 0 以下の事業、直接支出のブロックがない事業、直接支出のブロックに合計支出額が未記載のものがある事業、金額が未記載の間接経費がある事業は照合しない（0 とみなさない）
//   - 「次の段」は、そのブロックだけを支出元とするブロック。未記載の額が混じるブロックは置き換えない
//   - 「手がかり」は額が 1% 以内で合う相手を機械的に挙げるだけで、原因を言うものではない
//   - レコード番号（rNNNN）は CSV の論理レコード番号で、ヘッダを 1 とする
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

	"github.com/kwrkb/zailoop/internal/render"
)

func fail(format string, a ...any) {
	fmt.Fprintf(os.Stderr, format+"\n", a...)
	os.Exit(1)
}

// each は 1 ファイルを読み、列名で引ける行と論理レコード番号（ヘッダを 1）を渡す。
func each(dir, prefix string, year int, fn func(rec int, col func(string) string)) {
	paths, _ := filepath.Glob(filepath.Join(dir, fmt.Sprintf("%s_RS_%d_*.csv", prefix, year)))
	if len(paths) != 1 {
		fail("%s の %d 年度 CSV が 1 つに定まらない: %v", prefix, year, paths)
	}
	f, err := os.Open(paths[0])
	if err != nil {
		fail("%v", err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	head, err := r.Read()
	if err != nil {
		fail("%v", err)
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
			fail("%v", err)
		}
		fn(rec, func(name string) string {
			i, ok := idx[name]
			if !ok {
				fail("%s の %d 年度に列 %q がない", prefix, year, name)
			}
			if i >= len(row) {
				return ""
			}
			return strings.TrimSpace(row[i])
		})
	}
}

// yen は金額の欄を読む。空欄は ok が false。数値でなければ止まる。
func yen(s string) (int64, bool) {
	s = strings.ReplaceAll(s, ",", "")
	if s == "" {
		return 0, false
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v, true
	}
	f, err := strconv.ParseFloat(s, 64)
	if err != nil || f != math.Trunc(f) {
		fail("金額を読めない: %q", s)
	}
	return int64(f), true
}

func tsv(s string) string {
	if s = strings.Join(strings.Fields(s), " "); s == "" {
		return "-"
	}
	return s
}

type budget struct {
	rec                                       int
	initial, supp, carried, current, executed string
	reason, remarks                           string
}

type block struct {
	number, name, role string
	total              int64
	valid              bool
	payees             []string
	first, last        int
}

type flow struct {
	rec            int
	from, to, note string
	ministry       bool
}

type project struct {
	id, name, ministry, remark string
	remarkRec                  int
	budgets                    map[int]*budget
	blocks                     []*block
	flows                      []flow
	indirect                   int64
	indirectRecs               []string
	indirectBlank              bool // 名称か項目だけがあって金額が未記載の間接経費がある
}

const total = "（一般会計・特別会計合計）"

func load(dir string, year int) (map[string]*project, []string) {
	ps := map[string]*project{}
	var ids []string
	each(dir, "1-2", year, func(rec int, col func(string) string) {
		id := col("予算事業ID")
		if ps[id] != nil {
			return // 主要経費で重複する行
		}
		ps[id] = &project{id: id, name: col("事業名"), ministry: col("府省庁"), remark: col("備考"), remarkRec: rec, budgets: map[int]*budget{}}
		ids = append(ids, id)
	})
	get := func(id, table string) *project {
		p := ps[id]
		if p == nil {
			fail("%s の %d 年度の予算事業ID %s が 1-2 にない", table, year, id)
		}
		return p
	}
	each(dir, "2-1", year, func(rec int, col func(string) string) {
		fy, err := strconv.Atoi(col("予算年度"))
		if err != nil {
			return
		}
		p := get(col("予算事業ID"), "2-1")
		if p.budgets[fy] != nil {
			return // 会計ごとの行には同じ合計が繰り返し入る
		}
		p.budgets[fy] = &budget{
			rec: rec, initial: col("当初予算" + total), supp: col("補正予算" + total), carried: col("前年度から繰越し" + total),
			current: col("計（一般会計・特別会計歳出予算現額合計）"), executed: col("執行額" + total),
			reason: col("主な増減理由"), remarks: col("その他特記事項"),
		}
	})
	each(dir, "5-1", year, func(rec int, col func(string) string) {
		no := col("支出先ブロック番号")
		if no == "" {
			return
		}
		p := get(col("予算事業ID"), "5-1")
		var b *block
		for _, x := range p.blocks {
			if x.number == no {
				b = x
			}
		}
		if b == nil {
			b = &block{number: no, name: col("支出先ブロック名"), role: col("事業を行う上での役割"), first: rec}
			p.blocks = append(p.blocks, b)
		}
		b.last = rec
		if v, ok := yen(col("ブロックの合計支出額")); ok {
			b.total += v // 同じ番号でブロック名が違うものは別に合計が載る
			b.valid = true
		}
		if v := col("支出先の合計支出額"); v != "" && len(b.payees) < 3 {
			b.payees = append(b.payees, col("支出先名")+"="+v)
		}
	})
	each(dir, "5-2", year, func(rec int, col func(string) string) {
		p := get(col("予算事業ID"), "5-2")
		if to := col("支出先の支出先ブロック"); to != "" {
			p.flows = append(p.flows, flow{rec: rec, from: col("支出元の支出先ブロック"), to: to, note: col("資金の流れの補足情報"),
				ministry: strings.EqualFold(col("担当組織からの支出"), "TRUE")})
		}
		if v, ok := yen(col("国自らが支出する間接経費の金額")); ok {
			p.indirect += v
			p.indirectRecs = append(p.indirectRecs, fmt.Sprintf("r%d", rec))
		} else if col("国自らが支出する間接経費") != "" || col("国自らが支出する間接経費の項目") != "" {
			p.indirectBlank = true
		}
	})
	return ps, ids
}

// place は 5-2 から見たブロックの位置。
func (p *project) place(no string) string {
	ministry, payer := false, false
	for _, f := range p.flows {
		if f.to == no {
			ministry = ministry || f.ministry
			payer = payer || f.from != ""
		}
	}
	switch {
	case ministry && payer:
		return "直接と経由"
	case ministry:
		return "直接"
	case payer:
		return "経由"
	}
	return "流れの記載なし"
}

// nextTier は、次の段（そのブロックだけを支出元とするブロック）がある直接支出のブロックを次の段の合計に置き換えたときの増減と、
// 置き換えたブロックの番号を返す。次の段に未記載の額があるブロックは置き換えない。
func (p *project) nextTier(tops []*block) (diff int64, names string) {
	payers := map[string]map[string]bool{}
	for _, f := range p.flows {
		if payers[f.to] == nil {
			payers[f.to] = map[string]bool{}
		}
		payers[f.to][f.from] = true
	}
	var used []string
	for _, x := range tops {
		var sum int64
		n, ok := 0, true
		for _, y := range p.blocks {
			if y.number == x.number || !payers[y.number][x.number] {
				continue
			}
			n++
			ok = ok && y.valid && len(payers[y.number]) == 1
			sum += y.total
		}
		if n > 0 && ok {
			diff += sum - x.total
			used = append(used, x.number)
		}
	}
	return diff, strings.Join(used, "・")
}

type gap struct {
	p                      *project
	state                  string // 照合しない理由。空なら照合した
	executed, direct, both int64
	orphan                 int64
	ratio                  float64
	hints                  []string
}

func (g *gap) spent() int64 { return g.direct + g.p.indirect }

func near(a, b int64) bool {
	return b != 0 && math.Abs(float64(a-b)) <= 0.01*math.Abs(float64(b))
}

func check(p *project, fy int) *gap {
	g := &gap{p: p}
	b := p.budgets[fy]
	if b == nil {
		g.state = "予算表に行なし"
		return g
	}
	ex, ok := yen(b.executed)
	if !ok || ex <= 0 {
		g.state = "執行額が空欄か 0 以下"
		return g
	}
	g.executed = ex
	seen := map[string]bool{}
	direct := 0
	for _, x := range p.blocks {
		seen[x.number] = true
		switch p.place(x.number) {
		case "直接":
			direct++
			if !x.valid {
				g.state = "合計支出額が未記載のブロックあり"
			}
			g.direct += x.total
		case "直接と経由":
			g.both += x.total
		case "流れの記載なし":
			g.orphan += x.total
		}
	}
	for _, f := range p.flows {
		if p.place(f.to) == "直接" && !seen[f.to] {
			g.state = "5-1 にないブロックあり"
		}
	}
	if g.state == "" && p.indirectBlank {
		g.state = "金額が未記載の間接経費あり"
	}
	if g.state == "" && direct == 0 {
		g.state = "直接支出のブロックなし"
	}
	if g.state != "" {
		return g
	}
	s := g.spent()
	g.ratio = float64(s-ex) / float64(ex)
	if near(s, ex) {
		return g
	}
	hint := func(ok bool, t string) {
		if ok {
			g.hints = append(g.hints, t)
		}
	}
	hint(p.indirect != 0 && near(g.direct, ex), "間接経費を足さなければ執行額と合う")
	hint(g.both != 0 && near(s+g.both, ex), "直接と経由の両方に当たるブロックを足すと執行額と合う")
	hint(g.orphan != 0 && near(s+g.orphan, ex), "流れの記載がないブロックを足すと執行額と合う")
	hint(near(s*1000, ex) || near(s, ex*1000), "1,000 倍の桁違い")
	val := func(y int, f func(*budget) string) int64 {
		if x := p.budgets[y]; x != nil {
			v, _ := yen(f(x))
			return v
		}
		return 0
	}
	cur := func(x *budget) string { return x.current }
	exe := func(x *budget) string { return x.executed }
	ini := func(x *budget) string { return x.initial }
	hint(near(s, val(fy, cur)), "現額と合う")
	hint(near(s, val(fy, ini)), "当初予算と合う")
	hint(near(s, val(fy, func(x *budget) string { return x.supp })), "補正予算と合う")
	hint(near(s, val(fy, cur)-val(fy, func(x *budget) string { return x.carried })), "現額から前年度繰越を引いた額と合う")
	hint(near(s, ex-val(fy, func(x *budget) string { return x.carried })), "執行額から前年度繰越を引いた額と合う")
	hint(near(s, ex+val(fy+1, func(x *budget) string { return x.carried })), "執行額に翌年度繰越を足した額と合う")
	hint(near(s, val(fy-1, exe)), "前の年度の執行額と合う")
	hint(near(s, val(fy+1, ini)), "翌年度の当初予算と合う")
	hint(near(s, ex-val(fy+1, func(x *budget) string { return x.carried })), "執行額から翌年度繰越を引いた額と合う")
	hint(near(s, ex-val(fy, func(x *budget) string { return x.supp })), "執行額から補正予算を引いた額と合う")
	var tops []*block
	for _, x := range p.blocks {
		if p.place(x.number) == "直接" {
			tops = append(tops, x)
		}
	}
	for i, x := range tops {
		hint(x.total != 0 && near(s-x.total, ex), "ブロック "+x.number+" を除くと執行額と合う")
		for _, y := range tops[:i] {
			hint(x.total != 0 && x.total == y.total && near(s-x.total, ex), "ブロック "+y.number+" と "+x.number+" が同額")
		}
	}
	// 一部のブロックだけ 1,000 倍・1,000 分の 1 で書かれた例。ブロックが多いと偶然合うので 6 つまで
	if n := len(tops); n > 1 && n <= 6 {
		for m := 1; m < 1<<n; m++ {
			big, small := s, s
			var names []string
			for i, x := range tops {
				if m&(1<<i) != 0 {
					big += x.total/1000 - x.total
					small += x.total*1000 - x.total
					names = append(names, x.number)
				}
			}
			if near(big, ex) || near(small, ex) {
				g.hints = append(g.hints, "ブロック "+strings.Join(names, "・")+" だけ 1,000 倍の桁違い")
				break
			}
		}
	}
	if n, names := p.nextTier(tops); names != "" {
		hint(near(s+n, ex), "ブロック "+names+" を次の段のブロックに置き換えると執行額と合う")
		for _, add := range []int64{g.orphan, g.both, g.orphan + g.both} {
			if add != 0 && near(s+n+add, ex) {
				hint(true, "ブロック "+names+" を次の段のブロックに置き換え、流れの記載がないブロックなども足すと執行額と合う")
				break
			}
		}
	}
	return g
}

func main() {
	dir := flag.String("dir", "data/csv", "CSV のディレクトリ")
	year := flag.Int("year", 2026, "シート年度（照合するのは前年度の執行）")
	ratio := flag.Float64("ratio", 0.1, "差 ÷ 執行額の絶対値がこれを超える事業を出す")
	summary := flag.Bool("summary", false, "gap の行だけ出す")
	flag.Parse()
	fy := *year - 1

	ps, ids := load(*dir, *year)
	count := map[string]int{}
	var gaps []*gap
	want := map[string]bool{}
	for _, id := range flag.Args() {
		if ps[id] == nil {
			fail("%d 年度シートに予算事業ID %s がない", *year, id)
		}
		want[id] = true
	}
	for _, id := range ids {
		g := check(ps[id], fy)
		switch a := math.Abs(g.ratio); {
		case g.state != "":
			count["照合しない: "+g.state]++
		case a <= 0.01:
			count["1% 以内"]++
		case a <= *ratio:
			count[fmt.Sprintf("1%%〜%g%%", *ratio*100)]++
		default:
			count[fmt.Sprintf("%g%% 超", *ratio*100)]++
			if len(want) == 0 {
				gaps = append(gaps, g)
			}
		}
		if want[id] {
			gaps = append(gaps, g)
		}
	}
	sort.SliceStable(gaps, func(i, j int) bool {
		abs := func(g *gap) int64 { return max(g.spent()-g.executed, g.executed-g.spent()) }
		return abs(gaps[i]) > abs(gaps[j])
	})

	fmt.Println("# " + render.Attribution)
	fmt.Println("# " + render.Disclaimer)
	fmt.Printf("# gap\t予算事業ID\t府省庁\t事業名\tFY%d 執行額（2-1）\t直接支出の計\t間接経費\t差\t差÷執行額\t手がかり\n", fy)
	if !*summary {
		fmt.Println("# block\t予算事業ID\tブロック\t位置\t合計支出額\tブロック名\t役割\t支出先（先頭 3 件）\t5-1 のレコード")
		fmt.Println("# flow\t予算事業ID\t支出元→支出先\t補足情報\t5-2 のレコード")
		fmt.Println("# budget\t予算事業ID\t予算年度\t当初\t補正\t前年度繰越\t現額\t執行額\t2-1 のレコード")
		fmt.Println("# text\t予算事業ID\t欄\t原文\tレコード")
	}
	for _, g := range gaps {
		p := g.p
		if g.state != "" {
			fmt.Printf("gap\t%s\t%s\t%s\t%s\n", p.id, p.ministry, tsv(p.name), "照合しない: "+g.state)
		} else {
			fmt.Printf("gap\t%s\t%s\t%s\t%d\t%d\t%d\t%d\t%+.1f%%\t%s\n", p.id, p.ministry, tsv(p.name),
				g.executed, g.direct, p.indirect, g.spent()-g.executed, g.ratio*100, tsv(strings.Join(g.hints, "；")))
		}
		if *summary {
			continue
		}
		for _, x := range p.blocks {
			amt := "(空欄)"
			if x.valid {
				amt = strconv.FormatInt(x.total, 10)
			}
			fmt.Printf("block\t%s\t%s\t%s\t%s\t%s\t%s\t%s\tr%d〜r%d\n", p.id, x.number, p.place(x.number), amt, tsv(x.name), tsv(x.role), tsv(strings.Join(x.payees, "；")), x.first, x.last)
		}
		for _, f := range p.flows {
			if f.note == "" {
				continue
			}
			from := f.from
			if f.ministry {
				from = strings.TrimPrefix(from+"・担当組織", "・")
			}
			fmt.Printf("flow\t%s\t%s→%s\t%s\tr%d\n", p.id, from, f.to, tsv(f.note), f.rec)
		}
		for y := fy - 1; y <= fy+1; y++ {
			if b := p.budgets[y]; b != nil {
				fmt.Printf("budget\t%s\t%d\t%s\t%s\t%s\t%s\t%s\tr%d\n", p.id, y, tsv(b.initial), tsv(b.supp), tsv(b.carried), tsv(b.current), tsv(b.executed), b.rec)
			}
		}
		if p.remark != "" {
			fmt.Printf("text\t%s\t1-2 備考\t%s\tr%d\n", p.id, tsv(p.remark), p.remarkRec)
		}
		for y := fy - 1; y <= fy+1; y++ {
			if b := p.budgets[y]; b != nil {
				if b.reason != "" {
					fmt.Printf("text\t%s\t2-1 増減理由 FY%d\t%s\tr%d\n", p.id, y, tsv(b.reason), b.rec)
				}
				if b.remarks != "" {
					fmt.Printf("text\t%s\t2-1 特記事項 FY%d\t%s\tr%d\n", p.id, y, tsv(b.remarks), b.rec)
				}
			}
		}
	}
	keys := make([]string, 0, len(count))
	for k := range count {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fmt.Fprintf(os.Stderr, "%d 年度シート %d 事業:", *year, len(ids))
	for _, k := range keys {
		fmt.Fprintf(os.Stderr, " / %s %d", k, count[k])
	}
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, render.Attribution)
	fmt.Fprintln(os.Stderr, render.Disclaimer)
}
