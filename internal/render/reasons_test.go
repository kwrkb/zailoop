package render

import (
	"bytes"
	"strings"
	"testing"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/rs"
)

func TestTextContractReasons(t *testing.T) {
	y := rs.Yen{Value: 1000, Valid: true}
	c := rs.Contract{Summary: "契約", Amount: y, Method: "随意契約（その他）", Bidders: "1", Reason: "理由\n改善策"}
	s := &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "1", Name: "x"},
		Blocks: []rs.PayeeBlock{{Number: "A", Total: y, Payees: []rs.Payee{{Name: "支出先", Contracts: []rs.Contract{c, c, c, c, c}}}}}}
	text := func() string {
		var buf bytes.Buffer
		if err := Text(&buf, lifecycle.Build(s, lifecycle.Options{}), Options{}); err != nil {
			t.Fatal(err)
		}
		return buf.String()
	}
	out := text()
	for _, want := range []string{"2026年度シートの記載どおり 記載 1 種類・契約 5 件", ContractReasonNote, "  - 理由\n    改善策\n",
		"A  1,000 円  支出先  契約  随意契約（その他）、入札者数 1", "ほか 2 件"} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q\n%s", want, out)
		}
	}
	s.Blocks[0].Payees[0].Contracts = []rs.Contract{{Summary: "契約", Amount: y, Reason: "-"}}
	if strings.Contains(text(), "理由と改善策") {
		t.Error("ダッシュだけの記載では節を出さない")
	}
}
