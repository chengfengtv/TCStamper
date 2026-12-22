import Foundation

struct RunResult { var out: Data; var err: String; var code: Int32 }

func runProc(_ exe: String, _ args: [String]) -> RunResult {
    let p = Process()
    p.executableURL = URL(fileURLWithPath: exe)
    p.arguments = args
    let o = Pipe(), e = Pipe()
    p.standardOutput = o
    p.standardError = e
    p.standardInput = FileHandle.nullDevice
    let box = DataBox()
    let g = DispatchGroup()
    g.enter()
    DispatchQueue.global().async {
        box.data = e.fileHandleForReading.readDataToEndOfFile()
        g.leave()
    }
    do { try p.run() } catch { return RunResult(out: Data(), err: "\(error)", code: -1) }
    let out = o.fileHandleForReading.readDataToEndOfFile()
    p.waitUntilExit()
    g.wait()
    return RunResult(out: out, err: String(data: box.data, encoding: .utf8) ?? "", code: p.terminationStatus)
}

final class DataBox: @unchecked Sendable { var data = Data() }

final class CancelToken: @unchecked Sendable {
    private let lock = NSLock()
    private var _cancelled = false
    private var _proc: Process?

    var isCancelled: Bool {
        lock.lock(); defer { lock.unlock() }
        return _cancelled
    }

    func setProcess(_ p: Process?) {
        lock.lock()
        _proc = p
        let shouldKill = _cancelled
        lock.unlock()
        if shouldKill, let p, p.isRunning { p.terminate() }
    }

    func cancel() {
        lock.lock()
        _cancelled = true
        let p = _proc
        lock.unlock()
        if let p, p.isRunning { p.terminate() }
    }
}

struct MediaInfo {
    var videoFPS: Double
    var videoStart: Double
    var audioStart: Double
    var audioChannels: Int
    var hasTimecode: Bool
    var duration: Double
}

enum Tools {
    static func path(_ name: String) -> String? {
        var dirs = [String]()
        if let r = Bundle.main.resourcePath { dirs.append(r) }
        dirs += ["/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"]
        for d in dirs {
            let p = d + "/" + name
            if FileManager.default.isExecutableFile(atPath: p) { return p }
        }
        return nil
    }

    static func probe(_ file: String) -> MediaInfo? {
        guard let ffprobe = path("ffprobe") else { return nil }
        let r = runProc(ffprobe, ["-v", "error", "-show_format", "-show_streams", "-of", "json", file])
        guard r.code == 0,
              let j = try? JSONSerialization.jsonObject(with: r.out) as? [String: Any],
              let streams = j["streams"] as? [[String: Any]] else { return nil }
        func rate(_ s: String?) -> Double {
            guard let s = s else { return 0 }
            let p = s.split(separator: "/")
            if p.count == 2, let a = Double(p[0]), let b = Double(p[1]), b != 0 { return a / b }
            return Double(s) ?? 0
        }
        var vf = 0.0, vs = 0.0, as_ = 0.0, ch = 0, dur = 0.0
        if let fmt = j["format"] as? [String: Any], let ds = fmt["duration"] as? String, let d = Double(ds) {
            dur = d
        }
        var haveV = false, haveA = false, tc = false
        for s in streams {
            let type = s["codec_type"] as? String
            if type == "video", !haveV {
                haveV = true
                vf = rate(s["avg_frame_rate"] as? String)
                if vf == 0 { vf = rate(s["r_frame_rate"] as? String) }
                vs = Double(s["start_time"] as? String ?? "0") ?? 0
                if dur <= 0, let ds = s["duration"] as? String, let d = Double(ds) { dur = d }
                if (s["tags"] as? [String: Any])?["timecode"] != nil { tc = true }
            } else if type == "audio", !haveA {
                haveA = true
                ch = s["channels"] as? Int ?? 0
                as_ = Double(s["start_time"] as? String ?? "0") ?? 0
            } else if (s["codec_tag_string"] as? String) == "tmcd" { tc = true }
        }
        guard haveV, haveA, vf > 0 else { return nil }
        return MediaInfo(videoFPS: vf, videoStart: vs, audioStart: as_, audioChannels: ch, hasTimecode: tc, duration: dur)
    }

    /// 读取某声道前 8 秒的 48kHz 单声道 float 采样
    static func readChannel(_ file: String, channel: Int) -> [Float]? {
        guard let ffmpeg = path("ffmpeg") else { return nil }
        let r = runProc(ffmpeg, ["-v", "error", "-t", "8", "-i", file, "-vn", "-map", "0:a:0",
                                 "-af", "pan=mono|c0=c\(channel)", "-ar", "48000", "-f", "f32le", "-"])
        guard r.code == 0, r.out.count >= 4 else { return nil }
        return r.out.withUnsafeBytes { Array($0.bindMemory(to: Float.self)) }
    }

    struct Analysis { var timecode: String; var detail: String; var alreadyHasTC: Bool; var ltcChannel: Int; var channels: Int; var duration: Double }

    static func analyze(_ file: String) -> Result<Analysis, ToolError> {
        guard path("ffmpeg") != nil, path("ffprobe") != nil else {
            return .failure(ToolError("找不到 ffmpeg（请先 brew install ffmpeg）"))
        }
        guard let info = probe(file) else { return .failure(ToolError("无法读取视频/音频流")) }
        for c in 0..<max(info.audioChannels, 1) {
            guard let s = readChannel(file, channel: c), let ltc = LTC.decode(samples: s) else { continue }
            let tc = LTC.videoTimecode(ltc: ltc, videoFPS: info.videoFPS,
                                       offset: info.videoStart - info.audioStart)
            let side = info.audioChannels > 1 ? (c == 0 ? "左" : (c == 1 ? "右" : "\(c + 1)")) + "声道 " : ""
            return .success(Analysis(timecode: tc,
                                     detail: "\(side)LTC \(ltc.fps)fps · 视频 \(String(format: "%g", info.videoFPS))fps",
                                     alreadyHasTC: info.hasTimecode,
                                     ltcChannel: c, channels: info.audioChannels, duration: info.duration))
        }
        return .failure(ToolError("音频里没有检测到 LTC 时码"))
    }

    /// 无损重新封装并写入时码，支持进度回调和取消。返回输出文件。
    static func convert(input: URL, timecode: String, replace: Bool,
                        keepLTC: Bool = true, ltcChannel: Int = 0, channels: Int = 2,
                        duration: Double = 0, cancel: CancelToken? = nil,
                        onProgress: (@Sendable (Double) -> Void)? = nil) -> Result<URL, ToolError> {
        guard let ffmpeg = path("ffmpeg") else { return .failure(ToolError("找不到 ffmpeg")) }
        if cancel?.isCancelled == true { return .failure(ToolError("已取消", cancelled: true)) }
        let fm = FileManager.default
        let dir0 = input.deletingLastPathComponent()
        // 默认输出到原视频旁边的"带时码"子文件夹；替换模式直接放回原目录
        let dir = replace ? dir0 : dir0.appendingPathComponent("带时码", isDirectory: true)
        if !replace {
            do { try fm.createDirectory(at: dir, withIntermediateDirectories: true) }
            catch { return .failure(ToolError("无法创建文件夹：\(error.localizedDescription)")) }
        }
        let base = input.deletingPathExtension().lastPathComponent
        var name = "\(base).MOV"
        var out = dir.appendingPathComponent(name)
        var n = 2
        // 替换模式下若同名文件就是原文件（原件已是 .MOV），先写临时再换
        while fm.fileExists(atPath: out.path) && !(replace && out.path == input.path) {
            name = "\(base)_\(n).MOV"
            out = dir.appendingPathComponent(name); n += 1
        }
        let tmp = dir0.appendingPathComponent(".\(base).tcstamper.part")
        try? fm.removeItem(at: tmp)
        var args = ["-v", "error", "-nostats", "-progress", "pipe:1", "-y", "-i", input.path,
                    "-map", "0:v", "-map", "0:a?", "-map_metadata", "0", "-c", "copy", "-timecode", timecode]
        if !keepLTC && channels >= 2 {
            // 去掉 LTC 声道：只有音频需要重新编码（AAC 256k），视频仍是原样复制
            let rest = (0..<channels).filter { $0 != ltcChannel }
            let pan: String
            if rest.count == 1 {
                pan = "pan=stereo|c0=c\(rest[0])|c1=c\(rest[0])"   // 单声道复制到左右
            } else {
                pan = "pan=\(rest.count)c|" + rest.enumerated().map { "c\($0.offset)=c\($0.element)" }.joined(separator: "|")
            }
            args += ["-c:a", "aac", "-b:a", "256k", "-af", pan]
        }
        args += ["-f", "mov", tmp.path]

        let p = Process()
        p.executableURL = URL(fileURLWithPath: ffmpeg)
        p.arguments = args
        let o = Pipe(), e = Pipe()
        p.standardOutput = o
        p.standardError = e
        p.standardInput = FileHandle.nullDevice
        let errBox = DataBox()
        let g = DispatchGroup()
        g.enter()
        DispatchQueue.global().async {
            errBox.data = e.fileHandleForReading.readDataToEndOfFile()
            g.leave()
        }
        do { try p.run() } catch {
            return .failure(ToolError("启动 ffmpeg 失败：\(error)"))
        }
        cancel?.setProcess(p)

        // 读取 ffmpeg -progress pipe:1 实时进度
        let outHandle = o.fileHandleForReading
        var buf = Data()
        while true {
            let chunk = outHandle.availableData
            if chunk.isEmpty { break }
            buf.append(chunk)
            while let nl = buf.firstIndex(of: 0x0A) {
                let lineData = buf[..<nl]
                buf.removeSubrange(...nl)
                if let line = String(data: lineData, encoding: .utf8) {
                    if line.hasPrefix("out_time_us="), duration > 0,
                       let us = Double(line.dropFirst("out_time_us=".count).trimmingCharacters(in: .whitespacesAndNewlines)) {
                        let frac = min(max(us / (duration * 1_000_000.0), 0.0), 0.99)
                        onProgress?(frac)
                    } else if line.hasPrefix("progress=end") {
                        onProgress?(1.0)
                    }
                }
            }
        }
        p.waitUntilExit()
        g.wait()
        cancel?.setProcess(nil)

        if cancel?.isCancelled == true {
            try? fm.removeItem(at: tmp)
            return .failure(ToolError("已取消", cancelled: true))
        }
        guard p.terminationStatus == 0 else {
            try? fm.removeItem(at: tmp)
            let errStr = String(data: errBox.data, encoding: .utf8) ?? ""
            return .failure(ToolError("ffmpeg 失败：" + errStr.trimmingCharacters(in: .whitespacesAndNewlines)))
        }
        onProgress?(1.0)
        // 保留原文件的创建/修改时间
        if let attrs = try? fm.attributesOfItem(atPath: input.path) {
            var a = [FileAttributeKey: Any]()
            if let c = attrs[.creationDate] { a[.creationDate] = c }
            if let m = attrs[.modificationDate] { a[.modificationDate] = m }
            try? fm.setAttributes(a, ofItemAtPath: tmp.path)
        }
        do {
            if replace {
                try fm.trashItem(at: input, resultingItemURL: nil)
            }
            try fm.moveItem(at: tmp, to: out)
        } catch {
            try? fm.removeItem(at: tmp)
            return .failure(ToolError("保存失败：\(error.localizedDescription)"))
        }
        return .success(out)
    }
}

struct ToolError: Error {
    var message: String
    var cancelled: Bool = false
    init(_ m: String, cancelled: Bool = false) { message = m; self.cancelled = cancelled }
}
