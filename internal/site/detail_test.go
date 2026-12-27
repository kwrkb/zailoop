package site

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
	"github.com/kwrkb/zailoop/internal/rs"
)

func TestDetailEscapesHTML(t *testing.T) {
	s := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1", Name: `<script>alert("x")</script>`, Ministry: "A&B"},
		Evaluation: rs.Evaluation{SelfCheck: "<b>bold</b>"}}
	tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
	var buf bytes.Buffer
	if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "<script>alert") || strings.Contains(out, "<b>bold") {
		t.Errorf("unescaped HTML in output")
	}
	if !strings.Contains(out, "&lt;script&gt;") || !strings.Contains(out, "A&amp;B") {
		t.Errorf("expected escaped text, got:\n%s", out)
	}
}

func TestDetailAllZeroShowsRemarks(t *testing.T) {
	z := rs.Yen{Valid: true}
	s := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1", Name: "x", Remarks: "備考の本文", URL: "javascript:alert(1)"},
		Budgets: []rs.BudgetYear{{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: z}}}}
	tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
	var buf bytes.Buffer
	if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "備考（2025年度シートの基本情報）: 備考の本文") || strings.Contains(out, "記載はありません") {
		t.Errorf("remarks should explain the zero section:\n%s", out)
	}
	if strings.Contains(out, "<summary>備考</summary>") {
		t.Errorf("remarks are already in the zero section")
	}
	if strings.Contains(out, `href="javascript:`) {
		t.Errorf("unsafe URL scheme in href")
	}
}

func TestIndexJSONEscapesScriptTerminator(t *testing.T) {
	s := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1", Name: `x</script><script>alert(1)`}}
	lc := lifecycle.Build(s, lifecycle.Options{})
	ib := newIndexBuilder(2024)
	ib.add(lifecycle.Summarize(lc, lifecycle.Thresholds{}))
	var buf bytes.Buffer
	if err := writeIndex(&buf, ib.payload(2024, 2023, lifecycle.DefaultThresholds(), "now"), ib.entry()); err != nil {
		t.Fatal(err)
	}
	if strings.Count(buf.String(), "</script>") != 2 { // データ script と app.js の 2 つだけ
		t.Errorf("unexpected </script> count in:\n%s", buf.String())
	}
}

func TestRelatedGroups(t *testing.T) {
	rels := []rs.Related{
		{ID: "1936", Name: "親", Kind: "親事業"},
		{ID: "9", Name: "外", Kind: "その他関連先"},
		{ID: "10", Name: "内", Kind: "その他関連先"},
		{ID: "../x", Name: "不正", Kind: ""},
	}
	got := relatedGroups(rels, map[string]bool{"1936": true, "10": true, "../x": true}, "../")
	if len(got) != 3 || got[0].Kind != "親事業" || got[1].Kind != "その他関連先" || got[2].Kind != "関連性の記載なし" {
		t.Fatalf("groups = %+v", got)
	}
	if got[0].Items[0].Href != "../p/1936.html" {
		t.Errorf("parent href = %q", got[0].Items[0].Href)
	}
	if got[1].Items[0].Href != "" || got[1].Items[1].Href != "../p/10.html" {
		t.Errorf("only known IDs should link: %+v", got[1].Items)
	}
	if got[2].Items[0].Href != "" {
		t.Errorf("non-numeric ID must not become a path: %+v", got[2].Items[0])
	}
}

func TestDetailObligationsCollapseOverTen(t *testing.T) {
	for n, collapsed := range map[int]bool{10: false, 11: true} {
		s := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1", Name: "x"}}
		for i := 0; i < n; i++ {
			s.Obligations = append(s.Obligations, rs.Obligation{Block: "A", Summary: "契約", Amount: rs.Yen{Value: 1, Valid: true}})
		}
		tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
		var buf bytes.Buffer
		if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
			t.Fatal(err)
		}
		if got := strings.Contains(buf.String(), "件を表示</summary>"); got != collapsed {
			t.Errorf("%d contracts: collapsed = %v, want %v", n, got, collapsed)
		}
	}
}

func TestDetailContractReasons(t *testing.T) {
	y := rs.Yen{Value: 1, Valid: true}
	page := func(kinds, perKind int) string {
		var cs []rs.Contract
		for i := 0; i < kinds; i++ {
			for j := 0; j < perKind; j++ {
				cs = append(cs, rs.Contract{Summary: "契約", Amount: y, Bidders: "1", Reason: fmt.Sprintf("理由<%d>", i)})
			}
		}
		s := &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1", Name: "x"},
			Blocks: []rs.PayeeBlock{{Number: "A", Total: y, Payees: []rs.Payee{{Name: "支出先", Contracts: cs}}}}}
		tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
		var buf bytes.Buffer
		if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if strings.Contains(page(0, 0), `id="contract-reasons"`) {
		t.Error("記載がなければ節を出さない")
	}
	for _, c := range []struct {
		kinds, perKind        int
		byKind, byKindInsides bool
	}{{1, 1, false, false}, {5, 5, false, false}, {6, 1, true, false}, {1, 6, false, true}} {
		out := page(c.kinds, c.perKind)
		if !strings.Contains(out, "<p>理由&lt;0&gt;</p>") || !strings.Contains(out, render.ContractReasonNote) || strings.Count(out, "<br><span class=\"sub\">支出先</span>") != c.kinds*c.perKind {
			t.Errorf("%+v: 原文・注記・契約のどれかが欠けている", c)
		}
		if strings.Contains(out, "種類の記載を表示</summary>") != c.byKind || strings.Contains(out, "<summary>この記載の契約") != c.byKindInsides {
			t.Errorf("%+v: 折りたたみが違う", c)
		}
	}
}

func TestDetailDataSource(t *testing.T) {
	src := func(y int) rs.Source {
		return rs.Source{Year: y, Files: []rs.SourceFile{{Table: "1-2", Name: fmt.Sprintf("1-2_RS_%d_事業概要等.csv", y)}}}
	}
	s24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1", Name: "x"}, Source: src(2024)}
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1", Name: "x"}, Source: src(2025)}
	for _, c := range []struct {
		sheets []*rs.Sheet
		want   []string
	}{
		{[]*rs.Sheet{s24}, []string{"<summary>データ出典: 2024年度の配布 CSV（表 1-2）</summary>", "<code>1-2_RS_2024_事業概要等.csv</code>"}},
		{[]*rs.Sheet{s24, s25}, []string{"<summary>データ出典: 2024年度・2025年度の配布 CSV（表 1-2）</summary>", "<code>1-2_RS_2024_事業概要等.csv</code>", "<code>1-2_RS_2025_事業概要等.csv</code>"}},
	} {
		tl := lifecycle.Track(c.sheets, lifecycle.Thresholds{})
		var buf bytes.Buffer
		if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
			t.Fatal(err)
		}
		for _, want := range c.want {
			if !strings.Contains(buf.String(), want) {
				t.Errorf("%d sheets: missing %q", len(c.sheets), want)
			}
		}
	}

	// Sheet.Source を埋めない Source から来たシート: Track はゼロ値の Source を積むが、節は出さない。
	bare := &rs.Sheet{FiscalYear: 2023, Project: rs.Project{ID: "1", Name: "x"}}
	for _, clear := range []bool{false, true} {
		tl := lifecycle.Track([]*rs.Sheet{bare}, lifecycle.Thresholds{})
		if clear {
			tl.Sources = nil
		}
		var buf bytes.Buffer
		if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(buf.String(), "データ出典") {
			t.Errorf("detail without source files should not have the data-source section (Sources=%v)", tl.Sources)
		}
	}

	// 記録のあるシートと無いシートが混ざるときは、記録のある年度だけを並べる。
	tl := lifecycle.Track([]*rs.Sheet{bare, s24}, lifecycle.Thresholds{})
	var buf bytes.Buffer
	if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if !strings.Contains(out, "<summary>データ出典: 2024年度の配布 CSV（表 1-2）</summary>") {
		t.Errorf("mixed sheets: missing summary for the recorded year")
	}
	for _, bad := range []string{">0年度<", ">2023年度<"} {
		if strings.Contains(out, bad) {
			t.Errorf("mixed sheets: unexpected %q in data-source section", bad)
		}
	}
}

func TestDetailOutcomesCollapseOverTen(t *testing.T) {
	for n, collapsed := range map[int]bool{10: false, 12: true} {
		s := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1", Name: "x"}}
		for i := 0; i < n; i++ {
			s.Indicators = append(s.Indicators, rs.Indicator{Kind: "アウトカム", Metric: fmt.Sprintf("指標%02d", i), Actuals: map[int]string{2024: "1"}})
		}
		tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
		var buf bytes.Buffer
		if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
			t.Fatal(err)
		}
		out := buf.String()
		if got := strings.Contains(out, "残り 2 件を表示（全 12 件）</summary>"); got != collapsed {
			t.Errorf("%d outcomes: collapsed = %v, want %v", n, got, collapsed)
		}
		for i := 0; i < n; i++ { // 折りたたんでも全行を出す
			if !strings.Contains(out, fmt.Sprintf("指標%02d", i)) {
				t.Errorf("%d outcomes: 指標%02d missing", n, i)
			}
		}
		if collapsed && strings.Index(out, "指標09") > strings.Index(out, "<details class=\"more-outcomes\">") {
			t.Errorf("first 10 outcomes should be outside <details>")
		}
	}
}

func TestDetailYearBarsUnsettledExecution(t *testing.T) {
	s := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1", Name: "x"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), Current: y(100), Executed: y(0)}},
		{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), Executed: y(0)}},
	}}
	tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
	var buf bytes.Buffer
	if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	i := strings.Index(out, `<table class="yeartable">`)
	j := strings.Index(out[i:], "</table>")
	table := out[i : i+j]
	rows := strings.Split(table, "<tr><th>")[2:] // [0] は表の先頭、[1] は見出し行
	if len(rows) != 2 || !strings.Contains(rows[0], "0 円") || !strings.Contains(rows[1], "未確定") {
		t.Errorf("year bars = %s", table)
	}
}

func TestLoopDelta(t *testing.T) {
	for _, c := range []struct {
		lp   lifecycle.Loop
		want string
	}{
		{lifecycle.Loop{Closed: true, Initial: y(100e8), NextInitial: y(120e8)}, "+20 億円、+20.0%"},
		{lifecycle.Loop{Closed: true, Initial: y(100e8), NextInitial: y(95e8)}, "−5 億円、−5.0%"},
		{lifecycle.Loop{Closed: true, Initial: y(100), NextInitial: y(100)}, "増減なし"},
		{lifecycle.Loop{Closed: true, Initial: y(0), NextInitial: y(5e4)}, "+5 万円"},
		{lifecycle.Loop{Closed: false, Initial: y(100), NextInitial: y(200)}, ""},
		{lifecycle.Loop{Closed: true, Initial: rs.Yen{}, NextInitial: y(200)}, ""},
	} {
		if got := loopDelta(c.lp); got != c.want {
			t.Errorf("loopDelta(%+v) = %q, want %q", c.lp, got, c.want)
		}
	}
}

func TestAmtHTML(t *testing.T) {
	if got := string(amtHTML(y(161700000000))); got != `1,617 億円<small class="full">161,700,000,000 円</small>` {
		t.Errorf("amtHTML = %q", got)
	}
	if got := string(amtHTML(y(500))); got != "500 円" { // 短い表記と全桁が同じなら 1 行
		t.Errorf("amtHTML small = %q", got)
	}
	if got := string(amtHTML(rs.Yen{})); got != "—" {
		t.Errorf("amtHTML invalid = %q", got)
	}
}

// 複数年度では推移を「年度をまたぐ推移」の 1 つの表にまとめ、執行未確定の年度は横棒なしで未確定と出す
func TestDetailMultiTimelineMerged(t *testing.T) {
	s24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1", Name: "x"}, Budgets: []rs.BudgetYear{
		{Year: 2023, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100e8), Current: y(100e8), Executed: y(90e8)}},
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100e8), NextRequest: y(150e8)}},
	}, Evaluation: rs.Evaluation{Reflection: "縮減"}}
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1", Name: "x"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100e8), Current: y(100e8), Executed: y(80e8)}},
		{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: y(120e8)}},
	}}
	tl := lifecycle.Track([]*rs.Sheet{s24, s25}, lifecycle.Thresholds{})
	var buf bytes.Buffer
	if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
		t.Fatal(err)
	}
	out := buf.String()
	if strings.Contains(out, "予算年度ごとの推移") || !strings.Contains(out, "年度をまたぐ推移") {
		t.Errorf("multi-year page should have only the merged timeline")
	}
	for _, want := range []string{
		`<span>100 億円<small class="full">10,000,000,000 円</small></span>`, "<span>未確定</span>",
		"FY2024 当初 <strong>100 億円</strong> → FY2025 当初 <strong>120 億円</strong>（&#43;20 億円、&#43;20.0%）", // html/template は + を &#43; にする
		"10,000,000,000 円 → 12,000,000,000 円",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("detail missing %q", want)
		}
	}
}

func TestIndexRowPastLoops(t *testing.T) {
	b := newIndexBuilder(2026)
	b.add(lifecycle.Summary{ID: "1", Name: "x", SheetYear: 2026, PastLoops: []lifecycle.Loop{
		{SheetYear: 2024, Reflection: "縮減", Initial: y(100), NextInitial: y(120), NextReflection: "現状通り", Closed: true, Verdict: lifecycle.VerdictContradiction},
		{SheetYear: 2023, Reflection: "", Initial: rs.Yen{}, NextInitial: y(5), Closed: true},
	}})
	b.add(lifecycle.Summary{ID: "2", Name: "y", SheetYear: 2026})
	js, err := json.Marshal(b.rows)
	if err != nil {
		t.Fatal(err)
	}
	refl, next := b.reflections.get("縮減")+1, b.reflections.get("現状通り")+1
	if want := fmt.Sprintf(`"pl":[[2024,%d,100,120,3,%d],[2023,0,null,5,0,0]]`, refl, next); !strings.Contains(string(js), want) {
		t.Errorf("row json = %s, want %s", js, want)
	}
	if strings.Count(string(js), `"pl"`) != 1 { // 過去のループがない行には出さない
		t.Errorf("pl should be omitted when empty: %s", js)
	}
}

func TestDetailOfficialSheetLinks(t *testing.T) {
	sheets := []*rs.Sheet{
		{FiscalYear: 2024, Project: rs.Project{ID: "719", Name: "x"}},
		{FiscalYear: 2026, Project: rs.Project{ID: "719", Name: "x"}},
	}
	tl := lifecycle.Track(sheets, lifecycle.Thresholds{})
	var buf bytes.Buffer
	if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
		t.Fatal(err)
	}
	// 手元にあるシートの年度だけにリンクを張る
	for year, want := range map[int]int{2024: 1, 2025: 0, 2026: 1} {
		link := fmt.Sprintf(`href="https://rssystem.go.jp/project?fiscalYear=%d&amp;projectNumbers=000719"`, year)
		if got := strings.Count(buf.String(), link); got != want {
			t.Errorf("%d: %d links, want %d", year, got, want)
		}
	}
}

func TestDetailLegalBasis(t *testing.T) {
	page := func(laws, provisions, plans int) string {
		s := &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1", Name: "x"}}
		for i := range laws {
			for j := range provisions {
				s.Laws = append(s.Laws, rs.Law{Name: fmt.Sprintf("法<%d>", i), ID: "503AC0000000001", Article: fmt.Sprintf("第%d条", j)})
			}
		}
		for i := range plans {
			s.Plans = append(s.Plans, rs.Plan{Name: fmt.Sprintf("計画<%d>", i), URL: "https://a.example/?x=1"})
		}
		if plans > 0 {
			s.Laws = append(s.Laws, rs.Law{Name: "ID なしの法", ID: "IDなし"})
			s.Plans[0].URL = "https://a.example/、https://b.example/"
		}
		tl := lifecycle.Track([]*rs.Sheet{s}, lifecycle.Thresholds{})
		var buf bytes.Buffer
		if err := writeDetail(&buf, tl, lifecycle.SummarizeTimeline(tl, lifecycle.Thresholds{}), lifecycle.Thresholds{}, nil, "now"); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	if strings.Contains(page(0, 0, 0), `id="legal-basis"`) {
		t.Error("記載がなければ節を出さない")
	}
	out := page(1, 5, 2)
	for _, want := range []string{render.LegalBasisNote, `<a href="https://laws.e-gov.go.jp/law/503AC0000000001" rel="external">法&lt;0&gt;</a>`, "条: 第4条",
		`<span class="raw">ID なしの法</span> <span class="sub">法令ID IDなし</span>`,
		`<span class="sub raw">https://a.example/、https://b.example/</span>`, `<a class="sub" href="https://a.example/?x=1" rel="external">`} {
		if !strings.Contains(out, want) {
			t.Errorf("ページに %q がない", want)
		}
	}
	if strings.Contains(out, "件を表示</summary>") || strings.Contains(out, "<summary>条・項・号") {
		t.Error("少なければ折りたたまない")
	}
	if out := page(11, 6, 11); strings.Count(out, "件を表示</summary>") != 2 || strings.Count(out, "<summary>条・項・号 6 件</summary>") != 11 {
		t.Error("法令・計画が 11 件以上、条・項・号が 6 件以上なら折りたたむ")
	}
}
