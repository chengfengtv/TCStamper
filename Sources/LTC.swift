import Foundation

/// 解码结果：音频第 0 个采样点对应的时码（以 LTC 的"标签秒"表示）
struct LTCResult {
    var labelSecondsAtSample0: Double   // 音频起点对应的时码（秒，LTC 速率）
    var fps: Int                        // LTC 名义帧率
    var drop: Bool                      // 丢帧标志
    var firstLabel: String
    var frames: Int
}

enum LTC {
    static let sampleRate = 48000.0

    /// 从单声道 float 采样里解码 LTC。失败返回 nil。
    static func decode(samples: [Float]) -> LTCResult? {
        guard samples.count > 9600 else { return nil }
        var sum = 0.0
        for v in samples { sum += Double(v) }
        let mean = Float(sum / Double(samples.count))
        var peak: Float = 0
        for v in samples { peak = max(peak, abs(v - mean)) }
        guard peak > 0.02 else { return nil }
        let th = peak * 0.1

        var edges = [Int]()
        var state = samples[0] - mean > 0
        for i in 1..<samples.count {
            let v = samples[i] - mean
            if state { if v < -th { state = false; edges.append(i) } }
            else { if v > th { state = true; edges.append(i) } }
        }
        guard edges.count > 400 else { return nil }
        var iv = [Int](); iv.reserveCapacity(edges.count)
        for i in 0..<(edges.count - 1) { iv.append(edges[i + 1] - edges[i]) }
        let sorted = iv.sorted()
        let s = Double(sorted[sorted.count / 4])          // 半个比特的长度
        let T = s * 2                                     // 比特周期
        let fpsEst = sampleRate / (T * 80)
        guard fpsEst > 22.5, fpsEst < 31 else { return nil }
        let fps = Int(fpsEst.rounded())

        // 双相标记解码
        var bits = [UInt8](), pos = [Int]()
        var i = 0
        while i < iv.count {
            let d = Double(iv[i])
            if d > 0.75 * T && d < 1.3 * T {
                bits.append(0); pos.append(edges[i]); i += 1
            } else if d > 0.3 * T && d <= 0.75 * T {
                if i + 1 < iv.count, Double(iv[i + 1]) > 0.3 * T, Double(iv[i + 1]) <= 0.75 * T {
                    bits.append(1); pos.append(edges[i]); i += 2
                } else { i += 1 }
            } else { i += 1 }
        }
        guard bits.count >= 160 else { return nil }

        let sync: [UInt8] = [0,0,1,1,1,1,1,1,1,1,1,1,1,1,0,1]
        struct F { var start: Int; var h: Int; var m: Int; var s: Int; var f: Int; var drop: Bool }
        var frames = [F]()
        var k = 0
        while k + 80 <= bits.count {
            if Array(bits[(k + 64)..<(k + 80)]) == sync {
                func v(_ a: Int, _ n: Int) -> Int {
                    var r = 0
                    for j in 0..<n { r |= Int(bits[k + a + j]) << j }
                    return r
                }
                let f = v(0, 4) + 10 * v(8, 2)
                let sec = v(16, 4) + 10 * v(24, 3)
                let mi = v(32, 4) + 10 * v(40, 3)
                let h = v(48, 4) + 10 * v(56, 2)
                if f < fps + 1, sec < 60, mi < 60, h < 24 {
                    frames.append(F(start: pos[k], h: h, m: mi, s: sec, f: f, drop: bits[k + 10] == 1))
                }
                k += 80
            } else { k += 1 }
        }
        guard frames.count >= 3 else { return nil }

        // 找连续 3 帧间隔正确的起点
        let frameLen = T * 80
        for j in 0..<(frames.count - 2) {
            let d1 = Double(frames[j + 1].start - frames[j].start)
            let d2 = Double(frames[j + 2].start - frames[j + 1].start)
            if abs(d1 - frameLen) < frameLen * 0.03 && abs(d2 - frameLen) < frameLen * 0.03 {
                let fr = frames[j]
                let idx = labelToIndex(h: fr.h, m: fr.m, s: fr.s, f: fr.f, fps: fps, drop: fr.drop)
                let rate = realRate(fps: fps, drop: fr.drop)
                let sec0 = Double(idx) / rate - Double(fr.start) / sampleRate
                let label = String(format: "%02d:%02d:%02d%@%02d", fr.h, fr.m, fr.s, fr.drop ? ";" : ":", fr.f)
                return LTCResult(labelSecondsAtSample0: sec0, fps: fps, drop: fr.drop,
                                 firstLabel: label, frames: frames.count)
            }
        }
        return nil
    }

    // MARK: - 时码数学

    static func realRate(fps: Int, drop: Bool) -> Double {
        drop ? Double(fps) * 1000.0 / 1001.0 : Double(fps)
    }

    static func labelToIndex(h: Int, m: Int, s: Int, f: Int, fps: Int, drop: Bool) -> Int {
        var n = (h * 3600 + m * 60 + s) * fps + f
        if drop && fps >= 30 {
            let dn = fps / 15
            let totalMin = h * 60 + m
            n -= dn * (totalMin - totalMin / 10)
        }
        return n
    }

    static func indexToLabel(_ index: Int, fps: Int, drop: Bool) -> String {
        let day = fps * 86400
        var n = ((index % day) + day) % day
        if drop && fps >= 30 {
            let dn = fps / 15
            let per10 = fps * 600 - 9 * dn
            let perMin = fps * 60 - dn
            let d = n / per10
            let r = n % per10
            n += 9 * dn * d
            if r >= dn { n += dn * ((r - dn) / perMin) }
        }
        let f = n % fps
        let secTotal = n / fps
        return String(format: "%02d:%02d:%02d%@%02d", secTotal / 3600, (secTotal / 60) % 60,
                      secTotal % 60, drop && fps >= 30 ? ";" : ":", f)
    }

    /// 计算视频第 0 帧的时码字符串。
    /// - Parameters:
    ///   - ltc: 解码结果
    ///   - videoFPS: 视频真实帧率（如 50、29.97）
    ///   - offset: 视频起点相对音频起点的偏移（秒）= videoStart - audioStart
    static func videoTimecode(ltc: LTCResult, videoFPS: Double, offset: Double) -> String {
        let t = ltc.labelSecondsAtSample0 + offset
        let nominal = Int(videoFPS.rounded())
        let useDrop = ltc.drop && nominal >= 30
        let rate = useDrop ? videoFPS : Double(nominal)
        let idx = Int((t * rate).rounded())
        return indexToLabel(idx, fps: nominal, drop: useDrop)
    }
}
