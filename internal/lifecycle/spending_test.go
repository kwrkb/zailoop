package lifecycle

import (
	"testing"

	"github.com/kwrkb/zailoop/internal/rs"
)

func spendingSheet(executed rs.Yen, blocks []rs.PayeeBlock, flows []rs.Flow, indirect ...int64) *rs.Sheet {
	s := &rs.Sheet{FiscalYear: 2026, Blocks: blocks, Flows: flows, Budgets: []rs.BudgetYear{
		{Year: 2025, HasTotal: true, Total: rs.BudgetTotal{Current: rs.Yen{Value: 1_000_000, Valid: true}, Executed: executed}},
	}}
	for _, v := range indirect {
		s.IndirectCosts = append(s.IndirectCosts, rs.IndirectCost{Amount: rs.Yen{Value: v, Valid: true}})
	}
	return s
}

func TestSpending(t *testing.T) {
	yen := func(v int64) rs.Yen { return rs.Yen{Value: v, Valid: true} }
	block := func(no string, v int64) rs.PayeeBlock { return rs.PayeeBlock{Number: no, Total: yen(v)} }
	top := func(no string) rs.Flow { return rs.Flow{To: no, FromMinistry: true} }
	via := func(from, to string) rs.Flow { return rs.Flow{From: from, To: to} }

	for _, c := range []struct {
		name    string
		sheet   *rs.Sheet
		state   State
		total   int64
		matched bool
		reading SpendingReading
		signal  bool
	}{
		{"再委託は足さない", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 1000), block("B", 600)}, []rs.Flow{top("A"), via("A", "B")}), StateOK, 1000, true, ReadingDirect, false},
		{"間接経費を足す", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 700)}, []rs.Flow{top("A")}, 200, 100), StateOK, 1000, true, ReadingDirect, false},
		{"同じ流れが 2 行でも 1 回", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 1000)}, []rs.Flow{top("A"), top("A")}), StateOK, 1000, true, ReadingDirect, false},
		{"同じ番号のブロックは足す", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 400), block("A", 600)}, []rs.Flow{top("A")}), StateOK, 1000, true, ReadingDirect, false},
		{"移替えは次の段で合う", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 5000), block("B", 700), block("C", 300), block("D", 200)}, []rs.Flow{top("A"), via("A", "B"), via("A", "C"), via("C", "D")}), StateOK, 5000, true, ReadingNextTier, false},
		{"次の段に額の未記載があれば置き換えない", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 5000), block("B", 1000)}, []rs.Flow{top("A"), via("A", "B"), via("A", "C")}), StateOK, 5000, false, ReadingDirect, true},
		{"次の段がほかからも受けていれば置き換えない", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 5000), block("B", 1000), block("X", 1)}, []rs.Flow{top("A"), via("A", "B"), via("X", "B")}), StateOK, 5000, false, ReadingDirect, true},
		{"移替え元が 0 円でも次の段で合う", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 0), block("B", 1000)}, []rs.Flow{top("A"), via("A", "B")}), StateOK, 0, true, ReadingNextTier, false},
		{"置き換えと流れの記載漏れの両方", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 800), block("B", 100), block("C", 900)}, []rs.Flow{top("A"), via("A", "B")}), StateOK, 800, true, ReadingNextTierUnplaced, false},
		{"一部だけの置き換えは試さない", spendingSheet(yen(1500), []rs.PayeeBlock{block("A", 5000), block("B", 1000), block("C", 500), block("D", 200)}, []rs.Flow{top("A"), via("A", "B"), top("C"), via("C", "D")}), StateOK, 5500, false, ReadingDirect, true},
		{"流れの記載がないブロック", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 600), block("B", 400)}, []rs.Flow{top("A")}), StateOK, 600, true, ReadingUnplaced, false},
		{"直接と経由の両方", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 600), block("B", 400)}, []rs.Flow{top("A"), top("B"), via("A", "B")}), StateOK, 600, true, ReadingUnplaced, false},
		{"5% の差は兆候にしない", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 950)}, []rs.Flow{top("A")}), StateOK, 950, false, ReadingDirect, false},
		{"ちょうど 10% は兆候にしない", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 900)}, []rs.Flow{top("A")}), StateOK, 900, false, ReadingDirect, false},
		{"10% を超える差", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 899)}, []rs.Flow{top("A")}), StateOK, 899, false, ReadingDirect, true},
		{"執行額 0 は比べない", spendingSheet(yen(0), []rs.PayeeBlock{block("A", 900)}, []rs.Flow{top("A")}), StateNotComputable, 0, false, ReadingDirect, false},
		{"執行額が空欄", spendingSheet(rs.Yen{}, []rs.PayeeBlock{block("A", 900)}, []rs.Flow{top("A")}), StateMissing, 0, false, ReadingDirect, false},
		{"直接支出のブロックがない", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 900)}, nil), StateMissing, 0, false, ReadingDirect, false},
		{"足すブロックの額が未記載", spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 100)}, []rs.Flow{top("A"), top("B")}), StateNotComputable, 0, false, ReadingDirect, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			lc := Build(c.sheet, Options{})
			sp := lc.Spending
			if sp.State != c.state || sp.Total.Value != c.total || sp.Matched != c.matched || sp.Reading != c.reading {
				t.Errorf("spending = %+v", sp)
			}
			if got := Detect(lc, Thresholds{}).Has(SignalSpendingGap); got != c.signal {
				t.Errorf("signal = %v, want %v (ratio %v)", got, c.signal, sp.Ratio())
			}
			// 照合は執行額・予算表の値を変えない
			if lc.Execution.Executed != c.sheet.Budgets[0].Total.Executed {
				t.Errorf("executed changed: %+v", lc.Execution)
			}
		})
	}

	lc := Build(spendingSheet(yen(1000), []rs.PayeeBlock{block("A", 899)}, []rs.Flow{top("A")}), Options{})
	if Detect(lc, Thresholds{SpendingGapRatio: 0.2}).Has(SignalSpendingGap) {
		t.Error("threshold 0.2 should not flag a 10.1% gap")
	}
}

// Issue #53 の回帰値（2026 年度シートの抜粋を独自に再集計したもの）。
func TestSpendingFixtures(t *testing.T) {
	for _, c := range []struct {
		id              string
		state           State
		direct, ind     int64
		executed, delta int64
	}{
		{"11", StateOK, 246_336_727, 0, 246_336_727, 0},           // A から D への支払いを重ねて足さない
		{"1319", StateOK, 205_700, 2_659_400, 2_865_000, 100},     // 間接経費 2 項目
		{"18556", StateOK, 1_050_664_000, 0, 1_050_664_595, -595}, // 端数の差を残す
		{"3522", StateOK, 315_356_459_000, 0, 315_356_459_000, 0}, // 会計別の行に繰り返される執行額は 1 回だけ
		{"1937", StateNotComputable, 0, 0, 0, 0},                  // 執行額が空欄（新形式は 0 と読む）
	} {
		s, err := (rs.Dir{Path: "../../testdata/2026", Year: 2026}).LoadSheet(c.id)
		if err != nil {
			t.Fatal(err)
		}
		sp := Build(s, Options{}).Spending
		if sp.State != c.state || sp.Direct.Value != c.direct || sp.Indirect.Value != c.ind || sp.Executed.Value != c.executed || sp.Diff() != c.delta {
			t.Errorf("%s: %+v (diff %d)", c.id, sp, sp.Diff())
		}
	}
}

// 名称や項目だけがあって金額がない間接経費は、0 円とみなさず照合しない。明示の 0 円は照合する。
func TestSpendingIndirectMissing(t *testing.T) {
	yen := func(v int64) rs.Yen { return rs.Yen{Value: v, Valid: true} }
	for _, c := range []struct {
		name     string
		amount   rs.Yen
		state    State
		indirect rs.Yen
		signal   bool
	}{
		{"未記載", rs.Yen{}, StateNotComputable, rs.Yen{}, false},
		{"明示の 0 円", yen(0), StateOK, yen(200), true},
	} {
		// 直接支出 500 ＋ 記載のある間接経費 200 は執行額 1000 に足りないので、未記載を 0 円とみなすと兆候が付く
		s := spendingSheet(yen(1000), []rs.PayeeBlock{{Number: "A", Total: yen(500)}}, []rs.Flow{{To: "A", FromMinistry: true}}, 200)
		s.IndirectCosts = append(s.IndirectCosts, rs.IndirectCost{Name: "事務費", Item: "旅費", Amount: c.amount})
		lc := Build(s, Options{})
		if sp := lc.Spending; sp.State != c.state || sp.Indirect != c.indirect || sp.Total.Valid != (c.state == StateOK) {
			t.Errorf("%s: %+v", c.name, sp)
		}
		if got := Detect(lc, Thresholds{}).Has(SignalSpendingGap); got != c.signal {
			t.Errorf("%s: signal = %v, want %v", c.name, got, c.signal)
		}
	}
}

func TestSpendingUnplaced(t *testing.T) {
	yen := func(v int64) rs.Yen { return rs.Yen{Value: v, Valid: true} }
	s := spendingSheet(yen(1000), []rs.PayeeBlock{{Number: "A", Total: yen(300)}, {Number: "B", Total: yen(200)}, {Number: "C", Total: yen(50)}},
		[]rs.Flow{{To: "A", FromMinistry: true}, {To: "C", From: "A"}})
	if sp := Build(s, Options{}).Spending; sp.Matched || sp.Total.Value != 300 || sp.Unplaced != yen(200) {
		t.Errorf("spending = %+v", sp)
	}
}
