package rs

import (
	"strings"
	"testing"
)

// 旧形式（契約行）と新形式（1 行 1 契約）のどちらでも、理由の記載をその契約に読む。
func TestContractReason(t *testing.T) {
	sheet, err := fixtureDir().LoadSheet("11")
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, b := range sheet.Blocks {
		for _, p := range b.Payees {
			for _, c := range p.Contracts {
				if c.Reason != "" {
					got = append(got, b.Number+" "+c.Bidders+" "+c.Reason)
				}
			}
		}
	}
	if len(got) != 4 || !strings.HasPrefix(got[0], "A 0 現行稼動している機器を交換する場合は著しい支障が生じるおそれがあることから") || !strings.HasPrefix(got[3], "B 1 下見積もり提出業者に入札しなかった理由を確認したところ") {
		t.Errorf("旧形式の理由 = %q", got)
	}

	dir := newTestDir2026(t, map[string][]csvValues{"5-1": {
		{"支出先ブロック番号": "A", "ブロックの合計支出額": "300", "支出先名": "甲", "支出先の合計支出額": "300", "金額": "100", ContractReasonColumn: "理由1\n改善策"},
		{"支出先ブロック番号": "A", "支出先名": "甲", "金額": "200", ContractReasonColumn: "--"},
	}})
	sheet, err = dir.LoadSheet("test")
	if err != nil {
		t.Fatal(err)
	}
	cs := sheet.Blocks[0].Payees[0].Contracts
	if len(cs) != 2 || cs[0].Reason != "理由1\n改善策" || cs[1].Reason != "--" {
		t.Errorf("新形式の契約 = %+v", cs)
	}
}
