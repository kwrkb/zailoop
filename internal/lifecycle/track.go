package lifecycle

import (
	"fmt"
	"slices"
	"sort"
	"strconv"

	"github.com/kwrkb/zailoop/internal/rs"
)

// NameAt は事業年度ごとの事業名（名称変更の履歴）。
type NameAt struct {
	SheetYear int
	Name      string
}

// YearRow は予算年度 1 年分。値は「その予算年度を含む最新のシート」から取る。
type YearRow struct {
	FY            int
	Request       rs.Yen // FY−1 の行の翌年度要求額（= FY の概算要求）
	Initial       rs.Yen
	Supplementary rs.Yen
	CarriedIn     rs.Yen
	Reserve       rs.Yen
	Current       rs.Yen
	Executed      rs.Yen
	ExecRate      rs.Ratio
	ExecState     State
	CarriedOut    rs.Yen
	Unused        rs.Yen
	UnusedState   State
	Source        int        // 値を取ったシートの事業年度
	Revised       []Revision // 古いシートと違った項目
}

// Revision は同じ予算年度の金額が、古いシートと値を取った新しいシートで違ったもの。
type Revision struct {
	FY       int
	Item     string // 当初予算 / 歳出予算現額 / 執行額
	OldSheet int    // 古いシートの事業年度
	Old      rs.Yen
	NewSheet int // 値を取ったシートの事業年度
	New      rs.Yen
	// NewBlank は新しいシートのセルが空欄で、0 と読んだこと（2026 年度形式）。
	// 値は 0 のまま扱い、表示で「空欄」と言うためだけに使う。どちらの値が正しいかは言わない。
	// 間のシートが同じ額（0）を空欄でなく書いていれば立てない。その 0 は府省が書いた値で、空欄はそれを引き継いだだけ。
	NewBlank bool
}

// BlankText は空欄を 0 と読んだ値の表示。
const BlankText = "空欄（0 円として表示）"

func (r Revision) String() string {
	newText := yenText(r.New.Value)
	if r.NewBlank {
		newText = BlankText
	}
	return fmt.Sprintf("FY%d %s: %d年度シート %s → %d年度シート %s", r.FY, r.Item, r.OldSheet, yenText(r.Old.Value), r.NewSheet, newText)
}

// yenText は円を 3 桁区切りで表す（render.YenValue と同じ書き方。render はこのパッケージを読むので、ここに持つ）。
func yenText(v int64) string {
	neg := v < 0
	if neg {
		v = -v
	}
	s := strconv.FormatInt(v, 10)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	if neg {
		s = "-" + s
	}
	return s + " 円"
}

// RevisedText は推移の表の出典に添える印。改訂がなければ空。
// 表の列を広げないよう短く書き、どの項目が空欄だったかは注記と兆候の根拠に任せる。
func (y YearRow) RevisedText() string {
	if len(y.Revised) == 0 {
		return ""
	}
	if slices.ContainsFunc(y.Revised, func(r Revision) bool { return r.NewBlank }) {
		return "（改訂・空欄あり）"
	}
	return "（改訂）"
}

// LoopVerdict はシート S の「反映状況」と、翌年のシートで分かった FY S+1 当初予算の整合。
type LoopVerdict int

const (
	VerdictUnknown       LoopVerdict = iota // 翌年のシートがない、または当初予算が比較できない
	VerdictNeutral                          // 反映状況が増減を約束していない（現状通り・執行等改善 など）
	VerdictConsistent                       // 縮減・廃止・終了予定 → 翌年当初が減った（または 0）
	VerdictContradiction                    // 縮減・廃止・終了予定 → 翌年当初が増えた（表示は「反映要確認」。不正や無駄の判定ではない）
)

func (v LoopVerdict) String() string {
	switch v {
	case VerdictNeutral:
		return "判定対象外"
	case VerdictConsistent:
		return "整合"
	case VerdictContradiction:
		return "反映要確認"
	}
	return "不明"
}

// Loop はシート S の評価・反映が翌年にどうなったか。
type Loop struct {
	SheetYear        int    // S
	TeamOpinion      string // S の推進チーム所見
	Reflection       string // S の反映状況
	ReflectedGeneral rs.Yen // S の反映額（一般会計）
	Initial          rs.Yen // FY S 当初（S シート）
	NextRequest      rs.Yen // FY S+1 概算要求（S シート）
	ChangeReason     string // FY S+1 概算要求の主な増減理由（S シート。要求時の説明で、成立した当初予算の説明ではない）
	NextInitial      rs.Yen // FY S+1 当初（S+1 シート）。Closed のときだけ有効
	NextReflection   string // S+1 シートの反映状況。Closed のときだけ（S+1 のループが閉じていなくても、横断ビューで S+1 の反映を出せるように持つ）
	Executed         rs.Yen // FY S 執行（S+1 シートで確定）
	ExecRate         rs.Ratio
	Closed           bool // S+1 のシートがある
	Verdict          LoopVerdict
	Signals          Signal
}

// Timeline は 1 事業の複数年度シートを束ねたもの。
type Timeline struct {
	ID         string
	Names      []NameAt
	SheetYears []int       // 手元にあるシートの事業年度（昇順）
	Latest     *Lifecycle  // 最新シートの Lifecycle
	Sources    []rs.Source // シートごとの元 CSV 群（事業年度の昇順）
	Years      []YearRow   // 予算年度の昇順
	Loops      []Loop      // シートごと（昇順）
	Notes      []string
	// PastParents は古いシートの 1-5 に親事業として記載があり、最新シートには同じ親事業の記載がないもの。
	PastParents []SheetRelated
}

// PrevLoop は最新シートの 1 年前のシートのループ（最新シートで閉じたもの）を返す。
// 中間の年度のシートがない事業（例: 2024・2026 年度だけ）や、飛び飛びの年度を結合したときは false。
// 2 年離れたシートの反映状況と当初予算を「前年」として比べないようにする。
func (tl *Timeline) PrevLoop() (Loop, bool) {
	if len(tl.Loops) < 2 || tl.Latest == nil {
		return Loop{}, false
	}
	lp := tl.Loops[len(tl.Loops)-2]
	if !lp.Closed || lp.SheetYear != tl.Latest.SheetYear-1 {
		return Loop{}, false
	}
	return lp, true
}

// SheetRelated はどの事業年度のシートの記載かを添えた関連事業。
type SheetRelated struct {
	SheetYear int
	rs.Related
}

// Track は同じ事業の複数年度シート（事業年度の昇順でなくてよい）から Timeline を作る。
// 重なる予算年度の値は新しいシートを正とし、古いシートとの差異は Revised と Notes に残す。
func Track(sheets []*rs.Sheet, th Thresholds) *Timeline {
	if len(sheets) == 0 {
		return nil
	}
	ss := append([]*rs.Sheet(nil), sheets...)
	sort.SliceStable(ss, func(i, j int) bool { return ss[i].FiscalYear < ss[j].FiscalYear })
	tl := &Timeline{ID: ss[len(ss)-1].Project.ID}
	lcs := make([]*Lifecycle, len(ss))
	for i, s := range ss {
		lcs[i] = Build(s, Options{})
		tl.SheetYears = append(tl.SheetYears, s.FiscalYear)
		tl.Sources = append(tl.Sources, s.Source)
		if len(tl.Names) == 0 || tl.Names[len(tl.Names)-1].Name != s.Project.Name {
			tl.Names = append(tl.Names, NameAt{SheetYear: s.FiscalYear, Name: s.Project.Name})
		}
		if s.Project.ID != tl.ID {
			tl.Notes = append(tl.Notes, fmt.Sprintf("事業年度%d のシートは予算事業ID %s（%s と異なる）", s.FiscalYear, s.Project.ID, tl.ID))
		}
	}
	tl.Latest = lcs[len(lcs)-1]
	tl.PastParents = pastParents(lcs)
	tl.Years = trackYears(ss, tl)
	tl.Loops = trackLoops(ss, lcs, th)
	return tl
}

// pastParents は新しいシートから順に見て、より新しいシートに無い親事業を拾う（同じ ID は最新の記載だけ）。
func pastParents(lcs []*Lifecycle) []SheetRelated {
	seen := map[string]bool{}
	for _, p := range lcs[len(lcs)-1].Parents() {
		seen[p.ID] = true
	}
	var out []SheetRelated
	for i := len(lcs) - 2; i >= 0; i-- {
		for _, p := range lcs[i].Parents() {
			if !seen[p.ID] {
				seen[p.ID] = true
				out = append(out, SheetRelated{SheetYear: lcs[i].SheetYear, Related: p})
			}
		}
	}
	return out
}

func trackYears(ss []*rs.Sheet, tl *Timeline) []YearRow {
	// 予算年度の和集合
	fys := map[int]bool{}
	for _, s := range ss {
		for _, b := range s.Budgets {
			if b.HasTotal {
				fys[b.Year] = true
			}
		}
	}
	var years []int
	for y := range fys {
		years = append(years, y)
	}
	sort.Ints(years)
	var rows []YearRow
	for _, fy := range years {
		row := YearRow{FY: fy, ExecState: StateMissing, UnusedState: StateMissing}
		// 最新シートから順に探す
		var newest *rs.Sheet
		var written [3]bool // 最新より古いシートが、最新と同じ額を空欄でなく書いていた項目（当初予算・歳出予算現額・執行額の順）
		for i := len(ss) - 1; i >= 0; i-- {
			if b := ss[i].Budget(fy); b != nil && b.HasTotal {
				if newest == nil {
					newest = ss[i]
					row.Source = ss[i].FiscalYear
					lc := Build(ss[i], Options{ActualYear: fy})
					row.Initial, row.Supplementary, row.CarriedIn, row.Reserve, row.Current = lc.Enacted.Initial, lc.Enacted.Supplementary, lc.Enacted.CarriedIn, lc.Enacted.Reserve, lc.Enacted.Current
					row.Executed, row.ExecRate, row.ExecState = lc.Execution.Executed, lc.Execution.Rate, lc.Execution.State
					row.CarriedOut, row.Unused, row.UnusedState = lc.Settlement.CarriedOut, lc.Settlement.Unused, lc.Settlement.UnusedState
					if fy > ss[i].FiscalYear-1 {
						// 事業年度以降の予算年度は執行が未確定
						row.ExecState, row.UnusedState = StateMissing, StateMissing
						row.Executed, row.Unused = rs.Yen{}, rs.Yen{}
					}
				} else {
					// 古いシートとの差異
					nb := newest.Budget(fy).Total
					for k, d := range []struct {
						name           string
						o, n           rs.Yen
						unless         bool
						oBlank, nBlank bool // 古いシート・最新シートのセルが空欄だった
					}{
						{"当初予算", b.Total.Initial, nb.Initial, false, b.Total.Blank.Initial, nb.Blank.Initial},
						{"歳出予算現額", b.Total.Current, nb.Current, false, b.Total.Blank.Current, nb.Blank.Current},
						{"執行額", b.Total.Executed, nb.Executed, fy > ss[i].FiscalYear-1, b.Total.Blank.Executed, nb.Blank.Executed}, // 古いシートで未確定なら比較しない
					} {
						if d.unless || !d.o.Valid || !d.n.Valid {
							continue
						}
						if d.o.Value == d.n.Value {
							if !d.oBlank {
								written[k] = true // このシートは最新と同じ額を、空欄でなく書いている
							}
							continue
						}
						r := Revision{FY: fy, Item: d.name, OldSheet: ss[i].FiscalYear, Old: d.o, NewSheet: newest.FiscalYear, New: d.n, NewBlank: d.nBlank && !written[k]}
						row.Revised = append(row.Revised, r)
						tl.Notes = append(tl.Notes, r.String())
					}
				}
			}
		}
		// 要求: FY−1 の行を含む最新シートの翌年度要求額
		for i := len(ss) - 1; i >= 0; i-- {
			if b := ss[i].Budget(fy - 1); b != nil && b.HasTotal && b.Total.NextRequest.Valid {
				row.Request = b.Total.NextRequest
				break
			}
		}
		rows = append(rows, row)
	}
	return rows
}

func trackLoops(ss []*rs.Sheet, lcs []*Lifecycle, th Thresholds) []Loop {
	var loops []Loop
	for i, lc := range lcs {
		S := lc.SheetYear
		lp := Loop{
			SheetYear:        S,
			TeamOpinion:      lc.Evaluation.TeamOpinion,
			Reflection:       lc.Reflection.Status,
			ReflectedGeneral: lc.Reflection.ReflectedGeneral,
			Initial:          lc.Reflection.NextInitial, // Build の NextInitial は FY N+1 = FY S の当初
			NextRequest:      lc.Reflection.Amount,      // FY S+1 の概算要求
			ChangeReason:     lc.Reflection.ChangeReason,
		}
		if lc.Reflection.NextInitialState != StateOK {
			lp.Initial = rs.Yen{}
		}
		if lc.Reflection.State != StateOK {
			lp.NextRequest = rs.Yen{}
		}
		// 翌年のシート
		for j := i + 1; j < len(ss); j++ {
			if ss[j].FiscalYear != S+1 {
				continue
			}
			lp.Closed = true
			next := lcs[j] // N = S
			lp.NextReflection = next.Reflection.Status
			if next.Enacted.State == StateOK {
				lp.Executed, lp.ExecRate = next.Execution.Executed, next.Execution.Rate
				if next.Execution.State != StateOK {
					lp.Executed = rs.Yen{}
				}
			}
			if next.Reflection.NextInitialState == StateOK {
				lp.NextInitial = next.Reflection.NextInitial // FY S+1 当初
			}
			break
		}
		lp.Verdict = judgeLoop(lp)
		lp.Signals = DetectLoop(lp)
		loops = append(loops, lp)
	}
	return loops
}

// judgeLoop は反映状況と翌年当初の増減の整合を判定する。
func judgeLoop(lp Loop) LoopVerdict {
	if !lp.Closed || !lp.NextInitial.Valid || !lp.Initial.Valid {
		return VerdictUnknown
	}
	if lp.Reflection == "縮減" || EndsProject(lp.Reflection) {
		if lp.NextInitial.Value > lp.Initial.Value {
			return VerdictContradiction
		}
		return VerdictConsistent
	}
	return VerdictNeutral
}

// EndsProject は反映状況が事業の終了（廃止・終了予定）を表すか。
// 「予定通り終了」は 2026 年度シートでの「終了予定」。
func EndsProject(reflection string) bool {
	switch reflection {
	case "廃止", "終了予定", "予定通り終了":
		return true
	}
	return false
}

// SummarizeTimeline は最新シートの Summary に、前年シートの反映状況とループ検証の結果を足す。
func SummarizeTimeline(tl *Timeline, th Thresholds) Summary {
	sm := Summarize(tl.Latest, th)
	sm.SheetYears = tl.SheetYears
	prev, hasPrev := tl.PrevLoop()
	for _, lp := range tl.Loops {
		if lp.Closed && (!hasPrev || lp.SheetYear < prev.SheetYear) {
			sm.PastLoops = append(sm.PastLoops, lp)
		}
	}
	if hasPrev {
		sm.PrevReflection = prev.Reflection
		sm.PrevInitial = prev.Initial
		sm.PrevChangeReason = prev.ChangeReason
		sm.LoopVerdict = prev.Verdict
		sm.Signals |= prev.Signals
	}
	sm.Signals |= DetectRevision(tl, th)
	for _, n := range tl.Names {
		if n.Name != tl.Latest.Project.Name {
			sm.Renamed = true
		}
	}
	return sm
}
