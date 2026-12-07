import Foundation
import SwiftUI

/// Lê o retrato do supaco: roda `supaco vigiar json` (só lê o cache local, sem rede)
/// sempre que island.json muda e, de reserva, a cada minuto.
@MainActor
final class Store: ObservableObject {
    @Published var snap = Snapshot()
    @Published var loaded = false
    @Published var failure: String?
    @Published var now = Date()
    @Published var syncing = false

    let notifier = Notifier()
    private var watcher: DispatchSourceFileSystemObject?
    private var dirWatcher: DispatchSourceFileSystemObject?
    private var timer: Timer?

    static let home = FileManager.default.homeDirectoryForCurrentUser
    static let configDir = home.appending(path: ".config/supaco")
    static let island = configDir.appending(path: "island.json")

    static var binary: String {
        let candidates = [
            home.appending(path: ".local/bin/supaco").path,
            "/opt/homebrew/bin/supaco",
            "/usr/local/bin/supaco",
        ]
        return candidates.first { FileManager.default.isExecutableFile(atPath: $0) } ?? candidates[0]
    }

    init() {
        notifier.requestAuthorization()
        reload()
        watchIsland()
        timer = Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { [weak self] _ in
            Task { @MainActor in
                guard let self else { return }
                self.now = Date()
                self.reload()
                self.notifier.remindClasses(self.today, now: self.now)
            }
        }
    }

    // MARK: dados

    func reload() {
        let bin = Self.binary
        Task.detached {
            let result = Self.run(bin, ["vigiar", "json"])
            await MainActor.run {
                switch result {
                case .success(let data):
                    do {
                        let s = try JSONDecoder().decode(Snapshot.self, from: data)
                        self.snap = s
                        self.failure = nil
                        self.notifier.deliver(events: s.events)
                    } catch {
                        self.failure = "Não consegui ler a resposta do supaco."
                    }
                case .failure(let err):
                    self.failure = err.localizedDescription
                }
                self.loaded = true
            }
        }
    }

    /// Pede ao monitor uma verificação agora (Classroom + SUAP).
    func syncNow() {
        syncing = true
        let bin = Self.binary
        Task.detached {
            _ = Self.run(bin, ["vigiar", "sync"])
            await MainActor.run {
                self.syncing = false
                self.reload()
            }
        }
    }

    nonisolated static func run(_ bin: String, _ args: [String]) -> Result<Data, Error> {
        let p = Process()
        p.executableURL = URL(fileURLWithPath: bin)
        p.arguments = args
        var env = ProcessInfo.processInfo.environment
        env["PATH"] = "\(home.path)/.local/bin:/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin"
        p.environment = env
        let out = Pipe()
        p.standardOutput = out
        p.standardError = FileHandle.nullDevice
        do {
            try p.run()
        } catch {
            return .failure(NSError(domain: "supaco", code: 1, userInfo: [NSLocalizedDescriptionKey: "supaco não encontrado em \(bin)"]))
        }
        let data = out.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        return .success(data)
    }

    private func watchIsland() {
        watcher?.cancel()
        let fd = open(Self.island.path, O_EVTONLY)
        guard fd >= 0 else {
            // ainda não existe: vigia a pasta até aparecer
            let dfd = open(Self.configDir.path, O_EVTONLY)
            guard dfd >= 0 else { return }
            let src = DispatchSource.makeFileSystemObjectSource(fileDescriptor: dfd, eventMask: .write, queue: .main)
            src.setEventHandler { [weak self] in
                guard let self else { return }
                if FileManager.default.fileExists(atPath: Self.island.path) {
                    self.dirWatcher?.cancel()
                    self.dirWatcher = nil
                    self.watchIsland()
                    self.reload()
                }
            }
            src.setCancelHandler { close(dfd) }
            src.resume()
            dirWatcher = src
            return
        }
        // gravação atômica troca o arquivo (rename): reabre depois de cada mudança
        let src = DispatchSource.makeFileSystemObjectSource(fileDescriptor: fd, eventMask: [.write, .rename, .delete], queue: .main)
        src.setEventHandler { [weak self] in
            guard let self else { return }
            self.reload()
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.3) { self.watchIsland() }
        }
        src.setCancelHandler { close(fd) }
        src.resume()
        watcher = src
    }

    // MARK: horários

    func classes(weekday: Int) -> [Class] {
        snap.week.first { $0.weekday == weekday }?.classes ?? []
    }

    var todayWeekday: Int { Calendar.current.component(.weekday, from: now) - 1 }
    var today: [Class] { classes(weekday: todayWeekday) }

    /// Aula em andamento ou a próxima de hoje.
    var current: (Class, live: Bool)? {
        for c in today {
            if now < c.endDate(on: now) {
                return (c, now >= c.startDate(on: now))
            }
        }
        return nil
    }

    /// Próximo dia (a partir de amanhã) que tem aula.
    var nextSchoolDay: (weekday: Int, classes: [Class])? {
        for i in 1...7 {
            let wd = (todayWeekday + i) % 7
            let cs = classes(weekday: wd)
            if !cs.isEmpty { return (wd, cs) }
        }
        return nil
    }

    var pending: [Activity] { snap.tasks.sorted { ($0.due == 0 ? Int64.max : $0.due) < ($1.due == 0 ? Int64.max : $1.due) } }
    var lateCount: Int { snap.tasks.filter(\.late).count }

    /// Texto curto que vai na barra de menus.
    var menuTitle: String {
        if let cur = current {
            let c = cur.0, live = cur.live
            let name = c.sigla?.isEmpty == false ? shortName(c.course) : c.course
            return live ? "\(name) · até \(c.end)" : "\(c.start) \(name)"
        }
        if lateCount > 0 { return "\(lateCount) atrasada\(lateCount > 1 ? "s" : "")" }
        return ""
    }

    var statusOK: Bool { snap.daemon && snap.auth == "ok" && failure == nil }
}

/// "Estrutura de Dados Lineares" → "EDL"; nomes curtos ficam como estão.
func shortName(_ name: String) -> String {
    let words = name.split(separator: " ").filter { $0.count > 2 }
    if name.count <= 14 || words.count < 2 { return name }
    return words.prefix(4).compactMap { $0.first.map { String($0).uppercased() } }.joined()
}

let weekdayShort = ["Dom", "Seg", "Ter", "Qua", "Qui", "Sex", "Sáb"]
let weekdayLong = ["Domingo", "Segunda", "Terça", "Quarta", "Quinta", "Sexta", "Sábado"]
