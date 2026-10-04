package api

import (
	"testing"
	"time"
)

func TestDetectAndApplyShift(t *testing.T) {
	// SUAP diz segunda; as aulas acontecem às terças. Hoje: quinta 2025-10-30.
	d := Diary{ID: 7, Disciplina: DiaryDisciplina{Sigla: "TEC.9", Descricao: "Redes"},
		Boletim:  &BoletimEntry{Disciplina: "TEC.9 - Redes"},
		Horarios: []DiaryHorario{{Dia: "Segunda", Horario: "13:00 - 14:30"}}}
	var aulas []Aula
	for _, day := range []string{"2025-10-07", "2025-10-14", "2025-10-21", "2025-10-28"} { // terças
		aulas = append(aulas, Aula{Data: day, Disciplina: "TEC.9 - Redes"})
	}
	now := time.Date(2025, 10, 30, 9, 0, 0, 0, time.Local)
	shifts := DetectShifts([]Diary{d}, aulas, now, time.Time{})
	if len(shifts) != 1 || shifts[0].From != 1 || shifts[0].To != 2 {
		t.Fatalf("shifts = %+v", shifts)
	}
	ds := []Diary{d}
	ap := ApplyShifts(ds, shifts, map[string]ShiftDecision{shifts[0].Key(): {Status: "confirmed", Start: "13:30"}})
	if len(ap) != 1 || ap[0].Status != "confirmed" || ap[0].EffStart != "13:30" || ap[0].EffEnd != "15:00" {
		t.Errorf("situação: %+v", ap)
	}
	if ds[0].Horarios[0].Dia != "Terça" || ds[0].Horarios[0].Horario != "13:30 - 15:00" || len(ds[0].Moved) != 1 {
		t.Errorf("não aplicou: %+v", ds[0])
	}
	if d.Horarios[0].Dia != "Segunda" {
		t.Error("o diário original não pode ser alterado")
	}
}

func TestNoShiftWhenClassesMatchSchedule(t *testing.T) {
	d := Diary{ID: 1, Boletim: &BoletimEntry{Disciplina: "TEC.9 - Redes"}, Disciplina: DiaryDisciplina{Sigla: "TEC.9"},
		Horarios: []DiaryHorario{{Dia: "Terça", Horario: "13:00 - 14:30"}}}
	var aulas []Aula
	for _, day := range []string{"2025-10-07", "2025-10-14", "2025-10-21", "2025-10-28"} {
		aulas = append(aulas, Aula{Data: day, Disciplina: "TEC.9 - Redes"})
	}
	if s := DetectShifts([]Diary{d}, aulas, time.Date(2025, 10, 30, 9, 0, 0, 0, time.Local), time.Time{}); len(s) != 0 {
		t.Errorf("%+v", s)
	}
}
