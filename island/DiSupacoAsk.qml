import QtQuick
import QtQuick.Layouts
import qs.services
import qs.modules.common
import qs.modules.common.widgets
import qs.modules.common.functions

// Delivery ask (deadline day, or the last hour): a ready activity waiting for a decision,
// ahead of the other Classroom views. Enviar lets the userscript hand it in by itself,
// Revisar attaches and stops before Entregar, the clock icon snoozes for 30 min.
Item {
    id: ask
    required property Item di
    anchors.fill: parent

    readonly property var backend: IslandEvents.supaco
    readonly property var task: ask.backend?.ask?.task ?? null
    readonly property string level: ask.backend?.ask?.level ?? ""
    readonly property bool last: (ask.level === "last" || ask.level === "overdue" || ask.level === "auth")
    readonly property color accent: ask.last ? IslandEvents.colorError : IslandEvents.colorAttention
    // Pressed once: the card stays a moment saying what is happening, then the snooze hides it
    property string sent: ""
    onTaskChanged: sent = ""
    readonly property bool authAlert: ask.level === "auth"

    property real breath: 0
    SequentialAnimation on breath {
        running: ask.task !== null
        loops: Animation.Infinite
        NumberAnimation { to: 1; duration: ask.last ? 700 : 1100; easing.type: Easing.InOutSine }
        NumberAnimation { to: 0; duration: ask.last ? 700 : 1100; easing.type: Easing.InOutSine }
    }

    Component.onCompleted: ask.backend?.touch()

    RowLayout {
        anchors {
            fill: parent
            leftMargin: 6
            rightMargin: 5
        }
        spacing: 8

        Item {
            implicitWidth: 28
            implicitHeight: 28

            Rectangle {
                anchors.centerIn: parent
                width: 28 + 4 * ask.breath
                height: width
                radius: width / 2
                color: ColorUtils.transparentize(ask.accent, 0.78 + 0.1 * ask.breath)
            }
            MaterialSymbol {
                anchors.centerIn: parent
                text: ask.sent !== "" ? "hourglass_top" : "send"
                iconSize: 16
                fill: 1
                color: ask.accent
            }
        }

        ColumnLayout {
            Layout.fillWidth: true
            Layout.minimumWidth: 0
            spacing: -3

            StyledText {
                Layout.fillWidth: true
                text: ask.task?.title ?? ""
                font.pixelSize: Appearance.font.pixelSize.smaller
                font.weight: Font.DemiBold
                color: Appearance.colors.colOnLayer0
                elide: Text.ElideRight
            }
            StyledText {
                Layout.fillWidth: true
                text: ask.sent === "send" ? "Entregando sozinho…"
                    : ask.sent === "review" ? "Abrindo para revisar…"
                    : ask.authAlert ? "Reconecte para atualizar e confirmar entregas"
                    : `${ask.backend?.dueText(ask.task?.due ?? 0) ?? ""} · ${(ask.task?.decisions ?? 0) > 0 ? `${ask.task.decisions} pergunta(s) antes de enviar` : ask.task?.ready ? "pronta para revisar" : "precisa de você"}`
                font.pixelSize: Appearance.font.pixelSize.smallest
                font.features: { "tnum": 1 }
                color: ask.accent
                elide: Text.ElideRight
            }
        }

        AnswerButton {
            visible: ask.sent === "" && !ask.authAlert
            icon: "snooze"
            onTap: ask.backend.snooze(ask.task.id)
        }
        AnswerButton {
            visible: ask.sent === "" && !ask.authAlert
            icon: "visibility"
            label: ask.task?.ready ? "Revisar" : "Abrir"
            onTap: {
                ask.sent = "review"
                if (ask.task.ready) ask.backend.review(ask.task.id)
                else ask.backend.openClassroom(ask.task.id)
            }
        }
        AnswerButton {
            visible: ask.sent === "" && (ask.authAlert || ask.task?.ready)
            icon: ask.authAlert ? "login" : "send"
            label: ask.authAlert ? "Reconectar" : "Enviar"
            primary: true
            onTap: {
                if (ask.authAlert) ask.backend.login()
                else { ask.sent = "send"; ask.backend.send(ask.task.id) }
            }
        }
    }

    component AnswerButton: Rectangle {
        id: button
        property string icon: ""
        property string label: ""
        property bool primary: false
        signal tap()
        implicitWidth: buttonRow.implicitWidth + (button.label !== "" ? 16 : 10)
        implicitHeight: 26
        radius: 13
        color: button.primary ? (buttonMouse.containsMouse ? Qt.lighter(IslandEvents.colorSuccess, 1.12) : IslandEvents.colorSuccess)
            : buttonMouse.containsMouse ? ColorUtils.transparentize(ask.accent, 0.7) : Appearance.colors.colLayer2
        scale: buttonMouse.pressed ? 0.94 : 1

        Behavior on scale {
            NumberAnimation { duration: IslandMotion.micro; easing.type: Easing.OutCubic }
        }
        Behavior on color {
            ColorAnimation { duration: IslandMotion.micro }
        }

        RowLayout {
            id: buttonRow
            anchors.centerIn: parent
            spacing: 3
            MaterialSymbol {
                text: button.icon
                iconSize: 14
                fill: 1
                color: button.primary ? "#0b1f10" : Appearance.colors.colOnLayer2
            }
            StyledText {
                visible: button.label !== ""
                text: button.label
                font.pixelSize: Appearance.font.pixelSize.smallest
                font.weight: Font.DemiBold
                color: button.primary ? "#0b1f10" : Appearance.colors.colOnLayer2
            }
        }

        MouseArea {
            id: buttonMouse
            anchors.fill: parent
            hoverEnabled: true
            cursorShape: Qt.PointingHandCursor
            onClicked: button.tap()
        }
    }
}
