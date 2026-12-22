package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

var ErrCancelled = errors.New("已取消")

type MediaInfo struct {
	VideoFPS      float64
	VideoStart    float64
	AudioStart    float64
	AudioChannels int
	HasTimecode   bool
	Duration      float64
}

type Analysis struct {
	Timecode     string
	Detail       string
	AlreadyHasTC bool
	LTCChannel   int
	Channels     int
	Duration     float64
}

func findTool(name string) string {
	exeName := name
	if runtime.GOOS == "windows" {
		exeName += ".exe"
	}
	// 1. Check alongside the executable first
	if exe, err := os.Executable(); err == nil {
		dir := filepath.Dir(exe)
		for _, sub := range []string{dir, filepath.Join(dir, "bin")} {
			p := filepath.Join(sub, exeName)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	// 2. Check PATH
	if p, err := exec.LookPath(exeName); err == nil {
		return p
	}
	// 3. Common macOS homebrew fallback (for local testing)
	if runtime.GOOS != "windows" {
		for _, d := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/usr/bin"} {
			p := filepath.Join(d, exeName)
			if st, err := os.Stat(p); err == nil && !st.IsDir() {
				return p
			}
		}
	}
	return ""
}

func parseRate(s string) float64 {
	if s == "" {
		return 0
	}
	parts := strings.Split(s, "/")
	if len(parts) == 2 {
		a, err1 := strconv.ParseFloat(parts[0], 64)
		b, err2 := strconv.ParseFloat(parts[1], 64)
		if err1 == nil && err2 == nil && b != 0 {
			return a / b
		}
	}
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func probeMedia(file string) (*MediaInfo, error) {
	ffprobe := findTool("ffprobe")
	if ffprobe == "" {
		return nil, errors.New("找不到 ffprobe（请将 ffmpeg.exe 和 ffprobe.exe 放到程序同目录，或加入系统 PATH）")
	}
	cmd := exec.Command(ffprobe, "-v", "error", "-show_format", "-show_streams", "-of", "json", file)
	setHideWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return nil, errors.New("无法读取视频/音频流")
	}
	var parsed struct {
		Format struct {
			Duration string `json:"duration"`
		} `json:"format"`
		Streams []struct {
			CodecType      string            `json:"codec_type"`
			CodecTagString string            `json:"codec_tag_string"`
			AvgFrameRate   string            `json:"avg_frame_rate"`
			RFrameRate     string            `json:"r_frame_rate"`
			StartTime      string            `json:"start_time"`
			Duration       string            `json:"duration"`
			Channels       int               `json:"channels"`
			Tags           map[string]string `json:"tags"`
		} `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return nil, errors.New("无法解析媒体信息")
	}
	info := &MediaInfo{}
	info.Duration, _ = strconv.ParseFloat(parsed.Format.Duration, 64)
	var haveV, haveA bool
	for _, s := range parsed.Streams {
		switch s.CodecType {
		case "video":
			if !haveV {
				haveV = true
				info.VideoFPS = parseRate(s.AvgFrameRate)
				if info.VideoFPS == 0 {
					info.VideoFPS = parseRate(s.RFrameRate)
				}
				info.VideoStart, _ = strconv.ParseFloat(s.StartTime, 64)
				if info.Duration <= 0 {
					info.Duration, _ = strconv.ParseFloat(s.Duration, 64)
				}
				if _, ok := s.Tags["timecode"]; ok {
					info.HasTimecode = true
				}
			}
		case "audio":
			if !haveA {
				haveA = true
				info.AudioChannels = s.Channels
				info.AudioStart, _ = strconv.ParseFloat(s.StartTime, 64)
			}
		default:
			if s.CodecTagString == "tmcd" {
				info.HasTimecode = true
			}
		}
	}
	if !haveV || !haveA || info.VideoFPS <= 0 {
		return nil, errors.New("无法读取视频/音频流")
	}
	return info, nil
}

func readChannel(file string, channel int) ([]float32, error) {
	ffmpeg := findTool("ffmpeg")
	if ffmpeg == "" {
		return nil, errors.New("找不到 ffmpeg")
	}
	cmd := exec.Command(ffmpeg, "-v", "error", "-t", "8", "-i", file, "-vn", "-map", "0:a:0",
		"-af", fmt.Sprintf("pan=mono|c0=c%d", channel), "-ar", "48000", "-f", "f32le", "-")
	setHideWindow(cmd)
	out, err := cmd.Output()
	if err != nil || len(out) < 4 {
		return nil, errors.New("读取音频失败")
	}
	n := len(out) / 4
	samples := make([]float32, n)
	for i := 0; i < n; i++ {
		bits := binary.LittleEndian.Uint32(out[i*4 : i*4+4])
		samples[i] = math.Float32frombits(bits)
	}
	return samples, nil
}

func analyzeFile(file string) (*Analysis, error) {
	if findTool("ffmpeg") == "" || findTool("ffprobe") == "" {
		return nil, errors.New("找不到 ffmpeg / ffprobe（请放到程序同目录或加入 PATH）")
	}
	info, err := probeMedia(file)
	if err != nil {
		return nil, err
	}
	chCount := info.AudioChannels
	if chCount < 1 {
		chCount = 1
	}
	for c := 0; c < chCount; c++ {
		samples, err := readChannel(file, c)
		if err != nil {
			continue
		}
		ltc := decodeLTC(samples)
		if ltc == nil {
			continue
		}
		tc := videoTimecode(ltc, info.VideoFPS, info.VideoStart-info.AudioStart)
		side := ""
		if info.AudioChannels > 1 {
			switch c {
			case 0:
				side = "左声道 "
			case 1:
				side = "右声道 "
			default:
				side = fmt.Sprintf("%d声道 ", c+1)
			}
		}
		detail := fmt.Sprintf("%sLTC %dfps · 视频 %gfps", side, ltc.FPS, info.VideoFPS)
		return &Analysis{
			Timecode:     tc,
			Detail:       detail,
			AlreadyHasTC: info.HasTimecode,
			LTCChannel:   c,
			Channels:     info.AudioChannels,
			Duration:     info.Duration,
		}, nil
	}
	return nil, errors.New("音频里没有检测到 LTC 时码")
}

func convertFile(ctx context.Context, input, timecode string, replace, keepLTC bool,
	ltcChannel, channels int, duration float64, onProgress func(float64)) (string, error) {
	ffmpeg := findTool("ffmpeg")
	if ffmpeg == "" {
		return "", errors.New("找不到 ffmpeg")
	}
	if ctx.Err() != nil {
		return "", ErrCancelled
	}
	dir0 := filepath.Dir(input)
	dir := dir0
	if !replace {
		dir = filepath.Join(dir0, "带时码")
		if err := os.MkdirAll(dir, 0755); err != nil {
			return "", fmt.Errorf("无法创建文件夹：%v", err)
		}
	}
	ext := filepath.Ext(input)
	base := strings.TrimSuffix(filepath.Base(input), ext)
	name := base + ".MOV"
	outPath := filepath.Join(dir, name)
	for n := 2; ; n++ {
		_, err := os.Stat(outPath)
		if os.IsNotExist(err) {
			break
		}
		if replace && strings.EqualFold(outPath, input) {
			break
		}
		name = fmt.Sprintf("%s_%d.MOV", base, n)
		outPath = filepath.Join(dir, name)
	}
	tmp := filepath.Join(dir0, "."+base+".tcstamper.part")
	_ = os.Remove(tmp)

	args := []string{
		"-v", "error", "-nostats", "-progress", "pipe:1", "-y",
		"-i", input, "-map", "0:v", "-map", "0:a?", "-map_metadata", "0",
		"-c", "copy", "-timecode", timecode,
	}
	if !keepLTC && channels >= 2 {
		var rest []int
		for i := 0; i < channels; i++ {
			if i != ltcChannel {
				rest = append(rest, i)
			}
		}
		var pan string
		if len(rest) == 1 {
			pan = fmt.Sprintf("pan=stereo|c0=c%d|c1=c%d", rest[0], rest[0])
		} else {
			parts := make([]string, len(rest))
			for idx, ch := range rest {
				parts[idx] = fmt.Sprintf("c%d=c%d", idx, ch)
			}
			pan = fmt.Sprintf("pan=%dc|%s", len(rest), strings.Join(parts, "|"))
		}
		args = append(args, "-c:a", "aac", "-b:a", "256k", "-af", pan)
	}
	args = append(args, "-f", "mov", tmp)

	cmd := exec.CommandContext(ctx, ffmpeg, args...)
	setHideWindow(cmd)
	var errBuf bytes.Buffer
	cmd.Stderr = &errBuf
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return "", err
	}
	if err := cmd.Start(); err != nil {
		return "", fmt.Errorf("启动 ffmpeg 失败：%v", err)
	}

	sc := bufio.NewScanner(stdout)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if strings.HasPrefix(line, "out_time_us=") && duration > 0 {
			if us, err := strconv.ParseFloat(strings.TrimPrefix(line, "out_time_us="), 64); err == nil {
				frac := us / (duration * 1e6)
				if frac < 0 {
					frac = 0
				}
				if frac > 0.99 {
					frac = 0.99
				}
				if onProgress != nil {
					onProgress(frac)
				}
			}
		} else if line == "progress=end" && onProgress != nil {
			onProgress(1.0)
		}
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		_ = os.Remove(tmp)
		return "", ErrCancelled
	}
	if waitErr != nil {
		_ = os.Remove(tmp)
		msg := strings.TrimSpace(errBuf.String())
		if msg == "" {
			msg = waitErr.Error()
		}
		return "", errors.New("ffmpeg 失败：" + msg)
	}
	if onProgress != nil {
		onProgress(1.0)
	}

	// Preserve modification time
	if st, err := os.Stat(input); err == nil {
		_ = os.Chtimes(tmp, st.ModTime(), st.ModTime())
	}

	if replace {
		if err := moveToTrash(input); err != nil {
			_ = os.Remove(tmp)
			return "", fmt.Errorf("移入回收站失败：%v", err)
		}
	}
	if err := os.Rename(tmp, outPath); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("保存失败：%v", err)
	}
	return outPath, nil
}
