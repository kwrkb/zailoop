package lifecycle

import (
	"math"

	"github.com/kwrkb/zailoop/internal/rs"
)

// 4-1 の反映額は、シート年度によって減額の符号の書き方が違う（docs/data-survey.md §12）。
// 2024 年度シートは減額を負の値、2025・2026 年度シートは正の値で書いている。
// 読み込み（rs）と表示はシートの原値のまま扱い、年度をまたいで比べる・足すときだけ
// ReflectedChange で「減額を負」に揃える。Signal・Verdict は反映額を使わない。

// reflectedSigns は、シートの原値に掛けると「減額を負」になる係数。全件の分布を確かめた年度だけを載せる。
// 載っていない年度は推測で変換しない（ReflectedChange は無効になる）。
var reflectedSigns = map[int]int64{
	2024: 1,
	2025: -1,
	2026: -1,
}

// ReflectedDecreaseNegative はシート年度 sheetYear の反映額が減額を負の値で書いているか。
// known が false なら書き方を確かめていない年度。
func ReflectedDecreaseNegative(sheetYear int) (negative, known bool) {
	f, ok := reflectedSigns[sheetYear]
	return f > 0, ok
}

// ReflectedRaw は反映額の一般会計と特別会計（勘定ごと）をシートの原値のまま足したもの。
// 符号の向きはシート年度による。どれも空欄なら無効、桁あふれも無効にする。
func ReflectedRaw(r Reflection) rs.Yen {
	return sumReflected(r, 1)
}

// ReflectedChange は反映額の合計を「減額を負」に揃えた値。符号の書き方を確かめていない
// シート年度では無効。絶対値にはしない（逆の符号で書かれた行があれば、そのまま逆に残る）。
func ReflectedChange(sheetYear int, r Reflection) rs.Yen {
	f, ok := reflectedSigns[sheetYear]
	if !ok {
		return rs.Yen{}
	}
	return sumReflected(r, f)
}

func sumReflected(r Reflection, f int64) rs.Yen {
	var sum rs.Yen
	add := func(y rs.Yen) bool {
		if !y.Valid {
			return true
		}
		v := y.Value
		if f < 0 {
			if v == math.MinInt64 {
				return false
			}
			v = -v
		}
		if (v > 0 && sum.Value > math.MaxInt64-v) || (v < 0 && sum.Value < math.MinInt64-v) {
			return false
		}
		sum.Value += v
		sum.Valid = true
		return true
	}
	if !add(r.ReflectedGeneral) {
		return rs.Yen{}
	}
	for _, sp := range r.ReflectedSpecial {
		if !add(sp.Amount) {
			return rs.Yen{}
		}
	}
	return sum
}
