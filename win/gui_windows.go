//go:build windows

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	comdlg32 = syscall.NewLazyDLL("comdlg32.dll")

	procGetModuleHandleW        = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW        = user32.NewProc("RegisterClassExW")
	procCreateWindowExW         = user32.NewProc("CreateWindowExW")
	procShowWindow              = user32.NewProc("ShowWindow")
	procUpdateWindow            = user32.NewProc("UpdateWindow")
	procGetMessageW             = user32.NewProc("GetMessageW")
	procTranslateMessage        = user32.NewProc("TranslateMessage")
	procDispatchMessageW        = user32.NewProc("DispatchMessageW")
	procDefWindowProcW          = user32.NewProc("DefWindowProcW")
	procPostQuitMessage         = user32.NewProc("PostQuitMessage")
	procPostMessageW            = user32.NewProc("PostMessageW")
	procSendMessageW            = user32.NewProc("SendMessageW")
	procMoveWindow              = user32.NewProc("MoveWindow")
	procGetClientRect           = user32.NewProc("GetClientRect")
	procEnableWindow            = user32.NewProc("EnableWindow")
	procSetWindowTextW          = user32.NewProc("SetWindowTextW")
	procLoadCursorW             = user32.NewProc("LoadCursorW")
	procLoadIconW               = user32.NewProc("LoadIconW")
	procMessageBoxW             = user32.NewProc("MessageBoxW")
	procGetDC                   = user32.NewProc("GetDC")
	procReleaseDC               = user32.NewProc("ReleaseDC")
	procGetDeviceCaps           = gdi32.NewProc("GetDeviceCaps")
	procCreateFontW             = gdi32.NewProc("CreateFontW")
	procDeleteObject            = gdi32.NewProc("DeleteObject")
	procInitCommonControlsEx    = comctl32.NewProc("InitCommonControlsEx")
	procDragAcceptFiles         = shell32.NewProc("DragAcceptFiles")
	procDragQueryFileW          = shell32.NewProc("DragQueryFileW")
	procDragFinish              = shell32.NewProc("DragFinish")
	procGetOpenFileNameW        = comdlg32.NewProc("GetOpenFileNameW")
)

const (
	wsOverlappedWindow = 0x00CF0000
	wsVisible          = 0x10000000
	wsChild            = 0x40000000
	wsTabStop          = 0x00010000
	wsBorder           = 0x00800000
	wsExClientEdge     = 0x00000200
	wsExAcceptFiles    = 0x00000010

	wmDestroy   = 0x0002
	wmSize      = 0x0005
	wmSetFont   = 0x0030
	wmNotify    = 0x004E
	wmCommand   = 0x0111
	wmDropFiles = 0x0233
	wmAppSync   = 0x8001

	bsPushButton    = 0x0000
	bsDefPushButton = 0x0001
	bsAutoCheckBox  = 0x0003
	bmGetCheck      = 0x00F0
	bmSetCheck      = 0x00F1
	bstChecked      = 1
	bstUnchecked    = 0

	lvsReport        = 0x0001
	lvsShowSelAlways = 0x0008
	lvsExFullRowSel  = 0x00000020
	lvsExGridLines   = 0x00000001
	lvsExDoubleBuf   = 0x00010000
	lvmFirst         = 0x1000
	lvmDeleteAll     = lvmFirst + 9
	lvmGetItemCount  = lvmFirst + 4
	lvmSetExtStyle   = lvmFirst + 54
	lvmInsertItemW   = lvmFirst + 77
	lvmSetItemW      = lvmFirst + 76
	lvmInsertColumnW = lvmFirst + 97
	lvmSetColWidth   = lvmFirst + 30
	lvfText          = 0x0001
	lvcfFmt          = 0x0001
	lvcfWidth        = 0x0002
	lvcfText         = 0x0004
	lvcfSubItem      = 0x0008
	nmDblClk         = ^uint32(2) // (UINT)-3

	pbmSetRange32 = 0x0406
	pbmSetPos     = 0x0402
	pbsSmooth     = 0x01

	ssLeft       = 0x0000
	ssEndEllips  = 0x0000C000
	swShow       = 5
	colorBtnFace = 15
	idcArrow     = 32512
	logPixelsY   = 90

	idListView    = 100
	idProgress    = 101
	idProgLabel   = 102
	idChkAuto     = 201
	idChkReplace  = 202
	idChkKeepLTC  = 203
	idBtnAdd      = 301
	idBtnClear    = 302
	idBtnCancel   = 303
	idBtnConvert  = 304
	idHintLabel   = 401
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type rect struct {
	left, top, right, bottom int32
}

type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type initCommonControlsExStruct struct {
	dwSize uint32
	dwICC  uint32
}

type lvColumnW struct {
	mask       uint32
	fmt        int32
	cx         int32
	_pad       uint32
	pszText    *uint16
	cchTextMax int32
	iSubItem   int32
	iImage     int32
	iOrder     int32
	cxMin      int32
	cxDefault  int32
	cxIdeal    int32
}

type lvItemW struct {
	mask       uint32
	iItem      int32
	iSubItem   int32
	state      uint32
	stateMask  uint32
	_pad       uint32
	pszText    *uint16
	cchTextMax int32
	iImage     int32
	lParam     uintptr
	iIndent    int32
	iGroupId   int32
	cColumns   uint32
	_pad2      uint32
	puColumns  *uint32
	piColFmt   *int32
	iGroup     int32
}

type nmhdr struct {
	hwndFrom uintptr
	idFrom   uintptr
	code     uint32
	_pad     uint32
}

type nmItemActivate struct {
	hdr      nmhdr
	iItem    int32
	iSubItem int32
}

type openFileNameW struct {
	lStructSize       uint32
	_pad0             uint32
	hwndOwner         uintptr
	hInstance         uintptr
	lpstrFilter       *uint16
	lpstrCustomFilter *uint16
	nMaxCustFilter    uint32
	nFilterIndex      uint32
	lpstrFile         *uint16
	nMaxFile          uint32
	_pad1             uint32
	lpstrFileTitle    *uint16
	nMaxFileTitle     uint32
	_pad2             uint32
	lpstrInitialDir   *uint16
	lpstrTitle        *uint16
	flags             uint32
	nFileOffset       uint16
	nFileExtension    uint16
	lpstrDefExt       *uint16
	lCustData         uintptr
	lpfnHook          uintptr
	lpTemplateName    *uint16
	pvReserved        uintptr
	dwReserved        uint32
	flagsEx           uint32
}

type itemState int

const (
	stAnalyzing itemState = iota
	stReady
	stConverting
	stDone
	stFailed
)

type item struct {
	id         int
	path       string
	state      itemState
	timecode   string
	ltcChannel int
	channels   int
	duration   float64
	progress   float64
	detail     string
	message    string
	output     string
}

type appState struct {
	mu           sync.Mutex
	items        []*item
	nextID       int
	cfg          Config
	isConverting bool
	batchDone    int
	batchTotal   int
	cancelFn     context.CancelFunc
	analyzeQueue chan int

	hwnd       uintptr
	hList      uintptr
	hProg      uintptr
	hProgLbl   uintptr
	hChkAuto   uintptr
	hChkRep    uintptr
	hChkKeep   uintptr
	hBtnAdd    uintptr
	hBtnClear  uintptr
	hBtnCancel uintptr
	hBtnConv   uintptr
	hHint      uintptr
	hFont      uintptr
	dpi        int32
}

var app = &appState{
	analyzeQueue: make(chan int, 1024),
}

func u16(s string) *uint16 {
	p, _ := syscall.UTF16PtrFromString(s)
	return p
}

func (a *appState) sc(v int32) int32 {
	return v * a.dpi / 96
}

func (a *appState) triggerSync() {
	if a.hwnd != 0 {
		procPostMessageW.Call(a.hwnd, wmAppSync, 0, 0)
	}
}

func (a *appState) addPaths(paths []string) {
	exts := map[string]bool{".mp4": true, ".mov": true, ".m4v": true}
	var files []string
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		if st.IsDir() {
			_ = filepath.WalkDir(p, func(fp string, d os.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					return nil
				}
				if exts[strings.ToLower(filepath.Ext(fp))] {
					files = append(files, fp)
				}
				return nil
			})
		} else if exts[strings.ToLower(filepath.Ext(p))] {
			files = append(files, p)
		}
	}
	if len(files) == 0 {
		return
	}
	var newIDs []int
	a.mu.Lock()
	for _, f := range files {
		dup := false
		for _, it := range a.items {
			if strings.EqualFold(it.path, f) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		a.nextID++
		it := &item{id: a.nextID, path: f, state: stAnalyzing, message: "分析中…"}
		a.items = append(a.items, it)
		newIDs = append(newIDs, it.id)
	}
	a.mu.Unlock()
	a.triggerSync()
	for _, id := range newIDs {
		a.analyzeQueue <- id
	}
}

func (a *appState) workerLoop() {
	for id := range a.analyzeQueue {
		a.mu.Lock()
		var it *item
		for _, x := range a.items {
			if x.id == id {
				it = x
				break
			}
		}
		if it == nil {
			a.mu.Unlock()
			continue
		}
		p := it.path
		a.mu.Unlock()

		res, err := analyzeFile(p)
		autoRun := false
		a.mu.Lock()
		if err != nil {
			it.state = stFailed
			it.message = err.Error()
		} else {
			it.state = stReady
			it.timecode = res.Timecode
			it.ltcChannel = res.LTCChannel
			it.channels = res.Channels
			it.duration = res.Duration
			it.detail = res.Detail
			if res.AlreadyHasTC {
				it.detail += " · 已有时码，将覆盖"
			}
			it.message = it.detail
			autoRun = a.cfg.AutoConvert && !a.isConverting
		}
		a.mu.Unlock()
		a.triggerSync()
		if autoRun {
			a.startConvert([]int{id})
		}
	}
}

func (a *appState) startConvert(ids []int) {
	a.mu.Lock()
	if a.isConverting {
		a.mu.Unlock()
		return
	}
	if len(ids) == 0 {
		for _, it := range a.items {
			if it.state == stReady {
				ids = append(ids, it.id)
			}
		}
	}
	if len(ids) == 0 {
		a.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelFn = cancel
	a.isConverting = true
	a.batchDone = 0
	a.batchTotal = len(ids)
	rep := a.cfg.ReplaceOriginal
	keep := a.cfg.KeepLTC
	a.mu.Unlock()
	a.triggerSync()

	go func() {
		defer func() {
			a.mu.Lock()
			a.isConverting = false
			a.cancelFn = nil
			a.mu.Unlock()
			a.triggerSync()
		}()
		for _, id := range ids {
			if ctx.Err() != nil {
				break
			}
			a.mu.Lock()
			var it *item
			for _, x := range a.items {
				if x.id == id {
					it = x
					break
				}
			}
			if it == nil || it.state != stReady {
				a.mu.Unlock()
				continue
			}
			it.state = stConverting
			it.progress = 0
			it.message = "转换中… 0%"
			p, tc, lc, ch, dur := it.path, it.timecode, it.ltcChannel, it.channels, it.duration
			a.mu.Unlock()
			a.triggerSync()

			out, err := convertFile(ctx, p, tc, rep, keep, lc, ch, dur, func(frac float64) {
				a.mu.Lock()
				if it.state == stConverting {
					it.progress = frac
					it.message = fmt.Sprintf("转换中… %d%%", int(frac*100+0.5))
				}
				a.mu.Unlock()
				a.triggerSync()
			})

			a.mu.Lock()
			if err != nil {
				if err == ErrCancelled {
					it.state = stReady
					it.progress = 0
					it.message = "已取消（" + it.detail + "）"
				} else {
					it.state = stFailed
					it.progress = 0
					it.message = err.Error()
				}
			} else {
				it.state = stDone
				it.progress = 1.0
				it.output = out
				it.message = "完成 → " + filepath.Base(out) + "（双击打开位置）"
				a.batchDone++
			}
			a.mu.Unlock()
			a.triggerSync()
		}
	}()
}

func (a *appState) cancelConvert() {
	a.mu.Lock()
	fn := a.cancelFn
	a.mu.Unlock()
	if fn != nil {
		fn()
	}
}

func (a *appState) clearItems() {
	a.mu.Lock()
	kept := a.items[:0]
	for _, it := range a.items {
		if it.state == stAnalyzing || it.state == stConverting {
			kept = append(kept, it)
		}
	}
	a.items = kept
	a.mu.Unlock()
	a.triggerSync()
}

func (a *appState) syncUI() {
	a.mu.Lock()
	count := len(a.items)
	curCount, _, _ := procSendMessageW.Call(a.hList, lvmGetItemCount, 0, 0)
	if int(curCount) > count {
		procSendMessageW.Call(a.hList, lvmDeleteAll, 0, 0)
		curCount = 0
	}
	readyCount := 0
	var curProg float64
	for i, it := range a.items {
		if it.state == stReady {
			readyCount++
		}
		if it.state == stConverting {
			curProg = it.progress
		}
		name := filepath.Base(it.path)
		tc := it.timecode
		if tc == "" {
			tc = "-"
		}
		if i >= int(curCount) {
			lvi := lvItemW{mask: lvfText, iItem: int32(i), iSubItem: 0, pszText: u16(name)}
			procSendMessageW.Call(a.hList, lvmInsertItemW, 0, uintptr(unsafe.Pointer(&lvi)))
		} else {
			lvi := lvItemW{mask: lvfText, iItem: int32(i), iSubItem: 0, pszText: u16(name)}
			procSendMessageW.Call(a.hList, lvmSetItemW, 0, uintptr(unsafe.Pointer(&lvi)))
		}
		lvi1 := lvItemW{mask: lvfText, iItem: int32(i), iSubItem: 1, pszText: u16(tc)}
		procSendMessageW.Call(a.hList, lvmSetItemW, 0, uintptr(unsafe.Pointer(&lvi1)))
		lvi2 := lvItemW{mask: lvfText, iItem: int32(i), iSubItem: 2, pszText: u16(it.message)}
		procSendMessageW.Call(a.hList, lvmSetItemW, 0, uintptr(unsafe.Pointer(&lvi2)))
	}
	converting := a.isConverting
	bDone, bTotal := a.batchDone, a.batchTotal
	keepLTC := a.cfg.KeepLTC
	a.mu.Unlock()

	// Progress bar
	var pct int
	if converting && bTotal > 0 {
		frac := (float64(bDone) + curProg) / float64(bTotal)
		if frac > 1 {
			frac = 1
		}
		pct = int(frac*100 + 0.5)
		procSendMessageW.Call(a.hProg, pbmSetPos, uintptr(pct), 0)
		procSetWindowTextW.Call(a.hProgLbl, uintptr(unsafe.Pointer(u16(fmt.Sprintf("%d/%d · %d%%", bDone, bTotal, pct)))))
	} else if bTotal > 0 && bDone == bTotal {
		procSendMessageW.Call(a.hProg, pbmSetPos, 100, 0)
		procSetWindowTextW.Call(a.hProgLbl, uintptr(unsafe.Pointer(u16(fmt.Sprintf("完成 %d/%d", bDone, bTotal)))))
	} else {
		procSendMessageW.Call(a.hProg, pbmSetPos, 0, 0)
		procSetWindowTextW.Call(a.hProgLbl, uintptr(unsafe.Pointer(u16("就绪（拖入视频或文件夹）"))))
	}

	// Buttons
	var enClear, enCancel, enConv uintptr
	if count > 0 {
		enClear = 1
	}
	if converting {
		enCancel = 1
	}
	if !converting && readyCount > 0 {
		enConv = 1
	}
	procEnableWindow.Call(a.hBtnClear, enClear)
	procEnableWindow.Call(a.hBtnCancel, enCancel)
	procEnableWindow.Call(a.hBtnConv, enConv)
	if readyCount > 0 {
		procSetWindowTextW.Call(a.hBtnConv, uintptr(unsafe.Pointer(u16(fmt.Sprintf("转换 (%d)", readyCount)))))
	} else {
		procSetWindowTextW.Call(a.hBtnConv, uintptr(unsafe.Pointer(u16("转换"))))
	}
	if !keepLTC {
		procSetWindowTextW.Call(a.hHint, uintptr(unsafe.Pointer(u16("提示：已取消保留 LTC 声道，音频将重新编码为 AAC 256k（视频仍不转码）"))))
	} else {
		procSetWindowTextW.Call(a.hHint, uintptr(unsafe.Pointer(u16("拖入 MP4/MOV 或文件夹即可自动识别 LTC 时码；默认输出到同级「带时码」文件夹"))))
	}
}

func (a *appState) layout() {
	var rc rect
	procGetClientRect.Call(a.hwnd, uintptr(unsafe.Pointer(&rc)))
	w := rc.right - rc.left
	h := rc.bottom - rc.top
	pad := a.sc(12)
	rowH := a.sc(28)
	progH := a.sc(18)
	hintH := a.sc(18)

	bottomY := h - pad - hintH
	procMoveWindow.Call(a.hHint, uintptr(pad), uintptr(bottomY), uintptr(w-2*pad), uintptr(hintH), 1)

	ctrlY := bottomY - a.sc(6) - rowH
	// Left checkboxes (one row)
	x := pad
	cb1W := a.sc(92)
	cb2W := a.sc(92)
	cb3W := a.sc(112)
	procMoveWindow.Call(a.hChkAuto, uintptr(x), uintptr(ctrlY+a.sc(3)), uintptr(cb1W), uintptr(a.sc(22)), 1)
	x += cb1W + a.sc(8)
	procMoveWindow.Call(a.hChkRep, uintptr(x), uintptr(ctrlY+a.sc(3)), uintptr(cb2W), uintptr(a.sc(22)), 1)
	x += cb2W + a.sc(8)
	procMoveWindow.Call(a.hChkKeep, uintptr(x), uintptr(ctrlY+a.sc(3)), uintptr(cb3W), uintptr(a.sc(22)), 1)

	// Right buttons
	btnConvW := a.sc(88)
	btnCancelW := a.sc(64)
	btnClearW := a.sc(60)
	btnAddW := a.sc(76)
	gap := a.sc(6)
	rx := w - pad - btnConvW
	procMoveWindow.Call(a.hBtnConv, uintptr(rx), uintptr(ctrlY), uintptr(btnConvW), uintptr(rowH), 1)
	rx -= gap + btnCancelW
	procMoveWindow.Call(a.hBtnCancel, uintptr(rx), uintptr(ctrlY), uintptr(btnCancelW), uintptr(rowH), 1)
	rx -= gap + btnClearW
	procMoveWindow.Call(a.hBtnClear, uintptr(rx), uintptr(ctrlY), uintptr(btnClearW), uintptr(rowH), 1)
	rx -= gap + btnAddW
	procMoveWindow.Call(a.hBtnAdd, uintptr(rx), uintptr(ctrlY), uintptr(btnAddW), uintptr(rowH), 1)

	// Progress bar row
	progY := ctrlY - a.sc(8) - progH
	lblW := a.sc(170)
	procMoveWindow.Call(a.hProg, uintptr(pad), uintptr(progY), uintptr(w-2*pad-lblW-a.sc(8)), uintptr(progH), 1)
	procMoveWindow.Call(a.hProgLbl, uintptr(w-pad-lblW), uintptr(progY+a.sc(1)), uintptr(lblW), uintptr(progH), 1)

	// ListView fills top
	listH := progY - pad - a.sc(8)
	if listH < a.sc(80) {
		listH = a.sc(80)
	}
	listW := w - 2*pad
	procMoveWindow.Call(a.hList, uintptr(pad), uintptr(pad), uintptr(listW), uintptr(listH), 1)

	// Adjust column widths
	c0 := a.sc(200)
	c1 := a.sc(110)
	c2 := listW - c0 - c1 - a.sc(24)
	if c2 < a.sc(160) {
		c2 = a.sc(160)
	}
	procSendMessageW.Call(a.hList, lvmSetColWidth, 0, uintptr(c0))
	procSendMessageW.Call(a.hList, lvmSetColWidth, 1, uintptr(c1))
	procSendMessageW.Call(a.hList, lvmSetColWidth, 2, uintptr(c2))
}

func (a *appState) openFileDialog() {
	buf := make([]uint16, 32768)
	filter := utf16.Encode([]rune("视频文件 (*.mp4;*.mov;*.m4v)\x00*.mp4;*.mov;*.m4v\x00所有文件 (*.*)\x00*.*\x00\x00"))
	ofn := openFileNameW{
		lStructSize: uint32(unsafe.Sizeof(openFileNameW{})),
		hwndOwner:   a.hwnd,
		lpstrFilter: &filter[0],
		lpstrFile:   &buf[0],
		nMaxFile:    uint32(len(buf)),
		lpstrTitle:  u16("选择要嵌入时码的视频文件"),
		flags:       0x00080000 | 0x00000200 | 0x00001000, // OFN_EXPLORER | OFN_ALLOWMULTISELECT | OFN_FILEMUSTEXIST
	}
	ok, _, _ := procGetOpenFileNameW.Call(uintptr(unsafe.Pointer(&ofn)))
	if ok == 0 {
		return
	}
	// Parse double-null-terminated multi-select buffer
	var parts []string
	start := 0
	for i := 0; i < len(buf); i++ {
		if buf[i] == 0 {
			if i == start {
				break
			}
			parts = append(parts, syscall.UTF16ToString(buf[start:i]))
			start = i + 1
		}
	}
	if len(parts) == 1 {
		a.addPaths(parts)
	} else if len(parts) > 1 {
		dir := parts[0]
		var full []string
		for _, f := range parts[1:] {
			full = append(full, filepath.Join(dir, f))
		}
		a.addPaths(full)
	}
}

func wndProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	switch msg {
	case wmSize:
		app.layout()
		return 0
	case wmAppSync:
		app.syncUI()
		return 0
	case wmDropFiles:
		hDrop := wParam
		cnt, _, _ := procDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
		var paths []string
		buf := make([]uint16, 1024)
		for i := uintptr(0); i < cnt; i++ {
			n, _, _ := procDragQueryFileW.Call(hDrop, i, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
			if n > 0 {
				paths = append(paths, syscall.UTF16ToString(buf[:n]))
			}
		}
		procDragFinish.Call(hDrop)
		app.addPaths(paths)
		return 0
	case wmNotify:
		hdr := (*nmhdr)(unsafe.Pointer(lParam))
		if hdr.idFrom == idListView && hdr.code == nmDblClk {
			nm := (*nmItemActivate)(unsafe.Pointer(lParam))
			idx := int(nm.iItem)
			app.mu.Lock()
			var out string
			if idx >= 0 && idx < len(app.items) {
				out = app.items[idx].output
			}
			app.mu.Unlock()
			if out != "" {
				revealInExplorer(out)
			}
		}
		return 0
	case wmCommand:
		id := wParam & 0xFFFF
		switch id {
		case idChkAuto, idChkReplace, idChkKeepLTC:
			c1, _, _ := procSendMessageW.Call(app.hChkAuto, bmGetCheck, 0, 0)
			c2, _, _ := procSendMessageW.Call(app.hChkRep, bmGetCheck, 0, 0)
			c3, _, _ := procSendMessageW.Call(app.hChkKeep, bmGetCheck, 0, 0)
			app.mu.Lock()
			app.cfg.AutoConvert = (c1 == bstChecked)
			app.cfg.ReplaceOriginal = (c2 == bstChecked)
			app.cfg.KeepLTC = (c3 == bstChecked)
			cfg := app.cfg
			app.mu.Unlock()
			saveConfig(cfg)
			app.syncUI()
		case idBtnAdd:
			app.openFileDialog()
		case idBtnClear:
			app.clearItems()
		case idBtnCancel:
			app.cancelConvert()
		case idBtnConvert:
			app.startConvert(nil)
		}
		return 0
	case wmDestroy:
		app.cancelConvert()
		if app.hFont != 0 {
			procDeleteObject.Call(app.hFont)
		}
		procPostQuitMessage.Call(0)
		return 0
	}
	ret, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func main() {
	// Support --selftest on Windows CLI too
	if len(os.Args) >= 3 && os.Args[1] == "--selftest" {
		res, err := analyzeFile(os.Args[2])
		if err != nil {
			fmt.Println("ERROR:", err)
			os.Exit(1)
		}
		fmt.Printf("TC=%s  %s  hasTC=%v\n", res.Timecode, res.Detail, res.AlreadyHasTC)
		return
	}

	runtime.LockOSThread()
	app.cfg = loadConfig()

	icc := initCommonControlsExStruct{dwSize: 8, dwICC: 0x00000004 | 0x00000020} // ICC_LISTVIEW_CLASSES | ICC_PROGRESS_CLASS
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	hInst, _, _ := procGetModuleHandleW.Call(0)
	hCur, _, _ := procLoadCursorW.Call(0, idcArrow)
	hIcon, _, _ := procLoadIconW.Call(hInst, 1) // Resource ID 1 = AppIcon.ico

	hdc, _, _ := procGetDC.Call(0)
	dpi, _, _ := procGetDeviceCaps.Call(hdc, logPixelsY)
	procReleaseDC.Call(0, hdc)
	if dpi == 0 {
		dpi = 96
	}
	app.dpi = int32(dpi)

	clsName := u16("TCStamperMainWindow")
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		hIcon:         hIcon,
		hIconSm:       hIcon,
		hCursor:       hCur,
		hbrBackground: colorBtnFace + 1,
		lpszClassName: clsName,
	}
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))

	hwnd, _, _ := procCreateWindowExW.Call(
		wsExAcceptFiles,
		uintptr(unsafe.Pointer(clsName)),
		uintptr(unsafe.Pointer(u16("时码嵌入器 (TCStamper)"))),
		wsOverlappedWindow|wsVisible,
		0x80000000, 0x80000000,
		uintptr(app.sc(700)), uintptr(app.sc(460)),
		0, 0, hInst, 0,
	)
	app.hwnd = hwnd
	procDragAcceptFiles.Call(hwnd, 1)

	// Create crisp UI font (Microsoft YaHei UI)
	fontH := -int32(14 * app.dpi / 96)
	app.hFont, _, _ = procCreateFontW.Call(
		uintptr(fontH), 0, 0, 0, 400, 0, 0, 0, 1, 0, 0, 5, 0,
		uintptr(unsafe.Pointer(u16("Microsoft YaHei UI"))),
	)

	mk := func(ex uint32, cls, txt string, style uint32, id uintptr) uintptr {
		h, _, _ := procCreateWindowExW.Call(
			uintptr(ex), uintptr(unsafe.Pointer(u16(cls))), uintptr(unsafe.Pointer(u16(txt))),
			uintptr(wsChild|wsVisible|style), 0, 0, 10, 10, hwnd, id, hInst, 0,
		)
		procSendMessageW.Call(h, wmSetFont, app.hFont, 1)
		return h
	}

	app.hList = mk(wsExClientEdge, "SysListView32", "", lvsReport|lvsShowSelAlways|wsBorder, idListView)
	procSendMessageW.Call(app.hList, lvmSetExtStyle, 0, lvsExFullRowSel|lvsExGridLines|lvsExDoubleBuf)
	cols := []string{"文件名", "时码", "状态"}
	for i, title := range cols {
		col := lvColumnW{mask: lvcfFmt | lvcfWidth | lvcfText | lvcfSubItem, cx: app.sc(140), pszText: u16(title), iSubItem: int32(i)}
		procSendMessageW.Call(app.hList, lvmInsertColumnW, uintptr(i), uintptr(unsafe.Pointer(&col)))
	}

	app.hProg = mk(0, "msctls_progress32", "", pbsSmooth, idProgress)
	procSendMessageW.Call(app.hProg, pbmSetRange32, 0, 100)
	app.hProgLbl = mk(0, "STATIC", "就绪", ssLeft|ssEndEllips, idProgLabel)

	app.hChkAuto = mk(0, "BUTTON", "拖入即转换", bsAutoCheckBox|wsTabStop, idChkAuto)
	app.hChkRep = mk(0, "BUTTON", "替换原文件", bsAutoCheckBox|wsTabStop, idChkReplace)
	app.hChkKeep = mk(0, "BUTTON", "保留 LTC 声道", bsAutoCheckBox|wsTabStop, idChkKeepLTC)

	if app.cfg.AutoConvert {
		procSendMessageW.Call(app.hChkAuto, bmSetCheck, bstChecked, 0)
	}
	if app.cfg.ReplaceOriginal {
		procSendMessageW.Call(app.hChkRep, bmSetCheck, bstChecked, 0)
	}
	if app.cfg.KeepLTC {
		procSendMessageW.Call(app.hChkKeep, bmSetCheck, bstChecked, 0)
	}

	app.hBtnAdd = mk(0, "BUTTON", "添加文件", bsPushButton|wsTabStop, idBtnAdd)
	app.hBtnClear = mk(0, "BUTTON", "清空", bsPushButton|wsTabStop, idBtnClear)
	app.hBtnCancel = mk(0, "BUTTON", "取消", bsPushButton|wsTabStop, idBtnCancel)
	app.hBtnConv = mk(0, "BUTTON", "转换", bsDefPushButton|wsTabStop, idBtnConvert)
	app.hHint = mk(0, "STATIC", "", ssLeft|ssEndEllips, idHintLabel)

	app.layout()
	app.syncUI()
	procShowWindow.Call(hwnd, swShow)
	procUpdateWindow.Call(hwnd)

	go app.workerLoop()

	// Warn upfront if ffmpeg/ffprobe not found
	if findTool("ffmpeg") == "" || findTool("ffprobe") == "" {
		procMessageBoxW.Call(
			hwnd,
			uintptr(unsafe.Pointer(u16("未检测到 ffmpeg.exe 或 ffprobe.exe。\n\n请将它们放到 TCStamper.exe 同一目录下，或在终端运行：\nwinget install Gyan.FFmpeg"))),
			uintptr(unsafe.Pointer(u16("提示 - 时码嵌入器"))),
			0x00000030, // MB_ICONWARNING
		)
	}

	// Accept files passed via command line (dragged onto .exe icon)
	if len(os.Args) > 1 {
		app.addPaths(os.Args[1:])
	}

	var m msgStruct
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}
