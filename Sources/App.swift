import SwiftUI
import AppKit
import UniformTypeIdentifiers

struct Item: Identifiable {
    enum State { case analyzing, ready, converting, done, failed }
    let id = UUID()
    let url: URL
    var state: State = .analyzing
    var timecode: String = ""
    var ltcChannel = 0
    var channels = 2
    var duration: Double = 0
    var progress: Double = 0
    var detail: String = ""
    var message: String = "分析中…"
    var output: URL?
}

@MainActor
final class Model: ObservableObject {
    static let shared = Model()
    @Published var items: [Item] = []
    @Published var autoConvert: Bool {
        didSet { UserDefaults.standard.set(autoConvert, forKey: "autoConvert") }
    }
    @Published var replaceOriginal: Bool {
        didSet { UserDefaults.standard.set(replaceOriginal, forKey: "replaceOriginal") }
    }
    @Published var keepLTC: Bool {
        didSet { UserDefaults.standard.set(keepLTC, forKey: "keepLTC") }
    }
    @Published var targeted = false
    @Published var isConverting = false
    @Published var batchDone = 0
    @Published var batchTotal = 0
    private var chain: Task<Void, Never>?
    private var cancelToken: CancelToken?

    init() {
        let ud = UserDefaults.standard
        autoConvert = ud.object(forKey: "autoConvert") as? Bool ?? false
        replaceOriginal = ud.object(forKey: "replaceOriginal") as? Bool ?? false
        keepLTC = ud.object(forKey: "keepLTC") as? Bool ?? true
    }

    var readyCount: Int { items.filter { $0.state == .ready }.count }
    var busy: Bool { items.contains { $0.state == .analyzing || $0.state == .converting } }
    var overallProgress: Double {
        guard batchTotal > 0 else { return 0 }
        let cur = items.first(where: { $0.state == .converting })?.progress ?? 0
        return min(1.0, (Double(batchDone) + cur) / Double(batchTotal))
    }

    func add(urls: [URL]) {
        var files = [URL]()
        let exts: Set<String> = ["mp4", "mov", "m4v"]
        for u in urls {
            var isDir: ObjCBool = false
            FileManager.default.fileExists(atPath: u.path, isDirectory: &isDir)
            if isDir.boolValue {
                let e = FileManager.default.enumerator(at: u, includingPropertiesForKeys: nil,
                                                       options: [.skipsHiddenFiles])
                while let f = e?.nextObject() as? URL {
                    if exts.contains(f.pathExtension.lowercased()) { files.append(f) }
                }
            } else if exts.contains(u.pathExtension.lowercased()) {
                files.append(u)
            }
        }
        for f in files where !items.contains(where: { $0.url == f }) {
            let item = Item(url: f)
            items.append(item)
            let id = item.id
            let prev = chain
            chain = Task { [weak self] in
                await prev?.value
                let res = await Task.detached { Tools.analyze(f.path) }.value
                guard let self else { return }
                self.finishAnalysis(id: id, res)
                if self.autoConvert, self.status(id) == .ready {
                    let token = CancelToken()
                    self.cancelToken = token
                    self.isConverting = true
                    self.batchDone = 0
                    self.batchTotal = 1
                    await self.convert(id: id, token: token)
                    self.batchDone = 1
                    self.isConverting = false
                    self.cancelToken = nil
                }
            }
        }
    }

    private func status(_ id: UUID) -> Item.State? { items.first { $0.id == id }?.state }

    private func update(_ id: UUID, _ f: (inout Item) -> Void) {
        if let i = items.firstIndex(where: { $0.id == id }) { f(&items[i]) }
    }

    private func finishAnalysis(id: UUID, _ res: Result<Tools.Analysis, ToolError>) {
        update(id) {
            switch res {
            case .success(let a):
                $0.state = .ready; $0.timecode = a.timecode
                $0.ltcChannel = a.ltcChannel; $0.channels = a.channels; $0.duration = a.duration
                $0.detail = a.detail + (a.alreadyHasTC ? " · 已有时码，将覆盖" : "")
                $0.message = $0.detail
            case .failure(let e):
                $0.state = .failed; $0.message = e.message
            }
        }
    }

    func convertAll() {
        let ids = items.filter { $0.state == .ready }.map { $0.id }
        guard !ids.isEmpty else { return }
        let token = CancelToken()
        cancelToken = token
        let prev = chain
        chain = Task { [weak self] in
            await prev?.value
            guard let self else { return }
            self.isConverting = true
            self.batchDone = 0
            self.batchTotal = ids.count
            for id in ids {
                if token.isCancelled { break }
                await self.convert(id: id, token: token)
                if !token.isCancelled { self.batchDone += 1 }
            }
            self.isConverting = false
            self.cancelToken = nil
        }
    }

    func cancelConversion() {
        cancelToken?.cancel()
    }

    private func convert(id: UUID, token: CancelToken) async {
        guard let item = items.first(where: { $0.id == id }), item.state == .ready else { return }
        update(id) { $0.state = .converting; $0.progress = 0; $0.message = "转换中… 0%" }
        let url = item.url, tc = item.timecode, rep = replaceOriginal
        let keep = keepLTC, lc = item.ltcChannel, ch = item.channels, dur = item.duration
        let res = await Task.detached {
            Tools.convert(input: url, timecode: tc, replace: rep, keepLTC: keep,
                          ltcChannel: lc, channels: ch, duration: dur, cancel: token) { frac in
                Task { @MainActor in
                    Model.shared.update(id) {
                        if $0.state == .converting {
                            $0.progress = frac
                            $0.message = "转换中… \(Int((frac * 100).rounded()))%"
                        }
                    }
                }
            }
        }.value
        update(id) {
            switch res {
            case .success(let out):
                $0.state = .done; $0.progress = 1.0; $0.output = out
                $0.message = "完成 → " + out.lastPathComponent
            case .failure(let e):
                if e.cancelled {
                    $0.state = .ready; $0.progress = 0
                    $0.message = "已取消（" + ($0.detail.isEmpty ? "可重新转换" : $0.detail) + "）"
                } else {
                    $0.state = .failed; $0.progress = 0; $0.message = e.message
                }
            }
        }
    }

    func clear() { items.removeAll { $0.state != .analyzing && $0.state != .converting } }
}

final class AppDelegate: NSObject, NSApplicationDelegate {
    func application(_ application: NSApplication, open urls: [URL]) {
        Task { @MainActor in Model.shared.add(urls: urls) }
    }
    func applicationShouldTerminateAfterLastWindowClosed(_ sender: NSApplication) -> Bool { true }
}

@main
struct TCStamperApp: App {
    @NSApplicationDelegateAdaptor(AppDelegate.self) var delegate

    init() {
        // 命令行自检：TCStamper --selftest file.mp4
        let a = CommandLine.arguments
        if let i = a.firstIndex(of: "--selftest"), i + 1 < a.count {
            switch Tools.analyze(a[i + 1]) {
            case .success(let r): print("TC=\(r.timecode)  \(r.detail)  hasTC=\(r.alreadyHasTC)")
            case .failure(let e): print("ERROR: \(e.message)")
            }
            exit(0)
        }
    }

    var body: some Scene {
        WindowGroup {
            ContentView()
                .frame(minWidth: 600, minHeight: 420)
        }
        .windowResizability(.contentMinSize)
    }
}

struct ContentView: View {
    @ObservedObject var model = Model.shared

    var body: some View {
        VStack(spacing: 0) {
            ZStack {
                if model.items.isEmpty { dropHint } else { list }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
            .background(model.targeted ? Color.accentColor.opacity(0.12) : Color.clear)
            .onDrop(of: [.fileURL], isTargeted: $model.targeted) { providers in
                for p in providers {
                    p.loadItem(forTypeIdentifier: UTType.fileURL.identifier, options: nil) { data, _ in
                        if let d = data as? Data, let u = URL(dataRepresentation: d, relativeTo: nil) {
                            Task { @MainActor in Model.shared.add(urls: [u]) }
                        }
                    }
                }
                return true
            }
            Divider()
            VStack(spacing: 8) {
                if model.isConverting {
                    HStack(spacing: 10) {
                        ProgressView(value: model.overallProgress)
                        Text("\(model.batchDone)/\(model.batchTotal) · \(Int((model.overallProgress * 100).rounded()))%")
                            .font(.caption.monospacedDigit())
                            .foregroundStyle(.secondary)
                            .frame(minWidth: 72, alignment: .trailing)
                    }
                }
                HStack(spacing: 14) {
                    Toggle("拖入即转换", isOn: $model.autoConvert)
                    Toggle("替换原文件", isOn: $model.replaceOriginal)
                        .help("勾选：不建子文件夹，直接生成同名 .MOV 并把原件移入废纸篓。")
                    Toggle("保留 LTC 声道", isOn: $model.keepLTC)
                        .help("取消勾选：去掉带时码的声道，只留另一个声道（复制为立体声）。音频会重新编码为 AAC 256k，视频仍然不转码。")
                    Spacer()
                    Button("清空") { model.clear() }.disabled(model.items.isEmpty)
                    if model.isConverting {
                        Button("取消") { model.cancelConversion() }
                            .keyboardShortcut(.cancelAction)
                    } else {
                        Button(model.readyCount > 0 ? "转换 (\(model.readyCount))" : "转换") { model.convertAll() }
                            .keyboardShortcut(.defaultAction)
                            .disabled(model.readyCount == 0)
                    }
                }
                if !model.keepLTC {
                    Text("将去掉 LTC 声道，音频重新编码（视频仍不转码）")
                        .font(.caption).foregroundStyle(.orange).frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .padding(12)
        }
    }

    var dropHint: some View {
        VStack(spacing: 10) {
            Image(systemName: "arrow.down.doc").font(.system(size: 44)).foregroundStyle(.secondary)
            Text("把视频拖到这里").font(.title2)
            Text("自动读取音频里的 LTC 时码 → 无损写入视频时码轨（不转码）")
                .font(.callout).foregroundStyle(.secondary)
        }
        .padding(40)
        .overlay(RoundedRectangle(cornerRadius: 14)
            .strokeBorder(style: StrokeStyle(lineWidth: 2, dash: [8]))
            .foregroundStyle(.secondary.opacity(0.5)).padding(16))
    }

    var list: some View {
        List(model.items) { it in
            HStack(spacing: 10) {
                icon(it)
                VStack(alignment: .leading, spacing: 2) {
                    Text(it.url.lastPathComponent).font(.body).lineLimit(1)
                    Text(it.message).font(.caption)
                        .foregroundStyle(it.state == .failed ? Color.red : Color.secondary).lineLimit(2)
                }
                Spacer()
                if it.state == .converting {
                    ProgressView(value: it.progress)
                        .frame(width: 90)
                }
                if !it.timecode.isEmpty {
                    Text(it.timecode).font(.system(.body, design: .monospaced))
                        .padding(.horizontal, 8).padding(.vertical, 2)
                        .background(Color.accentColor.opacity(0.15), in: RoundedRectangle(cornerRadius: 6))
                }
                if let o = it.output {
                    Button { NSWorkspace.shared.activateFileViewerSelecting([o]) } label: {
                        Image(systemName: "magnifyingglass.circle")
                    }.buttonStyle(.borderless).help("在 Finder 中显示")
                }
            }
            .padding(.vertical, 3)
        }
    }

    @ViewBuilder func icon(_ it: Item) -> some View {
        switch it.state {
        case .analyzing, .converting: ProgressView().controlSize(.small).frame(width: 20)
        case .ready: Image(systemName: "clock.badge.checkmark").foregroundStyle(.blue).frame(width: 20)
        case .done: Image(systemName: "checkmark.circle.fill").foregroundStyle(.green).frame(width: 20)
        case .failed: Image(systemName: "exclamationmark.triangle.fill").foregroundStyle(.red).frame(width: 20)
        }
    }
}
