package main

import (
	"fmt"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// 直接呼叫 Windows UI Automation(COM)。只列舉按鈕名稱,不讀輸入內容,也不會點擊。

type comObj struct{ vtbl *[64]uintptr }

func (o *comObj) call(i int, args ...uintptr) uintptr {
	r, _, _ := syscall.SyscallN(o.vtbl[i], append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)...)
	return r
}
func (o *comObj) release() {
	if o != nil {
		o.call(2)
	}
}

type variant struct {
	vt      uint16
	_       [3]uint16
	val, _p uint64
}

var (
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	oleaut32         = windows.NewLazySystemDLL("oleaut32.dll")
	pCoCreate        = ole32.NewProc("CoCreateInstance")
	pSysFreeString   = oleaut32.NewProc("SysFreeString")
	clsidUIA         = windows.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201, Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidUIA           = windows.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a, Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	pEnumWindows     = user32.NewProc("EnumWindows")
	pIsWindowVisible = user32.NewProc("IsWindowVisible")
	pGetWindowPID    = user32.NewProc("GetWindowThreadProcessId")
)

type uia struct{ auto, cond, cache *comObj }

// newUIA 必須在固定 OS thread 上建立與使用。
func newUIA() (*uia, error) {
	if err := windows.CoInitializeEx(0, windows.COINIT_MULTITHREADED); err != nil && err != syscall.Errno(1) {
		return nil, err
	}
	u := &uia{}
	if hr, _, _ := pCoCreate.Call(uintptr(unsafe.Pointer(&clsidUIA)), 0, 1, uintptr(unsafe.Pointer(&iidUIA)), uintptr(unsafe.Pointer(&u.auto))); int32(hr) < 0 {
		return nil, fmt.Errorf("UI Automation 初始化失敗 0x%x", uint32(hr))
	}
	v := variant{vt: 3, val: 50000} // ControlType == Button;x64 以指標傳 VARIANT
	if hr := u.auto.call(23, 30003, uintptr(unsafe.Pointer(&v)), uintptr(unsafe.Pointer(&u.cond))); int32(hr) < 0 {
		return nil, fmt.Errorf("CreatePropertyCondition 0x%x", uint32(hr))
	}
	if hr := u.auto.call(20, uintptr(unsafe.Pointer(&u.cache))); int32(hr) < 0 {
		return nil, fmt.Errorf("CreateCacheRequest 0x%x", uint32(hr))
	}
	u.cache.call(3, 30005) // 一次把 Name 帶回來,避免逐一跨程序呼叫
	return u, nil
}

func (u *uia) buttons(hwnd windows.HWND) ([]string, error) {
	var el, arr *comObj
	if hr := u.auto.call(6, uintptr(hwnd), uintptr(unsafe.Pointer(&el))); int32(hr) < 0 || el == nil {
		return nil, fmt.Errorf("ElementFromHandle 0x%x", uint32(hr))
	}
	defer el.release()
	if hr := el.call(8, 4, uintptr(unsafe.Pointer(u.cond)), uintptr(unsafe.Pointer(u.cache)), uintptr(unsafe.Pointer(&arr))); int32(hr) < 0 {
		return nil, fmt.Errorf("FindAll 0x%x", uint32(hr))
	}
	if arr == nil {
		return nil, nil
	}
	defer arr.release()
	var n int32
	arr.call(3, uintptr(unsafe.Pointer(&n)))
	var out []string
	for i := int32(0); i < n; i++ {
		var b *comObj
		if hr := arr.call(4, uintptr(i), uintptr(unsafe.Pointer(&b))); int32(hr) < 0 || b == nil {
			continue
		}
		var s *uint16
		if hr := b.call(55, uintptr(unsafe.Pointer(&s))); int32(hr) >= 0 && s != nil {
			out = append(out, windows.UTF16PtrToString(s))
			pSysFreeString.Call(uintptr(unsafe.Pointer(s)))
		}
		b.release()
	}
	return out, nil
}

type topWindow struct {
	hwnd windows.HWND
	exe  string
}

var (
	enumOut []topWindow // 只在偵測執行緒使用
	enumCB  = syscall.NewCallback(func(h windows.HWND, _ uintptr) uintptr {
		if v, _, _ := pIsWindowVisible.Call(uintptr(h)); v == 0 {
			return 1
		}
		var pid uint32
		pGetWindowPID.Call(uintptr(h), uintptr(unsafe.Pointer(&pid)))
		p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
		if err != nil {
			return 1
		}
		defer windows.CloseHandle(p)
		buf := make([]uint16, 1024)
		n := uint32(len(buf))
		if windows.QueryFullProcessImageName(p, 0, &buf[0], &n) == nil {
			enumOut = append(enumOut, topWindow{h, filepath.Base(windows.UTF16ToString(buf[:n]))})
		}
		return 1
	})
)

func topWindows() []topWindow {
	enumOut = nil
	pEnumWindows.Call(enumCB, 0)
	return enumOut
}

func (u *uia) scan(a *DesktopApp, wins []topWindow) State {
	st := Off
	for _, w := range wins {
		if !a.process.MatchString(w.exe) {
			continue
		}
		s := Unknown
		if b, err := u.buttons(w.hwnd); err == nil && len(b) > 0 {
			s = a.classify(b)
		}
		if s > st {
			st = s
		}
	}
	return st
}
