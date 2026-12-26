package lifecycle

import (
	"math"
	"slices"
	"strings"

	"github.com/kwrkb/zailoop/internal/rs"
)

// SpendingReading は、支出先の欄を執行額と合わせられた読み方。
type SpendingReading int

const (
	ReadingDirect           SpendingReading = iota // 担当組織から直接支出したブロック＋間接経費（基本の読み方）
	ReadingNextTier                                // 直接支出のブロックを、そこから支出を受けた次の段のブロックに置き換える（移替えなど）
	ReadingUnplaced                                // 直接支出と言い切れないブロック（流れの記載がない、直接と経由の両方）も足す
	ReadingNextTierUnplaced                        // 次の段に置き換えたうえで、直接支出と言い切れないブロックも足す
)

// spendingMatch は、支出の計が執行額と「合う」とみなす差の割合。端数の丸めを許す。
const spendingMatch = 0.01

// Spending は FY N の執行額（2-1）と、支出先の記載（5-1・5-2）の照合。
// 支出の計は照合にだけ使い、執行額の代わりにも、執行額が 0・空欄の事業の穴埋めにもしない（VISION 設計判断 14）。
type Spending struct {
	FiscalYear int
	Direct     rs.Yen // 担当組織から直接支出したブロックの合計支出額の計
	Indirect   rs.Yen // 国自らが支出する間接経費の計（記載がなければ無効）
	Total      rs.Yen // Direct ＋ Indirect
	Executed   rs.Yen // 照合した執行額
	// Unplaced は、直接支出と言い切れず Total に入れていないブロック（流れの記載がない、直接と経由の両方）の計。なければ無効。
	Unplaced rs.Yen
	// State が OK のときだけ照合した。執行額か直接支出のブロックがなければ Missing、
	// 執行額が 0 以下か、足すブロックの合計支出額か間接経費の金額に未記載があれば NotComputable（0 円とみなさない）。
	State State
	// Reading は執行額と合った読み方。State が OK で、どの読み方でも合わなければ ReadingDirect のまま Matched が false。
	Reading SpendingReading
	Matched bool
}

// Diff は支出の計 − 執行額。
func (sp Spending) Diff() int64 { return sp.Total.Value - sp.Executed.Value }

// Ratio は |支出の計 − 執行額| ÷ 執行額。State が OK のときだけ意味を持つ。
func (sp Spending) Ratio() float64 {
	return math.Abs(float64(sp.Diff())) / float64(sp.Executed.Value)
}

func (sp Spending) matches(total int64) bool {
	return math.Abs(float64(total-sp.Executed.Value)) <= spendingMatch*float64(sp.Executed.Value)
}

// blockSource は、5-2 に書かれた、あるブロックへの支出元。
type blockSource struct {
	ministry bool
	from     []string // 支出元のブロック（出現順、重複なし）
}

func (b blockSource) direct() bool { return b.ministry && len(b.from) == 0 }

func blockSources(flows []rs.Flow) map[string]blockSource {
	out := map[string]blockSource{}
	for _, f := range flows {
		b := out[f.To]
		b.ministry = b.ministry || f.FromMinistry
		if f.From != "" && !slices.Contains(b.from, f.From) {
			b.from = append(b.from, f.From)
		}
		out[f.To] = b
	}
	return out
}

func buildSpending(s *rs.Sheet, n int) Spending {
	sp := Spending{FiscalYear: n, State: StateMissing}
	b := s.Budget(n)
	if b == nil || !b.HasTotal || !b.Total.Executed.Valid {
		return sp
	}
	sp.Executed = b.Total.Executed
	sources := blockSources(s.Flows)

	// 同じ番号でブロック名だけが違うブロックが並ぶことがあるので、番号ごとに足す。
	totals := map[string]rs.Yen{}
	var order []string
	for _, x := range s.Blocks {
		no := strings.TrimSpace(x.Number)
		t, seen := totals[no]
		if !seen {
			order = append(order, no)
			t.Valid = true
		}
		t.Value += x.Total.Value
		t.Valid = t.Valid && x.Total.Valid
		totals[no] = t
	}

	missing, found := false, false
	for no, src := range sources {
		if !src.direct() {
			continue
		}
		found = true
		t := totals[no]
		missing = missing || !t.Valid
		sp.Direct.Value += t.Value
	}
	if !found {
		return sp
	}
	for _, c := range s.IndirectCosts {
		missing = missing || !c.Amount.Valid // 名称か項目だけがあって金額がない行
		sp.Indirect.Valid = true
		sp.Indirect.Value += c.Amount.Value
	}
	if missing || sp.Executed.Value <= 0 {
		sp.Direct, sp.Indirect = rs.Yen{}, rs.Yen{}
		sp.State = StateNotComputable
		return sp
	}
	sp.Direct.Valid = true
	sp.Total = rs.Yen{Value: sp.Direct.Value + sp.Indirect.Value, Valid: true}
	sp.State = StateOK

	var orphan, both int64
	for _, no := range order {
		src := sources[no]
		switch {
		case !src.ministry && len(src.from) == 0:
			orphan += totals[no].Value
		case src.ministry && len(src.from) > 0:
			both += totals[no].Value
		}
	}
	if orphan+both != 0 {
		sp.Unplaced = rs.Yen{Value: orphan + both, Valid: true}
	}

	if sp.matches(sp.Total.Value) {
		sp.Matched = true
		return sp
	}
	next, replaced := nextTierTotal(sp.Total.Value, order, totals, sources)
	if replaced && sp.matches(next) {
		sp.Matched, sp.Reading = true, ReadingNextTier
		return sp
	}
	for _, add := range []int64{orphan, both, orphan + both} {
		if add != 0 && sp.matches(sp.Total.Value+add) {
			sp.Matched, sp.Reading = true, ReadingUnplaced
			return sp
		}
	}
	for _, add := range []int64{orphan, both, orphan + both} {
		if replaced && add != 0 && sp.matches(next+add) {
			sp.Matched, sp.Reading = true, ReadingNextTierUnplaced
			return sp
		}
	}
	return sp
}

// nextTierTotal は、直接支出のブロックのうち次の段があるものを、次の段の合計に置き換えた計を返す。
// 次の段は、そのブロックだけを支出元とするブロック。ほかの支出元もあるか、額が未記載のブロックが次の段にあれば置き換えない。
// 移替えの額を 0 と書くシートもあるので、合計が 0 のブロックも置き換える。
// 置き換えられるものはすべて置き換え、一部だけの組み合わせは試さない（ブロックが多いと偶然合い、本来の差を隠すため）。
// 1 つも置き換えられなければ ok は false。
func nextTierTotal(total int64, order []string, totals map[string]rs.Yen, sources map[string]blockSource) (_ int64, ok bool) {
	for _, no := range order {
		if !sources[no].direct() {
			continue
		}
		var sum int64
		children, usable := 0, true
		for child, src := range sources {
			if child == no || !slices.Contains(src.from, no) {
				continue
			}
			t, listed := totals[child] // 合計支出額のないブロックは s.Blocks に入らない
			children++
			usable = usable && listed && t.Valid && len(src.from) == 1 && !src.ministry
			sum += t.Value
		}
		if children > 0 && usable {
			total += sum - totals[no].Value
			ok = true
		}
	}
	return total, ok
}
