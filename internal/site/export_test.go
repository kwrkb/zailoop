package site

import (
	"bytes"
	"encoding/json"
	"flag"
	"html"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
	"github.com/kwrkb/zailoop/internal/rs"
)

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// embeddedRow は埋め込みの 1 行。過去のループ（pl）は配列で書かれ、PastLoop に戻せないので読み飛ばす。
type embeddedRow struct {
	Row
	PL json.RawMessage `json:"pl,omitempty"`
}

type embedded struct {
	Meta Meta          `json:"meta"`
	Rows []embeddedRow `json:"rows"`
}

// embeddedPayload は index.html に埋め込んだ一覧 JSON。
func embeddedPayload(t *testing.T, out string) embedded {
	t.Helper()
	b, _ := os.ReadFile(filepath.Join(out, "index.html"))
	s := string(b)
	const open = `<script id="zailoop-data" type="application/json">`
	i := strings.Index(s, open) + len(open)
	j := strings.Index(s[i:], "</script>")
	var p embedded
	if err := json.Unmarshal([]byte(s[i:i+j]), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

func eqPtr(a, b *int64) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// buildTestdataJSON は testdata を結合して書き出し、静的サイトの出力先と JSON の出力先を返す。
func buildTestdataJSON(t *testing.T, years ...int) (string, string) {
	t.Helper()
	out, root := t.TempDir(), t.TempDir()
	var dirs []rs.Dir
	for _, y := range years {
		dirs = append(dirs, rs.Dir{Path: filepath.Join("..", "..", "testdata", strconv.Itoa(y)), Year: y})
	}
	if _, err := BuildMulti(rs.Multi{Dirs: dirs}, out, Options{
		JSONRoot: root,
		Now:      func() time.Time { return time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC) },
	}); err != nil {
		t.Fatal(err)
	}
	return out, root
}

func TestBuildJSONHeadAndFiles(t *testing.T) {
	out, root := buildTestdataJSON(t, 2024, 2025, 2026)
	dir := filepath.Join(root, jsonDir)
	files := []string{"meta.json", "index.json", "search.json"}
	ps, _ := filepath.Glob(filepath.Join(dir, "p", "*.json"))
	htmls, _ := filepath.Glob(filepath.Join(out, "p", "*.html"))
	if len(ps) != len(htmls) || len(ps) == 0 {
		t.Fatalf("p/*.json = %d, p/*.html = %d", len(ps), len(htmls))
	}
	for _, p := range ps {
		files = append(files, filepath.Join("p", filepath.Base(p)))
	}
	for _, f := range files {
		var h jsonHead
		readJSON(t, filepath.Join(dir, f), &h)
		if h.Attribution != render.Attribution || h.Disclaimer != render.Disclaimer {
			t.Errorf("%s: attribution or disclaimer missing", f)
		}
		if !strings.HasPrefix(h.Schema, "zailoop.v1.") {
			t.Errorf("%s: schema = %q", f, h.Schema)
		}
		if h.Generated != "2026-12-13T12:00:00Z" {
			t.Errorf("%s: generated = %q", f, h.Generated)
		}
	}
	var meta jsonMeta
	readJSON(t, filepath.Join(dir, "meta.json"), &meta)
	if meta.Count != len(ps) || meta.LatestSheetYear != 2026 || len(meta.SheetYears) != 3 || len(meta.Signals) != len(lifecycle.SignalInfo) {
		t.Errorf("meta = %+v", meta)
	}
	if meta.Thresholds.LowExecRate != lifecycle.DefaultThresholds().LowExecRate {
		t.Errorf("thresholds should be filled with defaults: %+v", meta.Thresholds)
	}
	codes := map[string]string{}
	for _, v := range meta.Verdicts {
		codes[v.Code] = v.Label
	}
	if codes["needs_review"] != "反映要確認" || codes["consistent"] != "整合" {
		t.Errorf("verdicts = %+v", meta.Verdicts)
	}
	for _, c := range append(meta.Verdicts, meta.Signals...) {
		if strings.Contains(c.Code, "contradict") {
			t.Errorf("code should not read as a contradiction: %q", c.Code)
		}
	}
}

func TestSplitRelationKeepsRecordingSheetInBothDirections(t *testing.T) {
	destination := &rs.Sheet{FiscalYear: 2026, Project: rs.Project{ID: "19879", Name: "分割先の事業"}}
	source := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "2246", Name: "分割元の事業"},
		Evaluation: rs.Evaluation{Reflection: "終了予定"},
		Related:    []rs.Related{{ID: "19879", Kind: "分割先", Name: destination.Project.Name}},
	}
	unrelated := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "42", Name: destination.Project.Name}}
	root := t.TempDir()
	if _, err := BuildMulti(multiSheetSource{{destination}, {source}, {unrelated}}, t.TempDir(), Options{JSONRoot: root}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ id, other, kind string }{{"2246", "19879", "分割先"}, {"19879", "2246", "分割元"}, {"42", "", ""}} {
		var p jsonProject
		readJSON(t, filepath.Join(root, jsonDir, "p", tc.id+".json"), &p)
		if tc.other == "" {
			if len(p.SplitRelations) != 0 {
				t.Fatal(p.SplitRelations)
			}
			continue
		}
		if len(p.SplitRelations) != 1 {
			t.Fatal(p.SplitRelations)
		}
		r := p.SplitRelations[0]
		if r.ID != tc.other || r.Kind != tc.kind || r.SheetYear != 2024 || r.RecordedID != "2246" {
			t.Fatal(r)
		}
		if p.Loops[0].Verdict.Code != "unknown" || (p.Loops[0].SplitNote != "") != (tc.id == "2246") {
			t.Fatal(p.Loops)
		}
	}
}

// index.json は index.html に埋め込んだ一覧と、同じ事業・同じ値・同じ判定になる。
func TestBuildJSONIndexMatchesEmbedded(t *testing.T) {
	out, root := buildTestdataJSON(t, 2024, 2025, 2026)
	p := embeddedPayload(t, out)
	var idx jsonIndex
	readJSON(t, filepath.Join(root, jsonDir, "index.json"), &idx)
	if len(idx.Rows) != len(p.Rows) {
		t.Fatalf("rows = %d, embedded = %d", len(idx.Rows), len(p.Rows))
	}
	byID := map[string]jsonIndexRow{}
	for _, r := range idx.Rows {
		byID[r.ID] = r
	}
	for _, e := range p.Rows {
		r, ok := byID[e.ID]
		if !ok {
			t.Errorf("index.json missing %s", e.ID)
			continue
		}
		if r.Name != e.Name || r.Ministry != p.Meta.Ministries[e.Ministry] {
			t.Errorf("%s: name/ministry = %q/%q", e.ID, r.Name, r.Ministry)
		}
		for name, pair := range map[string][2]*int64{
			"request": {r.Request, e.Request}, "initial": {r.Initial, e.Initial}, "current": {r.Current, e.Current},
			"executed": {r.Executed, e.Executed}, "carriedOut": {r.CarriedOut, e.CarriedOut},
			"reflected.raw": {r.Reflected.Raw, e.Reflected}, "reflected.change": {r.Reflected.Change, e.ReflChange},
			"nextInitial": {r.NextInitial, e.NextInit}, "nextRequest": {r.NextRequest, e.NextReq},
		} {
			if !eqPtr(pair[0], pair[1]) {
				t.Errorf("%s: %s = %v, embedded %v", e.ID, name, pair[0], pair[1])
			}
		}
		switch {
		case r.PrevLoop == nil:
			if e.Verdict != 0 || e.PrevRefl != 0 {
				t.Errorf("%s: prevLoop is null but embedded verdict = %d", e.ID, e.Verdict)
			}
		case r.PrevLoop.Verdict.Code != verdictOf(lifecycle.LoopVerdict(e.Verdict)).Code || !eqPtr(r.PrevLoop.Initial, e.PrevInit) ||
			(e.PrevRefl != 0 && r.PrevLoop.Reflection != p.Meta.Reflections[e.PrevRefl-1]) || r.PrevLoop.SheetYear != r.SheetYear-1:
			t.Errorf("%s: prevLoop = %+v, embedded verdict %d", e.ID, r.PrevLoop, e.Verdict)
		}
		if got, want := strings.Join(r.Signals, ","), strings.Join(signalCodes(lifecycle.Signal(e.Signals)), ","); got != want {
			t.Errorf("%s: signals = %s, embedded %s", e.ID, got, want)
		}
		if r.Signals == nil || r.InitialByFY == nil {
			t.Errorf("%s: lists should be [] not null", e.ID)
		}
		if r.URL != render.SiteURL+"p/"+e.ID+".html" || r.Path != "data/v1/p/"+e.ID+".json" {
			t.Errorf("%s: url/path = %s / %s", e.ID, r.URL, r.Path)
		}
	}
}

// p/<ID>.json の金額・判定・出典が、同じ build の詳細ページに出ている。
func TestBuildJSONProjectMatchesHTML(t *testing.T) {
	out, root := buildTestdataJSON(t, 2024, 2025, 2026)
	ps, _ := filepath.Glob(filepath.Join(root, jsonDir, "p", "*.json"))
	unconfirmed := 0
	for _, f := range ps {
		var p jsonProject
		readJSON(t, f, &p)
		html, err := os.ReadFile(filepath.Join(out, "p", p.ID+".html"))
		if err != nil {
			t.Fatal(err)
		}
		page := string(html)
		if p.SourceSummary == "" || !strings.Contains(visibleText(page), p.SourceSummary) {
			t.Errorf("%s: source summary %q not on the page", p.ID, p.SourceSummary)
		}
		if p.Project.Name == "" || !strings.Contains(page, p.Project.Name) {
			t.Errorf("%s: name %q not on the page", p.ID, p.Project.Name)
		}
		sp := p.Latest.Spending
		if (sp.State == "ok") != (sp.Total != nil) || (sp.State == "ok") != strings.Contains(page, "執行額との照合（このサイトの計算）") {
			t.Errorf("%s: spending %+v does not match the page", p.ID, sp)
		}
		if sp.Total != nil && !strings.Contains(page, render.YenValue(*sp.Direct)) {
			t.Errorf("%s: direct spending %d not on the page", p.ID, *sp.Direct)
		}
		for _, y := range p.Years {
			for name, v := range map[string]*int64{"initial": y.Initial, "current": y.Current, "executed": y.Executed} {
				if v != nil && !strings.Contains(page, render.YenValue(*v)) {
					t.Errorf("%s FY%d %s %d not on the page", p.ID, y.FY, name, *v)
				}
			}
			if y.FY > y.SourceSheetYear-1 {
				if y.ExecState != stateUnconfirmed || y.Executed != nil {
					t.Errorf("%s FY%d (sheet %d): exec should be unconfirmed: %s %v", p.ID, y.FY, y.SourceSheetYear, y.ExecState, y.Executed)
				}
				unconfirmed++
			}
		}
		for _, lp := range p.Loops {
			if lp.Closed && !strings.Contains(page, lp.Verdict.Label) {
				t.Errorf("%s: loop %d verdict %q not on the page", p.ID, lp.SheetYear, lp.Verdict.Label)
			}
			if !lp.Closed && (lp.NextInitial != nil || lp.Verdict.Code != "unknown") {
				t.Errorf("%s: open loop %d should have no next initial: %+v", p.ID, lp.SheetYear, lp)
			}
		}
		// 反映額: 2024 年度シートは減額を負、2025・2026 年度シートは正で書く。change は減額を負に揃えた値
		if r := p.Latest.Reflection.Reflected; r.Raw != nil {
			neg, known := lifecycle.ReflectedDecreaseNegative(p.Latest.SheetYear)
			switch {
			case !known:
				if r.Change != nil {
					t.Errorf("%s: change should be null for an unverified sheet year", p.ID)
				}
			case neg && !eqPtr(r.Change, r.Raw), !neg && (r.Change == nil || *r.Change != -*r.Raw):
				t.Errorf("%s: reflected = %v / %v (sheet %d)", p.ID, *r.Raw, r.Change, p.Latest.SheetYear)
			}
		}
	}
	if unconfirmed == 0 {
		t.Error("testdata should have years whose execution is not settled")
	}

	var p884 jsonProject
	readJSON(t, filepath.Join(root, jsonDir, "p", "884.json"), &p884)
	if len(p884.Loops) != 3 || p884.Loops[0].ReflectedGeneral == nil || *p884.Loops[0].ReflectedGeneral != -569000 ||
		p884.Loops[1].ReflectedGeneral == nil || *p884.Loops[1].ReflectedGeneral != 7199000 {
		t.Errorf("884 loops = %+v", p884.Loops)
	}
	if pl := p884.PrevLoop; pl == nil || pl.SheetYear != 2025 || pl.Reflection != "縮減" || pl.Verdict.Code != "consistent" || p884.Latest.Reflection.Status == pl.Reflection {
		t.Errorf("884 prevLoop should carry the 2025 sheet's reflection, not the latest one: %+v", pl)
	}
	if p884.URL != render.SiteURL+"p/884.html" || len(p884.Sources) != 3 || p884.Sources[0].SheetYear != 2024 || len(p884.Sources[0].Files) == 0 {
		t.Errorf("884 url/sources = %s %+v", p884.URL, p884.Sources)
	}

	// 1937 は金額欄がすべて 0。0 円は null ではなく 0、親事業 1936 は抜粋にないのでページなし
	var p1937 jsonProject
	readJSON(t, filepath.Join(root, jsonDir, "p", "1937.json"), &p1937)
	if !p1937.Latest.AllZero {
		t.Error("1937 should be all zero")
	}
	zero := false
	for _, y := range p1937.Years {
		if y.Initial != nil && *y.Initial == 0 {
			zero = true
		}
	}
	if !zero {
		t.Errorf("1937 years should carry 0 (not null): %+v", p1937.Years)
	}
	for _, r := range append(p1937.Latest.Related, p1937.PastParents...) {
		if r.ID == "1936" && r.HasPage {
			t.Error("1936 has no page in testdata")
		}
	}

	var search jsonSearch
	readJSON(t, filepath.Join(root, jsonDir, "search.json"), &search)
	for _, r := range search.Rows {
		if r.ID == "1319" && len(r.Names) < 2 {
			t.Errorf("1319 was renamed; search should keep old names: %+v", r.Names)
		}
	}
}

// 古いシートにしかない事業は、そのシートの年度で一覧に載る。欠測は null と状態で表す。
func TestBuildJSONOlderSheetAndMissing(t *testing.T) {
	y := func(v int64) rs.Yen { return rs.Yen{Value: v, Valid: true} }
	only2024 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "42", Name: "旧"}, Budgets: []rs.BudgetYear{{Year: 2023, HasTotal: true, Total: rs.BudgetTotal{Initial: y(1), Current: y(1), Executed: y(1)}}}}
	both24 := &rs.Sheet{FiscalYear: 2024, Project: rs.Project{ID: "7", Name: "両"}}
	both25 := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "7", Name: "両"}, Budgets: []rs.BudgetYear{{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: y(2), Current: y(2), Executed: y(2)}}}}
	out, root := t.TempDir(), t.TempDir()
	if _, err := BuildMulti(multiSheetSource{{only2024}, {both24, both25}}, out, Options{Year: 2025, JSONRoot: root}); err != nil {
		t.Fatal(err)
	}
	var idx jsonIndex
	readJSON(t, filepath.Join(root, jsonDir, "index.json"), &idx)
	for _, r := range idx.Rows {
		switch r.ID {
		case "42":
			if r.SheetYear != 2024 || r.ActualFY != 2023 || r.Executed == nil || *r.Executed != 1 {
				t.Errorf("row 42 = %+v", r)
			}
		case "7":
			if r.SheetYear != 2025 || r.Request != nil || r.NextRequest != nil {
				t.Errorf("row 7 = %+v", r)
			}
		}
	}
	var p jsonProject
	readJSON(t, filepath.Join(root, jsonDir, "p", "7.json"), &p)
	if p.Latest.Request.State != "missing" || p.Latest.Request.Amount != nil {
		t.Errorf("7 request = %+v", p.Latest.Request)
	}
	b, _ := os.ReadFile(filepath.Join(root, jsonDir, "p", "7.json"))
	if !strings.Contains(string(b), `"amount":null`) || strings.Contains(string(b), `"signals":null`) {
		t.Errorf("7.json should spell missing amounts as null and empty lists as []: %s", b)
	}
}

func TestBuildJSONRejectsUnsafeYen(t *testing.T) {
	big := rs.Yen{Value: maxSafeYen + 1, Valid: true}
	sh := &rs.Sheet{FiscalYear: 2025, Project: rs.Project{ID: "9", Name: "大"}, Budgets: []rs.BudgetYear{{Year: 2024, HasTotal: true, Total: rs.BudgetTotal{Initial: big, Current: big, Executed: big}}}}
	_, err := BuildMulti(multiSheetSource{{sh}}, t.TempDir(), Options{JSONRoot: t.TempDir()})
	if err == nil || !strings.Contains(err.Error(), "2^53") {
		t.Fatalf("err = %v", err)
	}
	// JSON を書かないときは止めない
	if _, err := BuildMulti(multiSheetSource{{sh}}, t.TempDir(), Options{}); err != nil {
		t.Fatal(err)
	}
}

func TestBuildWithoutJSON(t *testing.T) {
	out := t.TempDir()
	if _, err := Build(rs.Dir{Path: filepath.Join("..", "..", "testdata", "2024"), Year: 2024}, out, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "data")); !os.IsNotExist(err) {
		t.Errorf("data/ should not be written without Options.JSONRoot: %v", err)
	}
}

// 静的サイトには JSON を置かない（VISION 13）。出力先が静的サイトの中なら止める。
func TestBuildRejectsJSONInsideSite(t *testing.T) {
	out := t.TempDir()
	src := rs.Dir{Path: filepath.Join("..", "..", "testdata", "2024"), Year: 2024}
	for _, root := range []string{out, filepath.Join(out, "x")} {
		if _, err := Build(src, out, Options{JSONRoot: root}); err == nil {
			t.Errorf("JSONRoot %s inside the site should be rejected", root)
		}
	}
	if _, err := Build(src, out, Options{JSONRoot: out + "-json"}); err != nil {
		t.Errorf("a sibling directory should be accepted: %v", err)
	}
	// --out data --json-out . のように、JSONRoot は out の外でも <JSONRoot>/data/v1 が out の中に入る場合も止める
	parent := t.TempDir()
	siteOut := filepath.Join(parent, "data")
	if _, err := Build(src, siteOut, Options{JSONRoot: parent}); err == nil {
		t.Errorf("JSONRoot %s whose data/v1 falls inside the site %s should be rejected", parent, siteOut)
	}
	if _, err := os.Stat(filepath.Join(parent, jsonDir)); err == nil {
		t.Errorf("JSON should not be written when the destination is rejected")
	}
}

var updateFixture = flag.Bool("update-mcp-fixture", false, "mcp/test/fixtures/data/v1 を testdata から書き直す")

// mcp/ のテストが読む JSON は、testdata（2024・2025・2026）を同じ build で書き出したもの。
// 古くなっていたら落ちる。書き直すには go test ./internal/site -run TestMCPFixture -update-mcp-fixture
func TestMCPFixture(t *testing.T) {
	_, root := buildTestdataJSON(t, 2024, 2025, 2026)
	got := filepath.Join(root, jsonDir)
	want := filepath.Join("..", "..", "mcp", "test", "fixtures", jsonDir)
	if *updateFixture {
		if err := os.RemoveAll(want); err != nil {
			t.Fatal(err)
		}
		if err := os.CopyFS(want, os.DirFS(got)); err != nil {
			t.Fatal(err)
		}
		return
	}
	files := map[string]bool{}
	for _, dir := range []string{got, want} {
		err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			rel, _ := filepath.Rel(dir, p)
			files[rel] = true
			return nil
		})
		if err != nil {
			t.Fatalf("%v（書き直すには -update-mcp-fixture）", err)
		}
	}
	for rel := range files {
		a, _ := os.ReadFile(filepath.Join(got, rel))
		b, _ := os.ReadFile(filepath.Join(want, rel))
		if !bytes.Equal(a, b) {
			t.Errorf("mcp/test/fixtures/%s/%s が testdata からの出力と違う。go test ./internal/site -run TestMCPFixture -update-mcp-fixture で書き直す", jsonDir, rel)
		}
	}
}

// 2024 年度だけの結合では ID 11 に一者応札等の理由の記載がある。JSON は同じ文をまとめ、契約はすべて持つ。
func TestBuildJSONContractReasons(t *testing.T) {
	out, root := buildTestdataJSON(t, 2024)
	b, err := os.ReadFile(filepath.Join(root, jsonDir, "p", "11.json"))
	if err != nil {
		t.Fatal(err)
	}
	var p jsonProject
	if err := json.Unmarshal(b, &p); err != nil {
		t.Fatal(err)
	}
	page, err := os.ReadFile(filepath.Join(out, "p", "11.html"))
	if err != nil {
		t.Fatal(err)
	}
	contracts := 0
	for _, r := range p.Latest.ContractReasons {
		contracts += len(r.Contracts)
		if !strings.Contains(string(page), "<p>"+html.EscapeString(r.Text)+"</p>") {
			t.Errorf("理由がページにない: %q", r.Text)
		}
	}
	if len(p.Latest.ContractReasons) != 3 || contracts != 4 {
		t.Errorf("記載 %d 種類・契約 %d 件, want 3, 4", len(p.Latest.ContractReasons), contracts)
	}
}

func TestBuildJSONLegalBasis(t *testing.T) {
	_, root := buildTestdataJSON(t, 2024, 2025, 2026)
	read := func(id string) jsonLatest {
		b, err := os.ReadFile(filepath.Join(root, jsonDir, "p", id+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), `"laws":null`) || strings.Contains(string(b), `"plans":null`) || strings.Contains(string(b), `"provisions":null`) {
			t.Errorf("%s: 記載がないときは null でなく空の配列にする", id)
		}
		var p jsonProject
		if err := json.Unmarshal(b, &p); err != nil {
			t.Fatal(err)
		}
		return p.Latest
	}
	l := read("11")
	if len(l.Laws) != 1 || l.Laws[0].LawID != "503AC0000000036" || l.Laws[0].URL != "https://laws.e-gov.go.jp/law/503AC0000000036" ||
		len(l.Laws[0].Provisions) != 1 || l.Laws[0].Provisions[0] != (jsonProvision{"第四条", "2", "第19号"}) || len(l.Plans) != 1 {
		t.Errorf("11 = %+v %+v", l.Laws, l.Plans)
	}
	if l := read("884"); len(l.Laws) != 0 || len(l.Plans) == 0 {
		t.Errorf("884 = %+v %+v", l.Laws, l.Plans)
	}
}

// 検索用の根拠法令: 一覧の JSON は名前と形式どおりの ID の組を番号で参照し、search.json はシートの値のまま持つ。
func TestBuildLawSearchData(t *testing.T) {
	sheet := func(id string, laws ...rs.Law) []*rs.Sheet {
		return []*rs.Sheet{{FiscalYear: 2026, Project: rs.Project{ID: id, Name: "x"}, Laws: laws}}
	}
	a := rs.Law{Name: "甲法", Number: "令和三年法律第一号", ID: "503AC0000000001", Article: "第一条"}
	a2, renumbered, noID := a, a, a
	a2.Article, renumbered.Number, noID.ID = "第二条", "", "IDなし"
	out, root := t.TempDir(), t.TempDir()
	if _, err := BuildMulti(multiSheetSource{sheet("1", a, a2, renumbered, noID), sheet("2", a), sheet("3")}, out, Options{JSONRoot: root}); err != nil {
		t.Fatal(err)
	}
	index, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	_, raw, _ := strings.Cut(string(index), `<script id="zailoop-data" type="application/json">`)
	raw, _, _ = strings.Cut(raw, "</script>")
	var p Payload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	if want := []LawRef{{"甲法", a.ID}, {"甲法", ""}}; !slices.Equal(p.Meta.Laws, want) || !strings.Contains(raw, `"laws":[["甲法","503AC0000000001"],["甲法",""]]`) {
		t.Errorf("meta.laws = %+v", p.Meta.Laws)
	}
	for i, want := range [][]int{{0, 1}, {0}, nil} {
		if !slices.Equal(p.Rows[i].Laws, want) {
			t.Errorf("rows[%d].lw = %v, want %v", i, p.Rows[i].Laws, want)
		}
	}
	var search jsonSearch
	readJSON(t, filepath.Join(root, jsonDir, "search.json"), &search)
	if want := []jsonSearchLaw{{"甲法", a.ID}, {"甲法", a.ID}, {"甲法", "IDなし"}}; !slices.Equal(search.Rows[0].Laws, want) {
		t.Errorf("search laws = %+v", search.Rows[0].Laws)
	}
	if search.Rows[2].Laws == nil {
		t.Error("記載がないときは null でなく空の配列にする")
	}
	page, _ := os.ReadFile(filepath.Join(out, "p", "1.html"))
	if n := strings.Count(string(page), `href="../index.html#list?law=503AC0000000001"`); n != 2 {
		t.Errorf("一覧へのリンク = %d, want 2（形式どおりの ID だけ）", n)
	}
}
