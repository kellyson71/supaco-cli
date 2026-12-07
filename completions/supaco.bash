# bash completion for supaco — https://github.com/kellyson71/supaco-cli
_supaco() {
    local cur prev
    cur="${COMP_WORDS[COMP_CWORD]}"
    prev="${COMP_WORDS[1]}"
    local cmds="hoje semana faltar faltas horario modo notas atividades resolver vigiar entregar notificar barra status perfil msgs google doc ilha limpar-cache logout version help"
    if [[ $COMP_CWORD -eq 1 ]]; then
        COMPREPLY=($(compgen -W "$cmds" -- "$cur"))
        return
    fi
    local sub=""
    case "$prev" in
        horario)  sub="confirmar ignorar aplicar hora" ;;
        modo)     sub="zueira serio" ;;
        vigiar)   sub="sync agora retomar ignorar restaurar adiar abrir classroom terminal nemo live status stats stop retry logs config service help" ;;
        entregar) sub="script --enviar" ;;
        barra)    sub="--texto --json" ;;
        google)   sub="login status logout config" ;;
        ilha)     sub="install uninstall" ;;
        hoje|semana|faltar|faltas|notas|atividades|status|perfil|msgs) sub="-r" ;;
    esac
    [[ $COMP_CWORD -eq 2 ]] && COMPREPLY=($(compgen -W "$sub" -- "$cur"))
}
complete -F _supaco supaco
