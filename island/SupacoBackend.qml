import QtQuick
import Quickshell
import Quickshell.Io
import qs.services
import qs.modules.common

// Local-only Supaco backend, loaded by IslandEvents when this file exists (see supacoAvailable there).
// Nothing is polled: the `supaco` monitor rewrites island.json only when something changes and inotify wakes us.
Scope {
    id: sup

    readonly property string home: Quickshell.env("HOME")
    readonly property string dir: Quickshell.env("SUPACO_DIR") || `${sup.home}/.config/supaco`

    property var state: ({})
    readonly property bool ready: (sup.state.v ?? 0) > 0
    readonly property var tasks: sup.state.tasks ?? []
    readonly property var ignored: sup.state.ignored ?? []
    // Late for over a week with nothing ready: out of the main list, one tap away
    readonly property var archived: sup.state.archived ?? []
    readonly property var solved: sup.state.solved ?? []
    readonly property var grades: sup.state.grades ?? []
    readonly property var events: sup.state.events ?? []
    readonly property string auth: sup.state.auth ?? "ok"
    readonly property bool autoResolve: sup.state.auto ?? false
    readonly property string agent: sup.agentFor(sup.state.tool ?? "claude")
    readonly property double lastSync: sup.state.lastSync ?? 0
    readonly property double nextCheck: sup.state.nextCheck ?? 0
    readonly property bool daemon: sup.state.daemon ?? false

    readonly property var running: sup.tasks.filter(t => t.run?.status === "running")
    readonly property int lateCount: sup.tasks.filter(t => t.due > 0 && t.due <= sup.now).length
    // Refreshed on every state change and by whoever is looking (see touch)
    property double now: Date.now()
    // Only a deadline that is still ahead and close: past ones live in the list, not on the island
    readonly property var soon: sup.tasks.find(t => t.due > sup.now && t.due - sup.now <= 2 * 3600000) ?? null
    readonly property int todayCount: sup.tasks.filter(t => t.due > sup.now && t.due - sup.now <= 24 * 3600000).length
    readonly property var next: sup.tasks.find(t => t.due > sup.now) ?? sup.tasks[0] ?? null

    // Planned delivery: rec (good day to deliver, a notification only), due (2 h left: the island
    // pins), last (30 min left: supaco sends by itself). Past the deadline nothing pins anymore.
    // "Depois" (snooze) hides it for a while.
    function askOf(t) {
        if (!t.due) return ""
        if (t.snooze && sup.now < t.snooze) return ""
        if (sup.now >= t.due) return ""
        if (sup.now >= (t.last || t.due - 30 * 60000)) return "last"
        if (sup.now >= (t.dueAsk || t.due - 2 * 3600000)) return "due"
        if (t.ready && t.rec && sup.now >= t.rec) return "rec"
        return ""
    }
    readonly property var askRank: ({ "": 0, "rec": 1, "due": 2, "last": 3, "overdue": 4 })
    // The most urgent delivery waiting for an answer; rec stays quiet, due and last take the island
    readonly property var ask: {
        if (sup.auth === "expired" || (sup.auth === "unlinked" && sup.tasks.length > 0))
            return { task: { id: "auth", title: "Classroom desconectado" }, level: "auth" }
        let best = null
        for (const t of sup.tasks) {
            const level = sup.askOf(t)
            if (!level || level === "rec") continue
            if (!best || sup.askRank[level] > sup.askRank[best.level] || (level === best.level && t.due < best.task.due))
                best = { task: t, level: level }
        }
        return best
    }
    readonly property var recommended: sup.tasks.find(t => sup.askOf(t) === "rec") ?? null

    // What earns a place on the island by itself, and the stamp that lets a dismissal stick until it changes
    readonly property bool live: sup.ready && (sup.running.length > 0 || sup.soon !== null || sup.auth === "expired" || sup.stopped)
    readonly property string stamp: `${sup.running.map(t => t.id).join(",")}:${sup.soon?.id ?? ""}:${sup.auth}`
    readonly property string askStamp: sup.ask ? `${sup.ask.task.id}:${sup.ask.level}` : ""

    property bool syncing: false
    property double lastSeq: -1

    function touch() {
        sup.now = Date.now()
        // Critical alerts remain discoverable until their underlying condition clears.
        if (sup.ask) IslandEvents.restoreIsland("supacoAsk")
        if (sup.auth === "expired" || sup.stopped) IslandEvents.restoreIsland("supaco")
    }

    function agentFor(tool) {
        return tool === "agy" ? "gemini" : tool === "codex" ? "codex" : "claude"
    }

    function kindIcon(kind) {
        switch (kind) {
            case "code":     return "code"
            case "doc":      return "description"
            case "slides":   return "co_present"
            case "quiz":     return "quiz"
            case "question": return "short_text"
            case "choice":   return "checklist"
            default:         return "assignment"
        }
    }

    function eventIcon(event) {
        switch (event?.kind) {
            case "new":       return sup.kindIcon(sup.tasks.find(t => t.id === event.taskId)?.kind ?? "")
            case "updated":   return "edit_calendar"
            case "due_soon":  return "alarm"
            case "turned_in": return "task_alt"
            case "graded":    return "grade"
            case "returned":  return "assignment_return"
            case "done":      return "check_circle"
            case "failed":    return "error"
            case "auth":      return "link_off"
            case "reconnect": return "link"
            case "start_ask":    return "play_circle"
            case "deliver_rec":
            case "deliver_due":  return "send"
            case "deliver_open": return "open_in_browser"
            case "deliver_ok":   return "task_alt"
            case "deliver_fail": return "error"
            case "suap_grade":   return "grade"
            default:          return "school"
        }
    }

    function eventTone(event) {
        switch (event?.kind) {
            case "due_soon":
            case "deliver_due":
            case "deliver_open":
            case "updated":   return "attention"
            case "failed":
            case "deliver_fail":
            case "auth":      return "error"
            case "graded":
            case "suap_grade": return sup.gradeTone(event)
            case "turned_in":
            case "deliver_ok":
            case "done":
            case "reconnect": return "success"
            default:          return "progress"
        }
    }

    // A grade below 60% of the maximum is not a celebration
    function gradeTone(event) {
        const match = String(event?.subtitle ?? "").match(/(\d+(?:[.,]\d+)?)\s*\/\s*(\d+(?:[.,]\d+)?)\s*$/)
        if (!match) return "success"
        const value = parseFloat(match[1].replace(",", ".")), max = parseFloat(match[2].replace(",", "."))
        return max > 0 && value / max < 0.6 ? "attention" : "success"
    }

    function eventLabel(event) {
        switch (event?.kind) {
            case "new":       return "Nova atividade"
            case "updated":   return "Atividade alterada"
            case "due_soon":  return "Prazo chegando"
            case "turned_in": return "Entregue"
            case "graded":    return "Nota lançada"
            case "returned":  return "Devolvida"
            case "done":      return "Resolução pronta"
            case "failed":    return "Resolução falhou"
            case "start_ask":    return "Ainda não comecei"
            case "deliver_rec":  return "Bom dia para entregar"
            case "deliver_due":  return "Entregar hoje"
            case "deliver_open": return "Abri a entrega"
            case "deliver_ok":   return "Entrega confirmada"
            case "deliver_fail": return "Entrega pendente"
            case "suap_grade":   return "Nota no SUAP"
            default:          return ""
        }
    }

    function toneColor(tone) {
        switch (tone) {
            case "attention": return IslandEvents.colorAttention
            case "error":     return IslandEvents.colorError
            case "success":   return IslandEvents.colorSuccess
            default:          return IslandEvents.colorProgress
        }
    }

    // "em 3 h", "amanhã 23:59", "atrasada há 2 dias"
    function dueText(due) {
        if (!due) return "sem prazo"
        const left = due - sup.now
        const hours = Math.abs(left) / 3600000
        if (left <= 0) {
            if (hours >= 48) return `atrasada há ${Math.floor(hours / 24)} dias`
            if (hours >= 1) return `atrasada há ${Math.floor(hours)} h`
            return "prazo acabou de vencer"
        }
        if (hours < 1) return `em ${Math.max(1, Math.round(left / 60000))} min`
        if (hours < 12) return `em ${Math.round(hours)} h`
        const date = new Date(due)
        const today = new Date(sup.now)
        const dayOf = d => new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime()
        const days = Math.round((dayOf(date) - dayOf(today)) / 86400000)
        const time = Qt.formatTime(date, "hh:mm")
        if (days === 0) return `hoje ${time}`
        if (days === 1) return `amanhã ${time}`
        if (days < 7) return `${["domingo", "segunda", "terça", "quarta", "quinta", "sexta", "sábado"][date.getDay()]} ${time}`
        return `${Qt.formatDate(date, "dd/MM")} ${time}`
    }

    function dueColor(task) {
        if (task.due > 0 && task.due <= sup.now) return IslandEvents.colorError
        if (task.due > 0 && task.due - sup.now <= 24 * 3600000) return IslandEvents.colorAttention
        return Appearance.colors.colOnLayer1
    }

    function agoText(time) {
        if (!time) return "nunca"
        const minutes = Math.floor((sup.now - time) / 60000)
        if (minutes < 1) return "agora"
        if (minutes < 60) return `há ${minutes} min`
        if (minutes < 1440) return `há ${Math.floor(minutes / 60)} h`
        return `há ${Math.floor(minutes / 1440)} d`
    }

    function gradeText(grade) {
        const value = Number.isInteger(grade.grade) ? grade.grade : grade.grade.toFixed(1)
        return grade.max > 0 ? `${value}/${grade.max}` : `${value}`
    }

    // The monitor publishes its next check; long past it means the monitor is gone
    readonly property bool stopped: sup.ready && (!sup.daemon || (sup.state.heartbeat ? sup.now - sup.state.heartbeat > 120000 : (sup.nextCheck > 0 && sup.now - sup.nextCheck > 5 * 60000)))

    function run(args) {
        Quickshell.execDetached(["sh", "-c", 'PATH="$HOME/.local/bin:$PATH" exec supaco "$@"', "supaco", ...args])
    }

    // The full window (supaco janela): activities, reviewer, prompt and settings
    function openDesk() { sup.run(["janela"]) }

    function sync() {
        sup.syncing = true
        syncGuard.restart()
        sup.run(["vigiar", "sync"])
    }
    function resolve(id) { sup.run(["vigiar", "agora", id]) }
    function stop(id) { sup.run(["vigiar", "stop", id]) }
    function retry(id) { sup.run(["vigiar", "retry", id]) }
    function openResult(id) { sup.run(["vigiar", "abrir", id]) }
    function openFolder(id) { sup.run(["vigiar", "nemo", id]) }
    function openTerminal(id) { sup.run(["vigiar", "terminal", id]) }
    // Classroom lives in the school's Chrome profile, which only the supaco binary knows how to pick
    function openClassroom(id) { sup.run(["vigiar", "classroom", id]) }
    // Publishes the folder, opens the activity and lets the userscript attach the link
    function deliver(id) { sup.run(["entregar", id]) }
    // "Enviar": same, but the userscript also clicks Entregar; the card hides while it runs
    function send(id) {
        sup.run(["vigiar", "adiar", id, "20m"])
        sup.run(["entregar", id, "--enviar"])
    }
    // "Revisar e enviar": attaches and stops before Entregar
    function review(id) {
        sup.run(["vigiar", "adiar", id, "20m"])
        sup.run(["entregar", id])
    }
    function snooze(id) { sup.run(["vigiar", "adiar", id, "30m"]) }
    // Reopens the Claude conversation the activity was solved in, in a new terminal window
    function resume(id) { sup.run(["vigiar", "retomar", id]) }
    // Opens a terminal window on the live transcript of a resolution
    function watch(id) { sup.run(["vigiar", "live", id]) }
    function ignore(id) { sup.run(["vigiar", "ignorar", id]) }
    function restore(id) { sup.run(["vigiar", "restaurar", id]) }
    function setAuto(on) { sup.run(["vigiar", "config", "auto", on ? "on" : "off"]) }
    function login() { sup.run(["google", "login"]) }
    function startMonitor() { sup.run(["vigiar", "service", "install"]) }

    // Keeps the delivery card honest (snooze ending, 22h arriving) while something is close to its deadline
    Timer {
        interval: 30000
        repeat: true
        running: sup.ready
        onTriggered: sup.touch()
    }

    Timer {
        id: syncGuard
        interval: 20000
        onTriggered: sup.syncing = false
    }

    function apply(text) {
        let parsed = null
        try {
            parsed = JSON.parse(text)
        } catch (e) {
            return
        }
        const first = sup.lastSeq < 0
        sup.now = Date.now()
        sup.syncing = false
        sup.state = parsed
        sup.touch()

        const newest = sup.events[0] ?? null
        if (!newest) {
            sup.lastSeq = 0
            return
        }
        // On shell start only an event that just happened is news; older ones were already seen
        const isNews = newest.seq > sup.lastSeq && (!first || sup.now - newest.at < 90000)
        const before = sup.lastSeq
        sup.lastSeq = newest.seq
        if (!isNews) return
        for (const event of [...sup.events].reverse()) {
            if (event.seq <= before || (first && event !== newest)) continue
            IslandEvents.logEvent(["failed", "auth"].includes(event.kind) ? "error" : "activity",
                sup.eventIcon(event), event.title, event.subtitle, null)
        }
        // A resolution starting already shows as a live activity
        // A resolution starting already shows as a live activity; a delivery ask has its own card
        if (newest.kind !== "started" && newest.kind !== "deliver_due")
            IslandEvents.supacoEvent.show(newest, ["new", "start_ask"].includes(newest.kind) ? 15000
                : ["due_soon", "failed", "auth", "graded", "suap_grade", "deliver_open", "deliver_fail", "deliver_ok"].includes(newest.kind) ? 9000 : 6500)
    }

    // Quickshell does not watch these local files, so `supaco ilha install` asks for the reload itself
    IpcHandler {
        target: "supaco"

        function reload(): void {
            Quickshell.reload(false)
        }
    }

    FileView {
        path: `${sup.dir}/island.json`
        watchChanges: true
        printErrors: false
        onFileChanged: reload()
        onLoaded: sup.apply(text())
    }
}
