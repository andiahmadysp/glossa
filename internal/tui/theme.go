package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Few styles, each with one job. Only the terminal's own sixteen colours, so any theme works.
var (
	bold   = lipgloss.NewStyle().Bold(true)
	dim    = lipgloss.NewStyle().Faint(true)
	accent = lipgloss.NewStyle().Foreground(lipgloss.Color("6")) // where you are
	warn   = lipgloss.NewStyle().Foreground(lipgloss.Color("3")) // needs a look
	bad    = lipgloss.NewStyle().Foreground(lipgloss.Color("1")) // did not work
)

const margin = 2

// cell is one section on the page edge.
type cell int

const (
	pendingCell cell = iota
	doneCell
	flaggedCell
	runningCell
)

// edge draws the page edge: one mark per section, squeezed when there are more sections than
// columns. It is the progress bar, and its length shows how big the book is.
func edge(cells []cell, width int, pulse bool) string {
	if width < 1 || len(cells) == 0 {
		return ""
	}
	n := min(len(cells), width)
	var b strings.Builder
	for i := range n {
		part := cells[i*len(cells)/n : max(i*len(cells)/n+1, (i+1)*len(cells)/n)]
		state := doneCell
		has := map[cell]bool{}
		for _, c := range part {
			has[c] = true
		}
		switch {
		case has[runningCell]:
			state = runningCell
		case has[flaggedCell]:
			state = flaggedCell
		case has[pendingCell]:
			state = pendingCell
		}
		switch state {
		case doneCell:
			b.WriteString("━")
		case flaggedCell:
			b.WriteString(warn.Render("━"))
		case runningCell:
			if pulse {
				b.WriteString(accent.Faint(true).Render("━"))
			} else {
				b.WriteString(accent.Render("━"))
			}
		default:
			b.WriteString(dim.Render("─"))
		}
	}
	return b.String()
}

// fit cuts s to width columns.
func fit(s string, width int) string {
	if width <= 0 {
		return ""
	}
	return ansi.Truncate(s, width, "…")
}

// pad cuts or fills s to exactly width columns.
func pad(s string, width int) string {
	s = fit(s, width)
	return s + strings.Repeat(" ", max(0, width-lipgloss.Width(s)))
}

// between puts left and right at the two ends of a line.
func between(left, right string, width int) string {
	room := width - lipgloss.Width(right)
	if room < 8 {
		return fit(left, width)
	}
	return pad(left, room-1) + " " + right
}

// wrap breaks text into lines no wider than width.
func wrap(s string, width int) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Fields(para) {
			switch {
			case line == "":
				line = word
			case lipgloss.Width(line)+1+lipgloss.Width(word) <= width:
				line += " " + word
			default:
				out = append(out, line)
				line = word
			}
			for lipgloss.Width(line) > width && width > 0 {
				head := ansi.Truncate(line, width, "")
				if head == "" {
					break
				}
				out = append(out, head)
				line = strings.TrimPrefix(line, head)
			}
		}
		out = append(out, line)
	}
	return out
}

// window returns the range of n rows to show so that cursor stays visible.
func window(n, cursor, height int) (int, int) {
	height = max(1, height)
	if n <= height {
		return 0, n
	}
	start := min(max(0, cursor-height/2), n-height)
	return start, start + height
}

// row marks the selected line with a pointer in the accent colour.
func row(selected bool, s string) string {
	if selected {
		return accent.Render("› ") + s
	}
	return "  " + s
}

type hint struct{ key, does string }

// hints lays out key hints, dropping from the end what does not fit.
func hints(list []hint, width int) string {
	out := ""
	for _, h := range list {
		next := h.key + " " + dim.Render(h.does)
		if out != "" {
			next = out + "   " + next
		}
		if lipgloss.Width(next) > width {
			break
		}
		out = next
	}
	return out
}

func number(n int) string {
	s := fmt.Sprintf("%d", n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func kilo(n int) string {
	if n < 1000 {
		return fmt.Sprintf("%d", n)
	}
	return fmt.Sprintf("%.1fk", float64(n)/1000)
}

func plural(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return number(n) + " " + one + "s"
}

// span says a duration the way a person would.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d min %02ds", int(d.Minutes()), int(d.Seconds())%60)
	}
	return fmt.Sprintf("%d h %02d min", int(d.Hours()), int(d.Minutes())%60)
}

// about rounds an estimate.
func about(d time.Duration) string {
	switch {
	case d < 90*time.Second:
		return "about a minute"
	case d < time.Hour:
		return fmt.Sprintf("about %d minutes", int(d.Round(time.Minute).Minutes()))
	}
	return fmt.Sprintf("about %.1f hours", d.Hours())
}

func clock(t time.Time) string {
	if time.Until(t) > 20*time.Hour {
		return t.Format("Mon 15:04")
	}
	return t.Format("15:04")
}
