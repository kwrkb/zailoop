package lifecycle

import (
	"reflect"
	"testing"

	"github.com/kwrkb/zailoop/internal/rs"
)

func TestContractReasons(t *testing.T) {
	c := func(summary, reason string) rs.Contract { return rs.Contract{Summary: summary, Reason: reason} }
	s := &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1"}, Blocks: []rs.PayeeBlock{
		{Number: "A", Payees: []rs.Payee{
			{Name: "甲", Contracts: []rs.Contract{c("契約1", "理由１\n改善策"), c("契約2", "--"), c("契約3", "")}},
			{Name: "乙", Contracts: []rs.Contract{c("契約4", " 予定価格が類推されるおそれがあるため ")}},
		}},
		{Number: "B", Payees: []rs.Payee{{Name: "丙", Contracts: []rs.Contract{c("契約5", "理由１\n改善策"), c("契約6", "－")}}}},
	}}
	type got struct {
		text      string
		contracts []string
	}
	var gots []got
	for _, r := range Build(s, Options{}).ContractReasons {
		g := got{text: r.Text}
		for _, x := range r.Contracts {
			g.contracts = append(g.contracts, x.Block+x.Payee+x.Summary)
		}
		gots = append(gots, g)
	}
	// 同じ文はブロックをまたいで 1 つにまとめる。ダッシュだけの記載は除き、落札率の非公表理由は残す。
	want := []got{{"理由１\n改善策", []string{"A甲契約1", "B丙契約5"}}, {"予定価格が類推されるおそれがあるため", []string{"A乙契約4"}}}
	if !reflect.DeepEqual(gots, want) {
		t.Errorf("ContractReasons = %q, want %q", gots, want)
	}
}

// 記載はシートのとおりに渡すだけで、金額・兆候を変えない。
func TestContractReasonsDoNotAffectSignals(t *testing.T) {
	s, err := (rs.Dir{Path: "../../testdata/2024", Year: 2024}).LoadSheet("11")
	if err != nil {
		t.Fatal(err)
	}
	with := Build(s, Options{})
	if len(with.ContractReasons) == 0 {
		t.Fatal("ID 11 の 2024 年度シートには記載があるはず")
	}
	for i := range s.Blocks {
		for j := range s.Blocks[i].Payees {
			for k := range s.Blocks[i].Payees[j].Contracts {
				s.Blocks[i].Payees[j].Contracts[k].Reason = ""
			}
		}
	}
	without := Build(s, Options{})
	if len(without.ContractReasons) != 0 || with.Spending != without.Spending ||
		!reflect.DeepEqual(Summarize(with, DefaultThresholds()), Summarize(without, DefaultThresholds())) {
		t.Error("理由の記載で集計か兆候が変わった")
	}
}
