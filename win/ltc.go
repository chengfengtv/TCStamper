package main

import (
	"fmt"
	"math"
	"sort"
)

const ltcSampleRate = 48000.0

type LTCResult struct {
	LabelSecondsAtSample0 float64
	FPS                   int
	Drop                  bool
	FirstLabel            string
	Frames                int
}

func decodeLTC(samples []float32) *LTCResult {
	if len(samples) <= 9600 {
		return nil
	}
	var sum float64
	for _, v := range samples {
		sum += float64(v)
	}
	mean := float32(sum / float64(len(samples)))
	var peak float32
	for _, v := range samples {
		d := v - mean
		if d < 0 {
			d = -d
		}
		if d > peak {
			peak = d
		}
	}
	if peak <= 0.02 {
		return nil
	}
	th := peak * 0.1

	edges := make([]int, 0, len(samples)/20)
	state := (samples[0] - mean) > 0
	for i := 1; i < len(samples); i++ {
		v := samples[i] - mean
		if state {
			if v < -th {
				state = false
				edges = append(edges, i)
			}
		} else {
			if v > th {
				state = true
				edges = append(edges, i)
			}
		}
	}
	if len(edges) <= 400 {
		return nil
	}
	iv := make([]int, len(edges)-1)
	for i := 0; i < len(edges)-1; i++ {
		iv[i] = edges[i+1] - edges[i]
	}
	sorted := make([]int, len(iv))
	copy(sorted, iv)
	sort.Ints(sorted)
	s := float64(sorted[len(sorted)/4])
	T := s * 2.0
	fpsEst := ltcSampleRate / (T * 80.0)
	if fpsEst <= 22.5 || fpsEst >= 31.0 {
		return nil
	}
	fps := int(math.Round(fpsEst))

	bits := make([]uint8, 0, len(iv))
	pos := make([]int, 0, len(iv))
	for i := 0; i < len(iv); {
		d := float64(iv[i])
		if d > 0.75*T && d < 1.3*T {
			bits = append(bits, 0)
			pos = append(pos, edges[i])
			i++
		} else if d > 0.3*T && d <= 0.75*T {
			if i+1 < len(iv) && float64(iv[i+1]) > 0.3*T && float64(iv[i+1]) <= 0.75*T {
				bits = append(bits, 1)
				pos = append(pos, edges[i])
				i += 2
			} else {
				i++
			}
		} else {
			i++
		}
	}
	if len(bits) < 160 {
		return nil
	}

	syncWord := [16]uint8{0, 0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1, 0, 1}
	type frame struct {
		start       int
		h, m, s, fr int
		drop        bool
	}
	var frames []frame
	for k := 0; k+80 <= len(bits); {
		match := true
		for j := 0; j < 16; j++ {
			if bits[k+64+j] != syncWord[j] {
				match = false
				break
			}
		}
		if match {
			val := func(a, n int) int {
				r := 0
				for j := 0; j < n; j++ {
					r |= int(bits[k+a+j]) << j
				}
				return r
			}
			f := val(0, 4) + 10*val(8, 2)
			sec := val(16, 4) + 10*val(24, 3)
			mi := val(32, 4) + 10*val(40, 3)
			hr := val(48, 4) + 10*val(56, 2)
			if f < fps+1 && sec < 60 && mi < 60 && hr < 24 {
				frames = append(frames, frame{
					start: pos[k], h: hr, m: mi, s: sec, fr: f, drop: bits[k+10] == 1,
				})
			}
			k += 80
		} else {
			k++
		}
	}
	if len(frames) < 3 {
		return nil
	}

	frameLen := T * 80.0
	for j := 0; j < len(frames)-2; j++ {
		d1 := float64(frames[j+1].start - frames[j].start)
		d2 := float64(frames[j+2].start - frames[j+1].start)
		if math.Abs(d1-frameLen) < frameLen*0.03 && math.Abs(d2-frameLen) < frameLen*0.03 {
			fr := frames[j]
			idx := labelToIndex(fr.h, fr.m, fr.s, fr.fr, fps, fr.drop)
			rate := realRate(fps, fr.drop)
			sec0 := float64(idx)/rate - float64(fr.start)/ltcSampleRate
			sep := ":"
			if fr.drop {
				sep = ";"
			}
			label := fmt.Sprintf("%02d:%02d:%02d%s%02d", fr.h, fr.m, fr.s, sep, fr.fr)
			return &LTCResult{
				LabelSecondsAtSample0: sec0,
				FPS:                   fps,
				Drop:                  fr.drop,
				FirstLabel:            label,
				Frames:                len(frames),
			}
		}
	}
	return nil
}

func realRate(fps int, drop bool) float64 {
	if drop {
		return float64(fps) * 1000.0 / 1001.0
	}
	return float64(fps)
}

func labelToIndex(h, m, s, f, fps int, drop bool) int {
	n := (h*3600+m*60+s)*fps + f
	if drop && fps >= 30 {
		dn := fps / 15
		totalMin := h*60 + m
		n -= dn * (totalMin - totalMin/10)
	}
	return n
}

func indexToLabel(index, fps int, drop bool) string {
	day := fps * 86400
	n := ((index % day) + day) % day
	if drop && fps >= 30 {
		dn := fps / 15
		per10 := fps*600 - 9*dn
		perMin := fps*60 - dn
		d := n / per10
		r := n % per10
		n += 9 * dn * d
		if r >= dn {
			n += dn * ((r - dn) / perMin)
		}
	}
	f := n % fps
	secTotal := n / fps
	sep := ":"
	if drop && fps >= 30 {
		sep = ";"
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%02d", secTotal/3600, (secTotal/60)%60, secTotal%60, sep, f)
}

func videoTimecode(ltc *LTCResult, videoFPS, offset float64) string {
	t := ltc.LabelSecondsAtSample0 + offset
	nominal := int(math.Round(videoFPS))
	useDrop := ltc.Drop && nominal >= 30
	rate := float64(nominal)
	if useDrop {
		rate = videoFPS
	}
	idx := int(math.Round(t * rate))
	return indexToLabel(idx, nominal, useDrop)
}
