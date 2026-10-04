# Completions for supaco
# https://github.com/kellyson71/supaco-cli

complete -c supaco -f

complete -c supaco -n '__fish_use_subcommand' -a hoje      -d 'Aulas de hoje'
complete -c supaco -n '__fish_use_subcommand' -a semana    -d 'Grade da semana'
complete -c supaco -n '__fish_use_subcommand' -a faltas    -d 'Frequencia e limite de faltas'
complete -c supaco -n '__fish_use_subcommand' -a notas     -d 'Notas e medias do semestre'
complete -c supaco -n '__fish_use_subcommand' -a status    -d 'Resumo rapido (IRA, hoje, alertas)'
complete -c supaco -n '__fish_use_subcommand' -a perfil    -d 'Perfil academico e progresso do curso'
complete -c supaco -n '__fish_use_subcommand' -a msgs      -d 'Mensagens nao lidas'
complete -c supaco -n '__fish_use_subcommand' -a atividades -d 'Tarefas do Classroom e avaliacoes do SUAP'
complete -c supaco -n '__fish_use_subcommand' -a google    -d 'Conectar o Google Classroom'
complete -c supaco -n '__fish_seen_subcommand_from google' -a 'login logout config'
complete -c supaco -n '__fish_use_subcommand' -a limpar-cache -d 'Apagar dados salvos'
complete -c supaco -n '__fish_use_subcommand' -a logout    -d 'Remover sessao e cache'
complete -c supaco -n '__fish_use_subcommand' -a help      -d 'Mostrar ajuda'
