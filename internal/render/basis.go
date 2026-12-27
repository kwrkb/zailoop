package render

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/kwrkb/zailoop/internal/lifecycle"
)

// LegalBasisNote は根拠法令と計画・通知等に添える注記。CLI と HTML で同じ文言を使う。
const LegalBasisNote = "シートに書かれたものだけで、記載のない根拠は補っていません。法令名・法令番号・法令ID の提供元は e-Gov です。e-Gov 法令検索で開く条文は、シートが作られた時点のものと違うことがあります。"

// maxProvisions は、1 つの法令について CLI で並べる条・項・号の件数の上限。HTML と JSON にはすべて出す。
const maxProvisions = 5

// lawIDPattern は法令ID の形（3 桁の元号・年と、種別・番号の 12 文字）。
var lawIDPattern = regexp.MustCompile(`^[0-9]{3}[0-9A-Z]{12}$`)

// LawURL は e-Gov 法令検索で法令を開く URL。形式どおりの法令ID でなければ空文字列。
// 閲覧者が開くためのリンクで、zailoop はこの URL を取得しない（その法令があるかは確かめない）。
func LawURL(id string) string {
	if !lawIDPattern.MatchString(id) {
		return ""
	}
	return "https://laws.e-gov.go.jp/law/" + id
}

// joinedURL は、URL の途中に別の URL がつながっている値。アーカイブの URL は、元の URL の前が「/」か「=」なので当てはまらない。
var joinedURL = regexp.MustCompile(`[^/=]https?:`)

// SheetURL はシートの URL 欄の値を、http(s) の URL 1 つと読めるときだけそのまま返す。
// 途中に空白がある値、複数の URL を並べた・つなげた値などは空文字列（直したり選んだりしない）。
func SheetURL(s string) string {
	if strings.ContainsAny(s, " \t\r\n　、，；;") || joinedURL.MatchString(s) {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return s
}

// LegalBasisCount は根拠法令と計画・通知等の件数。どちらもなければ空文字列。
func LegalBasisCount(lc *lifecycle.Lifecycle) string {
	var parts []string
	if n := len(lc.Laws); n > 0 {
		parts = append(parts, fmt.Sprintf("根拠法令 %d 件", n))
	}
	if n := len(lc.Plans); n > 0 {
		parts = append(parts, fmt.Sprintf("計画・通知等 %d 件", n))
	}
	return strings.Join(parts, "、")
}

// ProvisionText は条・項・号を、シートの書き方のまま 1 行にする。
func ProvisionText(p lifecycle.Provision) string {
	var parts []string
	for _, f := range []struct{ label, value string }{{"条", p.Article}, {"項", p.Paragraph}, {"号", p.Item}} {
		if f.value != "" {
			parts = append(parts, f.label+": "+f.value)
		}
	}
	return strings.Join(parts, "　")
}

// legalBasis は根拠法令と計画・通知等の節を書く。
func legalBasis(p *printer, lc *lifecycle.Lifecycle) {
	count := LegalBasisCount(lc)
	if count == "" {
		return
	}
	p.h("根拠法令・関係する計画と通知等", fmt.Sprintf("%d年度シートの記載どおり %s", lc.SheetYear, count))
	p.f("  %s", LegalBasisNote)
	indent := func(s string) string { return strings.ReplaceAll(s, "\n", "\n    ") }
	for _, l := range lc.Laws {
		p.f("  - %s", strings.Join(nonEmpty(indent(or(l.Name, "（法令名の記載なし）")), l.Number, or(LawURL(l.ID), l.ID)), "  "))
		for i, pv := range l.Provisions {
			if i == maxProvisions {
				p.f("      ほか %d 件", len(l.Provisions)-i)
				break
			}
			p.f("      %s", ProvisionText(pv))
		}
	}
	for _, pl := range lc.Plans {
		p.f("  - %s", strings.Join(nonEmpty(indent(or(pl.Name, "（計画・通知名の記載なし）")), indent(pl.URL)), "  "))
	}
}
