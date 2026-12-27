package site

import (
	"embed"
	"fmt"
	"html/template"
	"io"
	"strings"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
	"github.com/kwrkb/zailoop/internal/rs"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed assets/*
var assetFS embed.FS

var funcs = template.FuncMap{
	"yen":            render.Yen,
	"amt":            amtHTML,
	"amtp":           amtInline,
	"loopDelta":      loopDelta,
	"ratio":          render.Ratio,
	"term":           render.TermLabel,
	"carryNote":      render.CarriedOutNote,
	"payeeFrom":      render.PayeeFrom,
	"spendNote":      render.SpendingNote,
	"reasonNote":     func() string { return render.ContractReasonNote },
	"reasonCount":    render.ContractReasonCount,
	"contractMethod": render.ContractMethod,
	"basisCount":     render.LegalBasisCount,
	"basisNote":      func() string { return render.LegalBasisNote },
	"lawURL":         render.LawURL,
	"sheetLink":      render.SheetURL,
	"provision":      render.ProvisionText,
	"metric": func(o lifecycle.OutcomeLine) string {
		return render.MetricLabel(o)
	},
	"state": func(s lifecycle.State) string { return s.String() },
	"isOK":  func(s lifecycle.State) bool { return s == lifecycle.StateOK },
	"or": func(s, alt string) string {
		if s == "" {
			return alt
		}
		return s
	},
	"join": strings.Join,
	"pct":  func(w float64) string { return fmt.Sprintf("%.1f", w) },
	"ratePct": func(s string) float64 { // 達成率文字列 → 0〜100 に丸めた幅
		v, ok := lifecycle.ParseRate(s)
		if !ok || v < 0 {
			return 0
		}
		if v > 100 {
			return 100
		}
		return v
	},
	"yenSigned":         func(v int64) string { return render.YenValue(v) },
	"yenShort":          render.YenShort,
	"sheetURL":          render.SheetSearchURL,
	"termID":            termID,
	"disclaimer":        func() string { return render.Disclaimer },
	"repo":              func() string { return render.Repo },
	"canonical":         func(path string) string { return render.SiteURL + path }, // 正の URL。ページ間のリンクは相対のまま
	"sourceSummary":     render.SourceSummary,
	"contradictionNote": render.ContradictionNote,
	"reflectedSign":     render.ReflectedSign,
	"reflectedNote":     render.ReflectedNote,
	"loopReflectedNote": func() string { return render.LoopReflectedNote },
	"isAttn":            func(v lifecycle.LoopVerdict) bool { return v == lifecycle.VerdictContradiction },
	"inc":               func(n int) int { return n + 1 },
	"sub":               func(a, b int) int { return a - b },
	"verdict":           func(v lifecycle.LoopVerdict) string { return v.String() },
	"verdictClass": func(v lifecycle.LoopVerdict) string {
		switch v {
		case lifecycle.VerdictContradiction:
			return "attn"
		case lifecycle.VerdictConsistent:
			return "good"
		}
		return ""
	},
	"execText": func(y lifecycle.YearRow) string {
		switch y.ExecState {
		case lifecycle.StateOK:
			return render.Yen(y.Executed)
		case lifecycle.StateNotComputable:
			return render.Yen(y.Executed) + "（算出対象外）"
		}
		return "未確定"
	},
	"unusedText": func(y lifecycle.YearRow) string {
		switch y.UnusedState {
		case lifecycle.StateOK:
			return render.Yen(y.Unused)
		case lifecycle.StateNeedsReview:
			return "要確認"
		}
		return "—"
	},
}

var templates = template.Must(template.New("").Funcs(funcs).ParseFS(templateFS, "templates/*.html"))

// detailData は detail.html に渡すデータ。
type detailData struct {
	LC          *lifecycle.Lifecycle
	TL          *lifecycle.Timeline
	Multi       bool // 2 年度以上のシートがある
	Summary     lifecycle.Summary
	Digest      []string
	Flow        []flowStep
	WfIn, WfOut []wfRow
	WfNote      string
	YearBars    []yearBar // 単年度の生成のときだけ（複数年度は TLRows に統合）
	TLRows      []tlRow   // 複数年度の「年度をまたぐ推移」
	Badges      []badge
	Related     []relatedGroup
	Parents     []relatedLink // AllZero の事業だけ。金額欄の注記に使う
	PastParents []pastParent  // AllZero の事業だけ。古いシートにだけある親事業
	About       bool          // 事業の目的・概要・備考・事業概要URL のどれかを出す
	Generated   string
	Root        string // index.html への相対パス（"../"）
}

type yearBar struct {
	Year     int
	Initial  amountCell
	Current  amountCell
	Executed amountCell
}

// tlRow は「年度をまたぐ推移」の 1 行。当初・現額・執行は全年度で同じ尺度の横棒を持つ。
type tlRow struct {
	Y                          lifecycle.YearRow
	Initial, Current, Executed amountCell
}

// amountCell は推移表の金額セル。横棒と、短い表記＋全桁の 2 行目。
// 全桁は title ではなく本文に出す（タッチ端末でも読めるように）。
type amountCell struct {
	Bar
	HTML template.HTML
}

// amountCells は Bars と同じ尺度で横棒を求め、表示を短い表記＋全桁にする。値がなければ Note（なければ —）。
func amountCells(in []BarInput) []amountCell {
	bars := Bars(in, render.Yen)
	out := make([]amountCell, len(in))
	for i, b := range bars {
		out[i].Bar = b
		if in[i].Value.Valid {
			out[i].HTML = amtHTML(in[i].Value)
		} else {
			out[i].HTML = template.HTML(template.HTMLEscapeString(b.Text))
		}
	}
	return out
}

// amtHTML は金額を短い表記にし、全桁を小さな 2 行目に添える（表のセル用）。短い表記と全桁が同じなら 1 行。
func amtHTML(y rs.Yen) template.HTML {
	short, full := render.YenShort(y), render.Yen(y)
	if !y.Valid || short == full {
		return template.HTML(template.HTMLEscapeString(short))
	}
	return template.HTML(template.HTMLEscapeString(short) + `<small class="full">` + template.HTMLEscapeString(full) + `</small>`)
}

// amtInline は文中の金額。短い表記のあとに全桁を小さく括弧で添える。
func amtInline(y rs.Yen) template.HTML {
	short, full := render.YenShort(y), render.Yen(y)
	if !y.Valid || short == full {
		return template.HTML(template.HTMLEscapeString(short))
	}
	return template.HTML(template.HTMLEscapeString(short) + `<small class="full">（` + template.HTMLEscapeString(full) + `）</small>`)
}

// loopDelta はループ検証が比べる FY S 当初 → FY S+1 当初 の増減（額と率）。比べられなければ空。
func loopDelta(lp lifecycle.Loop) string {
	if !lp.Closed || !lp.Initial.Valid || !lp.NextInitial.Valid {
		return ""
	}
	d := lp.NextInitial.Value - lp.Initial.Value
	if d == 0 {
		return "増減なし"
	}
	s := "+" + render.YenShortValue(d)
	if d < 0 {
		s = "−" + render.YenShortValue(-d)
	}
	if c, ok := change(lp.Initial, lp.NextInitial); ok {
		s += "、" + c
	}
	return s
}

// timelineRows は「年度をまたぐ推移」の行を作る。執行が確定していない年度の執行は横棒を描かず「未確定」。
func timelineRows(tl *lifecycle.Timeline) []tlRow {
	var in []BarInput
	for _, y := range tl.Years {
		ex := BarInput{Value: y.Executed}
		if y.ExecState != lifecycle.StateOK && y.ExecState != lifecycle.StateNotComputable {
			ex = BarInput{Note: "未確定"}
		}
		in = append(in, BarInput{Value: y.Initial}, BarInput{Value: y.Current}, ex)
	}
	cells := amountCells(in)
	rows := make([]tlRow, len(tl.Years))
	for i, y := range tl.Years {
		rows[i] = tlRow{Y: y, Initial: cells[i*3], Current: cells[i*3+1], Executed: cells[i*3+2]}
		if y.ExecState == lifecycle.StateNotComputable {
			rows[i].Executed.HTML += "（算出対象外）"
		}
	}
	return rows
}

// relatedLink は関連事業 1 件。Href はページがある事業だけ埋める。
type relatedLink struct {
	ID, Name, Href string
}

// pastParent は古いシートにだけ記載のある親事業。
type pastParent struct {
	SheetYear int
	relatedLink
}

// relatedGroup は関連性ごとにまとめた関連事業（シートの出現順）。
type relatedGroup struct {
	Kind  string
	Items []relatedLink
}

func relatedGroups(rels []rs.Related, known map[string]bool, root string) []relatedGroup {
	var groups []relatedGroup
	index := map[string]int{}
	for _, r := range rels {
		kind := r.Kind
		if kind == "" {
			kind = "関連性の記載なし"
		}
		i, ok := index[kind]
		if !ok {
			i = len(groups)
			index[kind] = i
			groups = append(groups, relatedGroup{Kind: kind})
		}
		groups[i].Items = append(groups[i].Items, relatedLinkOf(r, known, root))
	}
	return groups
}

func relatedLinkOf(r rs.Related, known map[string]bool, root string) relatedLink {
	l := relatedLink{ID: r.ID, Name: r.Name}
	if known[r.ID] && idPattern.MatchString(r.ID) {
		l.Href = root + "p/" + r.ID + ".html"
	}
	return l
}

// writeDetail は 1 事業の詳細ページを書く。th は兆候の根拠の文言に使う（判定は sm で済んでいる）。
// known はページのある予算事業ID の集合で、関連事業をリンクにするかどうかに使う（nil なら名前だけ）。
func writeDetail(w io.Writer, tl *lifecycle.Timeline, sm lifecycle.Summary, th lifecycle.Thresholds, known map[string]bool, generated string) error {
	lc := tl.Latest
	var ybars []yearBar
	var tlRows []tlRow
	if len(tl.SheetYears) > 1 {
		tlRows = timelineRows(tl)
	} else if len(lc.Years) > 0 {
		var in []BarInput
		for _, y := range lc.Years {
			ex := BarInput{Value: y.Executed}
			if y.Year > lc.ActualYear { // 執行が確定していない年度は 0 円ではなく未確定（年度をまたぐ推移と同じ表記）
				ex = BarInput{Note: "未確定"}
			}
			in = append(in, BarInput{Value: y.Initial}, BarInput{Value: y.Current}, ex)
		}
		bars := amountCells(in)
		for i, y := range lc.Years {
			ybars = append(ybars, yearBar{Year: y.Year, Initial: bars[i*3], Current: bars[i*3+1], Executed: bars[i*3+2]})
		}
	}
	wfIn, wfOut, wfNote := waterfall(lc)
	const root = "../"
	var parents []relatedLink
	var past []pastParent
	if lc.AllZero {
		for _, p := range lc.Parents() {
			parents = append(parents, relatedLinkOf(p, known, root))
		}
		for _, p := range tl.PastParents {
			past = append(past, pastParent{SheetYear: p.SheetYear, relatedLink: relatedLinkOf(p.Related, known, root)})
		}
	}
	return templates.ExecuteTemplate(w, "detail.html", detailData{
		LC: lc, TL: tl, Multi: len(tl.SheetYears) > 1, Summary: sm,
		Digest: digest(tl), Flow: flowSteps(lc, sm), WfIn: wfIn, WfOut: wfOut, WfNote: wfNote,
		YearBars: ybars, TLRows: tlRows, Badges: signalBadges(tl, sm.Signals, th),
		Related: relatedGroups(lc.Related, known, root), Parents: parents, PastParents: past,
		About:     aboutSection(lc),
		Generated: generated, Root: root,
	})
}

// aboutSection は「事業の目的」などの欄を出すかを返す。金額がすべて 0 の事業の備考は、上の注記に出す。
func aboutSection(lc *lifecycle.Lifecycle) bool {
	pr := lc.Project
	return pr.Purpose != "" || pr.Summary != "" || pr.URL != "" || (pr.Remarks != "" && !lc.AllZero)
}

func unusedNote(st lifecycle.Settlement) string {
	switch st.UnusedState {
	case lifecycle.StateNeedsReview:
		return "算出不能／差額 " + render.YenValue(st.Diff) + "（要確認）"
	case lifecycle.StateNotComputable:
		return "算出対象外"
	}
	return st.UnusedState.String()
}

// nonZero は JSON 用に空欄と 0 を nil にする。
func nonZero(v rs.Yen) *int64 {
	if v.Value == 0 {
		return nil
	}
	return yenPtr(v)
}

// yenPtr は JSON 用に空欄を nil にする。
func yenPtr(v rs.Yen) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Value
	return &x
}
