package lifecycle

import (
	"math"
	"reflect"
	"testing"

	"github.com/kwrkb/zailoop/internal/rs"
)

func sp(v rs.Yen) rs.SpecialReflection {
	return rs.SpecialReflection{Account: "労働保険", Subaccount: "雇用勘定", Amount: v}
}

func TestReflectedChangeSameCutAcrossYears(t *testing.T) {
	// 同じ 100 円の縮減を、2024 年度シートは -100、2025・2026 年度シートは +100 と書く
	for _, c := range []struct {
		year int
		raw  int64
	}{{2024, -100}, {2025, 100}, {2026, 100}} {
		r := Reflection{ReflectedGeneral: y(c.raw)}
		if got := ReflectedChange(c.year, r); got != y(-100) {
			t.Errorf("%d: ReflectedChange(%d) = %+v, want -100", c.year, c.raw, got)
		}
		if got := ReflectedRaw(r); got != y(c.raw) {
			t.Errorf("%d: ReflectedRaw = %+v, want %d", c.year, got, c.raw)
		}
	}
}

func TestReflectedChangeCases(t *testing.T) {
	for _, c := range []struct {
		name       string
		year       int
		r          Reflection
		raw, delta rs.Yen
	}{
		{"一般会計と複数の特別会計", 2025, Reflection{ReflectedGeneral: y(10), ReflectedSpecial: []rs.SpecialReflection{sp(y(20)), {Account: "年金", Subaccount: "業務勘定", Amount: y(30)}}}, y(60), y(-60)},
		{"特別会計だけ", 2024, Reflection{ReflectedSpecial: []rs.SpecialReflection{sp(y(-7))}}, y(-7), y(-7)},
		{"すべて空欄", 2025, Reflection{ReflectedSpecial: []rs.SpecialReflection{{Account: "労働保険"}}}, rs.Yen{}, rs.Yen{}},
		{"明示の 0", 2026, Reflection{ReflectedGeneral: y(0)}, y(0), y(0)},
		{"特別会計の 0 は空欄と区別する", 2026, Reflection{ReflectedGeneral: y(5), ReflectedSpecial: []rs.SpecialReflection{sp(y(0))}}, y(5), y(-5)},
		// 逆の符号で書かれた行は絶対値にせず、向きを機械的に反転するだけ
		{"正負の混在", 2025, Reflection{ReflectedGeneral: y(100), ReflectedSpecial: []rs.SpecialReflection{sp(y(-30))}}, y(70), y(-70)},
		{"未確認の年度（新しい）", 2027, Reflection{ReflectedGeneral: y(100)}, y(100), rs.Yen{}},
		{"未確認の年度（古い）", 2023, Reflection{ReflectedGeneral: y(-100)}, y(-100), rs.Yen{}},
		{"年度なし", 0, Reflection{ReflectedGeneral: y(-100)}, y(-100), rs.Yen{}},
		{"反転できない最小値", 2025, Reflection{ReflectedGeneral: y(math.MinInt64)}, y(math.MinInt64), rs.Yen{}},
		{"最小値は 2024 ならそのまま", 2024, Reflection{ReflectedGeneral: y(math.MinInt64)}, y(math.MinInt64), y(math.MinInt64)},
		{"最大値の反転", 2025, Reflection{ReflectedGeneral: y(math.MaxInt64)}, y(math.MaxInt64), y(-math.MaxInt64)},
		{"和の桁あふれ（正）", 2024, Reflection{ReflectedGeneral: y(math.MaxInt64), ReflectedSpecial: []rs.SpecialReflection{sp(y(1))}}, rs.Yen{}, rs.Yen{}},
		{"和の桁あふれ（負）", 2025, Reflection{ReflectedGeneral: y(math.MaxInt64), ReflectedSpecial: []rs.SpecialReflection{sp(y(2))}}, rs.Yen{}, rs.Yen{}},
		{"境界ちょうど", 2024, Reflection{ReflectedGeneral: y(math.MaxInt64 - 1), ReflectedSpecial: []rs.SpecialReflection{sp(y(1))}}, y(math.MaxInt64), y(math.MaxInt64)},
	} {
		if got := ReflectedRaw(c.r); got != c.raw {
			t.Errorf("%s: ReflectedRaw = %+v, want %+v", c.name, got, c.raw)
		}
		if got := ReflectedChange(c.year, c.r); got != c.delta {
			t.Errorf("%s: ReflectedChange = %+v, want %+v", c.name, got, c.delta)
		}
	}
}

func TestReflectedDecreaseNegative(t *testing.T) {
	for _, c := range []struct {
		year       int
		neg, known bool
	}{{2023, false, false}, {2024, true, true}, {2025, false, true}, {2026, false, true}, {2027, false, false}} {
		if neg, known := ReflectedDecreaseNegative(c.year); neg != c.neg || known != c.known {
			t.Errorf("%d = %v, %v; want %v, %v", c.year, neg, known, c.neg, c.known)
		}
	}
}

// sheet884y2025Cut は 884 の 2025 年度シートの 4-1（縮減・一般会計 7,199,000。減額を正で記入）を載せたもの。
func sheet884y2025Cut() *rs.Sheet {
	s := sheet884y2025()
	s.Evaluation = rs.Evaluation{TeamOpinion: "事業内容の一部改善", Reflection: "縮減", ReflectedGeneral: y(7199000)}
	return s
}

func TestSummarizeReflected884(t *testing.T) {
	s24, s25 := sheet884(), sheet884y2025Cut()
	sm24 := Summarize(Build(s24, Options{}), Thresholds{})
	sm25 := Summarize(Build(s25, Options{}), Thresholds{})
	if sm24.Reflected != y(-569000) || sm24.ReflectedChange != y(-569000) {
		t.Errorf("2024: %+v / %+v", sm24.Reflected, sm24.ReflectedChange)
	}
	if sm25.Reflected != y(7199000) || sm25.ReflectedChange != y(-7199000) {
		t.Errorf("2025: %+v / %+v", sm25.Reflected, sm25.ReflectedChange)
	}
	// 原値は変えない
	if s25.Evaluation.ReflectedGeneral != y(7199000) {
		t.Errorf("sheet mutated: %+v", s25.Evaluation.ReflectedGeneral)
	}
	if lc := Build(s25, Options{}); lc.Reflection.ReflectedGeneral != y(7199000) {
		t.Errorf("Reflection mutated: %+v", lc.Reflection.ReflectedGeneral)
	}
	tl := Track([]*rs.Sheet{s24, s25}, Thresholds{})
	if tl.Loops[0].ReflectedGeneral != y(-569000) || tl.Loops[1].ReflectedGeneral != y(7199000) {
		t.Errorf("loops keep raw values: %+v %+v", tl.Loops[0].ReflectedGeneral, tl.Loops[1].ReflectedGeneral)
	}
	if sm := SummarizeTimeline(tl, Thresholds{}); sm.Reflected != y(7199000) || sm.ReflectedChange != y(-7199000) {
		t.Errorf("timeline summary: %+v / %+v", sm.Reflected, sm.ReflectedChange)
	}
}

func TestReflectedChangeIgnoresActualYear(t *testing.T) {
	// 符号の規則はシート年度で決まり、実績年度（ActualYear）を変えても変わらない
	for _, n := range []int{0, 2022, 2023, 2024} {
		sm := Summarize(Build(sheet884y2025Cut(), Options{ActualYear: n}), Thresholds{})
		if sm.ReflectedChange != y(-7199000) {
			t.Errorf("ActualYear %d: %+v", n, sm.ReflectedChange)
		}
	}
}

func TestReflectedAmountDoesNotAffectJudgement(t *testing.T) {
	// 反映額だけを変えても、兆候・ループ検証・根拠は変わらない
	set := func(s *rs.Sheet, general rs.Yen, special []rs.SpecialReflection) *rs.Sheet {
		s.Evaluation.ReflectedGeneral = general
		s.Evaluation.ReflectedSpecial = special
		return s
	}
	th := DefaultThresholds()
	base := Track([]*rs.Sheet{sheet884(), sheet884y2025Cut()}, th)
	bs := SummarizeTimeline(base, th)
	for _, v := range []struct {
		general rs.Yen
		special []rs.SpecialReflection
	}{
		{rs.Yen{}, nil},
		{y(0), nil},
		{y(569000), []rs.SpecialReflection{sp(y(-1))}},
		{y(math.MinInt64), []rs.SpecialReflection{sp(y(math.MaxInt64))}},
	} {
		tl := Track([]*rs.Sheet{set(sheet884(), v.general, v.special), set(sheet884y2025Cut(), v.general, v.special)}, th)
		sm := SummarizeTimeline(tl, th)
		if sm.Signals != bs.Signals || sm.LoopVerdict != bs.LoopVerdict {
			t.Errorf("%+v: signals %b verdict %v, want %b %v", v, sm.Signals, sm.LoopVerdict, bs.Signals, bs.LoopVerdict)
		}
		for i := range tl.Loops {
			if tl.Loops[i].Verdict != base.Loops[i].Verdict || tl.Loops[i].Signals != base.Loops[i].Signals {
				t.Errorf("%+v: loop %d = %v/%b", v, i, tl.Loops[i].Verdict, tl.Loops[i].Signals)
			}
		}
		if got, want := Explain(tl, sm.Signals, th), Explain(base, bs.Signals, th); !reflect.DeepEqual(got, want) {
			t.Errorf("%+v: evidence\n got %+v\nwant %+v", v, got, want)
		}
	}
}
