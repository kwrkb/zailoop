package rs

import (
	"reflect"
	"strings"
	"testing"
)

func TestLoadFlows(t *testing.T) {
	dir := newTestDir(t, map[string][]csvValues{"5-2": {
		{"担当組織からの支出": "TRUE", "支出先の支出先ブロック": " A ", "資金の流れの補足情報": "移替え"},
		{"担当組織からの支出": "FALSE", "支出元の支出先ブロック": "A", "支出先の支出先ブロック": "B"},
		{"国自らが支出する間接経費": "事務費", "国自らが支出する間接経費の項目": "旅費", "国自らが支出する間接経費の金額": " 1,000 "},
		{"国自らが支出する間接経費": "事務費", "国自らが支出する間接経費の項目": "金額の未記載"},
		{}, // 記載のない事業の空欄 1 行
	}})
	sheet, err := dir.LoadSheet("test")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Flow{{FromMinistry: true, To: "A", Note: "移替え"}, {From: "A", To: "B"}}; !reflect.DeepEqual(sheet.Flows, want) {
		t.Errorf("flows = %+v, want %+v", sheet.Flows, want)
	}
	if want := []IndirectCost{{Name: "事務費", Item: "旅費", Amount: Yen{1000, true}}, {Name: "事務費", Item: "金額の未記載"}}; !reflect.DeepEqual(sheet.IndirectCosts, want) {
		t.Errorf("indirect = %+v, want %+v", sheet.IndirectCosts, want)
	}
}

func TestFlowRejectsUnknownFlag(t *testing.T) {
	dir := newTestDir(t, map[string][]csvValues{"5-2": {{"担当組織からの支出": "1", "支出先の支出先ブロック": "A"}}})
	if _, err := dir.LoadSheet("test"); err == nil || !strings.Contains(err.Error(), "担当組織からの支出") {
		t.Errorf("err = %v, want an error about the flag column", err)
	}
}

// 差し替え前の形式（2024・2025）と新形式（2026）の抜粋を両方読めること。
func TestLoadFlowsFixtures(t *testing.T) {
	for _, d := range []Dir{fixtureDir(), {Path: "../../testdata/2025", Year: 2025}, {Path: "../../testdata/2026", Year: 2026}} {
		sheet, err := d.LoadSheet("884")
		if err != nil {
			t.Fatal(err)
		}
		if len(sheet.Flows) == 0 || !sheet.Flows[0].FromMinistry {
			t.Errorf("%d: flows = %+v", d.Year, sheet.Flows)
		}
	}
}
