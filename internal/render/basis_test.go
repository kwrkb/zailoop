package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/rs"
)

func TestLawURL(t *testing.T) {
	for id, want := range map[string]string{
		"322AC0000000067": "https://laws.e-gov.go.jp/law/322AC0000000067",
		"321CONSTITUTION": "https://laws.e-gov.go.jp/law/321CONSTITUTION",
		"":                "", "IDなし": "", "411AC000000009": "", "平成13年法律第148号": "", "504AC0000000043504AC0000000043": "",
		"414AC0000000094_20240524_506AC0000000037": "",
	} {
		if got := LawURL(id); got != want {
			t.Errorf("LawURL(%q) = %q, want %q", id, got, want)
		}
	}
}

// 例はどれも配布 CSV にある形（ホスト名は短くした）。
func TestSheetURL(t *testing.T) {
	for _, ok := range []string{
		"https://www.example.go.jp/a.pdf", "http://www.example.go.jp",
		"https://warp.ndl.go.jp/info:ndljp/pid/12187388/www.example.go.jp/a.pdf",
		"https://warp.ndl.go.jp/web/20230413040359/https://www.example.lg.jp/a.pdf",
	} {
		if SheetURL(ok) != ok {
			t.Errorf("SheetURL(%q) はリンクにできるはず", ok)
		}
	}
	for _, ng := range []string{
		"", "-", "ttps://www.example.go.jp/", "file:///E:/Users/a.pdf", "javascript:alert(1)", "https://", "https:///a.pdf",
		"https://www.example .go.jp/a.pdf", "https://a.example/、https://b.example/", "https://a.example/\nhttps://b.example/",
		"https://a.example/a.pdfhttps://a.example/a.pdf", "https://a.example/　https://b.example/",
	} {
		if got := SheetURL(ng); got != "" {
			t.Errorf("SheetURL(%q) = %q, want 空", ng, got)
		}
	}
}

func TestTextLegalBasis(t *testing.T) {
	text := func(s *rs.Sheet) string {
		s.FiscalYear, s.Project = 2026, rs.Project{ID: "1", Name: "x"}
		var buf bytes.Buffer
		if err := Text(&buf, lifecycle.Build(s, lifecycle.Options{}), Options{}); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	law := rs.Law{Name: "甲法", Number: "令和三年法律第一号", ID: "503AC0000000001", Article: "第四条", Item: "第19号"}
	out := text(&rs.Sheet{Laws: []rs.Law{law, law, law, law, law, law, law, {Name: "乙法", ID: "IDなし"}},
		Plans: []rs.Plan{{Name: "計画1\n計画2", URL: "https://a.example/"}}})
	for _, want := range []string{"2026年度シートの記載どおり 根拠法令 2 件、計画・通知等 1 件", LegalBasisNote,
		"  - 甲法  令和三年法律第一号  https://laws.e-gov.go.jp/law/503AC0000000001\n      条: 第四条　号: 第19号\n", "      ほか 2 件\n",
		"  - 乙法  IDなし\n", "  - 計画1\n    計画2  https://a.example/\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n%s", want, out)
		}
	}
	if strings.Contains(text(&rs.Sheet{}), "根拠法令") {
		t.Error("記載がなければ節を出さない")
	}
}
