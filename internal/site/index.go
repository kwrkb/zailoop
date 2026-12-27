package site

import (
	"bytes"
	"encoding/json"
	"html/template"
	"io"
	"math"
	"slices"
	"sort"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
)

// Row は一覧 JSON の 1 事業分。キーは短く、無効な値は省略する。
type Row struct {
	ID         string     `json:"id"`
	Name       string     `json:"n"`
	Ministry   int        `json:"m"`            // Meta.Ministries の添字
	Category   int        `json:"c"`            // Meta.Categories の添字
	Reflection int        `json:"rf"`           // Meta.Reflections の添字（-1 なし）
	Request    *int64     `json:"rq,omitempty"` // ① 概算要求
	Initial    *int64     `json:"in,omitempty"` // ② 当初
	Supp       *int64     `json:"sp,omitempty"` // ② 補正（0 以外のときだけ）
	Current    *int64     `json:"cu,omitempty"` // ② 現額
	Executed   *int64     `json:"ex,omitempty"` // ③ 執行
	ExecRate   *float64   `json:"er,omitempty"` // ③ 執行率
	ExecState  string     `json:"xs,omitempty"` // ③ 状態（OK 以外）
	CarriedOut *int64     `json:"co,omitempty"` // ④ 翌年度繰越
	Unused     *int64     `json:"un,omitempty"` // ④ 不用相当額
	UnusedDiff *int64     `json:"ud,omitempty"` // ④ 負の差額
	UnusedSt   string     `json:"us,omitempty"` // ④ 状態（OK 以外）
	Reflected  *int64     `json:"ra,omitempty"` // ⑥ 反映額（シートの原値の和。符号の向きはシート年度による）
	ReflChange *int64     `json:"rd,omitempty"` // ⑥ 反映額を「減額を負」に揃えた値（符号の書き方が未確認の年度は省略）
	NextInit   *int64     `json:"ni,omitempty"` // FY N+1 当初
	NextReq    *int64     `json:"nr,omitempty"` // ⑥ FY N+2 要求
	ByYear     []*int64   `json:"yr"`           // Meta.Years と同順の当初予算
	Outcomes   int        `json:"oc,omitempty"` // アウトカム指標数
	Rates      []float64  `json:"or,omitempty"` // 達成率（%）
	Signals    uint16     `json:"sg,omitempty"` // Signal ビット
	PrevRefl   int        `json:"pr,omitempty"` // 前年シートの反映状況（Meta.Reflections の添字 + 1。0 はなし）
	PrevInit   *int64     `json:"pi,omitempty"` // 前年シートの FY S 当初（当年当初との比較基準）
	Verdict    int        `json:"lv,omitempty"` // LoopVerdict（0 不明 1 対象外 2 整合 3 反映要確認）
	PastLoops  []PastLoop `json:"pl,omitempty"` // PrevLoop より前の閉じたループ（#loops で年度の組を切り替えて見る）
	Renamed    bool       `json:"rn,omitempty"` // 事業名が年度間で変わった
	Laws       []int      `json:"lw,omitempty"` // 根拠法令（Meta.Laws の添字）
	SheetYear  int        `json:"sy,omitempty"` // この行の最新シートの事業年度（Meta.SheetYear と違うときだけ）。実績は sy−1 年度
}

// PastLoop は過去の閉じたループ 1 つ。JSON では [シート年度, 反映状況, FY S 当初, FY S+1 当初, 判定, S+1 の反映状況] の配列にする
// （4,800 事業ほどに付くので、キー名を繰り返さない）。反映状況は Meta.Reflections の添字 + 1（0 はなし）、
// 当初は無効なら null、判定は LoopVerdict。判定は lifecycle のものをそのまま入れ、ここでは判定しない。
// S+1 の反映状況は、S+1 のシートのループが閉じていない（S+2 のシートがない）事業でも横断ビューに出せるように持つ。
type PastLoop struct {
	Sheet          int
	Reflection     int
	Initial        *int64
	NextInitial    *int64
	Verdict        int
	NextReflection int
}

func (p PastLoop) MarshalJSON() ([]byte, error) {
	return json.Marshal([]any{p.Sheet, p.Reflection, p.Initial, p.NextInitial, p.Verdict, p.NextReflection})
}

// SignalMeta は Signal の説明と件数。
type SignalMeta struct {
	Bit         uint16 `json:"bit"`
	Code        string `json:"code"`
	Label       string `json:"label"`
	Description string `json:"description"`
	Count       int    `json:"count"`
}

// LawRef は根拠法令の記載 1 種類。JSON では [法令名, 法令ID] の配列にする（1,500 種類ほどあるので、キー名を繰り返さない）。
// 法令ID は形式どおりのものだけを入れ、ほかは空にする。
type LawRef struct{ Name, ID string }

func (l LawRef) MarshalJSON() ([]byte, error) { return json.Marshal([2]string{l.Name, l.ID}) }

func (l *LawRef) UnmarshalJSON(b []byte) error {
	var v [2]string
	err := json.Unmarshal(b, &v)
	l.Name, l.ID = v[0], v[1]
	return err
}

// Meta は一覧 JSON の付帯情報。
type Meta struct {
	SheetYear   int                  `json:"sheetYear"`
	ActualYear  int                  `json:"actualYear"`
	Years       []int                `json:"years"` // Row.ByYear の年度
	Ministries  []string             `json:"ministries"`
	Categories  []string             `json:"categories"`
	Reflections []string             `json:"reflections"`
	Laws        []LawRef             `json:"laws"` // 根拠法令の記載（法令名と法令ID の組）。検索用
	Signals     []SignalMeta         `json:"signals"`
	Thresholds  lifecycle.Thresholds `json:"thresholds"`
	SheetYears  []int                `json:"sheetYears"` // 結合したシートの事業年度
	Count       int                  `json:"count"`
	Attribution string               `json:"attribution"`
	Generated   string               `json:"generated"`
	Terms       []Term               `json:"terms"` // 見出しの用語の説明（terms.html と同じ）
}

// Payload は index.html に埋め込む JSON 全体。
type Payload struct {
	Meta Meta  `json:"meta"`
	Rows []Row `json:"rows"`
}

// indexBuilder は Summary を Row に変換しつつ meta の辞書を育てる。
type indexBuilder struct {
	sheetYear   int // 基準（最新）の事業年度
	sheetYears  map[int]bool
	years       []int
	ministries  dict
	categories  dict
	reflections dict
	laws        []LawRef
	lawIndex    map[LawRef]int
	rows        []Row
	counts      map[lifecycle.Signal]int
	reasons     map[string]string // 反映要確認の事業の、前年シートに書かれた当年度要求の主な増減理由（入口のカード用。JSON には入れない）
}

type dict struct {
	idx  map[string]int
	list []string
}

func (d *dict) get(s string) int {
	if d.idx == nil {
		d.idx = map[string]int{}
	}
	if i, ok := d.idx[s]; ok {
		return i
	}
	d.idx[s] = len(d.list)
	d.list = append(d.list, s)
	return len(d.list) - 1
}

func newIndexBuilder(sheetYear int) *indexBuilder {
	b := &indexBuilder{sheetYear: sheetYear, counts: map[lifecycle.Signal]int{}, sheetYears: map[int]bool{}, lawIndex: map[LawRef]int{}, reasons: map[string]string{}}
	for y := sheetYear - 3; y <= sheetYear; y++ {
		b.years = append(b.years, y)
	}
	return b
}

func (b *indexBuilder) add(sm lifecycle.Summary) {
	r := Row{
		ID: sm.ID, Name: sm.Name,
		Ministry: b.ministries.get(sm.Ministry), Category: b.categories.get(sm.Category), Reflection: -1,
		Request: yenPtr(sm.Request), Initial: yenPtr(sm.Initial), Supp: nonZero(sm.Supplementary), Current: yenPtr(sm.Current), Executed: yenPtr(sm.Executed),
		CarriedOut: yenPtr(sm.CarriedOut), Unused: yenPtr(sm.Unused), Reflected: yenPtr(sm.Reflected), ReflChange: yenPtr(sm.ReflectedChange),
		NextInit: yenPtr(sm.NextInitial), NextReq: yenPtr(sm.NextRequest),
		Outcomes: sm.OutcomeCount, Rates: sm.OutcomeRates, Signals: uint16(sm.Signals),
	}
	if sm.Reflection != "" {
		r.Reflection = b.reflections.get(sm.Reflection)
	}
	if sm.PrevReflection != "" {
		r.PrevRefl = b.reflections.get(sm.PrevReflection) + 1
	}
	r.PrevInit = yenPtr(sm.PrevInitial)
	r.Verdict = int(sm.LoopVerdict)
	for _, lp := range sm.PastLoops {
		pl := PastLoop{Sheet: lp.SheetYear, Initial: yenPtr(lp.Initial), NextInitial: yenPtr(lp.NextInitial), Verdict: int(lp.Verdict)}
		if lp.Reflection != "" {
			pl.Reflection = b.reflections.get(lp.Reflection) + 1
		}
		if lp.NextReflection != "" {
			pl.NextReflection = b.reflections.get(lp.NextReflection) + 1
		}
		r.PastLoops = append(r.PastLoops, pl)
	}
	for _, l := range sm.Laws {
		ref := LawRef{Name: l.Name}
		if render.LawURL(l.ID) != "" {
			ref.ID = l.ID
		}
		if ref == (LawRef{}) {
			continue
		}
		i, ok := b.lawIndex[ref]
		if !ok {
			i = len(b.laws)
			b.lawIndex[ref] = i
			b.laws = append(b.laws, ref)
		}
		if !slices.Contains(r.Laws, i) { // 法令番号だけが違う記載は同じ組になる
			r.Laws = append(r.Laws, i)
		}
	}
	r.Renamed = sm.Renamed
	if sm.SheetYear != 0 && sm.SheetYear != b.sheetYear {
		r.SheetYear = sm.SheetYear
	}
	for _, y := range sm.SheetYears {
		b.sheetYears[y] = true
	}
	if sm.ExecRate.Valid {
		v := math.Round(sm.ExecRate.Value*1000) / 1000
		r.ExecRate = &v
	}
	if sm.ExecState != lifecycle.StateOK {
		r.ExecState = sm.ExecState.String()
	}
	if sm.UnusedState != lifecycle.StateOK {
		r.UnusedSt = sm.UnusedState.String()
		if sm.UnusedState == lifecycle.StateNeedsReview {
			d := sm.UnusedDiff
			r.UnusedDiff = &d
		}
	}
	r.ByYear = make([]*int64, len(b.years))
	for i, y := range sm.Years {
		for j, yy := range b.years {
			if y == yy {
				r.ByYear[j] = yenPtr(sm.InitialByYear[i])
			}
		}
	}
	for _, d := range lifecycle.SignalInfo {
		if sm.Signals.Has(d.Signal) {
			b.counts[d.Signal]++
		}
	}
	if sm.Signals.Has(lifecycle.SignalReflectionContradicted) {
		b.reasons[sm.ID] = sm.PrevChangeReason
	}
	b.rows = append(b.rows, r)
}

func (b *indexBuilder) payload(sheetYear, actualYear int, th lifecycle.Thresholds, generated string) Payload {
	var sigs []SignalMeta
	for _, d := range lifecycle.SignalInfo {
		sigs = append(sigs, SignalMeta{Bit: uint16(d.Signal), Code: d.Code, Label: d.Label, Description: d.Description, Count: b.counts[d.Signal]})
	}
	var sheetYears []int
	for y := range b.sheetYears {
		sheetYears = append(sheetYears, y)
	}
	sort.Ints(sheetYears)
	if sheetYears == nil {
		sheetYears = []int{sheetYear}
	}
	return Payload{
		Meta: Meta{
			SheetYear: sheetYear, ActualYear: actualYear, Years: b.years, SheetYears: sheetYears,
			Ministries: nonNil(b.ministries.list), Categories: nonNil(b.categories.list), Reflections: nonNil(b.reflections.list),
			Laws: append([]LawRef{}, b.laws...), Signals: sigs, Thresholds: th, Count: len(b.rows), Attribution: render.Attribution, Generated: generated,
			Terms: Terms,
		},
		Rows: b.rows,
	}
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// indexData は index.html に渡すデータ。Entry は入口（ハッシュなしで開いたとき）に出す。
type indexData struct {
	JSON  template.JS
	Meta  Meta
	Entry Entry
}

// writeIndex は一覧ページを書く。JSON は encoding/json の既定エスケープ（< > & を \u 化）で
// </script> の混入を防ぎ、template.JS で html/template の再エスケープを避ける。
func writeIndex(w io.Writer, p Payload, e Entry) error {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(true)
	if err := enc.Encode(p); err != nil {
		return err
	}
	return templates.ExecuteTemplate(w, "index.html", indexData{JSON: template.JS(bytes.TrimSpace(buf.Bytes())), Meta: p.Meta, Entry: e})
}

// listGroup は list.html の府省庁ごとのまとまり。
type listGroup struct {
	Ministry string
	Rows     []Row
}

type listData struct {
	Meta   Meta
	Groups []listGroup
}

// writeList は JS なしで全事業へ辿れる一覧を書く。
func writeList(w io.Writer, p Payload) error {
	byM := map[int][]Row{}
	for _, r := range p.Rows {
		byM[r.Ministry] = append(byM[r.Ministry], r)
	}
	var groups []listGroup
	for i, m := range p.Meta.Ministries {
		rows := byM[i]
		sort.SliceStable(rows, func(a, b int) bool { return rows[a].ID < rows[b].ID })
		groups = append(groups, listGroup{Ministry: m, Rows: rows})
	}
	return templates.ExecuteTemplate(w, "list.html", listData{Meta: p.Meta, Groups: groups})
}
