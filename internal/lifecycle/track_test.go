package lifecycle

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kwrkb/zailoop/internal/rs"
)

// sheet884y2025 は 884 の 2025 年度シートを模したもの（FY2025 当初 = 縮減後、FY2024 執行あり、FY2024 当初を改訂）。
func sheet884y2025() *rs.Sheet {
	return &rs.Sheet{
		FiscalYear: 2025,
		Project:    rs.Project{ID: "884", Name: "法教育の推進（改）", Ministry: "法務省"},
		Budgets: []rs.BudgetYear{
			{Year: 2022, HasTotal: true, Total: rs.BudgetTotal{Initial: y(30261000), Current: y(38481000), Executed: y(26000000), NextRequest: y(36000000)}},
			{Year: 2023, HasTotal: true, Total: rs.BudgetTotal{Initial: y(23737000), Current: y(40217000), Executed: y(28433000), CarriedOut: y(8260000), NextRequest: y(42023000)}},
			{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(11200000), Current: y(19429000), Executed: y(15000000), ExecRate: rs.Ratio{Value: 0.772, Valid: true}, CarriedOut: y(0), NextRequest: y(24844000)}},
			{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: y(9000000), Current: y(9000000), Executed: y(0), NextRequest: y(12000000)}},
		},
		Evaluation: rs.Evaluation{TeamOpinion: "現状通り", Reflection: "現状通り"},
	}
}

func TestTrack884(t *testing.T) {
	tl := Track([]*rs.Sheet{sheet884y2025(), sheet884()}, Thresholds{}) // 逆順で渡す
	if tl.ID != "884" || len(tl.SheetYears) != 2 || tl.SheetYears[0] != 2024 || tl.Latest.SheetYear != 2025 {
		t.Fatalf("timeline = %+v", tl)
	}
	if len(tl.Names) != 2 || tl.Names[1].Name != "法教育の推進（改）" {
		t.Errorf("names = %+v", tl.Names)
	}
	// 予算年度 2021〜2025
	if len(tl.Years) != 5 || tl.Years[0].FY != 2021 || tl.Years[4].FY != 2025 {
		t.Fatalf("years = %+v", tl.Years)
	}
	y2024 := tl.Years[3]
	if y2024.Source != 2025 || y2024.Initial.Value != 11200000 || y2024.Executed.Value != 15000000 || y2024.ExecState != StateOK || y2024.Request.Value != 42023000 {
		t.Errorf("FY2024 row = %+v", y2024)
	}
	if len(y2024.Revised) != 1 || !strings.Contains(y2024.Revised[0].String(), "当初予算") || !strings.Contains(y2024.Revised[0].String(), "2024年度シート 11,169,000 円 → 2025年度シート 11,200,000 円") {
		t.Errorf("revised = %v", y2024.Revised)
	}
	y2025 := tl.Years[4]
	if y2025.Source != 2025 || y2025.Initial.Value != 9000000 || y2025.Request.Value != 24844000 || y2025.ExecState != StateMissing || y2025.Executed.Valid {
		t.Errorf("FY2025 row = %+v", y2025)
	}
	y2021 := tl.Years[0]
	if y2021.Source != 2024 || y2021.Initial.Value != 28854000 {
		t.Errorf("FY2021 row = %+v", y2021)
	}
	// ループ: 2024 シートの縮減 → FY2025 当初 9,000,000 < FY2024 当初 11,169,000 → 整合
	if len(tl.Loops) != 2 {
		t.Fatalf("loops = %+v", tl.Loops)
	}
	l24 := tl.Loops[0]
	if !l24.Closed || l24.Reflection != "縮減" || l24.Initial.Value != 11169000 || l24.NextRequest.Value != 24844000 || l24.NextInitial.Value != 9000000 || l24.Executed.Value != 15000000 || l24.Verdict != VerdictConsistent {
		t.Errorf("loop 2024 = %+v", l24)
	}
	l25 := tl.Loops[1]
	if l25.Closed || l25.Verdict != VerdictUnknown || l25.Reflection != "現状通り" {
		t.Errorf("loop 2025 = %+v", l25)
	}
	// 2024 シートに書かれた FY2025 要求の増減理由がループに付き、サマリでは前年シートの理由になる
	if l24.ChangeReason != "庁費：調査研究経費等による増" {
		t.Errorf("loop 2024 reason = %q", l24.ChangeReason)
	}
	sm := SummarizeTimeline(tl, Thresholds{})
	if sm.PrevChangeReason != "庁費：調査研究経費等による増" {
		t.Errorf("summary reason = %q", sm.PrevChangeReason)
	}
	if sm.ID != "884" || sm.PrevReflection != "縮減" || sm.LoopVerdict != VerdictConsistent || !sm.Renamed || len(sm.SheetYears) != 2 || sm.Initial.Value != 11200000 {
		t.Errorf("summary = %+v", sm)
	}
	if sm.Signals.Has(SignalReflectionContradicted) {
		t.Errorf("unexpected contradiction")
	}
	// FY2024 当初 11,169,000 → 11,200,000 は 0.28% で、既定の閾値 1% 未満
	if sm.Signals.Has(SignalAmountRevised) {
		t.Errorf("unexpected amount_revised: %v", QualifyingRevisions(tl, Thresholds{}))
	}
	if !SummarizeTimeline(tl, Thresholds{RevisionRatio: 0.001}).Signals.Has(SignalAmountRevised) {
		t.Errorf("amount_revised not detected with 0.1%%")
	}
}

func TestTrackContradictionAndZeroed(t *testing.T) {
	s24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), NextRequest: y(150)}},
	}, Evaluation: rs.Evaluation{Reflection: "廃止"}}
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), Current: y(100), Executed: y(80)}},
		{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: y(200)}},
	}}
	tl := Track([]*rs.Sheet{s24, s25}, Thresholds{})
	if tl.Loops[0].Verdict != VerdictContradiction || !tl.Loops[0].Signals.Has(SignalReflectionContradicted) {
		t.Errorf("loop = %+v", tl.Loops[0])
	}
	if evs := Explain(tl, SignalReflectionContradicted, Thresholds{}); len(evs) != 1 || evs[0].Year != 2024 || evs[0].Text != "廃止" || evs[0].Base.Value != 100 || evs[0].Amount.Value != 200 {
		t.Errorf("contradiction evidence = %+v", evs)
	}
	s25.Budgets[1].Total.Initial = y(0)
	tl = Track([]*rs.Sheet{s24, s25}, Thresholds{})
	if tl.Loops[0].Verdict != VerdictConsistent || !tl.Loops[0].Signals.Has(SignalRequestZeroed) {
		t.Errorf("zeroed loop = %+v", tl.Loops[0])
	}
	if evs := Explain(tl, SignalRequestZeroed, Thresholds{}); len(evs) != 1 || evs[0].Base.Value != 150 || evs[0].Amount.Value != 0 || !evs[0].Amount.Valid {
		t.Errorf("zeroed evidence = %+v", evs)
	}
	// 現状通りは判定対象外
	s24.Evaluation.Reflection = "現状通り"
	if tl := Track([]*rs.Sheet{s24, s25}, Thresholds{}); tl.Loops[0].Verdict != VerdictNeutral {
		t.Errorf("neutral = %+v", tl.Loops[0])
	}
}

func TestAmountRevised(t *testing.T) {
	// 古いシート 2024 の FY2023（確定）と FY2024（当年度）、新しいシート 2025 で値を変えて比べる
	old := func() *rs.Sheet {
		return &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
			{Year: 2023, HasTotal: true, Total: rs.BudgetTotal{Initial: y(1000), Current: y(1000), Executed: y(900)}},
			{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(1000), Current: y(1000)}},
		}}
	}
	cases := []struct {
		name string
		set  func(b []rs.BudgetYear) // 新しいシートの FY2023, FY2024
		want []string                // QualifyingRevisions の Item（差の大きい順）
	}{
		{"変化なし", func(b []rs.BudgetYear) {}, nil},
		{"当年度の当初が 1% 以上", func(b []rs.BudgetYear) { b[1].Total.Initial = y(1010) }, []string{"当初予算"}},
		{"当年度の当初が 1% 未満", func(b []rs.BudgetYear) { b[1].Total.Initial = y(1009) }, nil},
		{"当年度の現額が変わるだけ", func(b []rs.BudgetYear) { b[1].Total.Current = y(3000) }, nil},
		{"当年度の現額が 0 になる", func(b []rs.BudgetYear) { b[1].Total.Current = y(0) }, []string{"歳出予算現額"}},
		{"確定年度の現額", func(b []rs.BudgetYear) { b[0].Total.Current = y(1100) }, []string{"歳出予算現額"}},
		{"確定年度の執行と当初（差の大きい順）", func(b []rs.BudgetYear) { b[0].Total.Executed = y(500); b[0].Total.Initial = y(1200) }, []string{"執行額", "当初予算"}},
	}
	for _, c := range cases {
		s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
			{Year: 2023, HasTotal: true, Total: rs.BudgetTotal{Initial: y(1000), Current: y(1000), Executed: y(900)}},
			{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(1000), Current: y(1000), Executed: y(800)}},
		}}
		c.set(s25.Budgets)
		tl := Track([]*rs.Sheet{old(), s25}, Thresholds{})
		var got []string
		for _, r := range QualifyingRevisions(tl, Thresholds{}) {
			got = append(got, r.Item)
		}
		if strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
		if has := SummarizeTimeline(tl, Thresholds{}).Signals.Has(SignalAmountRevised); has != (len(c.want) > 0) {
			t.Errorf("%s: signal = %v", c.name, has)
		}
	}
	// 旧が 0 なら閾値によらず数える。根拠は差の大きい順の改訂
	s24 := old()
	s24.Budgets[0].Total.Initial = y(0)
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2023, HasTotal: true, Total: rs.BudgetTotal{Initial: y(5), Current: y(1000), Executed: y(900)}},
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(0), Current: y(0)}},
	}}
	tl := Track([]*rs.Sheet{s24, s25}, Thresholds{RevisionRatio: 0.5})
	evs := Explain(tl, SignalAmountRevised, Thresholds{RevisionRatio: 0.5})
	if len(evs) != 1 || len(evs[0].Revisions) != 3 {
		t.Fatalf("evidence = %+v", evs)
	}
	if r := evs[0].Revisions[0]; r.FY != 2024 || r.Old.Value != 1000 || r.New.Value != 0 || r.OldSheet != 2024 || r.NewSheet != 2025 {
		t.Errorf("largest = %+v", r)
	}
	if r := evs[0].Revisions[2]; r.FY != 2023 || r.Item != "当初予算" || r.Old.Value != 0 || r.New.Value != 5 {
		t.Errorf("from zero = %+v", r)
	}
}

// 中間の年度のシートがない事業（2024・2026 年度だけ）では、2024 年度シートのループを「前年」にしない。
func TestTrackGapSheetYears(t *testing.T) {
	s24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), NextRequest: y(150)}},
	}, Evaluation: rs.Evaluation{Reflection: "廃止"}}
	s26 := &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), Current: y(100), Executed: y(80)}},
		{Year: 2026, HasTotal: true, Total: rs.BudgetTotal{Initial: y(200)}},
	}}
	tl := Track([]*rs.Sheet{s24, s26}, Thresholds{})
	if _, ok := tl.PrevLoop(); ok {
		t.Errorf("PrevLoop should be absent for sheets %v", tl.SheetYears)
	}
	sm := SummarizeTimeline(tl, Thresholds{})
	if sm.PrevReflection != "" || sm.PrevInitial.Valid || sm.LoopVerdict != VerdictUnknown || sm.Signals.Has(SignalReflectionContradicted) || len(sm.PastLoops) != 0 {
		t.Errorf("summary = %+v", sm)
	}
	if evs := Explain(tl, SignalReflectionContradicted|SignalRequestZeroed, Thresholds{}); len(evs) != 2 || evs[0].Text != "" || evs[0].Year != 0 {
		t.Errorf("evidence = %+v", evs)
	}
	// 隣り合うシートなら前年のループとして使う
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100), NextRequest: y(150)}},
	}, Evaluation: rs.Evaluation{Reflection: "廃止"}}
	tl = Track([]*rs.Sheet{s24, s25, s26}, Thresholds{})
	if lp, ok := tl.PrevLoop(); !ok || lp.SheetYear != 2025 {
		t.Errorf("PrevLoop = %+v, %v", lp, ok)
	}
	sm = SummarizeTimeline(tl, Thresholds{})
	if sm.PrevReflection != "廃止" || sm.LoopVerdict != VerdictContradiction {
		t.Errorf("adjacent summary = %+v", sm)
	}
	// 2024→2025 のループは過去のループとして持つ（兆候・LoopVerdict には入れない）
	if len(sm.PastLoops) != 1 || sm.PastLoops[0].SheetYear != 2024 || sm.PastLoops[0].Reflection != "廃止" || sm.PastLoops[0].NextInitial.Value != 100 || sm.PastLoops[0].Verdict != VerdictConsistent {
		t.Errorf("past loops = %+v", sm.PastLoops)
	}
}

// 2024・2025・2027 年度のシートがある事業: 2025 年度シートのループは閉じないが、
// 2024→2025 の過去のループに 2025 年度シートの反映状況を持つ（横断ビューの「S+1 反映」の列）。
func TestTrackPastLoopNextReflection(t *testing.T) {
	sheet := func(fy int, refl string) *rs.Sheet {
		return &rs.Sheet{FiscalYear: fy, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
			{Year: fy, HasTotal: true, Total: rs.BudgetTotal{Initial: y(100)}},
		}, Evaluation: rs.Evaluation{Reflection: refl}}
	}
	tl := Track([]*rs.Sheet{sheet(2024, "縮減"), sheet(2025, "現状通り"), sheet(2027, "廃止")}, Thresholds{})
	if _, ok := tl.PrevLoop(); ok {
		t.Errorf("PrevLoop should be absent for sheets %v", tl.SheetYears)
	}
	if lp := tl.Loops[1]; lp.Closed || lp.NextReflection != "" {
		t.Errorf("2025 loop = %+v", lp)
	}
	sm := SummarizeTimeline(tl, Thresholds{})
	if len(sm.PastLoops) != 1 || sm.PastLoops[0].SheetYear != 2024 || sm.PastLoops[0].NextReflection != "現状通り" {
		t.Errorf("past loops = %+v", sm.PastLoops)
	}
}

func TestTrackSingleSheet(t *testing.T) {
	tl := Track([]*rs.Sheet{sheet884()}, Thresholds{})
	if len(tl.Loops) != 1 || tl.Loops[0].Closed || len(tl.Years) != 4 {
		t.Errorf("single = %+v", tl)
	}
	sm := SummarizeTimeline(tl, Thresholds{})
	if sm.PrevReflection != "" || sm.LoopVerdict != VerdictUnknown {
		t.Errorf("summary = %+v", sm)
	}
	if Track(nil, Thresholds{}) != nil {
		t.Error("nil expected")
	}
}

func TestTrackPastParents(t *testing.T) {
	parent := func(id string) rs.Related { return rs.Related{ID: id, Name: "親" + id, Kind: "親事業"} }
	old := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "5"}, Related: []rs.Related{parent("497"), parent("1"), {ID: "7", Kind: "その他関連先"}}}
	cur := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "5"}, Related: []rs.Related{parent("1")}}
	tl := Track([]*rs.Sheet{cur, old}, Thresholds{})
	if len(tl.PastParents) != 1 || tl.PastParents[0].SheetYear != 2024 || tl.PastParents[0].ID != "497" {
		t.Errorf("PastParents = %+v", tl.PastParents)
	}
	if tl := Track([]*rs.Sheet{cur}, Thresholds{}); len(tl.PastParents) != 0 {
		t.Errorf("single sheet PastParents = %+v", tl.PastParents)
	}
}

func TestTrackSources(t *testing.T) {
	src := func(y int) rs.Source {
		return rs.Source{Year: y, Files: []rs.SourceFile{{Table: "1-2", Name: "1-2_RS_" + string(rune('0'+y%10)) + ".csv"}}}
	}
	s24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1"}, Source: src(2024)}
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Source: src(2025)}
	tl := Track([]*rs.Sheet{s25, s24}, Thresholds{})
	if len(tl.Sources) != 2 || tl.Sources[0].Year != 2024 || tl.Sources[1].Year != 2025 {
		t.Errorf("Sources = %+v, want 2024, 2025", tl.Sources)
	}
	if tl.Latest.Source.Year != 2025 || tl.Latest.Source.Files[0].Name != s25.Source.Files[0].Name {
		t.Errorf("Latest.Source = %+v", tl.Latest.Source)
	}
}

func TestJudgeLoopRenamedEnd(t *testing.T) {
	// 2026 年度シートの「予定通り終了」は「終了予定」と同じ扱い。
	for _, reflection := range []string{"終了予定", "予定通り終了"} {
		lp := Loop{Closed: true, Reflection: reflection, Initial: y(100), NextInitial: y(120)}
		if got := judgeLoop(lp); got != VerdictContradiction {
			t.Errorf("%s: verdict = %v, want contradiction", reflection, got)
		}
	}
}

func TestRevisionBlank(t *testing.T) {
	// 古いシートの確定した年度の執行額が、新しいシート（2026 年度形式）では空欄で、0 と読まれた場合。
	// 値は 0 のまま扱い（兆候の数え方は変えない）、表示だけ「空欄」と言う。
	s25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(0), Current: y(0), Executed: y(1878711000)}},
	}}
	newSheet := func(blank rs.BudgetBlank) *rs.Sheet {
		return &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
			{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(0), Current: y(0), Executed: y(0), Blank: blank}},
		}}
	}
	tl := Track([]*rs.Sheet{s25, newSheet(rs.BudgetBlank{Initial: true, Current: true, Executed: true})}, Thresholds{})
	row := tl.Years[0]
	if len(row.Revised) != 1 || !row.Revised[0].NewBlank || row.Executed.Value != 0 || !row.Executed.Valid {
		t.Fatalf("row = %+v", row)
	}
	if got, want := row.Revised[0].String(), "FY2024 執行額: 2025年度シート 1,878,711,000 円 → 2026年度シート 空欄（0 円として表示）"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
	if len(tl.Notes) != 1 || tl.Notes[0] != row.Revised[0].String() {
		t.Errorf("notes = %v", tl.Notes)
	}
	if got, want := row.RevisedText(), "（改訂・空欄あり）"; got != want {
		t.Errorf("RevisedText = %q, want %q", got, want)
	}
	if !SummarizeTimeline(tl, Thresholds{}).Signals.Has(SignalAmountRevised) {
		t.Error("空欄でも改訂の兆候は数える")
	}
	// 新しいシートが 0 と書いていた場合（2025 年度形式まで）は、これまでどおり
	tl = Track([]*rs.Sheet{s25, newSheet(rs.BudgetBlank{})}, Thresholds{})
	row = tl.Years[0]
	if got, want := row.Revised[0].String(), "FY2024 執行額: 2025年度シート 1,878,711,000 円 → 2026年度シート 0 円"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
	if got := row.RevisedText(); got != "（改訂）" {
		t.Errorf("RevisedText = %q", got)
	}
	// 間のシートが 0 と書いていた額が、最新のシートで空欄になっただけなら「空欄」とは言わない。
	// その 0 は府省が書いた値で、最新のシートはそれを空欄という書き方で引き継いでいる。
	s24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(14087561000), Current: y(14087561000)}},
	}}
	mid := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(0), Current: y(0), Executed: y(0)}},
	}}
	tl = Track([]*rs.Sheet{s24, mid, newSheet(rs.BudgetBlank{Initial: true, Current: true, Executed: true})}, Thresholds{})
	row = tl.Years[0]
	if len(row.Revised) != 2 || row.Revised[0].NewBlank || row.Revised[1].NewBlank || row.RevisedText() != "（改訂）" {
		t.Errorf("間のシートが 0 と書いた場合: revised = %v, text = %q", row.Revised, row.RevisedText())
	}
	if got, want := row.Revised[0].String(), "FY2024 当初予算: 2024年度シート 14,087,561,000 円 → 2026年度シート 0 円"; got != want {
		t.Errorf("String = %q, want %q", got, want)
	}
	// 間のシートも新形式で、同じ 0 を空欄で書いている場合（差し替え後の 2025 年度シート）も同じ
	midBlank := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(0), Current: y(0), Executed: y(0), Blank: rs.BudgetBlank{Initial: true, Current: true, Executed: true}}},
	}}
	tl = Track([]*rs.Sheet{s24, midBlank, newSheet(rs.BudgetBlank{Initial: true, Current: true, Executed: true})}, Thresholds{})
	row = tl.Years[0]
	if len(row.Revised) != 2 || row.Revised[0].NewBlank || row.Revised[1].NewBlank || row.RevisedText() != "（改訂）" {
		t.Errorf("間のシートも空欄の場合: revised = %v, text = %q", row.Revised, row.RevisedText())
	}
	// 間のシートがあっても、そのシートの額が最新と違えば（0 以外なら）空欄と言う
	tl = Track([]*rs.Sheet{s24, s25, newSheet(rs.BudgetBlank{Initial: true, Current: true, Executed: true})}, Thresholds{})
	row = tl.Years[0]
	var blankItems []string
	for _, r := range row.Revised {
		if r.NewBlank {
			blankItems = append(blankItems, fmt.Sprintf("%d %s", r.OldSheet, r.Item))
		}
	}
	// 2025 年度シートは当初・現額を 0 と書き、執行額だけ 0 以外。空欄と言うのは執行額だけ
	if strings.Join(blankItems, ",") != "2025 執行額" {
		t.Errorf("blank revisions = %v（revised = %v）", blankItems, row.Revised)
	}
	// 改訂のない年度には何も付けない（空欄が 0 のままの項目は差異ではない）
	same := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "1"}, Budgets: []rs.BudgetYear{
		{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(0), Current: y(0), Executed: y(0)}},
	}}
	tl = Track([]*rs.Sheet{same, newSheet(rs.BudgetBlank{Initial: true, Current: true, Executed: true})}, Thresholds{})
	if got := tl.Years[0].RevisedText(); got != "" || len(tl.Notes) != 0 {
		t.Errorf("RevisedText = %q, notes = %v", got, tl.Notes)
	}
}
