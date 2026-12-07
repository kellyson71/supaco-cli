import SwiftUI
import AppKit

// Painel da barra de menus com Liquid Glass de verdade (macOS 26: glassEffect).

enum PanelTab: String, CaseIterable, Identifiable {
    case hoje = "Hoje", semana = "Semana", atividades = "Atividades", avisos = "Avisos"
    var id: String { rawValue }
    var symbol: String {
        switch self {
        case .hoje: "sun.max.fill"
        case .semana: "calendar"
        case .atividades: "checklist"
        case .avisos: "bell.fill"
        }
    }
}

struct PanelView: View {
    @EnvironmentObject var store: Store
    @State private var section: PanelTab = .hoje
    @Namespace private var glass

    var body: some View {
        GlassEffectContainer(spacing: 10) {
            VStack(spacing: 12) {
                header
                picker
                ScrollView {
                    VStack(spacing: 10) {
                        switch section {
                        case .hoje: TodayView()
                        case .semana: WeekView()
                        case .atividades: ActivitiesView()
                        case .avisos: NoticesView()
                        }
                    }
                    .padding(.horizontal, 2)
                    .padding(.bottom, 4)
                }
                .scrollIndicators(.never)
                footer
            }
            .padding(14)
        }
        .frame(width: 380, height: 560)
        .animation(.smooth(duration: 0.25), value: section)
    }

    private var header: some View {
        HStack(spacing: 10) {
            Image(systemName: "graduationcap.fill")
                .font(.title2)
                .foregroundStyle(.tint)
            VStack(alignment: .leading, spacing: 1) {
                Text("Supaco").font(.headline)
                Text(Date.now.formatted(.dateTime.weekday(.wide).day().month(.wide)).capitalized(with: .current))
                    .font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            Button {
                store.syncNow()
            } label: {
                Image(systemName: "arrow.clockwise")
                    .rotationEffect(.degrees(store.syncing ? 360 : 0))
                    .animation(store.syncing ? .linear(duration: 1).repeatForever(autoreverses: false) : .default, value: store.syncing)
            }
            .buttonStyle(.glass)
            .help("Verificar Classroom e SUAP agora")
            Menu {
                Button("Abrir SUAP") { openLink("https://suap.ifrn.edu.br") }
                Button("Abrir Classroom") { openLink("https://classroom.google.com") }
                Divider()
                Toggle("Lembrar 10 min antes da aula", isOn: Binding(
                    get: { store.notifier.remindBeforeClass },
                    set: { store.notifier.remindBeforeClass = $0 }))
                Divider()
                Button("Sair") { NSApp.terminate(nil) }
            } label: {
                Image(systemName: "ellipsis")
            }
            .menuIndicator(.hidden)
            .buttonStyle(.glass)
            .fixedSize()
        }
    }

    private var picker: some View {
        HStack(spacing: 6) {
            ForEach(PanelTab.allCases) { s in
                let selected = s == section
                Button {
                    section = s
                } label: {
                    HStack(spacing: 5) {
                        Image(systemName: s.symbol)
                        if selected { Text(s.rawValue) }
                        if s == .atividades && store.lateCount > 0 {
                            Text("\(store.lateCount)")
                                .font(.caption2.bold())
                                .padding(.horizontal, 5).padding(.vertical, 1)
                                .background(.red, in: Capsule())
                                .foregroundStyle(.white)
                        }
                    }
                    .font(.callout.weight(selected ? .semibold : .regular))
                    .padding(.horizontal, selected ? 14 : 11)
                    .padding(.vertical, 7)
                    .frame(maxWidth: selected ? .infinity : nil)
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .glassEffect(selected ? Glass.regular.tint(.accentColor.opacity(0.35)).interactive() : Glass.regular.interactive(), in: .capsule)
                .glassEffectID(s.id, in: glass)
            }
        }
    }

    private var footer: some View {
        HStack(spacing: 6) {
            Circle()
                .fill(store.statusOK ? Color.green : Color.orange)
                .frame(width: 7, height: 7)
            Text(statusText).font(.caption).foregroundStyle(.secondary).lineLimit(1)
            Spacer()
        }
        .padding(.horizontal, 4)
    }

    private var statusText: String {
        if let f = store.failure { return f }
        if store.snap.auth == "expired" { return "Google desconectado: rode supaco google" }
        if store.snap.auth == "unlinked" { return "Classroom não conectado" }
        if !store.snap.daemon { return "Monitor parado: avisos novos só quando ele estiver ligado" }
        if store.snap.lastSync > 0 {
            return "Verificado " + Date(ms: store.snap.lastSync).formatted(.relative(presentation: .named))
        }
        return "Monitor ligado"
    }
}

func openLink(_ link: String?) {
    guard let link, let url = URL(string: link) else { return }
    NSWorkspace.shared.open(url)
}

func tint(_ name: String) -> Color {
    switch name {
    case "green": .green
    case "red": .red
    case "orange": .orange
    case "blue": .blue
    case "purple": .purple
    default: .gray
    }
}

/// Cartão de vidro padrão do painel.
struct Card<Content: View>: View {
    var tint: Color? = nil
    @ViewBuilder var content: Content
    var body: some View {
        content
            .padding(12)
            .frame(maxWidth: .infinity, alignment: .leading)
            .glassEffect(tint.map { Glass.regular.tint($0.opacity(0.25)) } ?? Glass.regular, in: .rect(cornerRadius: 18))
    }
}

struct SectionTitle: View {
    let text: String
    var trailing: String? = nil
    var body: some View {
        HStack {
            Text(text.uppercased()).font(.caption2.weight(.semibold)).foregroundStyle(.secondary)
            Spacer()
            if let trailing { Text(trailing).font(.caption2).foregroundStyle(.tertiary) }
        }
        .padding(.horizontal, 6)
        .padding(.top, 4)
    }
}

// MARK: Hoje

struct TodayView: View {
    @EnvironmentObject var store: Store

    var body: some View {
        if let cur = store.current {
            NowCard(c: cur.0, live: cur.live, now: store.now)
        } else if store.today.isEmpty {
            Card {
                Label("Sem aula hoje", systemImage: "cup.and.saucer.fill")
                    .font(.headline)
                if let next = store.nextSchoolDay, let first = next.classes.first {
                    Text("Próxima: \(weekdayLong[next.weekday]) às \(first.start) · \(first.course)")
                        .font(.callout).foregroundStyle(.secondary)
                }
            }
        } else {
            Card {
                Label("Aulas de hoje encerradas", systemImage: "checkmark.seal.fill").font(.headline)
                if let next = store.nextSchoolDay, let first = next.classes.first {
                    Text("Próxima: \(weekdayLong[next.weekday]) às \(first.start) · \(first.course)")
                        .font(.callout).foregroundStyle(.secondary)
                }
            }
        }

        if !store.today.isEmpty {
            SectionTitle(text: "Horário de hoje", trailing: "\(store.today.count) aula\(store.today.count > 1 ? "s" : "")")
            ForEach(store.today) { c in
                ClassRow(c: c, day: store.now, now: store.now)
            }
        }

        let urgent = store.pending.filter { $0.late || ($0.dueDate.map { $0.timeIntervalSinceNow < 48 * 3600 } ?? false) }
        if !urgent.isEmpty {
            SectionTitle(text: "Para entregar logo")
            ForEach(urgent.prefix(3)) { ActivityRow(t: $0) }
        }
    }
}

struct NowCard: View {
    let c: Class
    let live: Bool
    let now: Date

    var body: some View {
        let start = c.startDate(on: now), end = c.endDate(on: now)
        Card(tint: live ? .accentColor : nil) {
            VStack(alignment: .leading, spacing: 8) {
                HStack {
                    Text(live ? "AGORA" : "PRÓXIMA AULA")
                        .font(.caption2.weight(.bold)).foregroundStyle(live ? Color.accentColor : .secondary)
                    Spacer()
                    Text(live ? "termina \(end.formatted(.relative(presentation: .named)))" : start.formatted(.relative(presentation: .named)))
                        .font(.caption).foregroundStyle(.secondary)
                }
                Text(c.course).font(.title3.weight(.semibold)).lineLimit(2)
                HStack(spacing: 12) {
                    Label("\(c.start)–\(c.end)", systemImage: "clock")
                    if let room = c.room, !room.isEmpty { Label(room, systemImage: "mappin.and.ellipse") }
                    if let prof = c.prof, !prof.isEmpty { Label(prof, systemImage: "person").lineLimit(1) }
                }
                .font(.caption).foregroundStyle(.secondary)
                if live {
                    ProgressView(value: min(max(now.timeIntervalSince(start) / max(end.timeIntervalSince(start), 1), 0), 1))
                        .tint(.accentColor)
                }
            }
        }
    }
}

struct ClassRow: View {
    let c: Class
    let day: Date
    let now: Date

    var body: some View {
        let isToday = Calendar.current.isDate(day, inSameDayAs: now)
        let done = isToday && now >= c.endDate(on: now)
        let live = isToday && !done && now >= c.startDate(on: now)
        HStack(spacing: 12) {
            VStack(alignment: .trailing, spacing: 1) {
                Text(c.start).font(.callout.monospacedDigit().weight(.semibold))
                Text(c.end).font(.caption.monospacedDigit()).foregroundStyle(.secondary)
            }
            .frame(width: 44, alignment: .trailing)
            Capsule()
                .fill(live ? Color.accentColor : Color.secondary.opacity(0.35))
                .frame(width: 3)
            VStack(alignment: .leading, spacing: 2) {
                HStack(spacing: 6) {
                    Text(c.course).font(.callout.weight(.medium)).lineLimit(1)
                    if c.moved == true {
                        Image(systemName: "arrow.left.arrow.right").font(.caption2).foregroundStyle(.orange)
                            .help("Aula trocada de dia (detectada pelas aulas lançadas)")
                    }
                }
                HStack(spacing: 8) {
                    if let room = c.room, !room.isEmpty { Text(room) }
                    if let prof = c.prof, !prof.isEmpty { Text(prof).lineLimit(1) }
                    if let f = c.faltas, f > 0 { Text("\(f) falta\(f > 1 ? "s" : "")").foregroundStyle(f >= 10 ? Color.red : Color.secondary) }
                }
                .font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
        }
        .padding(.vertical, 8).padding(.horizontal, 10)
        .opacity(done ? 0.45 : 1)
        .glassEffect(live ? Glass.regular.tint(.accentColor.opacity(0.25)) : Glass.regular, in: .rect(cornerRadius: 14))
    }
}

// MARK: Semana

struct WeekView: View {
    @EnvironmentObject var store: Store
    @State private var selected: Int? = nil
    @Namespace private var ns

    private var days: [Int] {
        let withClasses = (0...6).filter { !store.classes(weekday: $0).isEmpty }
        return withClasses.isEmpty ? Array(1...5) : withClasses
    }

    var body: some View {
        let day = selected ?? (days.contains(store.todayWeekday) ? store.todayWeekday : days.first ?? 1)
        HStack(spacing: 6) {
            ForEach(days, id: \.self) { wd in
                let on = wd == day
                Button { selected = wd } label: {
                    VStack(spacing: 2) {
                        Text(weekdayShort[wd]).font(.callout.weight(on ? .bold : .regular))
                        Circle()
                            .fill(wd == store.todayWeekday ? Color.accentColor : .clear)
                            .frame(width: 4, height: 4)
                    }
                    .frame(maxWidth: .infinity)
                    .padding(.vertical, 7)
                    .contentShape(Capsule())
                }
                .buttonStyle(.plain)
                .glassEffect(on ? Glass.regular.tint(.accentColor.opacity(0.35)).interactive() : Glass.regular.interactive(), in: .capsule)
                .glassEffectID("d\(wd)", in: ns)
            }
        }
        .animation(.smooth(duration: 0.2), value: day)

        let list = store.classes(weekday: day)
        let date = dateFor(weekday: day)
        if list.isEmpty {
            Card { Label("Sem aula", systemImage: "cup.and.saucer.fill").foregroundStyle(.secondary) }
        } else {
            SectionTitle(text: weekdayLong[day], trailing: totalText(list))
            ForEach(list) { ClassRow(c: $0, day: date, now: store.now) }
        }
    }

    private func dateFor(weekday: Int) -> Date {
        let diff = (weekday - store.todayWeekday + 7) % 7
        return Calendar.current.date(byAdding: .day, value: diff, to: store.now) ?? store.now
    }

    private func totalText(_ list: [Class]) -> String {
        guard let first = list.first, let last = list.last else { return "" }
        return "\(first.start)–\(last.end)"
    }
}

// MARK: Atividades

struct ActivitiesView: View {
    @EnvironmentObject var store: Store

    var body: some View {
        if store.pending.isEmpty {
            Card { Label("Tudo entregue", systemImage: "checkmark.circle.fill").font(.headline).foregroundStyle(.green) }
        } else {
            SectionTitle(text: "Pendentes", trailing: "\(store.pending.count)")
            ForEach(store.pending) { ActivityRow(t: $0) }
        }
        if !store.snap.grades.isEmpty {
            SectionTitle(text: "Notas recentes")
            ForEach(store.snap.grades) { g in
                Button { openLink(g.link) } label: {
                    HStack(spacing: 10) {
                        Text(gradeText(g))
                            .font(.callout.monospacedDigit().weight(.bold))
                            .frame(minWidth: 46)
                            .padding(.vertical, 6)
                            .glassEffect(.regular.tint(.green.opacity(0.3)), in: .rect(cornerRadius: 10))
                        VStack(alignment: .leading, spacing: 1) {
                            Text(g.title).font(.callout).lineLimit(1)
                            Text(g.course).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                        }
                        Spacer(minLength: 0)
                    }
                    .padding(8)
                    .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .glassEffect(.regular.interactive(), in: .rect(cornerRadius: 14))
            }
        }
    }

    private func gradeText(_ g: Grade) -> String {
        let v = g.grade.formatted(.number.precision(.fractionLength(0...1)))
        if let m = g.max, m > 0 { return "\(v)/\(m.formatted(.number.precision(.fractionLength(0...1))))" }
        return v
    }
}

struct ActivityRow: View {
    let t: Activity

    var body: some View {
        Button { openLink(t.link) } label: {
            HStack(spacing: 10) {
                Image(systemName: t.late ? "exclamationmark.circle.fill" : (t.ready == true ? "checkmark.circle" : "circle"))
                    .foregroundStyle(t.late ? Color.red : (t.ready == true ? Color.green : Color.secondary))
                VStack(alignment: .leading, spacing: 2) {
                    Text(t.title).font(.callout.weight(.medium)).lineLimit(2)
                    Text(t.course).font(.caption).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer(minLength: 0)
                if let d = t.dueDate {
                    Text(dueText(d))
                        .font(.caption.weight(.semibold))
                        .foregroundStyle(t.late ? Color.red : (d.timeIntervalSinceNow < 24 * 3600 ? Color.orange : Color.secondary))
                        .multilineTextAlignment(.trailing)
                }
            }
            .padding(10)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .glassEffect(t.late ? Glass.regular.tint(.red.opacity(0.18)).interactive() : Glass.regular.interactive(), in: .rect(cornerRadius: 14))
    }

    private func dueText(_ d: Date) -> String {
        if t.late { return "atrasada\n" + d.formatted(.relative(presentation: .named)) }
        if Calendar.current.isDateInToday(d) { return "hoje\n" + d.formatted(date: .omitted, time: .shortened) }
        if Calendar.current.isDateInTomorrow(d) { return "amanhã\n" + d.formatted(date: .omitted, time: .shortened) }
        return d.formatted(.dateTime.weekday(.abbreviated).day().month(.abbreviated))
    }
}

// MARK: Avisos

struct NoticesView: View {
    @EnvironmentObject var store: Store

    var body: some View {
        if store.snap.events.isEmpty {
            Card { Label("Nenhum aviso ainda", systemImage: "bell.slash").foregroundStyle(.secondary) }
        } else {
            ForEach(store.snap.events) { ev in
                let style = EventStyle.of(ev.kind)
                HStack(alignment: .top, spacing: 10) {
                    Image(systemName: style.symbol)
                        .font(.callout)
                        .foregroundStyle(tint(style.tint))
                        .frame(width: 30, height: 30)
                        .glassEffect(.regular.tint(tint(style.tint).opacity(0.25)), in: .circle)
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(style.label).font(.caption.weight(.semibold)).foregroundStyle(tint(style.tint))
                            Spacer()
                            Text(Date(ms: ev.at).formatted(.relative(presentation: .named)))
                                .font(.caption2).foregroundStyle(.tertiary)
                        }
                        if ev.title != style.label { Text(ev.title).font(.callout).lineLimit(2) }
                        if let s = ev.subtitle, !s.isEmpty { Text(s).font(.caption).foregroundStyle(.secondary).lineLimit(2) }
                    }
                }
                .padding(10)
                .glassEffect(.regular, in: .rect(cornerRadius: 14))
            }
        }
    }
}
