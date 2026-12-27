// Package render は組み立て済みの lifecycle.Lifecycle を人が読む形で書き出す。
// 列名や CSV の知識は持たない。
package render

import (
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/rs"
)

// Attribution は出力に必ず含める出典表記。公共データ利用規約（PDL1.0）の求める
// 出典・加工したこと・加工の主体と、推奨されるデータの URL・規約名を入れる。
// HTML では internal/site/templates/partials.html の "credit" が同じ文言をリンク付きで出す。
const Attribution = "出典: 行政事業レビュー見える化サイトのデータを加工して作成（加工: zailoop / kwrkb）。データ: https://rssystem.go.jp/ 、公共データ利用規約 第1.0版（PDL1.0）"

// Disclaimer は出典と並べて出す注記。加工した情報を国が作成したかのように見せないため
// （見える化サイトの利用規約）、非公式であることと、独自の判定であることを明示する。
const Disclaimer = "zailoop は非公式のツールで、国や府省庁が作成したものではありません。兆候とループ検証は zailoop 独自の目印で、不正や無駄を判定するものではありません。"

// Repo はソースコードの置き場所。サイトのフッターと CLI の使い方に出す。
const Repo = "https://github.com/kwrkb/zailoop"

// SiteURL は公開中のサイト（末尾の / つき）。各ページの canonical と、機械可読 JSON に入れる
// 詳細ページの URL に使う。
const SiteURL = "https://zailoop.kwrkb.com/"

// maxReasonContracts は、同じ理由の記載がある契約を CLI で並べる件数の上限。HTML と JSON にはすべて出す。
const maxReasonContracts = 3

// SheetSearchURL は、見える化サイトのシート検索を事業年度と予算事業ID で絞った画面の URL。
// その事業のシート 1 件だけが並び、「詳細」から原本を開ける。閲覧者が開くためのリンクで、zailoop はこの URL を取得しない。
// ID は 6 桁に 0 で埋める。数字でない ID なら空文字列。
func SheetSearchURL(sheetYear int, id string) string {
	n, err := strconv.ParseUint(id, 10, 32)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("https://rssystem.go.jp/project?fiscalYear=%d&projectNumbers=%06d", sheetYear, n)
}

// SourceSummary は元になった CSV 群の 1 行要約。CLI と HTML で同じ文言を使う。
// 例: 「2024年度・2025年度の配布 CSV（表 1-2, 1-5, 2-1）」。ファイルの記録が無ければ空文字列。
func SourceSummary(sources []rs.Source) string {
	var years, tables []string
	seen := map[string]bool{}
	for _, s := range sources {
		if len(s.Files) == 0 {
			continue
		}
		years = append(years, fmt.Sprintf("%d年度", s.Year))
		for _, f := range s.Files {
			if !seen[f.Table] {
				seen[f.Table] = true
				tables = append(tables, f.Table)
			}
		}
	}
	if len(years) == 0 {
		return ""
	}
	return fmt.Sprintf("%sの配布 CSV（表 %s）", strings.Join(years, "・"), strings.Join(tables, ", "))
}

// Options は Text・Timeline の表示の設定。
type Options struct {
	SourceFiles bool // 元データの要約の下に、年度ごとの CSV ファイル名を並べる（show --sources）
}

// footer は出典表記 → 元データの要約（と CSV ファイル名）→ 注記の順に書く。
func footer(p *printer, sources []rs.Source, opt Options) {
	p.f("")
	p.f("%s", Attribution)
	if s := SourceSummary(sources); s != "" {
		p.f("元データ: %s", s)
		if opt.SourceFiles {
			for _, src := range sources {
				if len(src.Files) == 0 {
					continue
				}
				p.f("  %d年度", src.Year)
				for _, f := range src.Files {
					p.f("    %-4s %s", f.Table, f.Name)
				}
			}
		}
	}
	p.f("%s", Disclaimer)
}

// Text は 1 事業のライフサイクルをテキストで書き出す。
func Text(w io.Writer, lc *lifecycle.Lifecycle, opt Options) error {
	p := &printer{w: w}
	text(p, lc)
	footer(p, []rs.Source{lc.Source}, opt)
	return p.err
}

func text(p *printer, lc *lifecycle.Lifecycle) {
	pr := lc.Project
	p.f("%s  %s", pr.ID, pr.Name)
	p.f("%s", strings.TrimSpace(strings.Join(nonEmpty(pr.Ministry, pr.Bureau, pr.Division), " / ")))
	meta := nonEmpty(pr.Category, yearsLabel("開始", pr.StartYear), yearsLabel("終了予定", pr.EndYear))
	if len(pr.MajorExpense) > 0 {
		meta = append(meta, "主要経費: "+strings.Join(pr.MajorExpense, "、"))
	}
	if len(pr.Methods) > 0 {
		meta = append(meta, "実施方法: "+strings.Join(pr.Methods, "、"))
	}
	p.f("%s", strings.Join(meta, " | "))
	p.f("%d年度シート（予算年度 %s）  軸: %d年度執行実績", lc.SheetYear, intsJoin(lc.BudgetYears), lc.ActualYear)
	p.f("")

	n := lc.ActualYear
	// ① 要求
	p.h("① 要求", fmt.Sprintf("FY%d 概算要求", n))
	p.kv("要求額", amount(lc.Request.Amount, lc.Request.State))

	// ② 成立
	e := lc.Enacted
	p.h("② 成立", fmt.Sprintf("FY%d 予算", n))
	if e.State == lifecycle.StateOK {
		p.kv("当初予算", Yen(e.Initial))
		p.kv("補正予算", Yen(e.Supplementary))
		if e.RequestCoveredWithSupplementary {
			p.kv("要求額との比較", "当初と補正の合計が概算要求額以上")
		}
		p.kv("前年度繰越", Yen(e.CarriedIn))
		p.kv("予備費等", Yen(e.Reserve))
		p.kv("歳出予算現額", Yen(e.Current))
		if len(e.Items) > 0 {
			var parts []string
			for _, it := range e.Items {
				parts = append(parts, fmt.Sprintf("%s %s（%d件）", it.Kind, Yen(it.Amount), it.Count))
			}
			p.kv("内訳(2-2)", strings.Join(parts, "、"))
		}
		if e.Notes != "" {
			p.kv("その他特記事項", e.Notes)
		}
	} else {
		p.kv("予算", e.State.String())
	}

	// ③ 執行
	x := lc.Execution
	p.h("③ 執行", fmt.Sprintf("FY%d 執行実績", n))
	switch x.State {
	case lifecycle.StateOK:
		p.kv("執行額", Yen(x.Executed))
		p.kv("執行率", Ratio(x.Rate))
		if x.RateExCarried.Valid {
			v := Ratio(x.RateExCarried)
			if note := CarriedOutNote(lc.Settlement); note != "" {
				v += " 繰越額" + note
			}
			p.kv("参考・翌年度繰越を除いた執行率", v)
		}
	case lifecycle.StateNotComputable:
		p.kv("執行額", Yen(x.Executed)+"（歳出予算現額が 0 以下）")
		p.kv("執行率", "—（算出対象外）")
	default:
		p.kv("執行", x.State.String())
	}

	// ④ 決算
	st := lc.Settlement
	p.h("④ 決算", fmt.Sprintf("FY%d 繰越・不用（不用相当額は 現額−執行−翌年度繰越 の導出値）", n))
	p.kv("翌年度繰越", Yen(st.CarriedOut)+CarriedOutNote(st))
	switch st.UnusedState {
	case lifecycle.StateOK:
		p.kv("不用相当額", Yen(st.Unused))
	case lifecycle.StateNeedsReview:
		p.kv("不用相当額", fmt.Sprintf("算出不能／差額 %s（要確認）", YenValue(st.Diff)))
	case lifecycle.StateNotComputable:
		p.kv("不用相当額", "—（算出対象外）")
	default:
		p.kv("不用相当額", st.UnusedState.String())
	}

	// ⑤ 評価
	ev := lc.Evaluation
	p.h("⑤ 評価", fmt.Sprintf("%d年度シートの点検・評価", lc.SheetYear))
	p.kv("所管部局の点検", or(ev.SelfCheck, "（記載なし）"))
	p.kv("改善の方向性", or(ev.Improvement, "（記載なし）"))
	ext := or(ev.ExternalTarget, "（記載なし）")
	if ev.ExternalYear != "" {
		ext += fmt.Sprintf("（最終実施 %s年度）", ev.ExternalYear)
	}
	p.kv("外部有識者点検", ext)
	if ev.ExternalOpinion != "" {
		p.kv("  所見", ev.ExternalOpinion)
	}
	p.kv("推進チーム所見", or(ev.TeamOpinion, "（記載なし）"))
	if ev.TeamOpinionDetail != "" {
		p.kv("  詳細", ev.TeamOpinionDetail)
	}
	if len(ev.Outcomes) > 0 {
		p.kv(fmt.Sprintf("成果指標(FY%d)", n), "")
		for _, o := range ev.Outcomes {
			p.f("    - [%s%s] %s: 目標 %s / 実績 %s / 達成率 %s", o.Kind, TermLabel(o.Term), MetricLabel(o), or(o.Target, "—"), or(o.Actual, "—"), or(o.Rate, "—"))
		}
	}

	// ⑥ 翌年度反映
	r := lc.Reflection
	p.h("⑥ 翌年度反映", fmt.Sprintf("概算要求への反映と FY%d 要求", r.RequestYear))
	p.kv("反映状況", or(r.Status, "（記載なし）"))
	if r.Detail != "" {
		p.kv("  詳細", r.Detail)
	}
	if r.ReflectedGeneral.Valid {
		p.kv("反映額(一般会計)", Yen(r.ReflectedGeneral))
	}
	for _, sp := range r.ReflectedSpecial {
		p.kv("反映額(特別会計)", fmt.Sprintf("%s %s %s", sp.Account, sp.Subaccount, Yen(sp.Amount)))
	}
	if note := ReflectedNote(lc.SheetYear, r); note != "" {
		p.kv("  反映額の符号", note)
	}
	p.kv(fmt.Sprintf("FY%d 当初予算（参考）", n+1), amount(r.NextInitial, r.NextInitialState))
	p.kv(fmt.Sprintf("FY%d 概算要求", r.RequestYear), amount(r.Amount, r.State))
	if r.Demand.Valid && r.Demand.Value != 0 {
		p.kv("  うち要望額", Yen(r.Demand))
	}
	if r.ChangeReason != "" {
		p.kv(fmt.Sprintf("  主な増減理由（FY%d 要求）", r.RequestYear), r.ChangeReason)
	}

	// 支出先
	if lc.BlockCount > 0 {
		p.h("支出先ブロック", fmt.Sprintf("FY%d 実績、金額上位 %d / %d ブロック（ブロック間の資金移動があるため合計は事業総額ではない）", n, len(lc.Payees), lc.BlockCount))
		for _, b := range lc.Payees {
			line := fmt.Sprintf("%s %s", b.Number, b.Name)
			if b.Role != "" {
				line += "（" + b.Role + "）"
			}
			p.kv(line, Yen(b.Total)+"  "+PayeeFrom(b))
		}
		if note := SpendingNote(lc.Spending); note != "" {
			p.kv("執行額との照合（zailoop の計算）", note)
		}
	}

	if len(lc.ContractReasons) > 0 {
		p.h("一者応札・随意契約などの理由と改善策", fmt.Sprintf("%d年度シートの記載どおり %s", lc.SheetYear, ContractReasonCount(lc.ContractReasons)))
		p.f("  %s", ContractReasonNote)
		for _, r := range lc.ContractReasons {
			p.f("  - %s", strings.ReplaceAll(r.Text, "\n", "\n    "))
			for i, c := range r.Contracts {
				if i == maxReasonContracts {
					p.f("      ほか %d 件", len(r.Contracts)-i)
					break
				}
				p.f("      %s", strings.Join(nonEmpty(c.Block, Yen(c.Amount), c.Payee, c.Summary, ContractMethod(c)), "  "))
			}
		}
	}

	if len(lc.Obligations) > 0 {
		p.h("国庫債務負担行為等による契約", fmt.Sprintf("%d年度シートの記載どおり %d 件（予算表の執行額・支出先の支出額とは別の欄で、足し合わせない）", lc.SheetYear, len(lc.Obligations)))
		for _, o := range lc.Obligations {
			p.kv(strings.TrimSpace(o.Block+" "+or(o.Summary, "（契約名の記載なし）")), strings.Join(nonEmpty(Yen(o.Amount), o.Payee, o.Method), "  "))
		}
	}

	if len(lc.Related) > 0 {
		p.h("関連事業", "シートの記載どおり")
		for _, r := range lc.Related {
			p.kv(r.Kind, fmt.Sprintf("%s（ID %s）", r.Name, r.ID))
		}
	}
	legalBasis(p, lc)
	if pr.Remarks != "" {
		p.h("備考", fmt.Sprintf("%d年度シートの基本情報", lc.SheetYear))
		p.f("  %s", pr.Remarks)
	}
	if pr.URL != "" {
		p.kv("事業概要URL", pr.URL)
	}
	if lc.AllZero {
		p.h("注記", "")
		switch ps := lc.Parents(); {
		case len(ps) > 0:
			var names []string
			for _, r := range ps {
				names = append(names, fmt.Sprintf("%s（ID %s）", r.Name, r.ID))
			}
			p.f("  金額欄がすべて 0。関連事業に親事業として %s が記載されています", strings.Join(names, "、"))
		case len(lc.ZeroNotes) > 0 || pr.Remarks != "":
			p.f("  金額欄がすべて 0")
		default:
			p.f("  金額欄がすべて 0。「その他特記事項」「主な増減理由」「備考」に記載はありません")
		}
		for _, nt := range lc.ZeroNotes {
			p.f("  %s", nt)
		}
		if pr.Remarks != "" {
			p.f("  基本情報の「備考」に記載があります（上記）")
		}
		if len(lc.Obligations) > 0 {
			p.f("  国庫債務負担行為等による契約の記載があります（上記）")
		}
	}

	if len(lc.Notes) > 0 {
		p.h("注意", "")
		for _, nt := range lc.Notes {
			p.f("  - %s", nt)
		}
	}
}

type printer struct {
	w   io.Writer
	err error
}

func (p *printer) f(format string, a ...any) {
	if p.err != nil {
		return
	}
	_, p.err = fmt.Fprintf(p.w, format+"\n", a...)
}

func (p *printer) h(title, sub string) {
	p.f("")
	if sub != "" {
		p.f("%s  %s", title, sub)
	} else {
		p.f("%s", title)
	}
}

func (p *printer) kv(k, v string) {
	if v == "" {
		p.f("  %s", k)
		return
	}
	p.f("  %-18s %s", k, v)
}

func amount(v rs.Yen, st lifecycle.State) string {
	if st != lifecycle.StateOK {
		return st.String()
	}
	return Yen(v)
}

// Yen は円を 3 桁区切りで表す。空欄は「—」。
func Yen(v rs.Yen) string {
	if !v.Valid {
		return "—"
	}
	return YenValue(v.Value)
}

// YenValue は int64 の円を 3 桁区切りで表す。
func YenValue(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := fmt.Sprint(v)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String() + " 円"
	}
	return b.String() + " 円"
}

// Ratio は執行率などを百分率で表す。空欄は「—」。
func Ratio(r rs.Ratio) string {
	if !r.Valid {
		return "—"
	}
	return fmt.Sprintf("%.1f%%", r.Value*100)
}

func or(s, alt string) string {
	if s == "" {
		return alt
	}
	return s
}

func nonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if s != "" {
			out = append(out, s)
		}
	}
	return out
}

func yearsLabel(label, year string) string {
	if year == "" {
		return ""
	}
	return label + " " + year + "年度"
}

func intsJoin(xs []int) string {
	if len(xs) == 0 {
		return "なし"
	}
	if len(xs) == 1 {
		return fmt.Sprint(xs[0])
	}
	return fmt.Sprintf("%d〜%d", xs[0], xs[len(xs)-1])
}

// TermLabel はアウトカムの期間を「・短期」のように表す。
func TermLabel(term string) string {
	if term == "" {
		return ""
	}
	return "・" + strings.TrimLeft(term, "0123456789.")
}

// MetricLabel は指標名（無ければ目標）に単位を添える。
func MetricLabel(o lifecycle.OutcomeLine) string {
	s := o.Metric
	if s == "" {
		s = o.Goal
	}
	if o.Unit != "" {
		s += "[" + o.Unit + "]"
	}
	return s
}

// YenShort は円を兆・億・万で短く表す（web/src/format.ts の yenShort と同じ規則）。
// 3 桁以上は整数に丸めて 3 桁区切り、それ未満は小数 1 桁（末尾の .0 は落とす）。空欄は「—」。
func YenShort(v rs.Yen) string {
	if !v.Valid {
		return "—"
	}
	return YenShortValue(v.Value)
}

// YenShortValue は int64 の円を YenShort と同じ規則で表す。
func YenShortValue(v int64) string {
	neg := v < 0
	a := v
	if neg {
		a = -v
	}
	var s string
	switch {
	case a >= 1e12:
		s = shortNum(float64(a)/1e12) + " 兆円"
	case a >= 1e8:
		s = shortNum(float64(a)/1e8) + " 億円"
	case a >= 1e4:
		s = shortNum(float64(a)/1e4) + " 万円"
	default:
		s = fmt.Sprint(a) + " 円"
	}
	if neg {
		return "-" + s
	}
	return s
}

func shortNum(x float64) string {
	if x >= 100 {
		return strings.TrimSuffix(YenValue(int64(math.Floor(x+0.5))), " 円")
	}
	return strconv.FormatFloat(math.Floor(x*10+0.5)/10, 'f', -1, 64)
}

// CarriedOutNote は、翌年度繰越をシートの列ではなく翌予算年度の行から導いたときの注記を返す。
func CarriedOutNote(st lifecycle.Settlement) string {
	switch {
	case !st.CarriedOutDerived:
		return ""
	case st.CarriedOut.Valid:
		return "（翌年度の「前年度から繰越し」から導出）"
	default:
		return "（翌年度の行がないため不明）"
	}
}

// ReflectedSign は、シート年度 sheetYear の反映額が減額をどちらの符号で書いているかの短い説明。
// CLI と HTML で同じ文言を使う。表示する額はシートの原値のまま（符号を揃えない）。
func ReflectedSign(sheetYear int) string {
	neg, known := lifecycle.ReflectedDecreaseNegative(sheetYear)
	switch {
	case !known:
		return "減額の符号の向きは未確認"
	case neg:
		return "減額を負の値で記入"
	}
	return "減額を正の値で記入"
}

// ReflectedNote は ⑥ の反映額に添える説明。反映額がどれも空欄なら空文字列。
func ReflectedNote(sheetYear int, r lifecycle.Reflection) string {
	if !lifecycle.ReflectedRaw(r).Valid {
		return ""
	}
	if _, known := lifecycle.ReflectedDecreaseNegative(sheetYear); !known {
		return fmt.Sprintf("シートの記入どおりの値。%d年度シートが減額をどちらの符号で書いているかは確かめていない。", sheetYear)
	}
	return fmt.Sprintf("シートの記入どおりの値。%d年度シートは%sしている（このサイトの調べ。%s）。", sheetYear, ReflectedSign(sheetYear), ReflectedSignSummary())
}

// LoopReflectedNote はループ検証の欄に添える説明。CLI と HTML で同じ文言を使う。
const LoopReflectedNote = "各シートの行に出す反映額は一般会計だけで、シートの記入どおりの値（特別会計だけに記入がある年度は出さない）。判定には反映額を使わない。"

// ReflectedSignSummary は、確かめた年度ごとの減額の符号の書き方。例: 「2024年度シートは負、2025・2026年度シートは正」。
func ReflectedSignSummary() string {
	neg, pos := lifecycle.ReflectedSignYears()
	sheets := func(ys []int) string {
		s := make([]string, len(ys))
		for i, y := range ys {
			s[i] = strconv.Itoa(y)
		}
		return strings.Join(s, "・") + "年度シート"
	}
	return fmt.Sprintf("%sは負、%sは正", sheets(neg), sheets(pos))
}
