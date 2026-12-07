import Foundation
import UserNotifications

/// Notificações do sistema para os avisos do monitor (nota nova, aula cancelada, prazo…)
/// e lembrete 10 minutos antes de cada aula. Cada aviso sai uma única vez (pelo seq).
@MainActor
final class Notifier: NSObject, UNUserNotificationCenterDelegate {
    private let center = UNUserNotificationCenter.current()
    private let defaults = UserDefaults.standard
    private let seqKey = "lastNotifiedSeq"
    private let remindKey = "classReminders"

    var remindBeforeClass: Bool {
        get { defaults.object(forKey: remindKey) as? Bool ?? true }
        set { defaults.set(newValue, forKey: remindKey) }
    }

    func requestAuthorization() {
        center.delegate = self
        center.requestAuthorization(options: [.alert, .sound, .badge]) { _, _ in }
    }

    func deliver(events: [Event]) {
        guard let newest = events.map(\.seq).max() else { return }
        let last = defaults.object(forKey: seqKey) as? Int64
        defaults.set(max(newest, last ?? 0), forKey: seqKey)
        // primeira vez: só marca onde está, sem rajada de avisos antigos
        guard let last else { return }
        let fresh = events.filter { $0.seq > last }.sorted { $0.seq < $1.seq }
        for ev in fresh {
            let style = EventStyle.of(ev.kind)
            guard style.notify else { continue }
            post(id: "ev-\(ev.seq)", title: style.label, subtitle: ev.title == style.label ? nil : ev.title, body: ev.subtitle ?? "",
                 critical: ["class_cancel", "deliver_fail", "auth", "due_soon"].contains(ev.kind))
        }
    }

    func remindClasses(_ today: [Class], now: Date) {
        guard remindBeforeClass else { return }
        let day = Calendar.current.startOfDay(for: now)
        for c in today {
            let start = c.startDate(on: now)
            let mins = start.timeIntervalSince(now) / 60
            guard mins > 0, mins <= 10 else { continue }
            let key = "remind-\(Int(day.timeIntervalSince1970))-\(c.id)"
            if defaults.bool(forKey: key) { continue }
            defaults.set(true, forKey: key)
            var body = "Começa às \(c.start)"
            if let room = c.room, !room.isEmpty { body += " · \(room)" }
            post(id: key, title: "Aula em \(Int(mins.rounded(.up))) min", subtitle: c.course, body: body, critical: false)
        }
    }

    private func post(id: String, title: String, subtitle: String?, body: String, critical: Bool) {
        let content = UNMutableNotificationContent()
        content.title = title
        if let subtitle { content.subtitle = subtitle }
        content.body = body
        content.sound = .default
        content.interruptionLevel = critical ? .timeSensitive : .active
        center.add(UNNotificationRequest(identifier: id, content: content, trigger: nil))
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .sound, .list]
    }
}
