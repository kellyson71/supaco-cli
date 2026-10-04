package ui

import (
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type loginModel struct {
	inputs       []textinput.Model
	focused      int
	err          string
	loading      bool
	lembrarSenha bool
}

func newLoginModel() loginModel {
	mat := textinput.New()
	mat.Placeholder = "ex: 20241001000001"
	mat.Focus()
	mat.CharLimit = 20
	mat.Width = 30
	mat.Prompt = ""

	pwd := textinput.New()
	pwd.Placeholder = "senha"
	pwd.EchoMode = textinput.EchoPassword
	pwd.EchoCharacter = '*'
	pwd.CharLimit = 64
	pwd.Width = 30
	pwd.Prompt = ""

	return loginModel{
		inputs:       []textinput.Model{mat, pwd},
		focused:      0,
		lembrarSenha: true,
	}
}

func (m loginModel) Update(msg tea.Msg) (loginModel, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		// On the toggle step, handle toggle keys before passing to inputs
		if m.focused == 2 {
			switch msg.String() {
			case " ", "s", "S":
				m.lembrarSenha = !m.lembrarSenha
				return m, nil
			case "n", "N":
				m.lembrarSenha = false
				return m, nil
			}
		}
		switch msg.String() {
		case "tab", "down":
			m.err = ""
			steps := len(m.inputs) + 1 // +1 for toggle step
			m.focused = (m.focused + 1) % steps
			for i := range m.inputs {
				if i == m.focused {
					m.inputs[i].Focus()
				} else {
					m.inputs[i].Blur()
				}
			}
			if m.focused == 2 {
				m.inputs[1].Blur()
			}
		case "shift+tab", "up":
			m.err = ""
			steps := len(m.inputs) + 1
			m.focused = (m.focused - 1 + steps) % steps
			for i := range m.inputs {
				if i == m.focused {
					m.inputs[i].Focus()
				} else {
					m.inputs[i].Blur()
				}
			}
			if m.focused == 2 {
				m.inputs[1].Blur()
			}
		}
	}

	var cmds []tea.Cmd
	for i := range m.inputs {
		var cmd tea.Cmd
		m.inputs[i], cmd = m.inputs[i].Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

func (m loginModel) View(width, height int) string {
	field := func(label string, idx int) string {
		style := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(cLine).Padding(0, 1).Width(34)
		lbl := sDim.Render(label)
		if m.focused == idx {
			style = style.BorderForeground(cAccent)
			lbl = sAccent.Render(label)
		}
		return lbl + "\n" + style.Render(m.inputs[idx].View())
	}

	check := "[ ]"
	if m.lembrarSenha {
		check = "[x]"
	}
	toggle := sDim.Render("  Lembrar senha ") + sCyan.Bold(true).Render(check)
	if m.focused == 2 {
		toggle = sAccent.Render("› ") + sBold.Render("Lembrar senha ") + sCyan.Bold(true).Render(check) + sFaint.Render("  espaço alterna")
	}

	btn := pill("  Entrar →  ", ToneInfo)
	if m.loading {
		btn = sCyan.Render("Autenticando…")
	}
	errMsg := ""
	if m.err != "" {
		errMsg = sBad.Render("✗ " + m.err)
	}

	form := lipgloss.JoinVertical(lipgloss.Left,
		field("Matrícula", 0), "",
		field("Senha", 1), "",
		toggle, "",
		btn, "",
		errMsg,
		sFaint.Render("tab alterna · enter confirma · ctrl+c sai"),
	)
	content := lipgloss.JoinVertical(lipgloss.Center, logo(), sDim.Render("CLI do SUAP · IFRN"), "", card(form, 44, ToneNeutral))
	return lipgloss.Place(width, height, lipgloss.Center, lipgloss.Center, content)
}

func (m loginModel) Matricula() string {
	return strings.TrimSpace(m.inputs[0].Value())
}

func (m loginModel) Password() string {
	return m.inputs[1].Value()
}

func (m loginModel) LembrarSenha() bool {
	return m.lembrarSenha
}

func (m loginModel) IsReady() bool {
	return m.Matricula() != "" && m.Password() != ""
}
