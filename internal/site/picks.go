package site

import (
	"fmt"
	"sort"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
)

// pickCount は入口に出すカードの枚数。
const pickCount = 3

// Pick は index.html の入口に出す 1 事業のカード。
// 対象は lifecycle が「反映要確認」（縮減・廃止・終了予定なのに翌年度の当初予算が増えた）とした事業だけで、ここでは判定しない。
type Pick struct {
	ID         string
	Name       string
	Reflection string    // 前年シートの反映状況（縮減など）
	Bars       []PickBar // 前年度と当年度の当初予算
	Big        string    // 増え方の一言（「4.2 倍」「+333 億円」）
	Reason     string    // 前年シートに書かれた、当年度の概算要求の主な増減理由（空なら記載なし）
	ReasonYear int       // Reason を書いたシートの事業年度
}

// PickBar は年度ごとの当初予算の棒。Width は 2 本のうち大きい方を 100 とした割合。
type PickBar struct {
	Label string
	Value string
	Width float64
	Up    bool
}

// Entry は入口に渡すもの。Flagged はカードの候補（基準のシート年度の反映要確認）の事業数で、カードに出した分も含む。
type Entry struct {
	Picks     []Pick
	Flagged   int
	Total     int // 全事業数（データベースの見出し用）
	PrevSheet int // 方針を書いたシートの事業年度（= 基準のシート年度 − 1）
}

// entry は入口のカードを選ぶ。基準のシート年度の「反映要確認」の事業を、増えた額の大きい順に pickCount 件。
// 府省庁はカードに出さないが、同じ府省庁が並ばないよう 2 件目以降は飛ばす（足りなければ飛ばした事業で埋める）。
// 古いシートの行は比べる年度が 1 年ずれるので選ばない。
func (b *indexBuilder) entry() Entry {
	var cands []*Row
	for i := range b.rows {
		r := &b.rows[i]
		if r.SheetYear == 0 && lifecycle.Signal(r.Signals).Has(lifecycle.SignalReflectionContradicted) && r.PrevInit != nil && r.NextInit != nil && r.PrevRefl > 0 {
			cands = append(cands, r)
		}
	}
	sort.SliceStable(cands, func(i, j int) bool {
		return *cands[i].NextInit-*cands[i].PrevInit > *cands[j].NextInit-*cands[j].PrevInit
	})
	var chosen, skipped []*Row
	seen := map[int]bool{}
	for _, r := range cands {
		if len(chosen) == pickCount {
			break
		}
		if seen[r.Ministry] {
			skipped = append(skipped, r)
			continue
		}
		seen[r.Ministry] = true
		chosen = append(chosen, r)
	}
	for _, r := range skipped {
		if len(chosen) == pickCount {
			break
		}
		chosen = append(chosen, r)
	}
	e := Entry{Flagged: len(cands), Total: len(b.rows), PrevSheet: b.sheetYear - 1}
	for _, r := range chosen {
		e.Picks = append(e.Picks, b.pick(r))
	}
	return e
}

func (b *indexBuilder) pick(r *Row) Pick {
	prev, next := *r.PrevInit, *r.NextInit
	hi := float64(max(prev, next, 1))
	p := Pick{
		ID: r.ID, Name: r.Name, Reflection: b.reflections.list[r.PrevRefl-1],
		Bars: []PickBar{
			{Label: fmt.Sprintf("FY%d", b.sheetYear-1), Value: render.YenShortValue(prev), Width: pctOf(float64(prev), hi)},
			{Label: fmt.Sprintf("FY%d", b.sheetYear), Value: render.YenShortValue(next), Width: pctOf(float64(next), hi), Up: true},
		},
		Reason: b.reasons[r.ID], ReasonYear: b.sheetYear - 1,
	}
	if prev > 0 && float64(next)/float64(prev) >= 1.5 {
		p.Big = fmt.Sprintf("%.1f 倍", float64(next)/float64(prev))
	} else {
		p.Big = "+" + render.YenShortValue(next-prev)
	}
	return p
}

// pctOf は v/total を 0〜100 の割合にし、小数 1 桁に丸める。
func pctOf(v, total float64) float64 {
	if total <= 0 || v <= 0 {
		return 0
	}
	return min(100, float64(int(v/total*1000+0.5))/10)
}
