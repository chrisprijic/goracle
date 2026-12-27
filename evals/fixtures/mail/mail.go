// Package mail writes the reminder for unpaid invoices.
package mail

import (
	_ "embed"
	"strings"
	"text/template"
)

//go:embed reminder.tmpl
var text string

var reminder = template.Must(template.New("reminder").Funcs(template.FuncMap{
	"div100": func(cents int) int { return cents / 100 },
	"mod100": func(cents int) int { return cents % 100 },
}).Parse(text))

// Invoice is one bill, with its amount in cents.
type Invoice struct {
	Number string
	Cents  int
}

// Reminder returns the message that asks a customer to pay.
func Reminder(name string, due []Invoice) (string, error) {
	total := 0
	for _, i := range due {
		total += i.Cents
	}
	var b strings.Builder
	err := reminder.Execute(&b, map[string]any{"Name": name, "Due": due, "Total": total})
	return b.String(), err
}
