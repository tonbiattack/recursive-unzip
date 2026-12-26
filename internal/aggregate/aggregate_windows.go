//go:build windows

package aggregate

import (
	"encoding/json"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// 単一のプロセスへ引数を集約するためのWindowsメッセージ。
// WM_COPYDATA で同じ実行ファイルから起動された別プロセスのZIPパスを受け取る。
const (
	wmCopyData           = 0x004A
	wmTimer              = 0x0113
	wmDestroy            = 0x0002
	timerID              = 1
	quietPeriodMs        = 400
	maxWaitMs            = 3000
	copyDataMagic        = 0x52555A31
	errorAlready         = syscall.Errno(183)
	errorClassUsed       = syscall.Errno(1410)
	swHide               = 0
	swShow               = 5
	sendMessageTimeoutMs = 1000
	smtoAbortIfHung      = 0x0002
)

var (
	user32             = syscall.NewLazyDLL("user32.dll")
	kernel32           = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutexW   = kernel32.NewProc("CreateMutexW")
	procSetLastError   = kernel32.NewProc("SetLastError")
	procGetModuleH     = kernel32.NewProc("GetModuleHandleW")
	procGetConsoleWin  = kernel32.NewProc("GetConsoleWindow")
	procGetConsolePro  = kernel32.NewProc("GetConsoleProcessList")
	procRegisterClass  = user32.NewProc("RegisterClassExW")
	procCreateWindow   = user32.NewProc("CreateWindowExW")
	procFindWindow     = user32.NewProc("FindWindowW")
	procSendMsgTimeout = user32.NewProc("SendMessageTimeoutW")
	procDefWindowProc  = user32.NewProc("DefWindowProcW")
	procSetTimer       = user32.NewProc("SetTimer")
	procKillTimer      = user32.NewProc("KillTimer")
	procGetMessage     = user32.NewProc("GetMessageW")
	procTranslateMsg   = user32.NewProc("TranslateMessage")
	procDispatchMsg    = user32.NewProc("DispatchMessageW")
	procDestroyWindow  = user32.NewProc("DestroyWindow")
	procPostQuit       = user32.NewProc("PostQuitMessage")
	procShowWindow     = user32.NewProc("ShowWindow")
)

// wndClassEx は WNDCLASSEXW と同じ配置の構造体。
type wndClassEx struct {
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

// copyDataStruct は Windows の COPYDATASTRUCT。
type copyDataStruct struct {
	dwData uintptr
	cbData uint32
	lpData uintptr
}

// msgStruct は Windows の MSG。
type msgStruct struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct {
		x int32
		y int32
	}
}

// queueMessage は別プロセスから受け取るZIPパスの一覧。
type queueMessage struct {
	Paths []string `json:"paths"`
}

// collectorState はリーダーが受信中の状態を保持する。
type collectorState struct {
	mu        sync.Mutex
	paths     []string
	seen      map[string]struct{}
	accepting atomic.Bool
	hwnd      uintptr
}

var activeCollector atomic.Pointer[collectorState]

// queueKey は実行ファイルと起動オプションごとに集約キーを分ける。
// 異なる配置先の実行ファイルや設定の異なる実行同士が同じキューへ混ざらないようにする。
func queueKey(scope string) string {
	exe, err := os.Executable()
	if err != nil {
		exe = os.Args[0]
	}
	if abs, err := filepath.Abs(exe); err == nil {
		exe = abs
	}
	h := fnv.New64a()
	_, _ = h.Write([]byte(strings.ToLower(exe) + "\x00" + scope))
	return fmt.Sprintf("%016x", h.Sum64())
}

// Gather は同じ実行ファイル・同じオプションで同時に起動されたインスタンスのパスを1つにまとめる。
// 戻り値の bool が false の場合はリーダーへ送信済みなので、呼び出し元は終了してよい。
func Gather(scope string, paths []string) ([]string, bool) {
	key := queueKey(scope)
	mutexName := "Local\\recursive-unzip-queue-" + key
	className := "RecursiveUnzipQueue_" + key

	ownConsole := hasOwnConsole()
	hidden := false
	deadline := time.Now().Add(maxWaitMs * time.Millisecond)

	for {
		handle, alreadyExists, err := createMutex(mutexName)
		if err != nil {
			if time.Now().After(deadline) {
				return paths, true
			}
			time.Sleep(25 * time.Millisecond)
			continue
		}
		if !alreadyExists {
			// 最初のプロセスがリーダーになる。リーダー自身も含めて静穏期間を待つ。
			if hidden && ownConsole {
				showConsole()
			}
			runtime.LockOSThread()
			merged := collectAsLeader(handle, className, paths)
			runtime.UnlockOSThread()
			return merged, true
		}
		// 既存のミューテックスを開いただけなので、自分のハンドルはすぐ閉じる。
		_ = syscall.CloseHandle(syscall.Handle(handle))

		if ownConsole && !hidden {
			hideConsole()
			hidden = true
		}

		hwnd := findWindow(className)
		if hwnd != 0 && sendMessage(hwnd, paths) {
			return nil, false
		}

		if time.Now().After(deadline) {
			// リーダーへ渡せない場合は、自プロセスで処理を続ける。
			if hidden && ownConsole {
				showConsole()
			}
			return paths, true
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// createMutex は名前付きミューテックスを作成またはオープンする。
func createMutex(name string) (uintptr, bool, error) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false, err
	}
	// 直前の呼び出しの LastError が残っていても誤判定しないよう初期化する。
	procSetLastError.Call(0)
	handle, _, lastErr := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(namePtr)))
	if handle == 0 {
		return 0, false, lastErr
	}
	if errno, ok := lastErr.(syscall.Errno); ok && errno == errorAlready {
		return handle, true, nil
	}
	return handle, false, nil
}

// collectAsLeader は非表示ウィンドウを作り、他のインスタンスからパスを集める。
func collectAsLeader(mutex uintptr, className string, ownPaths []string) []string {
	state := &collectorState{seen: make(map[string]struct{})}
	state.add(ownPaths)
	state.accepting.Store(true)
	activeCollector.Store(state)
	defer func() {
		state.accepting.Store(false)
		activeCollector.Store(nil)
		_ = syscall.CloseHandle(syscall.Handle(mutex))
	}()

	hinstance, _, _ := procGetModuleH.Call(0)
	classPtr, _ := syscall.UTF16PtrFromString(className)
	titlePtr, _ := syscall.UTF16PtrFromString("recursive-unzip-queue")

	callback := syscall.NewCallback(windowProc)
	wc := wndClassEx{
		cbSize:        uint32(unsafe.Sizeof(wndClassEx{})),
		lpfnWndProc:   callback,
		hInstance:     hinstance,
		lpszClassName: classPtr,
	}
	atom, _, regErr := procRegisterClass.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		if errno, ok := regErr.(syscall.Errno); !ok || errno != errorClassUsed {
			// クラス登録に失敗したら、集約せずにそのまま処理する。
			return state.snapshot()
		}
	}

	// ウィンドウは表示せず、メッセージの受け口としてだけ使う。
	hwnd, _, _ := procCreateWindow.Call(
		0,
		uintptr(unsafe.Pointer(classPtr)),
		uintptr(unsafe.Pointer(titlePtr)),
		0,
		0, 0, 0, 0,
		0, 0,
		hinstance,
		0,
	)
	if hwnd == 0 {
		return state.snapshot()
	}
	state.hwnd = hwnd
	activeCollector.Store(state)

	if r, _, _ := procSetTimer.Call(hwnd, timerID, quietPeriodMs, 0); r == 0 {
		_, _, _ = procDestroyWindow.Call(hwnd)
		return state.snapshot()
	}

	messageLoop()
	_, _, _ = procDestroyWindow.Call(hwnd)
	return state.snapshot()
}

// messageLoop は WM_COPYDATA とタイマーを処理し、静穏期間が過ぎたら抜ける。
func messageLoop() {
	var msg msgStruct
	for {
		r, _, _ := procGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		procTranslateMsg.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMsg.Call(uintptr(unsafe.Pointer(&msg)))
		runtime.KeepAlive(&msg)
	}
}

// windowProc はリーダーの非表示ウィンドウへ届くメッセージを処理する。
func windowProc(hwnd, message, wParam, lParam uintptr) uintptr {
	switch message {
	case wmCopyData:
		state := activeCollector.Load()
		if state == nil || !state.accepting.Load() || lParam == 0 {
			return 0
		}
		// Windows が COPYDATASTRUCT を指すポインタを渡してくる。
		cds := (*copyDataStruct)(unsafe.Add(nil, int(lParam)))
		if cds.dwData != copyDataMagic || cds.lpData == 0 || cds.cbData < 2 || cds.cbData%2 != 0 {
			return 0
		}
		utf16 := unsafe.Slice((*uint16)(unsafe.Add(nil, int(cds.lpData))), int(cds.cbData/2))
		var incoming queueMessage
		if err := json.Unmarshal([]byte(syscall.UTF16ToString(utf16)), &incoming); err != nil {
			return 0
		}
		state.add(incoming.Paths)
		// 新しいパスが届くたびに静穏期間を延長する。
		_, _, _ = procSetTimer.Call(hwnd, timerID, quietPeriodMs, 0)
		return 1
	case wmTimer:
		if wParam != timerID {
			break
		}
		state := activeCollector.Load()
		if state != nil {
			state.accepting.Store(false)
		}
		_, _, _ = procKillTimer.Call(hwnd, timerID)
		procPostQuit.Call(0)
		return 0
	case wmDestroy:
		procPostQuit.Call(0)
		return 0
	}
	r, _, _ := procDefWindowProc.Call(hwnd, message, wParam, lParam)
	return r
}

// findWindow はリーダーの非表示ウィンドウを探す。
func findWindow(className string) uintptr {
	classPtr, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return 0
	}
	hwnd, _, _ := procFindWindow.Call(uintptr(unsafe.Pointer(classPtr)), 0)
	return hwnd
}

// sendMessage は自分のパス一覧をリーダーへ渡す。受け入れられれば true を返す。
func sendMessage(hwnd uintptr, paths []string) bool {
	body, err := json.Marshal(queueMessage{Paths: paths})
	if err != nil {
		return false
	}
	utf16, err := syscall.UTF16FromString(string(body))
	if err != nil || len(utf16) == 0 {
		return false
	}
	cds := copyDataStruct{
		dwData: copyDataMagic,
		cbData: uint32(len(utf16) * 2),
		lpData: uintptr(unsafe.Pointer(&utf16[0])),
	}
	var result uintptr
	r, _, _ := procSendMsgTimeout.Call(
		hwnd,
		wmCopyData,
		hwnd,
		uintptr(unsafe.Pointer(&cds)),
		smtoAbortIfHung,
		sendMessageTimeoutMs,
		uintptr(unsafe.Pointer(&result)),
	)
	runtime.KeepAlive(utf16)
	return r != 0 && result != 0
}

// add は重複を除いてパスを追加する。
func (s *collectorState) add(paths []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.seen == nil {
		s.seen = make(map[string]struct{})
	}
	for _, path := range paths {
		if path == "" {
			continue
		}
		if _, ok := s.seen[path]; ok {
			continue
		}
		s.seen[path] = struct{}{}
		s.paths = append(s.paths, path)
	}
}

// snapshot は現在集まっているパスのコピーを返す。
func (s *collectorState) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, len(s.paths))
	copy(out, s.paths)
	return out
}

// hasOwnConsole はプロセスが自分専用のコンソールを持つかを判定する。
// Explorerから起動されたインスタンスは専用コンソールを持つが、既存のターミナルから
// 起動された場合は親シェルと共用している。
func hasOwnConsole() bool {
	if procGetConsoleWin.Addr() == 0 {
		return false
	}
	var ids [2]uint32
	count, _, _ := procGetConsolePro.Call(uintptr(unsafe.Pointer(&ids[0])), uintptr(len(ids)))
	return count == 1
}

func consoleHandle() uintptr {
	if procGetConsoleWin.Addr() == 0 {
		return 0
	}
	hwnd, _, _ := procGetConsoleWin.Call()
	return hwnd
}

func hideConsole() {
	if hwnd := consoleHandle(); hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swHide)
	}
}

func showConsole() {
	if hwnd := consoleHandle(); hwnd != 0 {
		_, _, _ = procShowWindow.Call(hwnd, swShow)
	}
}
