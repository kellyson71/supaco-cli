# Atividades: revisão e contrato de confiabilidade

Revisão de 28/10/2026. Abrange CLI, monitor, Dynamic Island, userscript de entrega,
API pessoal e painel React. A árvore do CLI já continha alterações locais antes da revisão.

## Problemas encontrados e mudanças

- **O aviso desaparecia ao vencer.** Go, QML e React agora preservam a fase `overdue`.
  Atividades sem resolução também entram nos alertas de proximidade e atraso.
- **Rede/autenticação bloqueavam o relógio.** O ciclo de consultas roda separadamente;
  a cada 30 segundos o monitor avalia os prazos conhecidos e publica um heartbeat.
  Sem Google, os lembretes continuam, mas o estado remoto continua explicitamente incerto.
- **Habilitar a ilha silenciava o canal de reserva.** Alertas críticos também usam
  notificações de desktop quando `vigiar_notify` está habilitado. Falhas ficam em uma
  fila persistente; o monitor tenta novamente. Avisos superados ou de atividades
  entregues/ignoradas são descartados, sem repetir sucessos.
- **Autenticação vencida podia ficar escondida.** A ilha usa um cartão de reconexão
  prioritário. O relógio da interface permanece ativo, mesmo sem atividade pronta.
- **Adiamento consumia a última chamada.** A abertura automática tem marcador próprio;
  o fim do adiamento pode dispará-la. Adiar antes do prazo nunca esconde o vencimento.
  Falha de entrega remove o adiamento, reexibindo a pendência.
- **Mudança de prazo reaproveitava fases antigas.** Reinicia os marcadores de lembrete,
  abertura e adiamento. Consultas truncadas pela paginação agora falham explicitamente,
  evitando apagar atividades como se tivessem sido removidas pelo professor.
- **PC offline continuava verde.** O React considera heartbeat de até dois minutos,
  autenticação, erros e idade das consultas. Mantém o último retrato com indicação de
  indisponibilidade e atualiza periodicamente, inclusive sem comandos em andamento.
- **Pedidos podiam duplicar ou ficar presos.** Um slot por atividade e gravações
  condicionais por ETag protegem criação, aquisição e conclusão. Pedidos aguardando
  mais de 15 minutos expiram; execução sem conclusão por 20 minutos vira falha visível.
  O número da tentativa impede uma resposta antiga de encerrar uma tentativa nova.
  Falha de aquisição nunca executa a entrega. Não há reenvio automático de execução incerta.
- **Entregas concorrentes disputavam o navegador/userscript.** Uma trava local protege
  o fluxo entre CLI, ilha, abertura automática e comandos da web.
- **Retratos antigos podiam sobrescrever novos.** Envios locais são serializados e a
  API usa timestamp e ETag. Falha ao ler um arquivo não o marca como enviado.
- **Navegação e informação insuficientes.** Sidebar exclusiva do dono, indicador de
  atenção, radar de sete dias, próximo passo, leitura de enunciado/material, falha
  visível com dados em cache e nova tentativa disponível para comandos encerrados.
  A métrica de execução da IA deixou de ser chamada de porcentagem de acerto.

## Comportamento esperado

| Situação | Comportamento |
| --- | --- |
| Data recomendada, entrega pronta | Cartão persistente de revisão/entrega |
| 24 h, 3 h, 1 h e vencimento | Lembrete por transição, com tentativa persistida se o desktop falhar |
| Prazo próximo, sem arquivos prontos | Cartão com abertura da atividade, sem oferecer envio vazio |
| Prazo passou | Pendência continua na ilha e no painel |
| Token não pode ser renovado | Reconexão em destaque; relógio local continua |
| Notebook suspenso/desligado | Não há entrega nem aviso local durante a indisponibilidade; na volta o relógio reavalia o estado |
| Pedido via React | Aguardando → execução adquirida → confirmação ou falha explícita |
| Entrega não confirmada | Não apresentar como sucesso e não reenviar silenciosamente |

A confirmação de envio continua sendo o estado `TURNED_IN` consultado na API do
Classroom. A automação do navegador depende de sessão Google, perfil correto e
userscript instalado. O endpoint `turnIn` do Google tem restrição de associação ao
projeto que criou a atividade/anexo; não substitui genericamente esse fluxo.

## Validação

- `go test -race ./...` no CLI.
- `npm run test:activities` no React (Node com suporte a TypeScript e mock de módulos).
- TypeScript do frontend e da API; build de produção.
- Parsing dos QML e teste comparando as fases do QML e React.
- Navegador com dados simulados: desktop/mobile, conta dona/outra matrícula,
  pedido aguardando e heartbeat vencido. Nenhuma atividade real é enviada no teste.

Os testes da API substituem SUAP/Blob por implementações controladas para verificar
concorrência, expiração e autorização. Não certificam disponibilidade da produção,
permissões do Blob real ou o DOM atual do Classroom.

## Publicação e limites

CLI e API devem ser atualizados juntos: o protocolo de atualização de comandos agora
inclui `at`, que identifica a tentativa. Um CLI antigo será recusado pela nova API
em vez de executar sem aquisição válida. O React e a API exigem publicação no projeto
web para aparecerem na versão hospedada.

Acesso à página é autorizado no servidor pela matrícula obtida do SUAP e comparada
com `SUPACO_PESSOAL_MATRICULA`; esconder o ícone não é o controle de acesso.

Ainda não há um serviço independente que avise quando o próprio computador está
completamente desligado. Esse é o próximo investimento para cobrir prazos fora da
sessão desktop: agendador remoto e canal de push com consentimento. Um token de
refresh também pode ser revogado sem previsão; não se deve prometer validade infinita
ou inferir seu vencimento a partir da validade curta do access token.

## Próximas ideias

1. **Comprovante de entrega:** guardar horário confirmado, identificador da submissão
   e hashes dos anexos, distinguindo confirmação de observação posterior de uma nota.
2. **Modo viagem:** agenda remota com Web Push para os dias em que o PC ficará desligado.
3. **Revisão de cinco minutos:** checklist por tipo de atividade, com perguntas para o
   aluno explicar a solução e identificar partes que precisa estudar antes de enviar.
4. **Radar de carga:** combinar prazo, esforço estimado pelo aluno e horários livres,
   sugerindo blocos de estudo e antecipação de entregas.
5. **Simulador de incidentes:** exercitar token revogado, suspensão, perda de rede e
   falha do navegador numa conta de teste, mostrando quais canais receberam o aviso.

Referências: https://developers.google.com/identity/protocols/oauth2/
e https://developers.google.com/workspace/classroom/reference/rest/v1/courses.courseWork.studentSubmissions/turnIn
