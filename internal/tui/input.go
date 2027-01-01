package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
)

// input is a one line text field.
type input struct {
	value       []rune
	pos         int
	placeholder string
}

func newInput(value, placeholder string) input {
	r := []rune(value)
	return input{value: r, pos: len(r), placeholder: placeholder}
}

func (i input) String() string { return string(i.value) }

func (i *input) insert(s string) {
	var add []rune
	for _, r := range s {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		if unicode.IsPrint(r) {
			add = append(add, r)
		}
	}
	i.value = append(i.value[:i.pos], append(add, i.value[i.pos:]...)...)
	i.pos += len(add)
}

// key handles editing keys and reports whether it used the key.
func (i *input) key(msg tea.KeyPressMsg) bool {
	switch msg.String() {
	case "left":
		i.pos = max(0, i.pos-1)
	case "right":
		i.pos = min(len(i.value), i.pos+1)
	case "home", "ctrl+a":
		i.pos = 0
	case "end", "ctrl+e":
		i.pos = len(i.value)
	case "backspace":
		if i.pos > 0 {
			i.value = append(i.value[:i.pos-1], i.value[i.pos:]...)
			i.pos--
		}
	case "delete":
		if i.pos < len(i.value) {
			i.value = append(i.value[:i.pos], i.value[i.pos+1:]...)
		}
	case "ctrl+u":
		i.value, i.pos = i.value[i.pos:], 0
	case "ctrl+w", "alt+backspace":
		at := i.pos
		for at > 0 && i.value[at-1] == ' ' {
			at--
		}
		for at > 0 && i.value[at-1] != ' ' && i.value[at-1] != '/' {
			at--
		}
		i.value = append(i.value[:at], i.value[i.pos:]...)
		i.pos = at
	case "space":
		i.insert(" ")
	default:
		if msg.Text == "" {
			return false
		}
		i.insert(msg.Text)
	}
	return true
}

// view shows the field with a cursor, scrolled so the cursor is visible.
func (i input) view(width int) string {
	width = max(4, width)
	cursor := lipgloss.NewStyle().Reverse(true)
	if len(i.value) == 0 {
		return cursor.Render(" ") + " " + dim.Render(fit(i.placeholder, width-2))
	}
	from := 0
	for lipgloss.Width(string(i.value[from:i.pos])) > width-2 {
		from++
	}
	var b strings.Builder
	used := 0
	for j := from; j <= len(i.value); j++ {
		ch := " "
		if j < len(i.value) {
			ch = string(i.value[j])
		}
		if used += lipgloss.Width(ch); used > width {
			break
		}
		if j == i.pos {
			b.WriteString(cursor.Render(ch))
		} else if j < len(i.value) {
			b.WriteString(ch)
		}
	}
	return b.String()
}
