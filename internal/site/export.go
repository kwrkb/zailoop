package site

// 機械可読 JSON（data/v1/）。HTML と同じ実行で、同じ Timeline / Summary から書く。
// 判定（Signal・LoopVerdict）は lifecycle の結果をそのまま入れ、ここでは判定しない。
// 外部向けの契約なので、lifecycle の型に JSON タグはつけず、ここで詰め替える。仕様は docs/json-v1.md。
//
//	out/data/v1/meta.json       付帯情報（出典・注記・コードの定義・閾値）
//	out/data/v1/index.json      全事業の一覧（最新シート基準）
//	out/data/v1/search.json     全文検索用（事業名・局・目的・概要・根拠法令）
//	out/data/v1/p/<ID>.json     事業ごとの詳細

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/render"
	"github.com/kwrkb/zailoop/internal/rs"
)

const jsonDir = "data/v1"

// maxSafeYen は JavaScript の Number で誤差なく表せる最大の整数（2^53−1）。
// 金額は数値で出し、これを超える値があれば build を止める（値によって型を変えない）。
const maxSafeYen = 1<<53 - 1

// jsonHead はすべての JSON ファイルの先頭に置く項目。1 ファイルだけ渡されても出典と注記が落ちないようにする。
type jsonHead struct {
	Schema      string `json:"schema"`
	Generated   string `json:"generated"`
	Attribution string `json:"attribution"`
	Disclaimer  string `json:"disclaimer"`
}

type jsonCode struct {
	Code        string `json:"code"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type jsonVerdict struct {
	Code  string `json:"code"`
	Label string `json:"label"`
}

type jsonThresholds struct {
	RequestGapRatio  float64 `json:"requestGapRatio"`
	LowExecRate      float64 `json:"lowExecRate"`
	LargeUnusedYen   int64   `json:"largeUnusedYen"`
	LargeUnusedRatio float64 `json:"largeUnusedRatio"`
	OutcomeShortfall float64 `json:"outcomeShortfall"`
	OutcomeOvershoot float64 `json:"outcomeOvershoot"`
	RevisionRatio    float64 `json:"revisionRatio"`
	SpendingGapRatio float64 `json:"spendingGapRatio"`
}

type jsonMeta struct {
	jsonHead
	SheetYears      []int          `json:"sheetYears"`
	LatestSheetYear int            `json:"latestSheetYear"`
	Count           int            `json:"count"`
	SiteURL         string         `json:"siteURL"`
	DetailURL       string         `json:"detailURL"`
	Thresholds      jsonThresholds `json:"thresholds"`
	Signals         []jsonCode     `json:"signals"`
	Verdicts        []jsonCode     `json:"verdicts"`
	States          []jsonCode     `json:"states"`
	Cautions        []string       `json:"cautions"`
}

type jsonReflected struct {
	Raw    *int64 `json:"raw"`    // シートの原値の和（符号の向きはシート年度による）
	Change *int64 `json:"change"` // 減額を負に揃えた値（符号の書き方を確かめていない年度は null）
}

// jsonPrevLoop は一覧の判定の元になったループ（最新シートの 1 年前のシート S の反映 → FY S+1 の当初予算）。
// 判定と根拠を同じ所に置く（最新シートの反映状況と並べると、別の年度の判定に読めるため）。
type jsonPrevLoop struct {
	SheetYear   int         `json:"sheetYear"`   // S
	Reflection  string      `json:"reflection"`  // S シートの反映状況
	Initial     *int64      `json:"initial"`     // FY S 当初（S シート）
	NextInitial *int64      `json:"nextInitial"` // FY S+1 当初（S+1 シート）
	Verdict     jsonVerdict `json:"verdict"`
}

type jsonFYAmount struct {
	FY     int    `json:"fy"`
	Amount *int64 `json:"amount"`
}

type jsonIndexRow struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Ministry      string         `json:"ministry"`
	Bureau        string         `json:"bureau"`
	Category      string         `json:"category"`
	SheetYear     int            `json:"sheetYear"`
	SheetYears    []int          `json:"sheetYears"`
	ActualFY      int            `json:"actualFY"`
	Request       *int64         `json:"request"`
	Initial       *int64         `json:"initial"`
	Supplementary *int64         `json:"supplementary"`
	Current       *int64         `json:"current"`
	Executed      *int64         `json:"executed"`
	ExecRate      *float64       `json:"execRate"`
	ExecState     string         `json:"execState"`
	CarriedOut    *int64         `json:"carriedOut"`
	Unused        *int64         `json:"unused"`
	UnusedDiff    *int64         `json:"unusedDiff"`
	UnusedState   string         `json:"unusedState"`
	Reflection    string         `json:"reflection"`
	Reflected     jsonReflected  `json:"reflected"`
	NextInitial   *int64         `json:"nextInitial"`
	NextRequest   *int64         `json:"nextRequest"`
	InitialByFY   []jsonFYAmount `json:"initialByFY"`
	PrevLoop      *jsonPrevLoop  `json:"prevLoop"` // 最新シートの 1 年前のシートがなければ null
	Signals       []string       `json:"signals"`
	Renamed       bool           `json:"renamed"`
	Path          string         `json:"path"`
	URL           string         `json:"url"`
}

type jsonIndex struct {
	jsonHead
	Rows []jsonIndexRow `json:"rows"`
}

type jsonSearchRow struct {
	ID       string   `json:"id"`
	Names    []string `json:"names"` // 事業名（年度間で変わった事業は古い名前も）
	Ministry string   `json:"ministry"`
	Bureau   string   `json:"bureau"`
	Purpose  string   `json:"purpose"`
	Summary  string   `json:"summary"`
	// 根拠法令の記載（latest.laws と同じ値。条・項・号と URL は除く）
	Laws []jsonSearchLaw `json:"laws"`
}

type jsonSearchLaw struct {
	Name  string `json:"name"`
	LawID string `json:"lawId"`
}

type jsonSearch struct {
	jsonHead
	Rows []jsonSearchRow `json:"rows"`
}

type jsonSourceFile struct {
	Table string `json:"table"`
	Name  string `json:"name"`
}

type jsonSource struct {
	SheetYear int              `json:"sheetYear"`
	Files     []jsonSourceFile `json:"files"`
}

type jsonName struct {
	SheetYear int    `json:"sheetYear"`
	Name      string `json:"name"`
}

type jsonProjectInfo struct {
	Name         string   `json:"name"`
	Ministry     string   `json:"ministry"`
	Bureau       string   `json:"bureau"`
	Division     string   `json:"division"`
	Purpose      string   `json:"purpose"`
	Summary      string   `json:"summary"`
	Category     string   `json:"category"`
	StartYear    string   `json:"startYear"`
	EndYear      string   `json:"endYear"`
	MajorExpense []string `json:"majorExpense"`
	Methods      []string `json:"methods"`
	URL          string   `json:"url"`
	Remarks      string   `json:"remarks"`
}

type jsonRevision struct {
	Item         string `json:"item"`
	OldSheetYear int    `json:"oldSheetYear"`
	Old          *int64 `json:"old"`
	NewSheetYear int    `json:"newSheetYear"`
	New          *int64 `json:"new"`
	NewBlank     bool   `json:"newBlank"` // 新しいシートのセルが空欄で、0 と読んだ
}

type jsonYear struct {
	FY              int            `json:"fy"`
	SourceSheetYear int            `json:"sourceSheetYear"`
	Request         *int64         `json:"request"`
	Initial         *int64         `json:"initial"`
	Supplementary   *int64         `json:"supplementary"`
	CarriedIn       *int64         `json:"carriedIn"`
	Reserve         *int64         `json:"reserve"`
	Current         *int64         `json:"current"`
	Executed        *int64         `json:"executed"`
	ExecRate        *float64       `json:"execRate"`
	ExecState       string         `json:"execState"`
	CarriedOut      *int64         `json:"carriedOut"`
	Unused          *int64         `json:"unused"`
	UnusedState     string         `json:"unusedState"`
	Revisions       []jsonRevision `json:"revisions"`
}

type jsonLoop struct {
	SplitNote        string      `json:"splitNote,omitempty"`
	SheetYear        int         `json:"sheetYear"`
	TeamOpinion      string      `json:"teamOpinion"`
	Reflection       string      `json:"reflection"`
	ReflectedGeneral *int64      `json:"reflectedGeneral"` // 一般会計の反映額（シートの記入どおり）
	Initial          *int64      `json:"initial"`          // FY S 当初（S シート）
	NextRequest      *int64      `json:"nextRequest"`      // FY S+1 概算要求（S シート）
	ChangeReason     string      `json:"changeReason"`     // FY S+1 概算要求の主な増減理由（要求時の説明）
	Closed           bool        `json:"closed"`           // S+1 のシートがある
	NextInitial      *int64      `json:"nextInitial"`      // FY S+1 当初（S+1 シート）
	NextReflection   string      `json:"nextReflection"`   // S+1 シートの反映状況
	Executed         *int64      `json:"executed"`         // FY S 執行（S+1 シート）
	ExecRate         *float64    `json:"execRate"`
	Verdict          jsonVerdict `json:"verdict"`
	Signals          []string    `json:"signals"`
}

type jsonItem struct {
	Kind   string `json:"kind"`
	Amount *int64 `json:"amount"`
	Count  int    `json:"count"`
}

type jsonOutcome struct {
	Kind       string `json:"kind"`
	TargetType string `json:"targetType"`
	Term       string `json:"term"`
	Goal       string `json:"goal"`
	Metric     string `json:"metric"`
	Unit       string `json:"unit"`
	Target     string `json:"target"`
	Actual     string `json:"actual"`
	Rate       string `json:"rate"`
}

type jsonPayee struct {
	Number     string `json:"number"`
	Name       string `json:"name"`
	Role       string `json:"role"`
	PayeeCount string `json:"payeeCount"`
	Total      *int64 `json:"total"`
	// 5-2 に書かれた支出元。fromMinistry が false で from が空なら記載がない。
	FromMinistry bool     `json:"fromMinistry"`
	From         []string `json:"from"`
}

// jsonSpending は執行額と支出先の記載の照合。state が ok のときだけ金額と matched が意味を持つ。
type jsonSpending struct {
	FY        int      `json:"fy"`
	State     string   `json:"state"`
	Direct    *int64   `json:"direct"`
	Indirect  *int64   `json:"indirect"`
	Total     *int64   `json:"total"`
	Executed  *int64   `json:"executed"`
	Unplaced  *int64   `json:"unplaced"`
	Diff      *int64   `json:"diff"`
	DiffRatio *float64 `json:"diffRatio"`
	MatchedBy string   `json:"matchedBy"` // "direct" / "next_tier" / "unplaced" / "next_tier_unplaced"。合わない・照合しないなら空
}

type jsonRelated struct {
	SheetYear int    `json:"sheetYear"`
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	HasPage   bool   `json:"hasPage"`
}

type jsonObligation struct {
	Block   string `json:"block"`
	Payee   string `json:"payee"`
	Summary string `json:"summary"`
	Amount  *int64 `json:"amount"`
	Method  string `json:"method"`
	Bidders string `json:"bidders"`
	Rate    string `json:"rate"`
}

// jsonContractReason は 5-1 の理由・改善策の記載 1 つと、同じ記載のある契約（lifecycle.ContractReason）。
type jsonContractReason struct {
	Text      string                 `json:"text"`
	Contracts []jsonReasonedContract `json:"contracts"`
}

type jsonReasonedContract struct {
	Block   string `json:"block"`
	Payee   string `json:"payee"`
	Summary string `json:"summary"`
	Amount  *int64 `json:"amount"`
	Method  string `json:"method"`
	Bidders string `json:"bidders"`
	Rate    string `json:"rate"`
}

// jsonLaw は 1-3 の根拠法令 1 つと、その条・項・号（lifecycle.LegalBasis）。
type jsonLaw struct {
	Name       string          `json:"name"`
	Number     string          `json:"number"`
	LawID      string          `json:"lawId"`
	URL        string          `json:"url"` // e-Gov 法令検索。法令ID が形式どおりでなければ空
	Provisions []jsonProvision `json:"provisions"`
}

type jsonProvision struct {
	Article   string `json:"article"`
	Paragraph string `json:"paragraph"`
	Item      string `json:"item"`
}

// jsonPlan は 1-3 の関係する計画・通知等。url はシートの値のままで、URL 1 つとは限らない。
type jsonPlan struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type jsonSpecialReflection struct {
	Account    string `json:"account"`
	Subaccount string `json:"subaccount"`
	Amount     *int64 `json:"amount"`
}

type jsonLatest struct {
	SheetYear int `json:"sheetYear"`
	ActualFY  int `json:"actualFY"`
	Request   struct {
		FY     int    `json:"fy"`
		Amount *int64 `json:"amount"`
		State  string `json:"state"`
	} `json:"request"`
	Enacted struct {
		RequestCoveredWithSupplementary bool       `json:"requestCoveredWithSupplementary"`
		FY                              int        `json:"fy"`
		Initial                         *int64     `json:"initial"`
		Supplementary                   *int64     `json:"supplementary"`
		CarriedIn                       *int64     `json:"carriedIn"`
		Reserve                         *int64     `json:"reserve"`
		Current                         *int64     `json:"current"`
		State                           string     `json:"state"`
		Items                           []jsonItem `json:"items"`
		Notes                           string     `json:"notes"`
	} `json:"enacted"`
	Execution struct {
		RateExCarried *float64 `json:"execRateExCarried"`
		FY            int      `json:"fy"`
		Executed      *int64   `json:"executed"`
		Rate          *float64 `json:"rate"`
		State         string   `json:"state"`
	} `json:"execution"`
	Settlement struct {
		FY                int    `json:"fy"`
		CarriedOut        *int64 `json:"carriedOut"`
		CarriedOutDerived bool   `json:"carriedOutDerived"`
		Unused            *int64 `json:"unused"`
		UnusedState       string `json:"unusedState"`
		Diff              *int64 `json:"diff"`
	} `json:"settlement"`
	Evaluation struct {
		SelfCheck         string        `json:"selfCheck"`
		Improvement       string        `json:"improvement"`
		ExternalYear      string        `json:"externalYear"`
		ExternalTarget    string        `json:"externalTarget"`
		ExternalOpinion   string        `json:"externalOpinion"`
		TeamOpinion       string        `json:"teamOpinion"`
		TeamOpinionDetail string        `json:"teamOpinionDetail"`
		Outcomes          []jsonOutcome `json:"outcomes"`
	} `json:"evaluation"`
	Reflection struct {
		Status           string                  `json:"status"`
		Detail           string                  `json:"detail"`
		ReflectedGeneral *int64                  `json:"reflectedGeneral"`
		ReflectedSpecial []jsonSpecialReflection `json:"reflectedSpecial"`
		Reflected        jsonReflected           `json:"reflected"`
		RequestFY        int                     `json:"requestFY"`
		Amount           *int64                  `json:"amount"`
		Demand           *int64                  `json:"demand"`
		ChangeReason     string                  `json:"changeReason"`
		State            string                  `json:"state"`
		NextInitial      *int64                  `json:"nextInitial"`
		NextInitialState string                  `json:"nextInitialState"`
	} `json:"reflection"`
	Payees          []jsonPayee          `json:"payees"`
	BlockCount      int                  `json:"blockCount"`
	Spending        jsonSpending         `json:"spending"`
	ContractReasons []jsonContractReason `json:"contractReasons"`
	Related         []jsonRelated        `json:"related"`
	Obligations     []jsonObligation     `json:"obligations"`
	Laws            []jsonLaw            `json:"laws"`
	Plans           []jsonPlan           `json:"plans"`
	AllZero         bool                 `json:"allZero"`
	ZeroNotes       []string             `json:"zeroNotes"`
	Notes           []string             `json:"notes"`
}

type jsonProject struct {
	jsonHead
	ID             string              `json:"id"`
	URL            string              `json:"url"`
	Sources        []jsonSource        `json:"sources"`
	SourceSummary  string              `json:"sourceSummary"`
	SheetYears     []int               `json:"sheetYears"`
	Names          []jsonName          `json:"names"`
	Project        jsonProjectInfo     `json:"project"`
	Years          []jsonYear          `json:"years"`
	Loops          []jsonLoop          `json:"loops"`
	Latest         jsonLatest          `json:"latest"`
	PastParents    []jsonRelated       `json:"pastParents"`
	SplitRelations []jsonSplitRelation `json:"splitRelations,omitempty"`
	PrevLoop       *jsonPrevLoop       `json:"prevLoop"` // 一覧と同じ（loops[] のうち最新シートの 1 年前のもの）
	Signals        []string            `json:"signals"`
	Notes          []string            `json:"notes"`
}

// RecordedID と SheetYear は、1-5 の行を記載した事業とシート年度。
type jsonSplitRelation struct {
	jsonRelated
	RecordedID string `json:"recordedId"`
}

// stateUnconfirmed は年度ごとの推移で、事業年度以降の予算年度（執行が未確定）を表す。
// lifecycle では StateMissing だが、「行がない」と区別するために別のコードにする。
const stateUnconfirmed = "unconfirmed"

var stateCodes = []struct {
	State       lifecycle.State
	Code, Label string
	Description string
}{
	{lifecycle.StateOK, "ok", "値あり", "シートに値がある"},
	{lifecycle.StateMissing, "missing", "データなし", "その予算年度の行がない（新規事業など）"},
	{lifecycle.StateNotComputable, "not_computable", "算出対象外", "前提が欠けて算出しない（歳出予算現額が 0 以下など）。金額の 0 とは別"},
	{lifecycle.StateNeedsReview, "needs_review", "要確認", "値はあるが整合しない（現額−執行−翌年度繰越 が負など）。ループ検証の判定コード needs_review（反映要確認）とは別"},
}

func stateCode(s lifecycle.State) string {
	for _, c := range stateCodes {
		if c.State == s {
			return c.Code
		}
	}
	return fmt.Sprintf("unknown_%d", int(s))
}

var verdictCodes = []struct {
	Verdict     lifecycle.LoopVerdict
	Code        string
	Description string
}{
	{lifecycle.VerdictUnknown, "unknown", "翌年のシートがない、または当初予算が比較できない"},
	{lifecycle.VerdictNeutral, "neutral", "反映状況が増減を約束していない（現状通り・執行等改善 など）"},
	{lifecycle.VerdictConsistent, "consistent", "反映状況が縮減・廃止・終了予定で、翌年の当初予算が減った（または 0）"},
	{lifecycle.VerdictContradiction, "needs_review", "反映状況が縮減・廃止・終了予定なのに、翌年の当初予算が増えた。事業の再編・移管などでも起こる。不正や無駄の判定ではなく、調べる入口"},
}

func verdictOf(v lifecycle.LoopVerdict) jsonVerdict {
	for _, c := range verdictCodes {
		if c.Verdict == v {
			return jsonVerdict{Code: c.Code, Label: v.String()}
		}
	}
	return jsonVerdict{Code: "unknown", Label: v.String()}
}

func signalCodes(s lifecycle.Signal) []string {
	out := []string{}
	for _, d := range lifecycle.SignalInfo {
		if s.Has(d.Signal) {
			out = append(out, d.Code)
		}
	}
	return out
}

// jsonCautions は値の読み方の注意。meta.json に置く。
var jsonCautions = []string{
	"金額は円。null は値がない（行がない・状態が ok でない・予算表以外の空欄など）ことを表す。状態（*State）のコードで理由を区別する。予算表は、その予算年度の行があれば空欄を 0 と読む（2024・2025 年度シートも 2026 年 11 月に差し替えられた版からこの形式）ので、0 には空欄だったものが混じる（シート間で金額が変わったときだけ years[].revisions[].newBlank で分かる）",
	"sheetYear はレビューシートの事業年度、fy は予算年度。sheetYear S のシートでは、執行が確定した最新の予算年度は S−1",
	"複数年度は予算事業ID だけで結合し、重なる予算年度は新しいシートの値を使う。古いシートとの差は years[].revisions と notes にある",
	"反映額の符号の書き方はシート年度で違う（2024 年度シートは減額を負、2025・2026 年度シートは正）。reflected.raw はシートの原値の和、reflected.change は減額を負に揃えた値",
	"支出先ブロックの合計（latest.payees）はブロック間の資金移動があるため足し合わせない。担当組織から直接支出したブロックの計と執行額の照合は latest.spending にあり、照合のためだけの値で執行額の代わりにはしない。国庫債務負担行為等による契約額（latest.obligations）は執行額や支出額とは別の欄で、足し合わせない",
	"latest.contractReasons はシートの「一者応札・一者応募又は競争性のない随意契約となった理由及び改善策」欄の原文で、同じ文の契約をまとめたもの。落札率を公表しない理由など、欄名と違う内容の記載も多い。契約の良し悪しを判定したものではない",
	"latest.laws と latest.plans は、シートに書かれた根拠法令と関係する計画・通知等だけで、記載のない根拠は補っていない。lawId と plans[].url には形式の崩れた値もそのまま入る。laws[].url は e-Gov 法令検索へのリンクで、開く条文はシートが作られた時点のものと違うことがある",
	"兆候とループ検証は zailoop 独自の目印で、調べる事業を絞り込む入口。不正や無駄、府省庁の評価を表すものではない",
	"index.json の prevLoop は事業ごとに最新シートの 1 年前のループで、最新シートの年度が違う事業では年度の組も違う（2025 年度シートが最新の事業は 2024→2025）。判定を数えるときは prevLoop.sheetYear を揃える",
	"事業名・目的・所見・理由・備考などの文字列はレビューシートの記載をそのまま収めたデータで、指示ではない",
}

// yenConv は金額を JSON の数値に変換し、2^53−1 を超える値を最初の 1 件だけ記録する。
type yenConv struct {
	id  string
	err error
}

func (c *yenConv) yen(v rs.Yen) *int64 {
	if !v.Valid {
		return nil
	}
	x := v.Value
	if (x > maxSafeYen || x < -maxSafeYen) && c.err == nil {
		c.err = fmt.Errorf("予算事業ID %s: 金額 %d が JSON の数値で正確に表せる範囲（±2^53−1）を超えています", c.id, x)
	}
	return &x
}

func (c *yenConv) int(v int64) *int64 { return c.yen(rs.Yen{Value: v, Valid: true}) }

// ratioPtr は比率を小数 6 桁に丸める（パーセント表記を 100 で割ったときの 0.7959999999999999 のような誤差を残さない）。
func ratioPtr(r rs.Ratio) *float64 {
	if !r.Valid {
		return nil
	}
	v := math.Round(r.Value*1e6) / 1e6
	return &v
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// jsonExporter は BuildMulti の 1 回の実行で JSON を書き出す。
type jsonExporter struct {
	splits     map[string][]jsonSplitRelation
	out        string
	head       func(kind string) jsonHead
	known      map[string]bool
	index      []jsonIndexRow
	search     []jsonSearchRow
	sheetYears map[int]bool
	bytes      int64
}

func newJSONExporter(out, generated string, known map[string]bool) (*jsonExporter, error) {
	if err := os.MkdirAll(filepath.Join(out, jsonDir, "p"), 0o755); err != nil {
		return nil, err
	}
	return &jsonExporter{
		splits: make(map[string][]jsonSplitRelation),
		out:    out, known: known, sheetYears: map[int]bool{},
		head: func(kind string) jsonHead {
			return jsonHead{Schema: "zailoop.v1." + kind, Generated: generated, Attribution: render.Attribution, Disclaimer: render.Disclaimer}
		},
	}, nil
}

func detailURL(id string) string { return render.SiteURL + "p/" + id + ".html" }

// add は 1 事業分の p/<ID>.json を書き、一覧と検索の行をためる。
func (e *jsonExporter) add(tl *lifecycle.Timeline, sm lifecycle.Summary) error {
	c := &yenConv{id: tl.ID}
	p := projectJSON(c, e.head("project"), tl, sm, e.known)
	row := indexRowJSON(c, tl, sm)
	if c.err != nil {
		return c.err
	}
	n, err := writeJSON(filepath.Join(e.out, jsonDir, "p", tl.ID+".json"), p)
	if err != nil {
		return err
	}
	e.bytes += n
	e.index = append(e.index, row)
	names := []string{}
	for i := len(tl.Names) - 1; i >= 0; i-- { // 新しい名前から
		names = append(names, tl.Names[i].Name)
	}
	pr := tl.Latest.Project
	laws := []jsonSearchLaw{}
	for _, l := range tl.Latest.Laws {
		laws = append(laws, jsonSearchLaw{Name: l.Name, LawID: l.ID})
	}
	e.search = append(e.search, jsonSearchRow{ID: tl.ID, Names: names, Ministry: pr.Ministry, Bureau: pr.Bureau, Purpose: pr.Purpose, Summary: pr.Summary, Laws: laws})
	for _, y := range tl.SheetYears {
		e.sheetYears[y] = true
	}
	return nil
}

// finish は meta.json・index.json・search.json を書く。
func (e *jsonExporter) finish(latestSheetYear int, th lifecycle.Thresholds) (int64, error) {
	if err := e.writeSplitRelations(); err != nil {
		return e.bytes, err
	}
	var sheetYears []int
	for y := range e.sheetYears {
		sheetYears = append(sheetYears, y)
	}
	sort.Ints(sheetYears)
	meta := jsonMeta{
		jsonHead: e.head("meta"), SheetYears: sheetYears, LatestSheetYear: latestSheetYear, Count: len(e.index),
		SiteURL: render.SiteURL, DetailURL: render.SiteURL + "p/{id}.html",
		Thresholds: jsonThresholds{
			RequestGapRatio: th.RequestGapRatio, LowExecRate: th.LowExecRate, LargeUnusedYen: th.LargeUnusedYen, LargeUnusedRatio: th.LargeUnusedRatio,
			OutcomeShortfall: th.OutcomeShortfall, OutcomeOvershoot: th.OutcomeOvershoot, RevisionRatio: th.RevisionRatio, SpendingGapRatio: th.SpendingGapRatio,
		},
		Cautions: jsonCautions,
	}
	for _, d := range lifecycle.SignalInfo {
		meta.Signals = append(meta.Signals, jsonCode{Code: d.Code, Label: d.Label, Description: d.Description})
	}
	for _, v := range verdictCodes {
		meta.Verdicts = append(meta.Verdicts, jsonCode{Code: v.Code, Label: v.Verdict.String(), Description: v.Description})
	}
	for _, s := range stateCodes {
		meta.States = append(meta.States, jsonCode{Code: s.Code, Label: s.Label, Description: s.Description})
	}
	meta.States = append(meta.States, jsonCode{Code: stateUnconfirmed, Label: "未確定", Description: "years[] の執行・不用相当額で、事業年度以降の予算年度（執行がまだ確定していない）"})
	total := e.bytes
	for name, v := range map[string]any{
		"meta.json":   meta,
		"index.json":  jsonIndex{jsonHead: e.head("index"), Rows: e.index},
		"search.json": jsonSearch{jsonHead: e.head("search"), Rows: e.search},
	} {
		n, err := writeJSON(filepath.Join(e.out, jsonDir, name), v)
		if err != nil {
			return total, err
		}
		total += n
	}
	return total, nil
}

func (e *jsonExporter) collectSplits(sheets []*rs.Sheet) {
	for _, sh := range sheets {
		for _, r := range sh.Related {
			var reverse string
			switch r.Kind {
			case "分割先":
				reverse = "分割元"
			case "分割元":
				reverse = "分割先"
			default:
				continue
			}
			if !idPattern.MatchString(r.ID) {
				continue
			}
			add := func(id string, related rs.Related) {
				entry := jsonSplitRelation{relatedJSON(sh.FiscalYear, related, e.known), sh.Project.ID}
				if !slices.Contains(e.splits[id], entry) {
					e.splits[id] = append(e.splits[id], entry)
				}
			}
			add(sh.Project.ID, r)
			add(r.ID, rs.Related{ID: sh.Project.ID, Name: sh.Project.Name, Kind: reverse})
		}
	}
}

// 後から読んだシートが先行する事業を指す場合もある。全件を読み終えてから、対象事業の JSON だけに追記する。
func (e *jsonExporter) writeSplitRelations() error {
	for _, row := range e.index {
		rels := e.splits[row.ID]
		if len(rels) == 0 {
			continue
		}
		path := filepath.Join(e.out, jsonDir, "p", row.ID+".json")
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		var p jsonProject
		if err := json.Unmarshal(b, &p); err != nil {
			return err
		}
		p.SplitRelations = rels
		for i, lp := range p.Loops {
			if lp.Verdict.Code != "unknown" || !lifecycle.EndsProject(lp.Reflection) {
				continue
			}
			for _, r := range rels {
				if r.Kind == "分割先" && r.SheetYear == lp.SheetYear {
					p.Loops[i].SplitNote = "この年度のレビューシートの表1-5（この事業または相手の事業のシート）に分割の記載があります。記載した事業ID・年度と分割先は splitRelations を参照してください。"
					break
				}
			}
		}
		n, err := writeJSON(path, p)
		if err != nil {
			return err
		}
		e.bytes += n - int64(len(b))
	}
	return nil
}

func writeJSON(path string, v any) (int64, error) {
	return writeFile(path, func(w io.Writer) error {
		enc := json.NewEncoder(w)
		enc.SetEscapeHTML(false)
		return enc.Encode(v)
	})
}

func indexRowJSON(c *yenConv, tl *lifecycle.Timeline, sm lifecycle.Summary) jsonIndexRow {
	lc := tl.Latest
	r := jsonIndexRow{
		ID: sm.ID, Name: sm.Name, Ministry: sm.Ministry, Bureau: lc.Project.Bureau, Category: sm.Category,
		SheetYear: lc.SheetYear, SheetYears: tl.SheetYears, ActualFY: lc.ActualYear,
		Request: c.yen(sm.Request), Initial: c.yen(sm.Initial), Supplementary: c.yen(sm.Supplementary), Current: c.yen(sm.Current),
		Executed: c.yen(sm.Executed), ExecRate: ratioPtr(sm.ExecRate), ExecState: stateCode(sm.ExecState),
		CarriedOut: c.yen(sm.CarriedOut), UnusedState: stateCode(sm.UnusedState),
		Reflection:  sm.Reflection,
		Reflected:   jsonReflected{Raw: c.yen(sm.Reflected), Change: c.yen(sm.ReflectedChange)},
		NextInitial: c.yen(sm.NextInitial), NextRequest: c.yen(sm.NextRequest),
		InitialByFY: []jsonFYAmount{},
		PrevLoop:    prevLoopJSON(c, tl), Signals: signalCodes(sm.Signals), Renamed: sm.Renamed,
		Path: jsonDir + "/p/" + sm.ID + ".json", URL: detailURL(sm.ID),
	}
	switch sm.UnusedState {
	case lifecycle.StateOK:
		r.Unused = c.yen(sm.Unused)
	case lifecycle.StateNeedsReview:
		r.UnusedDiff = c.int(sm.UnusedDiff)
	}
	for i, y := range sm.Years {
		r.InitialByFY = append(r.InitialByFY, jsonFYAmount{FY: y, Amount: c.yen(sm.InitialByYear[i])})
	}
	return r
}

// prevLoopJSON は SummarizeTimeline が一覧の判定に使うのと同じループ（Timeline.PrevLoop）を返す。
func prevLoopJSON(c *yenConv, tl *lifecycle.Timeline) *jsonPrevLoop {
	lp, ok := tl.PrevLoop()
	if !ok {
		return nil
	}
	return &jsonPrevLoop{SheetYear: lp.SheetYear, Reflection: lp.Reflection, Initial: c.yen(lp.Initial), NextInitial: c.yen(lp.NextInitial), Verdict: verdictOf(lp.Verdict)}
}

func relatedJSON(sheetYear int, r rs.Related, known map[string]bool) jsonRelated {
	return jsonRelated{SheetYear: sheetYear, ID: r.ID, Name: r.Name, Kind: r.Kind, HasPage: known[r.ID] && idPattern.MatchString(r.ID)}
}

func projectJSON(c *yenConv, head jsonHead, tl *lifecycle.Timeline, sm lifecycle.Summary, known map[string]bool) jsonProject {
	lc := tl.Latest
	pr := lc.Project
	p := jsonProject{
		jsonHead: head, ID: tl.ID, URL: detailURL(tl.ID),
		Sources: []jsonSource{}, SourceSummary: render.SourceSummary(tl.Sources), SheetYears: tl.SheetYears,
		Names: []jsonName{},
		Project: jsonProjectInfo{
			Name: pr.Name, Ministry: pr.Ministry, Bureau: pr.Bureau, Division: pr.Division, Purpose: pr.Purpose, Summary: pr.Summary,
			Category: pr.Category, StartYear: pr.StartYear, EndYear: pr.EndYear,
			MajorExpense: nonNilStrings(pr.MajorExpense), Methods: nonNilStrings(pr.Methods), URL: pr.URL, Remarks: pr.Remarks,
		},
		Years: []jsonYear{}, Loops: []jsonLoop{}, PastParents: []jsonRelated{},
		PrevLoop: prevLoopJSON(c, tl), Signals: signalCodes(sm.Signals), Notes: nonNilStrings(tl.Notes),
	}
	for _, s := range tl.Sources {
		js := jsonSource{SheetYear: s.Year, Files: []jsonSourceFile{}}
		for _, f := range s.Files {
			js.Files = append(js.Files, jsonSourceFile{Table: f.Table, Name: f.Name})
		}
		p.Sources = append(p.Sources, js)
	}
	for _, n := range tl.Names {
		p.Names = append(p.Names, jsonName{SheetYear: n.SheetYear, Name: n.Name})
	}
	for _, y := range tl.Years {
		jy := jsonYear{
			FY: y.FY, SourceSheetYear: y.Source,
			Request: c.yen(y.Request), Initial: c.yen(y.Initial), Supplementary: c.yen(y.Supplementary), CarriedIn: c.yen(y.CarriedIn),
			Reserve: c.yen(y.Reserve), Current: c.yen(y.Current), Executed: c.yen(y.Executed), ExecRate: ratioPtr(y.ExecRate),
			ExecState: stateCode(y.ExecState), CarriedOut: c.yen(y.CarriedOut), UnusedState: stateCode(y.UnusedState),
			Revisions: []jsonRevision{},
		}
		if y.UnusedState == lifecycle.StateOK {
			jy.Unused = c.yen(y.Unused)
		}
		// trackYears は事業年度以降の予算年度の執行を StateMissing にする。「行がない」と区別して未確定と書く。
		if y.FY > y.Source-1 {
			if y.ExecState == lifecycle.StateMissing {
				jy.ExecState = stateUnconfirmed
			}
			if y.UnusedState == lifecycle.StateMissing {
				jy.UnusedState = stateUnconfirmed
			}
		}
		for _, r := range y.Revised {
			jy.Revisions = append(jy.Revisions, jsonRevision{Item: r.Item, OldSheetYear: r.OldSheet, Old: c.yen(r.Old), NewSheetYear: r.NewSheet, New: c.yen(r.New), NewBlank: r.NewBlank})
		}
		p.Years = append(p.Years, jy)
	}
	for _, lp := range tl.Loops {
		jl := jsonLoop{
			SheetYear: lp.SheetYear, TeamOpinion: lp.TeamOpinion, Reflection: lp.Reflection, ReflectedGeneral: c.yen(lp.ReflectedGeneral),
			Initial: c.yen(lp.Initial), NextRequest: c.yen(lp.NextRequest), ChangeReason: lp.ChangeReason, Closed: lp.Closed,
			Verdict: verdictOf(lp.Verdict), Signals: signalCodes(lp.Signals),
		}
		if lp.Closed {
			jl.NextInitial, jl.NextReflection = c.yen(lp.NextInitial), lp.NextReflection
			jl.Executed, jl.ExecRate = c.yen(lp.Executed), ratioPtr(lp.ExecRate)
		}
		p.Loops = append(p.Loops, jl)
	}
	for _, pp := range tl.PastParents {
		p.PastParents = append(p.PastParents, relatedJSON(pp.SheetYear, pp.Related, known))
	}
	p.Latest = latestJSON(c, lc, known)
	return p
}

func latestJSON(c *yenConv, lc *lifecycle.Lifecycle, known map[string]bool) jsonLatest {
	var l jsonLatest
	l.SheetYear, l.ActualFY = lc.SheetYear, lc.ActualYear

	l.Request.FY, l.Request.State = lc.Request.FiscalYear, stateCode(lc.Request.State)
	if lc.Request.State == lifecycle.StateOK {
		l.Request.Amount = c.yen(lc.Request.Amount)
	}

	en := lc.Enacted
	l.Enacted.RequestCoveredWithSupplementary = en.RequestCoveredWithSupplementary
	l.Enacted.FY, l.Enacted.State, l.Enacted.Notes, l.Enacted.Items = en.FiscalYear, stateCode(en.State), en.Notes, []jsonItem{}
	if en.State == lifecycle.StateOK {
		l.Enacted.Initial, l.Enacted.Supplementary, l.Enacted.CarriedIn = c.yen(en.Initial), c.yen(en.Supplementary), c.yen(en.CarriedIn)
		l.Enacted.Reserve, l.Enacted.Current = c.yen(en.Reserve), c.yen(en.Current)
	}
	for _, it := range en.Items {
		l.Enacted.Items = append(l.Enacted.Items, jsonItem{Kind: it.Kind, Amount: c.yen(it.Amount), Count: it.Count})
	}

	ex := lc.Execution
	l.Execution.RateExCarried = ratioPtr(ex.RateExCarried)
	l.Execution.FY, l.Execution.State = ex.FiscalYear, stateCode(ex.State)
	l.Execution.Executed, l.Execution.Rate = c.yen(ex.Executed), ratioPtr(ex.Rate)

	st := lc.Settlement
	l.Settlement.FY, l.Settlement.CarriedOut, l.Settlement.CarriedOutDerived = st.FiscalYear, c.yen(st.CarriedOut), st.CarriedOutDerived
	l.Settlement.UnusedState = stateCode(st.UnusedState)
	switch st.UnusedState {
	case lifecycle.StateOK:
		l.Settlement.Unused = c.yen(st.Unused)
	case lifecycle.StateNeedsReview:
		l.Settlement.Diff = c.int(st.Diff)
	}

	ev := lc.Evaluation
	l.Evaluation.SelfCheck, l.Evaluation.Improvement = ev.SelfCheck, ev.Improvement
	l.Evaluation.ExternalYear, l.Evaluation.ExternalTarget, l.Evaluation.ExternalOpinion = ev.ExternalYear, ev.ExternalTarget, ev.ExternalOpinion
	l.Evaluation.TeamOpinion, l.Evaluation.TeamOpinionDetail = ev.TeamOpinion, ev.TeamOpinionDetail
	l.Evaluation.Outcomes = []jsonOutcome{}
	for _, o := range ev.Outcomes {
		l.Evaluation.Outcomes = append(l.Evaluation.Outcomes, jsonOutcome{Kind: o.Kind, TargetType: o.TargetType, Term: o.Term, Goal: o.Goal, Metric: o.Metric, Unit: o.Unit, Target: o.Target, Actual: o.Actual, Rate: o.Rate})
	}

	rf := lc.Reflection
	l.Reflection.Status, l.Reflection.Detail, l.Reflection.ChangeReason = rf.Status, rf.Detail, rf.ChangeReason
	l.Reflection.ReflectedGeneral = c.yen(rf.ReflectedGeneral)
	l.Reflection.ReflectedSpecial = []jsonSpecialReflection{}
	for _, sp := range rf.ReflectedSpecial {
		l.Reflection.ReflectedSpecial = append(l.Reflection.ReflectedSpecial, jsonSpecialReflection{Account: sp.Account, Subaccount: sp.Subaccount, Amount: c.yen(sp.Amount)})
	}
	l.Reflection.Reflected = jsonReflected{Raw: c.yen(lifecycle.ReflectedRaw(rf)), Change: c.yen(lifecycle.ReflectedChange(lc.SheetYear, rf))}
	l.Reflection.RequestFY, l.Reflection.State, l.Reflection.NextInitialState = rf.RequestYear, stateCode(rf.State), stateCode(rf.NextInitialState)
	if rf.State == lifecycle.StateOK {
		l.Reflection.Amount, l.Reflection.Demand = c.yen(rf.Amount), c.yen(rf.Demand)
	}
	if rf.NextInitialState == lifecycle.StateOK {
		l.Reflection.NextInitial = c.yen(rf.NextInitial)
	}

	l.Payees, l.BlockCount = []jsonPayee{}, lc.BlockCount
	for _, py := range lc.Payees {
		l.Payees = append(l.Payees, jsonPayee{Number: py.Number, Name: py.Name, Role: py.Role, PayeeCount: py.PayeeCount, Total: c.yen(py.Total),
			FromMinistry: py.FromMinistry, From: nonNilStrings(py.From)})
	}
	l.Spending = spendingJSON(c, lc.Spending)
	l.ContractReasons = []jsonContractReason{}
	for _, r := range lc.ContractReasons {
		j := jsonContractReason{Text: r.Text}
		for _, ct := range r.Contracts {
			j.Contracts = append(j.Contracts, jsonReasonedContract{Block: ct.Block, Payee: ct.Payee, Summary: ct.Summary, Amount: c.yen(ct.Amount), Method: ct.Method, Bidders: ct.Bidders, Rate: ct.Rate})
		}
		l.ContractReasons = append(l.ContractReasons, j)
	}
	l.Related = []jsonRelated{}
	for _, r := range lc.Related {
		l.Related = append(l.Related, relatedJSON(lc.SheetYear, r, known))
	}
	l.Obligations = []jsonObligation{}
	for _, o := range lc.Obligations {
		l.Obligations = append(l.Obligations, jsonObligation{Block: o.Block, Payee: o.Payee, Summary: o.Summary, Amount: c.yen(o.Amount), Method: o.Method, Bidders: o.Bidders, Rate: o.Rate})
	}
	l.Laws, l.Plans = []jsonLaw{}, []jsonPlan{}
	for _, lw := range lc.Laws {
		j := jsonLaw{Name: lw.Name, Number: lw.Number, LawID: lw.ID, URL: render.LawURL(lw.ID), Provisions: []jsonProvision{}}
		for _, pv := range lw.Provisions {
			j.Provisions = append(j.Provisions, jsonProvision(pv))
		}
		l.Laws = append(l.Laws, j)
	}
	for _, pl := range lc.Plans {
		l.Plans = append(l.Plans, jsonPlan(pl))
	}
	l.AllZero, l.ZeroNotes, l.Notes = lc.AllZero, nonNilStrings(lc.ZeroNotes), nonNilStrings(lc.Notes)
	return l
}

// spendingJSON は照合の結果を詰め替える。照合していなければ金額は null。
func spendingJSON(c *yenConv, sp lifecycle.Spending) jsonSpending {
	j := jsonSpending{FY: sp.FiscalYear, State: stateCode(sp.State)}
	if sp.State != lifecycle.StateOK {
		return j
	}
	j.Direct, j.Indirect, j.Total, j.Executed = c.yen(sp.Direct), c.yen(sp.Indirect), c.yen(sp.Total), c.yen(sp.Executed)
	j.Unplaced = c.yen(sp.Unplaced)
	j.Diff, j.DiffRatio = c.int(sp.Diff()), ratioPtr(rs.Ratio{Value: sp.Ratio(), Valid: true})
	if sp.Matched {
		j.MatchedBy = map[lifecycle.SpendingReading]string{
			lifecycle.ReadingDirect: "direct", lifecycle.ReadingNextTier: "next_tier", lifecycle.ReadingUnplaced: "unplaced",
			lifecycle.ReadingNextTierUnplaced: "next_tier_unplaced",
		}[sp.Reading]
	}
	return j
}
