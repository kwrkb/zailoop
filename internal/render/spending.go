package render

import (
	"fmt"
	"strings"

	"github.com/kwrkb/zailoop/internal/lifecycle"
)

// PayeeFrom は支出先ブロックへの支出元を、シート（5-2）の記載どおりに表す。
func PayeeFrom(p lifecycle.PayeeSummary) string {
	var from []string
	if p.FromMinistry {
		from = append(from, "担当組織")
	}
	from = append(from, p.From...)
	if len(from) == 0 {
		return "支出元の記載なし"
	}
	return "支出元: " + strings.Join(from, "・")
}

// SpendingNote は執行額と支出先の記載の照合の説明。照合しなかった事業は空文字列。CLI と HTML で同じ文言を使う。
func SpendingNote(sp lifecycle.Spending) string {
	if sp.State != lifecycle.StateOK {
		return ""
	}
	s := "担当組織から直接支出したブロックの計 " + Yen(sp.Direct)
	if sp.Indirect.Valid {
		s += fmt.Sprintf(" ＋ 国自らが支出する間接経費 %s ＝ %s", Yen(sp.Indirect), Yen(sp.Total))
	}
	s += fmt.Sprintf("。FY%d 執行額 %s", sp.FiscalYear, Yen(sp.Executed))
	if sp.Matched && sp.Reading == lifecycle.ReadingDirect {
		return s + " と合う（差 1% 以内）。"
	}
	s += fmt.Sprintf(" との差は %s（執行額の %.1f%%）。", YenValue(sp.Diff()), sp.Ratio()*100)
	switch {
	case !sp.Matched:
		if sp.Unplaced.Valid {
			s += fmt.Sprintf("支出元の記載がない、または担当組織と別のブロックの両方から支出を受けたブロックの計 %s は足していない。", Yen(sp.Unplaced))
		}
		s += "支出先の一部だけを載せるなどの書き方の違いや、桁の書き間違いでも起こる。"
	case sp.Reading == lifecycle.ReadingNextTier:
		s += "直接支出のブロックを、そこから支出を受けた次のブロックに置き換えると執行額と合う（ほかの府省庁への移替えなど）。"
	case sp.Reading == lifecycle.ReadingNextTierUnplaced:
		s += "直接支出のブロックを、そこから支出を受けた次のブロックに置き換え（ほかの府省庁への移替えなど）、支出元の記載がないブロックや、担当組織と別のブロックの両方から支出を受けたブロックも足すと執行額と合う。"
	case sp.Reading == lifecycle.ReadingUnplaced:
		s += "支出元の記載がないブロックや、担当組織と別のブロックの両方から支出を受けたブロックも足すと執行額と合う。"
	}
	return s
}
