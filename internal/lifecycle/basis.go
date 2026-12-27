package lifecycle

import "github.com/kwrkb/zailoop/internal/rs"

// LegalBasis は 1-3 に書かれた根拠法令 1 つと、その条・項・号。
type LegalBasis struct {
	Name       string // 法令名（自由記述のこともある）
	Number     string // 法令番号
	ID         string // 法令ID（「IDなし」や形式の崩れた値もそのまま持つ）
	Provisions []Provision
}

// Provision は根拠法令の条・項・号。書き方（「第1号」「一」など）は揃えない。
type Provision struct{ Article, Paragraph, Item string }

// buildLaws は、法令名・法令番号・法令ID がすべて同じ行を 1 つにまとめ、シートに出てくる順に並べる。
// ダッシュだけの欄は記載なしとして扱う。記載のない根拠法令は補わない。
func buildLaws(s *rs.Sheet) []LegalBasis {
	var out []LegalBasis
	index := map[[3]string]int{}
	for _, l := range s.Laws {
		key := [3]string{Clean(l.Name), Clean(l.Number), Clean(l.ID)}
		p := Provision{Clean(l.Article), Clean(l.Paragraph), Clean(l.Item)}
		if key == ([3]string{}) && p == (Provision{}) {
			continue
		}
		i, seen := index[key]
		if !seen {
			i = len(out)
			index[key] = i
			out = append(out, LegalBasis{Name: key[0], Number: key[1], ID: key[2]})
		}
		if p != (Provision{}) {
			out[i].Provisions = append(out[i].Provisions, p)
		}
	}
	return out
}

// buildPlans は関係する計画・通知等を、シートに出てくる順に並べる。
func buildPlans(s *rs.Sheet) []rs.Plan {
	var out []rs.Plan
	for _, p := range s.Plans {
		if p = (rs.Plan{Name: Clean(p.Name), URL: Clean(p.URL)}); p != (rs.Plan{}) {
			out = append(out, p)
		}
	}
	return out
}
