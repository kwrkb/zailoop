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
