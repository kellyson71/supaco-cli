package zueira

import (
	"fmt"
	"math"
	"time"
)

// Captions: texto que está dentro de cada meme do supaco-react (no terminal o meme é a legenda).
var Captions = map[string]string{
	"falte-aula-filho": "falte aula filho", "falte-meu-filho": "falte meu filho", "falte-amanha": "falte amanhã",
	"caralho": "caralho", "senhor-cinema": "puta que pariu, senhor cinema", "fim-nao-esta-proximo": "o fim não está próximo",
	"fim-esta-proximo": "o fim está próximo", "reflita": "reflita", "alem-do-infinito": "você foi além do infinito, bro",
	"arrogante": "arrogante", "nao-sobrou-nada": "não sobrou nada", "baixo-em-disposicao": "baixo em disposição", "to-cansado-pai": "to cansado, pai",
	"como-vamos-contar-pra-ele": "como vamos contar pra ele", "como-vou-me-adaptar": "como vou me adaptar a essa merda",
	"calma-meu-patrao": "calma meu patrão", "tragico": "trágico", "e-os-guri": "é os guri, não adianta",
	"probabilidade-fe": "1% de probabilidade, 99% de fé", "bom-argumento": "bom argumento, mas não muda", "vai-se-atrever": "vai se atrever?",
	"homem-de-fe": "homem de fé", "evento-canonico": "é o evento canônico, não tem jeito", "chega-acabou-a-graca": "chega, acabou a graça",
	"quem-nao-arrisca": "quem não arrisca não petisca", "nao-ha-razoes-pra-sorrir": "não há razões pra sorrir", "eu-faria-esse-acordo": "eu faria esse acordo",
}

type line func(f Facts) string

func pct(v float64) int { return int(math.Round(v * 100)) }
func avg(f Facts) int   { return int(math.Round(f.Avg)) }

func em(d int) string {
	switch d {
	case 0:
		return "no mesmo dia"
	case 1:
		return "no dia seguinte"
	}
	return fmt.Sprintf("em %d dias", d)
}

func s(text string) line { return func(Facts) string { return text } }

var lines = map[Reason][]line{
	Folga: {
		func(f Facts) string { return fmt.Sprintf("pode. %d faltas sobrando, tá rico", f.Left) },
		s("falta aí. ninguém vai notar, nem você notava quando ia"),
		s("a cama venceu por w.o."),
		func(f Facts) string { return fmt.Sprintf("%d faltas no bolso. dinheiro parado não rende", f.Left) },
		s("vai na fé. a fé de que o professor não passa nada importante hoje"),
		s("pode faltar sim. eu não vi nada"),
	},
	Sobra: {
		func(f Facts) string {
			return fmt.Sprintf("restam %d aulas e você tem %d faltas. dá pra sumir até o fim. não tô recomendando, tô informando", f.Remaining, f.Left)
		},
		func(f Facts) string {
			return fmt.Sprintf("%d faltas pra %d aulas. matematicamente você já pode ir embora", f.Left, f.Remaining)
		},
		s("dá pra faltar o resto do semestre e ainda passar por frequência. o sistema tem falhas"),
	},
	RetaFinal: {
		s("falta não acumula pro semestre que vem. gasta"),
		func(f Facts) string {
			return fmt.Sprintf("%s pro fim e %d faltas sobrando. vai levar pra onde?", plural(f.WeeksLeft, "semana", "semanas"), f.Left)
		},
		s("fim de semestre com falta sobrando. ir pra aula é quase desperdício"),
	},
	NotaBoa: {
		func(f Facts) string { return fmt.Sprintf("média %d e falta sobrando. vai faltar por esporte", avg(f)) },
		func(f Facts) string {
			return fmt.Sprintf("com média %d você vai pra aula fazer o quê, humilhar?", avg(f))
		},
		func(f Facts) string { return fmt.Sprintf("média %d. pode faltar, o professor até descansa", avg(f)) },
	},
	Cansado: {
		func(f Facts) string { return fmt.Sprintf("%d aulas no dia. uma a menos é autocuidado", f.DayLessons) },
		func(f Facts) string {
			return fmt.Sprintf("%d aulas no mesmo dia. faltar uma é questão de saúde pública", f.DayLessons)
		},
		func(f Facts) string {
			return fmt.Sprintf("%d aulas. quem montou esse horário te odeia, revida", f.DayLessons)
		},
	},
	Comeco: {
		func(f Facts) string {
			return fmt.Sprintf("pode, mas o semestre tá em %d%%. vai queimar falta agora?", pct(f.Progress))
		},
		s("dá. só lembra que no fim do semestre você vai querer essas faltas de volta"),
		func(f Facts) string {
			return fmt.Sprintf("%d%% do semestre e já querendo faltar. respeito, mas guarda umas", pct(f.Progress))
		},
		s("pode. mas falta no começo é igual gastar o décimo terceiro em janeiro"),
	},
	SemNota: {
		s("nem tem nota ainda. você não sabe se é gênio ou se tá ferrado. descobre antes de faltar"),
		s("sem nota lançada. faltar agora é jogar sem ver o placar"),
		s("pode, mas sem nota nenhuma você tá apostando no escuro"),
	},
	NotaBaixa: {
		func(f Facts) string {
			return fmt.Sprintf("média %d. você não tá em posição de faltar, tá em posição de sentar na frente", avg(f))
		},
		func(f Facts) string {
			return fmt.Sprintf("com %d de média, essa aula é o que te separa da prova final", avg(f))
		},
		func(f Facts) string {
			return fmt.Sprintf("falta até sobra. o que não sobra é nota: média %d", avg(f))
		},
		func(f Facts) string { return fmt.Sprintf("média %d e querendo faltar. a audácia", avg(f)) },
	},
	Prova: {
		func(f Facts) string {
			return fmt.Sprintf("tem avaliação %s. se faltar, a revisão vai ser na base da oração", em(f.ExamIn))
		},
		func(f Facts) string {
			return fmt.Sprintf("avaliação %s. vai que o professor solta um \"isso cai\"", em(f.ExamIn))
		},
		func(f Facts) string {
			return fmt.Sprintf("avaliação %s e você pensando em faltar. corajoso", em(f.ExamIn))
		},
	},
	Limite: {
		func(f Facts) string {
			if f.After == 0 {
				return "se faltar essa, zera. última ficha do fliperama"
			}
			return fmt.Sprintf("falta essa e sobra %d. vida no fio da navalha", f.After)
		},
		func(f Facts) string { return fmt.Sprintf("falta e fica com %d. depois não vem chorar", f.After) },
		func(f Facts) string {
			return fmt.Sprintf("sobra %d se faltar. o você do futuro vai te odiar", f.After)
		},
		func(f Facts) string { return fmt.Sprintf("tecnicamente dá. sobra %d. eu só trabalho aqui", f.After) },
	},
	GastandoRapido: {
		func(f Facts) string {
			u := 0.0
			if f.Limit > 0 {
				u = float64(f.Used) / float64(f.Limit)
			}
			return fmt.Sprintf("%d%% das faltas em %d%% do semestre. nesse ritmo não chega no fim", pct(u), pct(f.Progress))
		},
		s("tá gastando falta igual salário no dia 5"),
		func(f Facts) string {
			return fmt.Sprintf("%d faltas com %d%% do semestre. calma, não é corrida", f.Used, pct(f.Progress))
		},
	},
	DuasSeguidas: {
		s("faltou a última também. duas seguidas já é sumiço"),
		s("você faltou a última. mais uma e o professor acha que você trancou"),
		s("segunda falta seguida. a turma já tá fazendo bolão se você volta"),
	},
	Cara: {
		func(f Facts) string { return fmt.Sprintf("essa custa %d faltas de uma vez. cara, hein", f.Cost) },
		func(f Facts) string {
			return fmt.Sprintf("%d aulas seguidas, %d faltas numa tacada. pensa", f.Cost, f.Cost)
		},
	},
	Precisa: {
		func(f Facts) string {
			return fmt.Sprintf("precisa de %s na %s pra fechar 60. e quer faltar. ousado", gradeStr(f.Need), f.NeedSigla)
		},
		func(f Facts) string {
			return fmt.Sprintf("tá precisando de %s na %s. a aula é meio que o tutorial", gradeStr(f.Need), f.NeedSigla)
		},
		func(f Facts) string {
			return fmt.Sprintf("%s na %s não vem de graça. vai pra aula", gradeStr(f.Need), f.NeedSigla)
		},
	},
	PrecisaPouco: {
		func(f Facts) string {
			if f.Need == 0 {
				return "a etapa já fechou em 60 sem a próxima prova. pode sumir"
			}
			return fmt.Sprintf("só precisa de %s na %s. dá pra tirar isso dormindo, então dorme", gradeStr(f.Need), f.NeedSigla)
		},
		func(f Facts) string {
			if f.Need == 0 {
				return fmt.Sprintf("nem precisa da %s pra passar na etapa. vai pra aula fazer o quê", f.NeedSigla)
			}
			return fmt.Sprintf("faltam %s pontos na %s pra fechar a etapa. tá ganho, pode sumir", gradeStr(f.Need), f.NeedSigla)
		},
	},
	Tarefa: {
		s("tem tarefa do classroom pra esse dia. faltar e não entregar é combo"),
		func(f Facts) string { return fmt.Sprintf("\"%s\" vence nesse dia. só avisando", f.Task) },
	},
	AulaUnica: {
		s("única aula do dia. vai sair de casa só pra isso?"),
		s("uma aula só. a passagem custa mais que o aprendizado"),
		s("se arrumar todo pra uma aula. pensa na logística"),
	},
	Cedo: {
		func(f Facts) string { return fmt.Sprintf("aula às %s. isso nem deveria ser legal", f.Start) },
		func(f Facts) string {
			return fmt.Sprintf("%s da manhã. seu corpo vai, sua alma fica na cama", f.Start)
		},
	},
	Sextou: {
		s("última de sexta. o professor também não quer estar lá"),
		s("sexta nesse horário. a sala vai estar vazia de qualquer jeito"),
	},
	Vicio: {
		func(f Facts) string {
			return fmt.Sprintf("você já faltou %d%% das %s. virou tradição", pct(f.WeekdayPct), f.Weekday)
		},
		func(f Facts) string {
			return fmt.Sprintf("pelo histórico, %s é seu dia oficial de faltar. só registrando", f.Weekday)
		},
	},
	ProfRelaxado: {
		func(f Facts) string {
			return fmt.Sprintf("o professor só lançou %d de %d aulas. se nem ele registra, quem sou eu", f.ProfDone, f.ProfExpected)
		},
		s("esse professor lança chamada quando lembra. arrisca"),
	},
	Sequencia: {
		func(f Facts) string {
			return fmt.Sprintf("%d dias seguidos sem faltar. vai quebrar isso agora?", f.Streak)
		},
		func(f Facts) string {
			return fmt.Sprintf("sequência de %d dias. o duolingo ficaria orgulhoso. não estraga", f.Streak)
		},
	},
	ZerouR: {
		s("não. senta lá. presença agora é igual boleto: obrigatória"),
		s("acabou o crédito. se faltar reprova e eu vou rir"),
		s("zero faltas sobrando. gastou tudo, agora aguenta"),
		func(f Facts) string {
			return fmt.Sprintf("nem pensa. %s já te deu todas as chances que tinha", f.Name)
		},
	},
	EstourouR: {
		func(f Facts) string {
			return fmt.Sprintf("%s além do limite. speedrun de reprovação any%%", plural(-f.Left, "falta", "faltas"))
		},
		s("você já passou do limite. tá indo por esporte agora"),
		func(f Facts) string {
			return fmt.Sprintf("limite? ficou %d pra trás. vai lá ver se o professor esquece", -f.Left)
		},
	},
}

var reasonMemes = map[Reason][]string{
	Folga:          {"falte-aula-filho", "falte-meu-filho", "eu-faria-esse-acordo", "quem-nao-arrisca"},
	Sobra:          {"falte-meu-filho", "baixo-em-disposicao", "eu-faria-esse-acordo", "falte-aula-filho"},
	RetaFinal:      {"fim-esta-proximo", "falte-aula-filho", "eu-faria-esse-acordo"},
	NotaBoa:        {"arrogante", "eu-faria-esse-acordo"},
	Cansado:        {"to-cansado-pai", "baixo-em-disposicao", "como-vou-me-adaptar"},
	PrecisaPouco:   {"arrogante", "falte-meu-filho", "eu-faria-esse-acordo"},
	AulaUnica:      {"baixo-em-disposicao", "falte-aula-filho", "eu-faria-esse-acordo"},
	Cedo:           {"to-cansado-pai", "como-vou-me-adaptar", "nao-ha-razoes-pra-sorrir", "baixo-em-disposicao"},
	Sextou:         {"falte-meu-filho", "baixo-em-disposicao", "quem-nao-arrisca"},
	ProfRelaxado:   {"falte-aula-filho", "falte-meu-filho", "quem-nao-arrisca"},
	Comeco:         {"fim-nao-esta-proximo", "calma-meu-patrao", "como-vou-me-adaptar", "reflita"},
	SemNota:        {"calma-meu-patrao", "quem-nao-arrisca", "fim-nao-esta-proximo"},
	NotaBaixa:      {"tragico", "e-os-guri", "senhor-cinema", "nao-ha-razoes-pra-sorrir", "caralho"},
	Prova:          {"vai-se-atrever", "bom-argumento", "evento-canonico", "homem-de-fe", "senhor-cinema"},
	Limite:         {"probabilidade-fe", "vai-se-atrever", "homem-de-fe", "reflita", "quem-nao-arrisca"},
	GastandoRapido: {"calma-meu-patrao", "como-vamos-contar-pra-ele", "caralho", "chega-acabou-a-graca"},
	DuasSeguidas:   {"calma-meu-patrao", "vai-se-atrever", "chega-acabou-a-graca", "reflita"},
	Cara:           {"vai-se-atrever", "reflita", "senhor-cinema"},
	Precisa:        {"e-os-guri", "probabilidade-fe", "homem-de-fe", "senhor-cinema", "reflita"},
	Tarefa:         {"bom-argumento", "evento-canonico", "vai-se-atrever"},
	Vicio:          {"calma-meu-patrao", "tragico", "caralho", "reflita"},
	Sequencia:      {"vai-se-atrever", "arrogante", "reflita"},
	ZerouR:         {"nao-sobrou-nada", "bom-argumento", "e-os-guri", "evento-canonico", "chega-acabou-a-graca", "como-vamos-contar-pra-ele"},
	EstourouR:      {"alem-do-infinito", "como-vamos-contar-pra-ele", "tragico", "e-os-guri", "nao-ha-razoes-pra-sorrir", "chega-acabou-a-graca"},
}

var mood = map[Verdict][]string{
	Pode:      {"falte-aula-filho", "falte-meu-filho", "baixo-em-disposicao", "to-cansado-pai", "arrogante", "eu-faria-esse-acordo", "quem-nao-arrisca"},
	Depende:   {"reflita", "senhor-cinema", "caralho", "calma-meu-patrao", "vai-se-atrever", "probabilidade-fe", "homem-de-fe", "quem-nao-arrisca"},
	MelhorNao: {"reflita", "senhor-cinema", "caralho", "nao-sobrou-nada", "e-os-guri", "bom-argumento", "tragico", "evento-canonico", "chega-acabou-a-graca"},
	Zerou:     {"nao-sobrou-nada", "alem-do-infinito", "caralho", "senhor-cinema", "bom-argumento", "e-os-guri", "como-vamos-contar-pra-ele", "evento-canonico", "chega-acabou-a-graca"},
	Estourou:  {"alem-do-infinito", "nao-sobrou-nada", "caralho", "senhor-cinema", "como-vamos-contar-pra-ele", "tragico", "e-os-guri", "nao-ha-razoes-pra-sorrir", "chega-acabou-a-graca"},
}

// Lines devolve todas as frases de um motivo, já preenchidas com os fatos.
func Lines(r Reason, f Facts) []string {
	out := make([]string, len(lines[r]))
	for i, fn := range lines[r] {
		out[i] = fn(f)
	}
	return out
}

func memePool(r Reason, v Verdict, tomorrow bool) []string {
	var list []string
	if tomorrow && v == Pode {
		list = append(list, "falte-amanha")
	}
	list = append(list, reasonMemes[r]...)
	list = append(list, mood[v]...)
	seen := map[string]bool{}
	var out []string
	for _, m := range list {
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out
}

// Seen guarda o que já apareceu (mais recente primeiro) para não repetir ao pedir "outra".
type Seen struct{ Memes, Lines []string }

func indexOf(list []string, v string) int {
	for i, x := range list {
		if x == v {
			return i
		}
	}
	return -1
}

func pickFresh(list []string, start int, avoid []string) string {
	for i := 0; i < len(list); i++ {
		c := list[(start+i)%len(list)]
		if indexOf(avoid, c) < 0 {
			return c
		}
	}
	best := list[0]
	for _, c := range list {
		if indexOf(avoid, c) > indexOf(avoid, best) {
			best = c
		}
	}
	return best
}

func hash(str string) uint32 {
	var h uint32
	for _, c := range str {
		h = h*31 + uint32(c)
	}
	return h
}

func mix(n uint32) uint32 {
	n = (n ^ (n >> 16)) * 0x45d9f3b
	n = (n ^ (n >> 16)) * 0x45d9f3b
	return n ^ (n >> 16)
}

// Say escolhe frase e meme da decisão. `roll` troca por outra opção, fugindo das já vistas.
func Say(d Decision, now time.Time, roll int, seen Seen) (line, meme string) {
	day := uint32(now.Unix() / 86400)
	ls := Lines(d.Main, d.Facts)
	tomorrow := d.Target.DaysAhead == 1 && (d.Main == Folga || d.Main == Sobra)
	pool := memePool(d.Main, d.Verdict, tomorrow)
	own := len(reasonMemes[d.Main])
	if tomorrow && d.Verdict == Pode {
		own++
	}
	if own < 1 {
		own = 1
	}
	h := mix(day*7919 + hash(fmt.Sprint(d.Target.D.ID)+string(d.Main)) + uint32(roll)*104729)
	return pickFresh(ls, int(mix(h+1)%uint32(len(ls))), seen.Lines), pickFresh(pool, int(h%uint32(own)), seen.Memes)
}
