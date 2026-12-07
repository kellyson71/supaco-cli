import QtQuick
import QtQuick.Layouts
import qs.services
import qs.modules.common
import qs.modules.common.widgets
import qs.modules.common.functions
import qs.modules.ii.bar

// Classroom on the island: what just happened, what the AI is solving, or the next deadline
RowLayout {
    id: su
    required property Item di
    anchors {
        fill: parent
        leftMargin: 4
        rightMargin: 12
    }
    spacing: 8

    readonly property var backend: IslandEvents.supaco
    readonly property var event: IslandEvents.supacoEvent.active ? IslandEvents.supacoEvent.payload : null
    readonly property var job: su.backend?.running[0] ?? null
    readonly property var soon: su.backend?.soon ?? null
    readonly property var next: su.backend?.next ?? null
    readonly property int count: su.backend?.tasks.length ?? 0

    // One mode at a time, most urgent first
    readonly property string mode: su.event ? "event"
        : su.backend?.auth === "expired" ? "auth"
        : su.backend?.stopped ? "stopped"
        : su.job ? "job"
        : su.soon ? "soon" : "rest"

    readonly property color accent: {
        switch (su.mode) {
            case "event": return su.backend.toneColor(su.backend.eventTone(su.event))
            case "stopped":
            case "auth":  return IslandEvents.colorError
            case "soon":  return IslandEvents.colorAttention
            default:      return Appearance.colors.colPrimary
        }
    }
    readonly property string icon: {
        switch (su.mode) {
            case "event": return su.backend.eventIcon(su.event)
            case "stopped": return "sync_problem"
            case "auth":  return "link_off"
            case "soon":  return "alarm"
            default:      return su.count === 0 ? "task_alt" : "school"
        }
    }
    readonly property string title: {
        switch (su.mode) {
            case "event": return su.event.title
            case "job":   return su.job.title
            case "stopped": return "Monitor sem sinal"
            case "auth":  return "Classroom desconectado"
            case "soon":  return su.soon.title
            default:      return su.count === 0 ? "Tudo entregue" : su.count === 1 ? "1 atividade" : `${su.count} atividades`
        }
    }
    readonly property string subtitle: {
        switch (su.mode) {
            case "event": {
                // Event subtitles come as "course · detail"; the label already says what happened
                const parts = su.event.subtitle.split(" · ")
                const label = su.backend.eventLabel(su.event)
                if (["new", "turned_in", "returned", "done", "failed"].includes(su.event.kind)) return `${label} · ${parts[0]}`
                return [label, parts.slice(1).join(" · ")].filter(Boolean).join(" · ") || su.event.subtitle
            }
            case "job":   return su.job.run.step || su.job.run.phase || "Resolvendo…"
            case "stopped": return "Toque para iniciar o monitor"
            case "auth":  return "Toque para entrar de novo"
            case "soon":  return `Entrega ${su.backend.dueText(su.soon.due)}`
            default:
                if (su.count === 0) return ""
                if (su.backend.lateCount > 0) return su.backend.lateCount === 1 ? "1 atrasada" : `${su.backend.lateCount} atrasadas`
                return su.next ? `${su.next.title} · ${su.backend.dueText(su.next.due)}` : ""
        }
    }

    Component.onCompleted: su.backend?.touch()

    // Relative deadlines only need the minute, and only while this is on screen
    Timer {
        interval: 60000
        repeat: true
        running: su.mode === "soon"
        onTriggered: su.backend?.touch()
    }

    TapHandler {
        enabled: su.mode === "auth" || su.mode === "stopped"
        onTapped: su.mode === "auth" ? su.backend.login() : su.backend.startMonitor()
    }

    Item {
        implicitWidth: 26
        implicitHeight: 26

        CircularProgress {
            id: ring
            anchors.fill: parent
            implicitSize: 26
            lineWidth: 3
            visible: su.mode === "job"
            value: 0.28
            colPrimary: su.accent
            colSecondary: ColorUtils.transparentize(su.accent, 0.75)
            spinning: su.mode === "job"

            Timer {
                interval: 60
                repeat: true
                running: ring.spinning
                onTriggered: ring.rotation = (ring.rotation + 22.5) % 360
            }
            onSpinningChanged: if (!ring.spinning) ring.rotation = 0
        }

        DiClaudeIcon {
            anchors.centerIn: parent
            visible: su.mode === "job"
            agent: su.backend?.agentFor(su.job?.run.tool ?? "claude") ?? "claude"
            size: 13
        }

        MaterialShapeWrappedMaterialSymbol {
            anchors.centerIn: parent
            visible: su.mode !== "job"
            wrappedShape: su.mode === "soon" || su.mode === "auth" ? MaterialShape.Shape.Cookie4Sided : MaterialShape.Shape.Cookie9Sided
            color: ColorUtils.transparentize(su.accent, 0.78)
            colSymbol: su.accent
            text: su.icon
            iconSize: 15
            fill: 1
            padding: 5

            SequentialAnimation on scale {
                running: su.mode === "soon" || su.mode === "auth"
                loops: Animation.Infinite
                alwaysRunToEnd: true
                NumberAnimation { to: 1.1; duration: IslandMotion.long; easing.type: Easing.InOutSine }
                NumberAnimation { to: 1; duration: IslandMotion.long; easing.type: Easing.InOutSine }
            }
        }
    }

    ColumnLayout {
        Layout.fillWidth: true
        Layout.minimumWidth: 0
        spacing: -3

        StyledText {
            Layout.fillWidth: true
            text: su.title
            font.pixelSize: Appearance.font.pixelSize.smaller
            font.weight: Font.DemiBold
            color: Appearance.colors.colOnLayer0
            elide: Text.ElideRight
        }
        StyledText {
            Layout.fillWidth: true
            visible: text !== ""
            text: su.subtitle
            font.pixelSize: Appearance.font.pixelSize.smallest
            font.features: { "tnum": 1 }
            color: su.mode === "soon" || su.mode === "auth" ? su.accent : Appearance.colors.colOnLayer0
            opacity: su.mode === "soon" || su.mode === "auth" ? 0.95 : 0.7
            elide: Text.ElideRight
        }
    }

    // New activity (or the 1/3 reminder): one tap starts the resolution; no tap, nothing happens
    readonly property var startable: su.mode === "event" && ["new", "start_ask"].includes(su.event?.kind)
        ? (su.backend?.tasks.find(t => t.id === su.event.taskId && !t.run) ?? null) : null
    Rectangle {
        id: startButton
        visible: su.startable !== null
        implicitWidth: startRow.implicitWidth + 16
        implicitHeight: 24
        radius: 12
        color: startMouse.containsMouse ? Qt.lighter(Appearance.colors.colPrimary, 1.12) : Appearance.colors.colPrimary
        scale: startMouse.pressed ? 0.94 : 1

        RowLayout {
            id: startRow
            anchors.centerIn: parent
            spacing: 3
            MaterialSymbol {
                text: "play_arrow"
                iconSize: 14
                fill: 1
                color: Appearance.colors.colOnPrimary
            }
            StyledText {
                text: "Começar"
                font.pixelSize: Appearance.font.pixelSize.smaller
                color: Appearance.colors.colOnPrimary
            }
        }
        MouseArea {
            id: startMouse
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: {
                su.backend.resolve(su.startable.id)
                IslandEvents.supacoEvent.active = false
            }
        }
    }

    Rectangle {
        visible: su.mode !== "rest" && su.count > 1 && su.startable === null
        implicitWidth: countText.implicitWidth + 8
        implicitHeight: 16
        radius: 8
        color: Appearance.colors.colSecondaryContainer

        StyledText {
            id: countText
            anchors.centerIn: parent
            text: su.count
            font.pixelSize: Appearance.font.pixelSize.smallest
            font.features: { "tnum": 1 }
            color: Appearance.colors.colOnSecondaryContainer
        }
    }
}
