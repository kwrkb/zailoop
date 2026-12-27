package lifecycle

import (
	"reflect"
	"testing"

	"github.com/kwrkb/zailoop/internal/rs"
)

func TestLegalBasis(t *testing.T) {
	a := rs.Law{Name: "甲法", Number: "令和三年法律第一号", ID: "503AC0000000001"}
	with := func(l rs.Law, article, paragraph, item string) rs.Law {
		l.Article, l.Paragraph, l.Item = article, paragraph, item
		return l
	}
	other := a
	other.ID = "IDなし" // 法令ID の記載が違えば、同じ名前でもまとめない
	lc := Build(&rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1"},
		Laws:  []rs.Law{with(a, "第四条", "1", "-"), other, {Name: "－", Article: "―"}, with(a, "第五条", "", "")},
		Plans: []rs.Plan{{Name: "-", URL: "ー"}, {Name: "\u00ad"}, {Name: "─"}, {Name: "計画", URL: "-"}}}, Options{})
	want := []LegalBasis{
		{Name: a.Name, Number: a.Number, ID: a.ID, Provisions: []Provision{{"第四条", "1", ""}, {"第五条", "", ""}}},
		{Name: a.Name, Number: a.Number, ID: "IDなし"},
	}
	if !reflect.DeepEqual(lc.Laws, want) {
		t.Errorf("Laws = %+v", lc.Laws)
	}
	if want := []rs.Plan{{Name: "計画"}}; !reflect.DeepEqual(lc.Plans, want) {
		t.Errorf("Plans = %+v", lc.Plans)
	}
}
