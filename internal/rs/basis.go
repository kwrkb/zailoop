package rs

import "strings"

var basisColumns = []string{"法令名", "法令番号", "法令ID", "条", "項", "号・号の細分", "計画通知名", "計画通知等URL"}

// basisBuilder は 1-3 の根拠法令と、関係する計画・通知等を読む。
// 1 行に政策・施策、根拠法令、計画・通知等が横に並ぶだけで、同じ行にあることに意味はない。
// 政策・施策は読まない。
type basisBuilder struct{ sheet *Sheet }

func (b *basisBuilder) row(r *csvRow) error {
	text := func(column string) string { return strings.TrimSpace(r.text(column)) }
	law := Law{
		Name: text("法令名"), Number: text("法令番号"), ID: text("法令ID"),
		Article: text("条"), Paragraph: text("項"), Item: text("号・号の細分"),
	}
	if law != (Law{}) {
		b.sheet.Laws = append(b.sheet.Laws, law)
	}
	if plan := (Plan{Name: text("計画通知名"), URL: text("計画通知等URL")}); plan != (Plan{}) {
		b.sheet.Plans = append(b.sheet.Plans, plan)
	}
	return nil
}

func (b *basisBuilder) finish() error { return nil }
