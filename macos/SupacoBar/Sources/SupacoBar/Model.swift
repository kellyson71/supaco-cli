import Foundation

// Espelho do retrato público que o supaco publica em ~/.config/supaco/island.json
// (o mesmo de `supaco vigiar json`). Horários em milissegundos.

struct Snapshot: Decodable {
    var v: Int = 1
    var daemon: Bool = false
    var auth: String = "ok"
    var lastSync: Int64 = 0
    var nextCheck: Int64 = 0
    var error: String?
    var tasks: [Activity] = []
    var grades: [Grade] = []
    var events: [Event] = []
    var week: [Day] = []

    enum CodingKeys: String, CodingKey { case v, daemon, auth, lastSync, nextCheck, error, tasks, grades, events, week }

    init() {}
    init(from d: Decoder) throws {
        let c = try d.container(keyedBy: CodingKeys.self)
        v = (try? c.decode(Int.self, forKey: .v)) ?? 1
        daemon = (try? c.decode(Bool.self, forKey: .daemon)) ?? false
        auth = (try? c.decode(String.self, forKey: .auth)) ?? "ok"
        lastSync = (try? c.decode(Int64.self, forKey: .lastSync)) ?? 0
        nextCheck = (try? c.decode(Int64.self, forKey: .nextCheck)) ?? 0
        error = try? c.decode(String.self, forKey: .error)
        tasks = (try? c.decode([Activity].self, forKey: .tasks)) ?? []
        grades = (try? c.decode([Grade].self, forKey: .grades)) ?? []
        events = (try? c.decode([Event].self, forKey: .events)) ?? []
        week = (try? c.decode([Day].self, forKey: .week)) ?? []
    }
}

struct Activity: Decodable, Identifiable, Hashable {
    let id: String
    let title: String
    let course: String
    var kindLabel: String?
    var due: Int64 = 0
    var late: Bool = false
    var link: String?
    var ready: Bool?

    var dueDate: Date? { due > 0 ? Date(ms: due) : nil }
}

struct Grade: Decodable, Identifiable, Hashable {
    let id: String
    let title: String
    let course: String
    let grade: Double
    var max: Double?
    let at: Int64
    var link: String?
}

struct Event: Decodable, Identifiable, Hashable {
    let seq: Int64
    let kind: String
    var taskId: String?
    let title: String
    var subtitle: String?
    let at: Int64
    var id: Int64 { seq }
}

struct Day: Decodable, Hashable {
    let weekday: Int // 0 = domingo
    let classes: [Class]
}

struct Class: Decodable, Hashable, Identifiable {
    let diaryId: Int
    let course: String
    var sigla: String?
    let start: String
    let end: String
    var room: String?
    var prof: String?
    var moved: Bool?
    var faltas: Int?
    var freq: Double?
    var id: String { "\(diaryId)-\(start)" }

    func startDate(on day: Date) -> Date { Self.clock(start, on: day) }
    func endDate(on day: Date) -> Date { Self.clock(end, on: day) }

    static func clock(_ hhmm: String, on day: Date) -> Date {
        let p = hhmm.split(separator: ":").compactMap { Int($0.trimmingCharacters(in: .whitespaces)) }
        guard p.count == 2 else { return day }
        return Calendar.current.date(bySettingHour: p[0], minute: p[1], second: 0, of: day) ?? day
    }
}

extension Date {
    init(ms: Int64) { self.init(timeIntervalSince1970: TimeInterval(ms) / 1000) }
}

/// Tipo de aviso: título curto, símbolo e se merece notificação do sistema.
struct EventStyle {
    let label: String
    let symbol: String
    let tint: String // nome lógico; a view converte em cor
    let notify: Bool

    static func of(_ kind: String) -> EventStyle {
        switch kind {
        case "suap_grade", "graded": return .init(label: "Nota nova", symbol: "star.fill", tint: "green", notify: true)
        case "class_cancel": return .init(label: "Aula cancelada", symbol: "calendar.badge.minus", tint: "red", notify: true)
        case "suap_message": return .init(label: "Mensagem do SUAP", symbol: "envelope.fill", tint: "blue", notify: true)
        case "new": return .init(label: "Atividade nova", symbol: "doc.badge.plus", tint: "blue", notify: true)
        case "updated": return .init(label: "Atividade alterada", symbol: "pencil.circle.fill", tint: "orange", notify: true)
        case "due_soon": return .init(label: "Prazo chegando", symbol: "clock.badge.exclamationmark.fill", tint: "orange", notify: true)
        case "returned": return .init(label: "Devolvida", symbol: "arrow.uturn.left.circle.fill", tint: "orange", notify: true)
        case "turned_in", "deliver_ok": return .init(label: "Entregue", symbol: "checkmark.circle.fill", tint: "green", notify: false)
        case "deliver_rec", "deliver_due", "deliver_open": return .init(label: "Hora de entregar", symbol: "paperplane.fill", tint: "orange", notify: true)
        case "deliver_fail": return .init(label: "Entrega não confirmada", symbol: "exclamationmark.triangle.fill", tint: "red", notify: true)
        case "started": return .init(label: "Resolvendo", symbol: "gearshape.2.fill", tint: "purple", notify: false)
        case "done": return .init(label: "Pronta para revisar", symbol: "sparkles", tint: "purple", notify: true)
        case "failed": return .init(label: "Resolução falhou", symbol: "xmark.octagon.fill", tint: "red", notify: true)
        case "asking", "start_ask": return .init(label: "Precisa de você", symbol: "questionmark.bubble.fill", tint: "orange", notify: true)
        case "auth": return .init(label: "Google desconectado", symbol: "key.slash", tint: "red", notify: true)
        case "reconnect": return .init(label: "Google reconectado", symbol: "key.fill", tint: "green", notify: false)
        default: return .init(label: "Aviso", symbol: "bell.fill", tint: "gray", notify: false)
        }
    }
}
