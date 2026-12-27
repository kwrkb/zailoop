package rs

import (
	"reflect"
	"testing"
)

// 根拠法令と計画・通知等は同じ行に並ぶだけなので別々に読み、値は前後の空白だけを除く。
func TestLegalBasis(t *testing.T) {
	sheet, err := fixtureDir2026().LoadSheet("11")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Law{{"デジタル庁設置法", "令和三年法律第三十六号", "503AC0000000036", "第四条", "2", "第19号"}}; !reflect.DeepEqual(sheet.Laws, want) {
		t.Errorf("Laws = %+v", sheet.Laws)
	}
	if len(sheet.Plans) != 1 || sheet.Plans[0].Name != "「政府共通プラットフォーム整備計画」（2011.11.２CIO連絡会議決定）" {
		t.Errorf("Plans = %+v", sheet.Plans)
	}

	sheet, err = newTestDir(t, map[string][]csvValues{"1-3": {
		{"政策": "政策だけの行"},
		{"番号（根拠法令）": "1", "法令名": " 甲法 ", "法令ID": "IDなし"},
		{"計画通知名": "計画\n別の計画", "計画通知等URL": "https://a.example/ https://b.example/"},
	}}).LoadSheet("test")
	if err != nil {
		t.Fatal(err)
	}
	if want := []Law{{Name: "甲法", ID: "IDなし"}}; !reflect.DeepEqual(sheet.Laws, want) {
		t.Errorf("Laws = %+v", sheet.Laws)
	}
	if want := []Plan{{"計画\n別の計画", "https://a.example/ https://b.example/"}}; !reflect.DeepEqual(sheet.Plans, want) {
		t.Errorf("Plans = %+v", sheet.Plans)
	}
}
