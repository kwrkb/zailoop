package render

import (
	"fmt"

	"github.com/kwrkb/zailoop/internal/lifecycle"
	"github.com/kwrkb/zailoop/internal/rs"
)

// ContractReasonNote は契約の理由に添える注記。CLI と HTML で同じ文言を使う。
const ContractReasonNote = "シートの「" + rs.ContractReasonColumn + "」欄の原文です。10億円未満の契約の記載や、落札率を公表しない理由など、欄名と違う内容の記載もあります。zailoop は契約の良し悪しを判定しません。"

// ContractReasonCount は記載と契約の件数。
func ContractReasonCount(reasons []lifecycle.ContractReason) string {
	n := 0
	for _, r := range reasons {
		n += len(r.Contracts)
	}
	return fmt.Sprintf("記載 %d 種類・契約 %d 件", len(reasons), n)
}

// ContractMethod は契約方式等と入札者数を、シートの記載どおりに 1 行にする。
func ContractMethod(c lifecycle.ReasonedContract) string {
	s := c.Method
	if c.Bidders != "" {
		if s != "" {
			s += "、"
		}
		s += "入札者数 " + c.Bidders
	}
	return s
}
