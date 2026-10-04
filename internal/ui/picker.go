package ui

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/kellyson71/supaco-cli/internal/ai"
	"github.com/kellyson71/supaco-cli/internal/api"
)

type pickerState int

const (
	stateSelectTask pickerState = iota
	stateSelectTool
)

type PickerResult struct {
	Task     api.Task
	Tool     ai.Tool
	Canceled bool
}

type pickerModel struct {
	state      pickerState
	tasks      []api.Task
	diaries    []api.Diary
	taskCursor int
	tools      []ai.ToolInfo
	toolCursor int

	width  int
	height int

	chosenTask *api.Task
	chosenTool ai.Tool
	canceled   bool
}

func NewPickerModel(tasks []api.Task, defaultTool ai.Tool, diaries []api.Diary) *pickerModel {
	availableTools := ai.AvailableTools()
	toolCursor := 0
	for i, t := range availableTools {
		if t.ID == defaultTool {
			toolCursor = i
			break
		}
	}

	// Popula os professores das tarefas usando os diários do SUAP se ainda não estiver preenchido
	for i := range tasks {
		if tasks[i].Professor == "" {
			tasks[i].Professor = FindCourseProfessor(tasks[i].Course, diaries)
		}
	}

	return &pickerModel{
		state:      stateSelectTask,
		tasks:      tasks,
		diaries:    diaries,
		taskCursor: 0,
		tools:      availableTools,
		toolCursor: toolCursor,
		width:      90,
		height:     24,
	}
}

func (m *pickerModel) Init() tea.Cmd {
	return nil
}

func (m *pickerModel) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil

	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			m.canceled = true
			return m, tea.Quit

		case "esc":
			if m.state == stateSelectTool {
				m.state = stateSelectTask
				return m, nil
			}
			m.canceled = true
			return m, tea.Quit

		case "backspace":
			if m.state == stateSelectTool {
				m.state = stateSelectTask
				return m, nil
			}

		case "up", "k":
			if m.state == stateSelectTask {
				if m.taskCursor > 0 {
					m.taskCursor--
				} else {
					m.taskCursor = len(m.tasks) - 1
				}
			} else {
				if m.toolCursor > 0 {
					m.toolCursor--
				} else {
					m.toolCursor = len(m.tools) - 1
				}
			}
			return m, nil

		case "down", "j":
			if m.state == stateSelectTask {
				if m.taskCursor < len(m.tasks)-1 {
					m.taskCursor++
				} else {
					m.taskCursor = 0
				}
			} else {
				if m.toolCursor < len(m.tools)-1 {
					m.toolCursor++
				} else {
					m.toolCursor = 0
				}
			}
			return m, nil

		case "enter":
			if m.state == stateSelectTask {
				if len(m.tasks) > 0 {
					task := m.tasks[m.taskCursor]
					m.chosenTask = &task
					m.state = stateSelectTool
				}
				return m, nil
			}
			// stateSelectTool
			if len(m.tools) > 0 {
				m.chosenTool = m.tools[m.toolCursor].ID
			} else {
				m.chosenTool = ai.ToolAgy
			}
			return m, tea.Quit

		case "1", "2", "3", "4", "5", "6", "7", "8", "9":
			num, _ := strconv.Atoi(msg.String())
			if m.state == stateSelectTask {
				idx := num - 1
				if idx >= 0 && idx < len(m.tasks) {
					m.taskCursor = idx
					task := m.tasks[m.taskCursor]
					m.chosenTask = &task
					m.state = stateSelectTool
				}
			} else {
				idx := num - 1
				if idx >= 0 && idx < len(m.tools) {
					m.toolCursor = idx
					m.chosenTool = m.tools[m.toolCursor].ID
					return m, tea.Quit
				}
			}
			return m, nil
		}
	}
	return m, nil
}

func (m *pickerModel) View() string {
	if m.state == stateSelectTask {
		return m.viewSelectTask()
	}
	return m.viewSelectTool()
}

func (m *pickerModel) viewSelectTask() string {
	var sb strings.Builder

	header := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render("SUPACO") +
		"  " + sBold.Render("Resolver Atividade com Agente de IA")
	sb.WriteString("\n  " + header + "\n")
	sb.WriteString("  " + sDim.Render("Navegue com ↑ / ↓ ou digite o número [1-"+strconv.Itoa(len(m.tasks))+"] · Enter seleciona · q sai") + "\n\n")

	w := m.width
	if w <= 0 {
		w = 90
	}
	availW := w - 8
	if availW < 40 {
		availW = 40
	}

	for i, t := range m.tasks {
		selected := i == m.taskCursor
		cursor := "   "
		titleStyle := sText
		if selected {
			cursor = sAccent.Render(" ▌ ")
			titleStyle = sBold
		}

		numBadge := sDim.Render(fmt.Sprintf("[%d] ", i+1))
		if selected {
			numBadge = sCyan.Bold(true).Render(fmt.Sprintf("[%d] ", i+1))
		}

		dueChip := ""
		if t.Due.IsZero() {
			dueChip = chip("sem prazo", ToneNeutral)
		} else {
			label, tone := dueLabel(t.Due)
			dueChip = chip(label, tone)
		}

		// Linha 1: Título completo + badge de prazo
		titleText := t.Title
		pfx := cursor + numBadge
		pfxW := lipgloss.Width(pfx)
		dueW := lipgloss.Width(dueChip)
		gapW := availW - pfxW - lipgloss.Width(titleText) - dueW
		if gapW < 2 {
			gapW = 2
		}

		line1 := pfx + titleStyle.Render(titleText) + strings.Repeat(" ", gapW) + dueChip
		sb.WriteString(line1 + "\n")

		// Linha 2: Disciplina · Professor · Anexos
		var meta []string
		meta = append(meta, t.Course)
		if t.Professor != "" {
			meta = append(meta, "Prof. "+t.Professor)
		}
		if len(t.Materials) > 0 {
			meta = append(meta, fmt.Sprintf("📎 %s", plural(len(t.Materials), "anexo", "anexos")))
		}
		metaLine := cursor + "    " + sDim.Render(strings.Join(meta, "  ·  "))
		sb.WriteString(metaLine + "\n")

		// Se selecionado, mostra prévia da pasta do GitHub
		if selected {
			repoDir, nextFolder := ai.FindCourseRepo(t.Course, t.Title)
			home, _ := filepath.Abs("/home/kellyson")
			shortRepo := repoDir
			if strings.HasPrefix(repoDir, home) {
				shortRepo = "~" + strings.TrimPrefix(repoDir, home)
			}
			folderPreview := cursor + "    " + sCyan.Render("↳ ") + sFaint.Render("Pasta: "+shortRepo+"/"+nextFolder)
			sb.WriteString(folderPreview + "\n")
		}

		sb.WriteString("\n")
	}

	return sb.String()
}

func (m *pickerModel) viewSelectTool() string {
	var sb strings.Builder

	header := lipgloss.NewStyle().Bold(true).Foreground(cText).Background(cBrand).Padding(0, 1).Render("SUPACO") +
		"  " + sBold.Render("Escolha o Agente de IA")
	sb.WriteString("\n  " + header + "\n\n")

	if m.chosenTask != nil {
		cardTitle := sBold.Render("Atividade Selecionada:")
		taskTitle := sCyan.Bold(true).Render(m.chosenTask.Title)
		prof := ""
		if m.chosenTask.Professor != "" {
			prof = " · Prof. " + m.chosenTask.Professor
		}
		courseLine := sDim.Render(m.chosenTask.Course + prof)

		repoDir, nextFolder := ai.FindCourseRepo(m.chosenTask.Course, m.chosenTask.Title)
		home, _ := filepath.Abs("/home/kellyson")
		shortRepo := repoDir
		if strings.HasPrefix(repoDir, home) {
			shortRepo = "~" + strings.TrimPrefix(repoDir, home)
		}
		pathLine := sFaint.Render("Destino: " + shortRepo + "/" + nextFolder)

		cardContent := card(cardTitle+"\n"+taskTitle+"\n"+courseLine+"\n"+pathLine, 80, ToneInfo)
		sb.WriteString("  " + strings.ReplaceAll(cardContent, "\n", "\n  ") + "\n\n")
	}

	sb.WriteString("  " + sDim.Render("Selecione o agente para resolver no terminal (com bypass total de permissões):") + "\n\n")

	for i, tool := range m.tools {
		selected := i == m.toolCursor
		cursor := "   "
		nameStyle := sText
		if selected {
			cursor = sAccent.Render(" ▌ ")
			nameStyle = sBold
		}

		num := fmt.Sprintf("[%d] ", i+1)
		if selected {
			num = sCyan.Bold(true).Render(num)
		} else {
			num = sDim.Render(num)
		}

		status := sOK.Render("✓ instalado")
		if !tool.Available {
			status = sWarn.Render("✗ não localizado no PATH")
		}

		flagDesc := ""
		switch tool.ID {
		case ai.ToolAgy:
			flagDesc = sDim.Render("agy --dangerously-skip-permissions -i")
		case ai.ToolClaude:
			flagDesc = sDim.Render("claude --dangerously-skip-permissions")
		case ai.ToolCodex:
			flagDesc = sDim.Render("codex --dangerously-bypass-approvals-and-sandbox")
		}

		l1 := cursor + num + nameStyle.Render(tool.Name) + "  " + status
		l2 := cursor + "    " + flagDesc
		sb.WriteString(l1 + "\n" + l2 + "\n\n")
	}

	sb.WriteString("  " + sDim.Render("Enter inicia o agente · Esc/Backspace volta · q sai") + "\n")
	return sb.String()
}

// SelectTaskAndTool roda o seletor interativo Bubble Tea e devolve a escolha
func SelectTaskAndTool(tasks []api.Task, defaultTool ai.Tool, diaries []api.Diary) (*PickerResult, error) {
	if len(tasks) == 0 {
		return &PickerResult{Canceled: true}, nil
	}

	model := NewPickerModel(tasks, defaultTool, diaries)
	p := tea.NewProgram(model)
	finalModel, err := p.Run()
	if err != nil {
		return nil, err
	}

	m, ok := finalModel.(*pickerModel)
	if !ok || m.canceled || m.chosenTask == nil {
		return &PickerResult{Canceled: true}, nil
	}

	return &PickerResult{
		Task:     *m.chosenTask,
		Tool:     m.chosenTool,
		Canceled: false,
	}, nil
}
