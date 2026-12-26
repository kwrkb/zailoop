package lifecycle

import "github.com/kwrkb/zailoop/internal/rs"

// ContractReason は 5-1「一者応札・一者応募又は競争性のない随意契約となった理由及び改善策」の記載 1 つと、
// 同じ記載のある契約。原文をそのまま持ち、内容による選り分けや判定はしない
// （落札率を公表しない理由など、欄名と違う内容の記載も多い。docs/data-survey.md §15）。
type ContractReason struct {
	Text      string
	Contracts []ReasonedContract
}

// ReasonedContract は理由の記載がある契約と、その支出先。
type ReasonedContract struct {
	Block string // 支出先ブロック番号
	Payee string // 支出先名
	rs.Contract
}

// buildContractReasons は、同じ文の記載を 1 つにまとめて、シートに出てくる順に並べる。
// 「-」などダッシュだけの記載は記載なしとして除く。
func buildContractReasons(s *rs.Sheet) []ContractReason {
	var out []ContractReason
	index := map[string]int{}
	for _, b := range s.Blocks {
		for _, p := range b.Payees {
			for _, c := range p.Contracts {
				text := Clean(c.Reason)
				if text == "" {
					continue
				}
				i, seen := index[text]
				if !seen {
					i = len(out)
					index[text] = i
					out = append(out, ContractReason{Text: text})
				}
				out[i].Contracts = append(out[i].Contracts, ReasonedContract{Block: b.Number, Payee: p.Name, Contract: c})
			}
		}
	}
	return out
}
