import QtQuick
import QtQuick.Layouts
import Quickshell.Io
import qs.services
import qs.modules.common
import qs.modules.common.widgets
import qs.modules.common.functions
import qs.modules.ii.bar

// Classroom activities: what is due, what the AI is solving, and the controls of the monitor on the side.
RowLayout {
    id: xs
    required property Item di
    spacing: 16
    implicitWidth: xs.wantedWidth
    readonly property real wantedWidth: 548
    readonly property real sideWidth: 168

    readonly property var backend: IslandEvents.supaco
    readonly property var tasks: xs.backend?.tasks ?? []
    readonly property var ignored: xs.backend?.ignored ?? []
    readonly property var archived: xs.backend?.archived ?? []
    readonly property var solved: xs.backend?.solved ?? []
    // Which extra list is open under the pending ones: "", "solved", "ignored" or "archived"
    property string drawer: ""
    readonly property bool showIgnored: xs.drawer === "ignored"
    readonly property bool showArchived: xs.drawer === "archived"
    readonly property bool showSolved: xs.drawer === "solved"
    onIgnoredChanged: if (xs.ignored.length === 0 && xs.showIgnored) xs.drawer = ""
    onArchivedChanged: if (xs.archived.length === 0 && xs.showArchived) xs.drawer = ""

    // The list is split by state, each group keeping the monitor's deadline order:
    // ready to deliver first, then what is still to do, then what is already late.
    readonly property var groupNames: ["Pronta para entregar", "Falta fazer", "Atrasadas"]
    function group(t) {
        if (!t) return 1
        if (t.run?.status === "done") return 0
        return t.due > 0 && t.due <= (xs.backend?.now ?? Date.now()) ? 2 : 1
    }
    readonly property var ordered: xs.tasks.map((t, i) => ({ t: t, i: i }))
        .sort((a, b) => xs.group(a.t) - xs.group(b.t) || a.i - b.i).map(x => x.t)
    readonly property var groupCount: [0, 1, 2].map(g => xs.tasks.filter(t => xs.group(t) === g).length)
    readonly property var grades: xs.backend?.grades ?? []
    readonly property var recent: (xs.backend?.events ?? []).filter(e => e.kind !== "started").slice(0, 3)
    readonly property string auth: xs.backend?.auth ?? "ok"
    readonly property bool needsLogin: xs.auth !== "ok"
    // Only one row is open at a time
    property string expandedId: ""

    Component.onCompleted: xs.backend?.touch()

    Timer {
        interval: 30000
        running: true
        repeat: true
        onTriggered: xs.backend?.touch()
    }

    function plain(text) {
        return String(text).replace(/&/g, "&amp;").replace(/</g, "&lt;")
    }

    function toggle(id) {
        xs.expandedId = xs.expandedId === id ? "" : id
    }

    component SectionLabel: StyledText {
        font.pixelSize: Appearance.font.pixelSize.smallest
        font.weight: Font.DemiBold
        color: Appearance.colors.colOnLayer0
        opacity: 0.6
    }

    component SmallButton: Rectangle {
        id: button
        property string icon: ""
        property string label: ""
        property color tint: Appearance.colors.colPrimary
        property bool solid: false
        property var onTap: () => {}
        implicitWidth: buttonRow.implicitWidth + (button.label !== "" ? 18 : 10)
        implicitHeight: 26
        radius: 13
        color: button.solid ? (buttonMouse.containsMouse ? Qt.lighter(button.tint, 1.12) : button.tint)
            : buttonMouse.containsMouse ? ColorUtils.transparentize(button.tint, 0.7) : ColorUtils.transparentize(button.tint, 0.85)
        scale: buttonMouse.pressed ? 0.94 : 1

        Behavior on color {
            ColorAnimation { duration: IslandMotion.micro }
        }
        Behavior on scale {
            NumberAnimation { duration: IslandMotion.micro; easing.type: Easing.OutBack }
        }

        RowLayout {
            id: buttonRow
            anchors.centerIn: parent
            spacing: 4
            MaterialSymbol {
                visible: button.icon !== ""
                text: button.icon
                iconSize: 15
                fill: 1
                color: button.solid ? Appearance.colors.colOnPrimary : button.tint
            }
            StyledText {
                visible: button.label !== ""
                text: button.label
                font.pixelSize: Appearance.font.pixelSize.smaller
                color: button.solid ? Appearance.colors.colOnPrimary : Appearance.colors.colOnLayer1
            }
        }

        MouseArea {
            id: buttonMouse
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: button.onTap()
        }
    }

    // A full-width notice with one action: the session dropped, or the monitor is not running
    component Notice: Rectangle {
        id: notice
        property string icon: ""
        property string title: ""
        property string detail: ""
        property string action: ""
        property color tint: IslandEvents.colorAttention
        property var onTap: () => {}
        Layout.fillWidth: true
        implicitHeight: noticeRow.implicitHeight + 16
        radius: 12
        color: ColorUtils.transparentize(notice.tint, 0.88)

        RowLayout {
            id: noticeRow
            anchors {
                left: parent.left
                right: parent.right
                verticalCenter: parent.verticalCenter
                leftMargin: 10
                rightMargin: 8
            }
            spacing: 9

            MaterialSymbol {
                text: notice.icon
                iconSize: 18
                fill: 1
                color: notice.tint
            }
            ColumnLayout {
                Layout.fillWidth: true
                Layout.minimumWidth: 0
                spacing: -2
                StyledText {
                    Layout.fillWidth: true
                    text: notice.title
                    font.pixelSize: Appearance.font.pixelSize.smaller
                    font.weight: Font.DemiBold
                    color: Appearance.colors.colOnLayer1
                    elide: Text.ElideRight
                }
                StyledText {
                    Layout.fillWidth: true
                    visible: text !== ""
                    text: notice.detail
                    font.pixelSize: Appearance.font.pixelSize.smallest
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.7
                    wrapMode: Text.Wrap
                    maximumLineCount: 2
                    elide: Text.ElideRight
                }
            }
            SmallButton {
                label: notice.action
                tint: notice.tint
                onTap: notice.onTap
            }
        }
    }

    ColumnLayout {
        id: mainColumn
        Layout.fillWidth: false
        Layout.preferredWidth: xs.wantedWidth - xs.sideWidth - xs.spacing
        Layout.maximumWidth: mainColumn.Layout.preferredWidth
        Layout.alignment: Qt.AlignTop
        spacing: 6

        RowLayout {
            id: header
            Layout.fillWidth: true
            spacing: 6
            DiCascade { target: header; index: 0 }

            MaterialSymbol {
                visible: xs.drawer !== ""
                text: "arrow_back"
                iconSize: 14
                color: Appearance.colors.colOnLayer0
                opacity: backMouse.containsMouse ? 0.9 : 0.6

                MouseArea {
                    id: backMouse
                    anchors.fill: parent
                    anchors.margins: -4
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: xs.drawer = ""
                }
            }
            SectionLabel {
                Layout.fillWidth: true
                text: xs.showSolved ? "Resolvidas" : xs.showIgnored ? "Ignoradas" : xs.showArchived ? "Arquivadas" : "Atividades"
            }
            SectionLabel {
                visible: !xs.needsLogin
                text: xs.backend?.syncing ? "Verificando…" : `Verificado ${xs.backend?.agoText(xs.backend.lastSync) ?? ""}`
                font.weight: Font.Normal
                font.features: { "tnum": 1 }
            }
            // Opens the full window, where everything fits
            Rectangle {
                implicitWidth: deskRow.implicitWidth + 14
                implicitHeight: 22
                radius: 11
                color: deskMouse.containsMouse ? Qt.lighter(Appearance.colors.colPrimary, 1.12) : Appearance.colors.colPrimary

                RowLayout {
                    id: deskRow
                    anchors.centerIn: parent
                    spacing: 3
                    MaterialSymbol {
                        text: "open_in_new"
                        iconSize: 13
                        color: Appearance.colors.colOnPrimary
                    }
                    StyledText {
                        text: "Abrir painel"
                        font.pixelSize: Appearance.font.pixelSize.smallest
                        font.weight: Font.DemiBold
                        color: Appearance.colors.colOnPrimary
                    }
                }
                MouseArea {
                    id: deskMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        xs.backend.openDesk()
                        xs.di.collapse()
                    }
                }
            }
            Item {
                implicitWidth: 20
                implicitHeight: 20

                MaterialSymbol {
                    id: syncIcon
                    anchors.centerIn: parent
                    text: "sync"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer0
                    opacity: syncMouse.containsMouse || xs.backend?.syncing ? 0.9 : 0.5

                    RotationAnimator on rotation {
                        running: xs.backend?.syncing ?? false
                        loops: Animation.Infinite
                        from: 0
                        to: 360
                        duration: 1100
                        onRunningChanged: if (!running) syncIcon.rotation = 0
                    }
                }
                MouseArea {
                    id: syncMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: xs.backend?.sync()
                }
            }
        }

        Notice {
            id: loginNotice
            visible: xs.needsLogin
            icon: "link_off"
            tint: IslandEvents.colorError
            title: xs.auth === "unlinked" ? "Classroom não conectado" : "A sessão do Google caiu"
            detail: xs.auth === "unlinked" ? "Entre com a conta da escola para acompanhar as atividades"
                : (xs.backend?.events.find(e => e.kind === "auth")?.subtitle ?? "")
            action: "Entrar"
            onTap: () => {
                xs.backend.login()
                xs.di.collapse()
            }
            DiCascade { target: loginNotice; index: 1 }
        }

        Notice {
            id: monitorNotice
            visible: !xs.needsLogin && (xs.backend?.stopped ?? false)
            icon: "visibility_off"
            title: "O monitor está parado"
            detail: "Atividades novas não serão detectadas"
            action: "Iniciar"
            onTap: () => xs.backend.startMonitor()
            DiCascade { target: monitorNotice; index: 1 }
        }

        Repeater {
            model: xs.drawer === "" ? xs.ordered.length : 0
            delegate: Item {
                id: row
                required property int index
                readonly property var d: xs.ordered[row.index] ?? ({})
                readonly property int grp: xs.group(row.d)
                // The first row of each group carries the group's label above its card
                readonly property bool head: row.index === 0 || xs.group(xs.ordered[row.index - 1]) !== row.grp
                readonly property real headH: row.head ? groupLabel.implicitHeight + (row.index === 0 ? 2 : 10) : 0
                readonly property var job: row.d.run ?? null
                readonly property bool open: xs.expandedId === row.d.id
                readonly property bool running: row.job?.status === "running"
                readonly property bool solved: row.job?.status === "done"
                readonly property bool failed: row.job?.status === "failed"
                readonly property color dueColor: xs.backend?.dueColor(row.d) ?? Appearance.colors.colOnLayer1
                readonly property color accent: row.running ? IslandEvents.colorProgress
                    : row.failed ? IslandEvents.colorError
                    : row.solved ? IslandEvents.colorSuccess
                    : row.d.late ? IslandEvents.colorError : Appearance.colors.colPrimary
                readonly property string status: row.running ? (row.job.step || row.job.phase || "Resolvendo…") : ""
                property bool showLog: false
                property string logText: ""
                property bool ready: false

                Layout.fillWidth: true
                implicitHeight: card.height + row.headH
                DiCascade { target: row; index: row.index + 2 }

                SectionLabel {
                    id: groupLabel
                    visible: row.head
                    anchors.left: parent.left
                    anchors.leftMargin: 4
                    y: row.headH - implicitHeight - 4
                    text: `${xs.groupNames[row.grp]} · ${xs.groupCount[row.grp]}`
                    color: row.grp === 2 ? IslandEvents.colorError : row.grp === 0 ? IslandEvents.colorSuccess : Appearance.colors.colOnLayer0
                }
                onOpenChanged: if (!row.open) row.showLog = false

                Timer {
                    interval: 60
                    running: true
                    onTriggered: row.ready = true
                }
                DiSpring {
                    id: rowHeight
                    target: rowBody.implicitHeight + 12
                    animated: row.ready
                    stiffness: 420
                    dampingRatio: 0.86
                }

                FileView {
                    path: row.showLog ? (row.job?.log ?? "") : ""
                    watchChanges: row.running
                    printErrors: false
                    onFileChanged: reload()
                    onLoaded: row.logText = text().split("\n").filter(l => l.trim() !== "").slice(-8).join("\n")
                }

                Rectangle {
                    id: card
                    y: row.headH
                    width: parent.width
                    height: rowHeight.value
                    radius: 12
                    clip: true
                    color: rowMouse.containsMouse || row.open ? Appearance.colors.colLayer2 : Appearance.colors.colLayer1

                    Behavior on color {
                        ColorAnimation { duration: IslandMotion.micro }
                    }

                    MouseArea {
                        id: rowMouse
                        anchors.fill: parent
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: xs.toggle(row.d.id)
                    }

                    ColumnLayout {
                        id: rowBody
                        anchors {
                            left: parent.left
                            right: parent.right
                            top: parent.top
                            leftMargin: 10
                            rightMargin: 10
                            topMargin: 6
                        }
                        spacing: 6

                        RowLayout {
                            Layout.fillWidth: true
                            spacing: 9

                            Item {
                                implicitWidth: 20
                                implicitHeight: 20

                                MaterialSymbol {
                                    anchors.centerIn: parent
                                    visible: !row.running
                                    text: row.solved ? "check_circle" : row.failed ? "error" : (xs.backend?.kindIcon(row.d.kind) ?? "assignment")
                                    iconSize: 17
                                    fill: 1
                                    color: row.accent
                                }
                                DiClaudeIcon {
                                    anchors.centerIn: parent
                                    visible: row.running
                                    agent: xs.backend?.agentFor(row.job?.tool ?? "claude") ?? "claude"
                                    size: 16

                                    SequentialAnimation on opacity {
                                        running: row.running
                                        loops: Animation.Infinite
                                        alwaysRunToEnd: true
                                        NumberAnimation { to: 0.4; duration: 700; easing.type: Easing.InOutSine }
                                        NumberAnimation { to: 1; duration: 700; easing.type: Easing.InOutSine }
                                    }
                                }
                            }

                            ColumnLayout {
                                Layout.fillWidth: true
                                Layout.minimumWidth: 0
                                spacing: -3

                                StyledText {
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    text: row.d.title ?? ""
                                    font.pixelSize: Appearance.font.pixelSize.smaller
                                    font.weight: Font.DemiBold
                                    color: Appearance.colors.colOnLayer1
                                    elide: Text.ElideRight
                                }
                                // Course stays quiet; only the deadline takes the urgency color
                                StyledText {
                                    readonly property bool urgent: row.dueColor !== Appearance.colors.colOnLayer1
                                    readonly property string due: xs.backend?.dueText(row.d.due) ?? ""
                                    Layout.fillWidth: true
                                    Layout.minimumWidth: 0
                                    textFormat: Text.StyledText
                                    text: row.running ? xs.plain(row.status)
                                        : `${xs.plain(row.d.course ?? "")} · ` + (urgent ? `<font color="${row.dueColor}">${due}</font>` : due)
                                    font.pixelSize: Appearance.font.pixelSize.smallest
                                    font.features: { "tnum": 1 }
                                    color: ColorUtils.transparentize(Appearance.colors.colOnLayer1, 0.4)
                                    elide: Text.ElideRight
                                }
                            }

                            Rectangle {
                                visible: row.solved || row.failed || ((row.d.fresh ?? false) && !row.running)
                                implicitWidth: tagText.implicitWidth + 12
                                implicitHeight: 18
                                radius: 9
                                color: ColorUtils.transparentize(row.accent, 0.82)

                                StyledText {
                                    id: tagText
                                    anchors.centerIn: parent
                                    text: row.solved ? "Pronta" : row.failed ? "Falhou" : "Nova"
                                    font.pixelSize: Appearance.font.pixelSize.smallest
                                    font.weight: Font.DemiBold
                                    color: row.accent
                                }
                            }

                            MaterialSymbol {
                                text: "expand_more"
                                iconSize: 16
                                color: Appearance.colors.colOnLayer1
                                opacity: rowMouse.containsMouse || row.open ? 0.7 : 0.35
                                rotation: row.open ? 180 : 0

                                Behavior on rotation {
                                    NumberAnimation { duration: IslandMotion.short; easing.type: Easing.OutCubic }
                                }
                            }
                        }

                        ColumnLayout {
                            Layout.fillWidth: true
                            visible: row.open
                            spacing: 6

                            StyledText {
                                Layout.fillWidth: true
                                text: [row.d.kindLabel, row.d.points > 0 ? `${row.d.points} pontos` : "",
                                    !row.job && row.d.startAt > (xs.backend?.now ?? 0) ? `começo sozinho ${xs.backend?.dueText(row.d.startAt) ?? ""}` : "",
                                    row.d.decisions > 0 ? `${row.d.decisions} pergunta(s) para você antes de enviar` : "",
                                    row.d.reviewed ? `revisor: ${row.d.reviewOk ? "aprovada" : "com ajustes"}, suspeita ${row.d.suspicion}/10` : "",
                                    row.running ? row.d.course : "",
                                    row.d.auto ? "" : "a IA só prepara um rascunho", row.failed ? row.job.error : ""]
                                    .filter(Boolean).join(" · ")
                                font.pixelSize: Appearance.font.pixelSize.smallest
                                color: Appearance.colors.colOnLayer1
                                opacity: 0.7
                                wrapMode: Text.Wrap
                                maximumLineCount: 2
                                elide: Text.ElideRight
                            }

                            Flow {
                                Layout.fillWidth: true
                                Layout.bottomMargin: 2
                                spacing: 6

                                SmallButton {
                                    visible: !row.job
                                    icon: "play_arrow"
                                    label: "Começar agora"
                                    solid: true
                                    onTap: () => xs.backend.resolve(row.d.id)
                                }
                                SmallButton {
                                    visible: row.solved
                                    icon: "open_in_new"
                                    label: "Abrir resultado"
                                    tint: IslandEvents.colorSuccess
                                    solid: true
                                    onTap: () => {
                                        xs.backend.openResult(row.d.id)
                                        xs.di.collapse()
                                    }
                                }
                                SmallButton {
                                    visible: (row.solved || row.failed) && (row.job?.dir ?? "") !== ""
                                    icon: "forum"
                                    label: "Retomar sessão"
                                    onTap: () => {
                                        xs.backend.resume(row.d.id)
                                        xs.di.collapse()
                                    }
                                }
                                SmallButton {
                                    visible: row.running
                                    icon: "visibility"
                                    label: "Ver ao vivo"
                                    solid: true
                                    onTap: () => {
                                        xs.backend.watch(row.d.id)
                                        xs.di.collapse()
                                    }
                                }
                                SmallButton {
                                    visible: row.running
                                    icon: "stop"
                                    label: "Parar"
                                    tint: IslandEvents.colorError
                                    onTap: () => xs.backend.stop(row.d.id)
                                }
                                SmallButton {
                                    visible: row.failed || row.solved
                                    icon: "replay"
                                    label: row.failed ? "Tentar de novo" : "Refazer"
                                    tint: row.accent
                                    onTap: () => xs.backend.retry(row.d.id)
                                }
                                SmallButton {
                                    icon: row.solved ? "send" : "school"
                                    label: row.solved ? "Entregar" : "Classroom"
                                    onTap: () => {
                                        if (row.solved) xs.backend.deliver(row.d.id)
                                        else xs.backend.openClassroom(row.d.id)
                                        xs.di.collapse()
                                    }
                                }
                                SmallButton {
                                    visible: (row.job?.dir ?? "") !== ""
                                    icon: "folder_open"
                                    label: "Pasta"
                                    onTap: () => {
                                        xs.backend.openFolder(row.d.id)
                                        xs.di.collapse()
                                    }
                                }
                                SmallButton {
                                    visible: (row.job?.log ?? "") !== ""
                                    icon: row.showLog ? "expand_less" : "subject"
                                    label: row.showLog ? "Ocultar log" : "Ver log"
                                    onTap: () => row.showLog = !row.showLog
                                }
                                SmallButton {
                                    visible: !row.running
                                    icon: "visibility_off"
                                    label: "Ignorar"
                                    tint: Appearance.colors.colOnLayer1
                                    onTap: () => {
                                        xs.expandedId = ""
                                        xs.backend.ignore(row.d.id)
                                    }
                                }
                            }

                            Rectangle {
                                Layout.fillWidth: true
                                Layout.bottomMargin: 2
                                visible: row.showLog
                                implicitHeight: logLabel.implicitHeight + 14
                                radius: 8
                                color: Appearance.colors.colLayer3

                                StyledText {
                                    id: logLabel
                                    anchors {
                                        left: parent.left
                                        right: parent.right
                                        verticalCenter: parent.verticalCenter
                                        margins: 8
                                    }
                                    text: row.logText !== "" ? row.logText : "Ainda sem saída"
                                    font.family: Appearance.font.family.monospace
                                    font.pixelSize: Appearance.font.pixelSize.smallest
                                    color: Appearance.colors.colOnLayer2
                                    wrapMode: Text.WrapAnywhere
                                    maximumLineCount: 8
                                    elide: Text.ElideRight
                                }
                            }
                        }
                    }

                    Item {
                        visible: row.running
                        anchors {
                            left: parent.left
                            right: parent.right
                            bottom: parent.bottom
                            leftMargin: 10
                            rightMargin: 10
                            bottomMargin: 3
                        }
                        height: 3
                        clip: true

                        Rectangle {
                            anchors.fill: parent
                            radius: 1.5
                            color: ColorUtils.transparentize(row.accent, 0.8)
                        }
                        Rectangle {
                            id: bar
                            height: parent.height
                            radius: 1.5
                            color: row.accent
                            width: parent.width * 0.3

                            NumberAnimation on x {
                                running: row.running
                                loops: Animation.Infinite
                                from: -bar.width
                                to: bar.parent.width
                                duration: 1200
                                easing.type: Easing.InOutQuad
                            }
                        }
                    }
                }
            }
        }

        Repeater {
            model: xs.showSolved ? xs.solved : []
            delegate: Rectangle {
                id: solvedRow
                required property var modelData
                readonly property bool failed: solvedRow.modelData.run?.status === "failed"
                Layout.fillWidth: true
                implicitHeight: 38
                radius: 12
                color: Appearance.colors.colLayer1

                RowLayout {
                    anchors {
                        fill: parent
                        leftMargin: 10
                        rightMargin: 6
                    }
                    spacing: 9

                    MaterialSymbol {
                        Layout.preferredWidth: 20
                        horizontalAlignment: Text.AlignHCenter
                        text: solvedRow.failed ? "error" : "check_circle"
                        iconSize: 17
                        fill: 1
                        color: solvedRow.failed ? IslandEvents.colorError : IslandEvents.colorSuccess
                    }
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.minimumWidth: 0
                        spacing: -3
                        StyledText {
                            Layout.fillWidth: true
                            text: solvedRow.modelData.title
                            font.pixelSize: Appearance.font.pixelSize.smaller
                            font.weight: Font.DemiBold
                            color: Appearance.colors.colOnLayer1
                            elide: Text.ElideRight
                        }
                        StyledText {
                            Layout.fillWidth: true
                            text: [solvedRow.modelData.course,
                                xs.backend?.agoText(solvedRow.modelData.run?.finished || solvedRow.modelData.run?.started),
                                solvedRow.modelData.open ? "falta entregar" : ""].filter(Boolean).join(" · ")
                            font.pixelSize: Appearance.font.pixelSize.smallest
                            font.features: { "tnum": 1 }
                            color: Appearance.colors.colOnLayer1
                            opacity: 0.6
                            elide: Text.ElideRight
                        }
                    }
                    SmallButton {
                        visible: (solvedRow.modelData.run?.dir ?? "") !== ""
                        icon: "open_in_new"
                        onTap: () => {
                            xs.backend.openResult(solvedRow.modelData.id)
                            xs.di.collapse()
                        }
                    }
                    SmallButton {
                        visible: (solvedRow.modelData.run?.dir ?? "") !== ""
                        icon: "forum"
                        label: "Retomar"
                        onTap: () => {
                            xs.backend.resume(solvedRow.modelData.id)
                            xs.di.collapse()
                        }
                    }
                }
            }
        }


        Repeater {
            model: xs.showIgnored ? xs.ignored : []
            delegate: Rectangle {
                id: ignoredRow
                required property var modelData
                Layout.fillWidth: true
                implicitHeight: 36
                radius: 12
                color: Appearance.colors.colLayer1
                opacity: 0.8

                RowLayout {
                    anchors {
                        fill: parent
                        leftMargin: 10
                        rightMargin: 6
                    }
                    spacing: 9

                    MaterialSymbol {
                        Layout.preferredWidth: 20
                        horizontalAlignment: Text.AlignHCenter
                        text: xs.backend?.kindIcon(ignoredRow.modelData.kind) ?? "assignment"
                        iconSize: 17
                        color: Appearance.colors.colOnLayer1
                        opacity: 0.5
                    }
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.minimumWidth: 0
                        spacing: -3
                        StyledText {
                            Layout.fillWidth: true
                            text: ignoredRow.modelData.title
                            font.pixelSize: Appearance.font.pixelSize.smaller
                            color: Appearance.colors.colOnLayer1
                            opacity: 0.75
                            elide: Text.ElideRight
                        }
                        StyledText {
                            Layout.fillWidth: true
                            text: ignoredRow.modelData.course
                            font.pixelSize: Appearance.font.pixelSize.smallest
                            color: Appearance.colors.colOnLayer1
                            opacity: 0.5
                            elide: Text.ElideRight
                        }
                    }
                    SmallButton {
                        icon: "undo"
                        label: "Restaurar"
                        onTap: () => xs.backend.restore(ignoredRow.modelData.id)
                    }
                }
            }
        }

        Repeater {
            model: xs.showArchived ? xs.archived : []
            delegate: Rectangle {
                id: archivedRow
                required property var modelData
                Layout.fillWidth: true
                implicitHeight: 36
                radius: 12
                color: Appearance.colors.colLayer1
                opacity: 0.8

                RowLayout {
                    anchors {
                        fill: parent
                        leftMargin: 10
                        rightMargin: 6
                    }
                    spacing: 9

                    MaterialSymbol {
                        Layout.preferredWidth: 20
                        horizontalAlignment: Text.AlignHCenter
                        text: xs.backend?.kindIcon(archivedRow.modelData.kind) ?? "assignment"
                        iconSize: 17
                        color: Appearance.colors.colOnLayer1
                        opacity: 0.5
                    }
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.minimumWidth: 0
                        spacing: -3
                        StyledText {
                            Layout.fillWidth: true
                            text: archivedRow.modelData.title
                            font.pixelSize: Appearance.font.pixelSize.smaller
                            color: Appearance.colors.colOnLayer1
                            opacity: 0.75
                            elide: Text.ElideRight
                        }
                        StyledText {
                            Layout.fillWidth: true
                            text: `${archivedRow.modelData.course} · ${xs.backend?.dueText(archivedRow.modelData.due) ?? ""}`
                            font.pixelSize: Appearance.font.pixelSize.smallest
                            color: Appearance.colors.colOnLayer1
                            opacity: 0.5
                            elide: Text.ElideRight
                        }
                    }
                    SmallButton {
                        icon: "undo"
                        label: "Manter na lista"
                        onTap: () => xs.backend.restore(archivedRow.modelData.id)
                    }
                }
            }
        }

        ColumnLayout {
            id: emptyState
            Layout.fillWidth: true
            Layout.topMargin: 30
            Layout.bottomMargin: 30
            visible: xs.tasks.length === 0 && !xs.needsLogin && xs.drawer === ""
            spacing: 2
            DiCascade { target: emptyState; index: 1 }

            MaterialSymbol {
                Layout.alignment: Qt.AlignHCenter
                text: "task_alt"
                iconSize: 30
                color: Appearance.colors.colOnLayer0
                opacity: 0.35
            }
            StyledText {
                Layout.alignment: Qt.AlignHCenter
                text: "Tudo entregue"
                font.pixelSize: Appearance.font.pixelSize.smaller
                font.weight: Font.DemiBold
                color: Appearance.colors.colOnLayer0
                opacity: 0.6
            }
            StyledText {
                Layout.alignment: Qt.AlignHCenter
                text: "Atividades novas do Classroom aparecem aqui"
                font.pixelSize: Appearance.font.pixelSize.smallest
                color: Appearance.colors.colOnLayer0
                opacity: 0.45
            }
        }
    }

    ColumnLayout {
        id: sideColumn
        Layout.fillWidth: false
        Layout.preferredWidth: xs.sideWidth
        Layout.maximumWidth: xs.sideWidth
        Layout.alignment: Qt.AlignTop
        spacing: 6

        RowLayout {
            id: summary
            Layout.fillWidth: true
            Layout.bottomMargin: 2
            spacing: 10
            DiCascade { target: summary; index: 1 }

            StyledText {
                text: xs.tasks.length
                font.pixelSize: 38
                font.weight: Font.DemiBold
                font.features: { "tnum": 1 }
                color: (xs.backend?.lateCount ?? 0) > 0 ? IslandEvents.colorError : Appearance.colors.colOnLayer0
            }
            ColumnLayout {
                Layout.fillWidth: true
                Layout.minimumWidth: 0
                spacing: -2

                StyledText {
                    Layout.fillWidth: true
                    text: "por entregar"
                    font.pixelSize: Appearance.font.pixelSize.smaller
                    font.weight: Font.DemiBold
                    color: Appearance.colors.colOnLayer0
                    elide: Text.ElideRight
                }
                StyledText {
                    Layout.fillWidth: true
                    text: {
                        const parts = []
                        const ready = xs.groupCount[0]
                        if (ready > 0) parts.push(ready === 1 ? "1 pronta" : `${ready} prontas`)
                        const late = xs.backend?.lateCount ?? 0
                        const today = xs.backend?.todayCount ?? 0
                        if (late > 0) parts.push(late === 1 ? "1 atrasada" : `${late} atrasadas`)
                        if (today > 0) parts.push(`${today} em 24 h`)
                        return parts.join(" · ") || "Nada urgente"
                    }
                    font.pixelSize: Appearance.font.pixelSize.smallest
                    font.features: { "tnum": 1 }
                    color: Appearance.colors.colOnLayer0
                    opacity: 0.6
                    elide: Text.ElideRight
                }
            }
        }

        Rectangle {
            id: autoCard
            readonly property bool on: xs.backend?.autoResolve ?? false
            Layout.fillWidth: true
            implicitHeight: 44
            radius: 12
            color: autoMouse.containsMouse ? Appearance.colors.colLayer2 : Appearance.colors.colLayer1
            DiCascade { target: autoCard; index: 2 }

            Behavior on color {
                ColorAnimation { duration: IslandMotion.micro }
            }

            RowLayout {
                anchors {
                    fill: parent
                    leftMargin: 10
                    rightMargin: 10
                }
                spacing: 8

                DiClaudeIcon {
                    agent: xs.backend?.agent ?? "claude"
                    size: 15
                    opacity: autoCard.on ? 1 : 0.4
                }
                ColumnLayout {
                    Layout.fillWidth: true
                    Layout.minimumWidth: 0
                    spacing: -2

                    StyledText {
                        Layout.fillWidth: true
                        text: "Auto-resolver"
                        font.pixelSize: Appearance.font.pixelSize.smaller
                        font.weight: Font.DemiBold
                        color: Appearance.colors.colOnLayer1
                        elide: Text.ElideRight
                    }
                    StyledText {
                        Layout.fillWidth: true
                        text: autoCard.on ? "Sozinho na metade do prazo" : "Desligado"
                        font.pixelSize: Appearance.font.pixelSize.smallest
                        color: Appearance.colors.colOnLayer1
                        opacity: 0.6
                        elide: Text.ElideRight
                    }
                }
                Rectangle {
                    implicitWidth: 30
                    implicitHeight: 18
                    radius: 9
                    color: autoCard.on ? Appearance.colors.colPrimary : ColorUtils.transparentize(Appearance.colors.colOnLayer1, 0.8)

                    Behavior on color {
                        ColorAnimation { duration: IslandMotion.short }
                    }

                    Rectangle {
                        width: 12
                        height: 12
                        radius: 6
                        anchors.verticalCenter: parent.verticalCenter
                        x: autoCard.on ? 15 : 3
                        color: autoCard.on ? Appearance.colors.colOnPrimary : Appearance.colors.colOnLayer1

                        Behavior on x {
                            NumberAnimation { duration: IslandMotion.short; easing.type: Easing.OutCubic }
                        }
                    }
                }
            }

            MouseArea {
                id: autoMouse
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: xs.backend?.setAuto(!autoCard.on)
            }
        }

        Rectangle {
            id: solvedCard
            visible: xs.solved.length > 0
            Layout.fillWidth: true
            implicitHeight: 30
            radius: 12
            color: solvedMouse.containsMouse || xs.showSolved ? Appearance.colors.colLayer2 : Appearance.colors.colLayer1
            DiCascade { target: solvedCard; index: 3 }

            Behavior on color {
                ColorAnimation { duration: IslandMotion.micro }
            }

            RowLayout {
                anchors {
                    fill: parent
                    leftMargin: 10
                    rightMargin: 8
                }
                spacing: 8

                MaterialSymbol {
                    text: "history"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.6
                }
                StyledText {
                    Layout.fillWidth: true
                    text: xs.solved.length === 1 ? "1 resolvida" : `${xs.solved.length} resolvidas`
                    font.pixelSize: Appearance.font.pixelSize.smallest
                    font.features: { "tnum": 1 }
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.75
                    elide: Text.ElideRight
                }
                MaterialSymbol {
                    text: "expand_more"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.5
                    rotation: xs.showSolved ? 180 : 0

                    Behavior on rotation {
                        NumberAnimation { duration: IslandMotion.short; easing.type: Easing.OutCubic }
                    }
                }
            }

            MouseArea {
                id: solvedMouse
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: xs.drawer = xs.showSolved ? "" : "solved"
            }
        }

        Rectangle {
            id: ignoredCard
            visible: xs.ignored.length > 0
            Layout.fillWidth: true
            implicitHeight: 30
            radius: 12
            color: ignoredMouse.containsMouse || xs.showIgnored ? Appearance.colors.colLayer2 : Appearance.colors.colLayer1
            DiCascade { target: ignoredCard; index: 3 }

            Behavior on color {
                ColorAnimation { duration: IslandMotion.micro }
            }

            RowLayout {
                anchors {
                    fill: parent
                    leftMargin: 10
                    rightMargin: 8
                }
                spacing: 8

                MaterialSymbol {
                    text: "visibility_off"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.6
                }
                StyledText {
                    Layout.fillWidth: true
                    text: xs.ignored.length === 1 ? "1 ignorada" : `${xs.ignored.length} ignoradas`
                    font.pixelSize: Appearance.font.pixelSize.smallest
                    font.features: { "tnum": 1 }
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.75
                    elide: Text.ElideRight
                }
                MaterialSymbol {
                    text: "expand_more"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.5
                    rotation: xs.showIgnored ? 180 : 0

                    Behavior on rotation {
                        NumberAnimation { duration: IslandMotion.short; easing.type: Easing.OutCubic }
                    }
                }
            }

            MouseArea {
                id: ignoredMouse
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: xs.drawer = xs.showIgnored ? "" : "ignored"
            }
        }

        Rectangle {
            id: archivedCard
            visible: xs.archived.length > 0
            Layout.fillWidth: true
            implicitHeight: 30
            radius: 12
            color: archivedMouse.containsMouse || xs.showArchived ? Appearance.colors.colLayer2 : Appearance.colors.colLayer1
            DiCascade { target: archivedCard; index: 3 }

            Behavior on color {
                ColorAnimation { duration: IslandMotion.micro }
            }

            RowLayout {
                anchors {
                    fill: parent
                    leftMargin: 10
                    rightMargin: 8
                }
                spacing: 8

                MaterialSymbol {
                    text: "inventory_2"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.6
                }
                StyledText {
                    Layout.fillWidth: true
                    text: xs.archived.length === 1 ? "1 arquivada" : `${xs.archived.length} arquivadas`
                    font.pixelSize: Appearance.font.pixelSize.smallest
                    font.features: { "tnum": 1 }
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.75
                    elide: Text.ElideRight
                }
                MaterialSymbol {
                    text: "expand_more"
                    iconSize: 15
                    color: Appearance.colors.colOnLayer1
                    opacity: 0.5
                    rotation: xs.showArchived ? 180 : 0

                    Behavior on rotation {
                        NumberAnimation { duration: IslandMotion.short; easing.type: Easing.OutCubic }
                    }
                }
            }

            MouseArea {
                id: archivedMouse
                anchors.fill: parent
                hoverEnabled: true
                cursorShape: Qt.PointingHandCursor
                onClicked: xs.drawer = xs.showArchived ? "" : "archived"
            }
        }

        SectionLabel {
            id: sideLabel
            Layout.topMargin: 2
            visible: xs.grades.length > 0 || xs.recent.length > 0
            text: xs.grades.length > 0 ? "Notas" : "Recentes"
            DiCascade { target: sideLabel; index: 3 }
        }

        Repeater {
            model: xs.grades.length > 0 ? xs.grades.slice(0, 3) : []
            delegate: Rectangle {
                id: gradeCard
                required property var modelData
                required property int index
                Layout.fillWidth: true
                implicitHeight: 38
                radius: 12
                color: gradeMouse.containsMouse ? Appearance.colors.colLayer2 : Appearance.colors.colLayer1
                DiCascade { target: gradeCard; index: gradeCard.index + 4 }

                RowLayout {
                    anchors {
                        fill: parent
                        leftMargin: 10
                        rightMargin: 10
                    }
                    spacing: 8

                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.minimumWidth: 0
                        spacing: -3
                        StyledText {
                            Layout.fillWidth: true
                            text: gradeCard.modelData.title
                            font.pixelSize: Appearance.font.pixelSize.smallest
                            font.weight: Font.DemiBold
                            color: Appearance.colors.colOnLayer1
                            elide: Text.ElideRight
                        }
                        StyledText {
                            Layout.fillWidth: true
                            text: gradeCard.modelData.course
                            font.pixelSize: Appearance.font.pixelSize.smallest
                            color: Appearance.colors.colOnLayer1
                            opacity: 0.6
                            elide: Text.ElideRight
                        }
                    }
                    StyledText {
                        text: xs.backend?.gradeText(gradeCard.modelData) ?? ""
                        font.pixelSize: Appearance.font.pixelSize.smaller
                        font.weight: Font.DemiBold
                        font.features: { "tnum": 1 }
                        color: IslandEvents.colorSuccess
                    }
                }

                MouseArea {
                    id: gradeMouse
                    anchors.fill: parent
                    hoverEnabled: true
                    cursorShape: Qt.PointingHandCursor
                    onClicked: {
                        xs.backend.openClassroom(gradeCard.modelData.id)
                        xs.di.collapse()
                    }
                }
            }
        }

        Repeater {
            model: xs.grades.length > 0 ? [] : xs.recent
            delegate: RowLayout {
                id: recentRow
                required property var modelData
                required property int index
                Layout.fillWidth: true
                spacing: 7
                DiCascade { target: recentRow; index: recentRow.index + 4 }

                MaterialSymbol {
                    text: xs.backend?.eventIcon(recentRow.modelData) ?? "school"
                    iconSize: 14
                    fill: 1
                    color: xs.backend?.toneColor(xs.backend.eventTone(recentRow.modelData)) ?? Appearance.colors.colPrimary
                }
                ColumnLayout {
                    Layout.fillWidth: true
                    Layout.minimumWidth: 0
                    spacing: -3
                    StyledText {
                        Layout.fillWidth: true
                        text: recentRow.modelData.title
                        font.pixelSize: Appearance.font.pixelSize.smallest
                        color: Appearance.colors.colOnLayer0
                        elide: Text.ElideRight
                    }
                    StyledText {
                        Layout.fillWidth: true
                        text: [xs.backend?.eventLabel(recentRow.modelData), xs.backend?.agoText(recentRow.modelData.at)].filter(Boolean).join(" · ")
                        font.pixelSize: Appearance.font.pixelSize.smallest
                        font.features: { "tnum": 1 }
                        color: Appearance.colors.colOnLayer0
                        opacity: 0.55
                        elide: Text.ElideRight
                    }
                }
            }
        }
    }
}
