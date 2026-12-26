package render

import (
	"testing"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/rs"
)

func TestSpendingNote(t *testing.T) {
	y := func(v int64) rs.Yen { return rs.Yen{Value: v, Valid: true} }
	base := lifecycle.Spending{FiscalYear: 2025, State: lifecycle.StateOK, Direct: y(700), Indirect: y(300), Total: y(1000), Executed: y(1000), Matched: true}
	gap := lifecycle.Spending{FiscalYear: 2025, State: lifecycle.StateOK, Direct: y(1500), Total: y(1500), Executed: y(1000)}
	next := gap
	next.Matched, next.Reading = true, lifecycle.ReadingNextTier
	partial := gap
	partial.Unplaced = y(200)
	unplaced := gap
	unplaced.Matched, unplaced.Reading = true, lifecycle.ReadingUnplaced
	combined := gap
	combined.Matched, combined.Reading = true, lifecycle.ReadingNextTierUnplaced
	for _, c := range []struct {
		sp   lifecycle.Spending
		want string
	}{
		{lifecycle.Spending{State: lifecycle.StateNotComputable}, ""},
		{base, "担当組織から直接支出したブロックの計 700 円 ＋ 国自らが支出する間接経費 300 円 ＝ 1,000 円。FY2025 執行額 1,000 円 と合う（差 1% 以内）。"},
		{gap, "担当組織から直接支出したブロックの計 1,500 円。FY2025 執行額 1,000 円 との差は 500 円（執行額の 50.0%）。支出先の一部だけを載せるなどの書き方の違いや、桁の書き間違いでも起こる。"},
		{partial, "担当組織から直接支出したブロックの計 1,500 円。FY2025 執行額 1,000 円 との差は 500 円（執行額の 50.0%）。支出元の記載がない、または担当組織と別のブロックの両方から支出を受けたブロックの計 200 円 は足していない。支出先の一部だけを載せるなどの書き方の違いや、桁の書き間違いでも起こる。"},
		{next, "担当組織から直接支出したブロックの計 1,500 円。FY2025 執行額 1,000 円 との差は 500 円（執行額の 50.0%）。直接支出のブロックを、そこから支出を受けた次のブロックに置き換えると執行額と合う（ほかの府省庁への移替えなど）。"},
		{combined, "担当組織から直接支出したブロックの計 1,500 円。FY2025 執行額 1,000 円 との差は 500 円（執行額の 50.0%）。直接支出のブロックを、そこから支出を受けた次のブロックに置き換え（ほかの府省庁への移替えなど）、支出元の記載がないブロックや、担当組織と別のブロックの両方から支出を受けたブロックも足すと執行額と合う。"},
		{unplaced, "担当組織から直接支出したブロックの計 1,500 円。FY2025 執行額 1,000 円 との差は 500 円（執行額の 50.0%）。支出元の記載がないブロックや、担当組織と別のブロックの両方から支出を受けたブロックも足すと執行額と合う。"},
	} {
		if got := SpendingNote(c.sp); got != c.want {
			t.Errorf("SpendingNote =\n%s\nwant\n%s", got, c.want)
		}
	}
}

func TestPayeeFrom(t *testing.T) {
	for want, p := range map[string]lifecycle.PayeeSummary{
		"支出元: 担当組織":   {FromMinistry: true},
		"支出元: A・B":    {From: []string{"A", "B"}},
		"支出元: 担当組織・A": {FromMinistry: true, From: []string{"A"}},
		"支出元の記載なし":    {},
	} {
		if got := PayeeFrom(p); got != want {
			t.Errorf("PayeeFrom(%+v) = %q, want %q", p, got, want)
		}
	}
}
