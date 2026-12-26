package rs

import (
	"fmt"
	"strings"
)

var flowColumns = []string{
	"支出元の支出先ブロック", "担当組織からの支出", "支出先の支出先ブロック", "資金の流れの補足情報",
	"国自らが支出する間接経費", "国自らが支出する間接経費の項目", "国自らが支出する間接経費の金額",
}

type flowBuilder struct{ sheet *Sheet }

// row は 5-2 の 1 行を読む。1 つの表に、ブロックへの資金の流れの行と、国自らが支出する間接経費の行が混ざる。
// どちらの記載もない事業は空欄 1 行だけを持つ。
func (b *flowBuilder) row(r *csvRow) error {
	amount := r.yen("国自らが支出する間接経費の金額")
	if r.err != nil {
		return r.err
	}
	if to := strings.TrimSpace(r.text("支出先の支出先ブロック")); to != "" {
		f := Flow{From: strings.TrimSpace(r.text("支出元の支出先ブロック")), To: to, Note: r.text("資金の流れの補足情報")}
		switch v := strings.TrimSpace(r.text("担当組織からの支出")); strings.ToUpper(v) {
		case "TRUE":
			f.FromMinistry = true
		case "FALSE", "":
		default:
			return fmt.Errorf("列 %q の値 %q は TRUE でも FALSE でもありません", "担当組織からの支出", v)
		}
		b.sheet.Flows = append(b.sheet.Flows, f)
	}
	name, item := r.text("国自らが支出する間接経費"), r.text("国自らが支出する間接経費の項目")
	if amount.Valid || strings.TrimSpace(name) != "" || strings.TrimSpace(item) != "" {
		b.sheet.IndirectCosts = append(b.sheet.IndirectCosts, IndirectCost{Name: name, Item: item, Amount: amount})
	}
	return nil
}

func (b *flowBuilder) finish() error { return nil }
