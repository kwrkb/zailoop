package site

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kwrkb/zailoop/internal/lifecycle"
)

func i64(v int64) *int64 { return &v }

func TestEntryPicks(t *testing.T) {
	b := newIndexBuilder(2026)
	a, c, d := b.ministries.get("A省"), b.ministries.get("B省"), b.ministries.get("C庁")
	shrink := b.reflections.get("縮減") + 1
	end := b.reflections.get("終了予定") + 1
	contra := uint16(lifecycle.SignalReflectionContradicted)
	row := func(id string, m, refl int, prev, next int64) Row {
		return Row{ID: id, Name: "事業" + id, Ministry: m, Signals: contra, PrevRefl: refl, PrevInit: i64(prev), NextInit: i64(next)}
	}
	b.rows = []Row{
		row("1", a, end, 100e8, 420e8),      // +320 億（1 位）
		row("2", a, shrink, 100e8, 400e8),   // +300 億。A 省が続くので後回し
		row("3", c, shrink, 1000e8, 1200e8), // +200 億（2 位）
		row("4", d, shrink, 10e8, 11e8),     // +1 億（3 位）
		row("5", d, shrink, 10e8, 10.5e8),   // +0.5 億。5 件目なのでカードには出ないが Flagged には数える
		{ID: "6", Name: "古いシート", Ministry: c, Signals: contra, PrevRefl: shrink, PrevInit: i64(1e8), NextInit: i64(9000e8), SheetYear: 2025},
		{ID: "7", Name: "目印なし", Ministry: c, PrevRefl: shrink, PrevInit: i64(1e8), NextInit: i64(9000e8)},
	}
	b.reasons["1"] = "単価増に伴う増額"

	e := b.entry()
	if len(e.Picks) != 3 || e.Flagged != 5 || e.Total != 7 {
		t.Fatalf("entry = %+v", e)
	}
	if got := []string{e.Picks[0].ID, e.Picks[1].ID, e.Picks[2].ID}; got[0] != "1" || got[1] != "3" || got[2] != "4" {
		t.Errorf("order = %v", got)
	}
	p := e.Picks[0]
	if p.Reflection != "終了予定" || p.Big != "4.2 倍" || p.Reason != "単価増に伴う増額" || p.ReasonYear != 2025 ||
		len(p.Bars) != 2 || p.Bars[0].Label != "FY2025" || p.Bars[1].Label != "FY2026" || p.Bars[1].Width != 100 || p.Bars[0].Width != 23.8 || !p.Bars[1].Up {
		t.Errorf("pick 1 = %+v", p)
	}
	if e.Picks[1].Big != "+200 億円" || e.Picks[1].Reason != "" {
		t.Errorf("pick 3 = %+v", e.Picks[1])
	}
}

// 府省庁が足りないときは、飛ばした事業で埋める
func TestEntryFillsFromSameMinistry(t *testing.T) {
	b := newIndexBuilder(2026)
	a := b.ministries.get("A省")
	refl := b.reflections.get("廃止") + 1
	contra := uint16(lifecycle.SignalReflectionContradicted)
	b.rows = []Row{
		{ID: "1", Name: "x", Ministry: a, Signals: contra, PrevRefl: refl, PrevInit: i64(100e8), NextInit: i64(130e8)},
		{ID: "2", Name: "y", Ministry: a, Signals: contra, PrevRefl: refl, PrevInit: i64(100e8), NextInit: i64(110e8)},
	}
	e := b.entry()
	if len(e.Picks) != 2 || e.Picks[0].ID != "1" || e.Picks[1].ID != "2" || e.Flagged != 2 {
		t.Errorf("entry = %+v", e)
	}
}

func TestEntryNoneForSingleYear(t *testing.T) {
	b := newIndexBuilder(2024)
	b.ministries.get("A省")
	b.rows = []Row{{ID: "1", Name: "x"}}
	if e := b.entry(); len(e.Picks) != 0 || e.Flagged != 0 {
		t.Errorf("entry = %+v", e)
	}
}

func TestIndexRendersEntry(t *testing.T) {
	b := newIndexBuilder(2026)
	m := b.ministries.get("A省")
	refl := b.reflections.get("終了予定") + 1
	contra := uint16(lifecycle.SignalReflectionContradicted)
	for _, id := range []string{"1", "2", "3", "4"} {
		b.rows = append(b.rows, Row{ID: id, Name: "事業" + id, Ministry: m, Signals: contra, PrevRefl: refl, PrevInit: i64(100e8), NextInit: i64(420e8)})
	}
	b.reasons["1"] = "単価増に伴う増額"
	var buf bytes.Buffer
	if err := writeIndex(&buf, b.payload(2026, 2025, lifecycle.DefaultThresholds(), "now"), b.entry()); err != nil {
		t.Fatal(err)
	}
	s := buf.String()
	for _, want := range []string{
		`<section id="entry"`, `href="p/1.html"`, "方針は「終了予定」", "2025年度のシートで「縮減・廃止・終了予定」とし、FY2026 の当初予算が増えた事業（増えた額の順）",
		"当初予算が <b>4.2 倍</b>", "2025年度シートに書かれた要求時の増減理由</span>単価増に伴う増額", `<em class="none">記載なし</em>`, `<a href="#loops?v=3">反映要確認の 4 事業をすべて見る →</a>`,
		"不正や無駄の判定ではありません", "データベース <small>全 4 事業を検索・絞り込み</small>",
		`<nav id="nav"><a href="#">トップ</a> <a href="#list">一覧</a>`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("index missing %q", want)
		}
	}
	if entry := s[strings.Index(s, `<section id="entry"`):strings.Index(s, `<section class="db">`)]; strings.Contains(entry, "A省") {
		t.Errorf("entry should not show the ministry")
	}
}

// 反映要確認がなければ入口を出さず、データベースだけにする
func TestIndexWithoutEntry(t *testing.T) {
	b := newIndexBuilder(2024)
	b.ministries.get("A省")
	b.rows = []Row{{ID: "1", Name: "x"}}
	var buf bytes.Buffer
	if err := writeIndex(&buf, b.payload(2024, 2023, lifecycle.DefaultThresholds(), "now"), b.entry()); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), `id="entry"`) || !strings.Contains(buf.String(), "データベース") || strings.Contains(buf.String(), `<a href="#">トップ</a>`) {
		t.Errorf("unexpected index:\n%s", buf.String())
	}
}
