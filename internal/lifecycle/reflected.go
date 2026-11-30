package lifecycle

import (
	"math"
	"slices"

	"github.com/kwrkb/zailoop/internal/rs"
)

// 4-1 の反映額は、シート年度によって減額の符号の書き方が違う（docs/data-survey.md §12）。
// 2024 年度シートは減額を負の値、2025・2026 年度シートは正の値で書いている。
// 読み込み（rs）と表示はシートの原値のまま扱い、年度をまたいで比べる・足すときだけ
// ReflectedChange で「減額を負」に揃える。Signal・Verdict は反映額を使わない。

// decreaseNegative は、シート年度ごとに反映額が減額を負の値で書いているか。全件の分布を確かめた年度だけを載せる。
// 載っていない年度は推測で変換しない（ReflectedChange は無効になる）。
var decreaseNegative = map[int]bool{
	2024: true,
	2025: false,
	2026: false,
}

// ReflectedDecreaseNegative はシート年度 sheetYear の反映額が減額を負の値で書いているか。
// known が false なら書き方を確かめていない年度。
func ReflectedDecreaseNegative(sheetYear int) (negative, known bool) {
	negative, known = decreaseNegative[sheetYear]
	return negative, known
}

// ReflectedSignYears は符号の書き方を確かめたシート年度を、減額を負で書く年度と正で書く年度に分けて昇順で返す。
func ReflectedSignYears() (negative, positive []int) {
	for y, neg := range decreaseNegative {
		if neg {
			negative = append(negative, y)
		} else {
			positive = append(positive, y)
		}
	}
	slices.Sort(negative)
	slices.Sort(positive)
	return negative, positive
}

// ReflectedRaw は反映額の一般会計と特別会計（勘定ごと）をシートの原値のまま足したもの。
// 符号の向きはシート年度による。どれも空欄なら無効、桁あふれも無効にする。
func ReflectedRaw(r Reflection) rs.Yen {
	sum := r.ReflectedGeneral
	for _, sp := range r.ReflectedSpecial {
		v := sp.Amount.Value
		switch {
		case !sp.Amount.Valid:
			continue
		case (v > 0 && sum.Value > math.MaxInt64-v) || (v < 0 && sum.Value < math.MinInt64-v):
			return rs.Yen{}
		}
		sum = rs.Yen{Value: sum.Value + v, Valid: true}
	}
	return sum
}

// ReflectedChange は反映額の合計を「減額を負」に揃えた値。符号の書き方を確かめていない
// シート年度では無効。絶対値にはしない（逆の符号で書かれた行があれば、そのまま逆に残る）。
func ReflectedChange(sheetYear int, r Reflection) rs.Yen {
	neg, known := decreaseNegative[sheetYear]
	raw := ReflectedRaw(r)
	switch {
	case !known || !raw.Valid:
		return rs.Yen{}
	case neg:
		return raw
	case raw.Value == math.MinInt64:
		return rs.Yen{}
	}
	return rs.Yen{Value: -raw.Value, Valid: true}
}
