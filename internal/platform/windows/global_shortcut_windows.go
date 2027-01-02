//go:build windows

package windows

import (
	"fmt"
	"runtime"
	"sync"
	"unsafe"
)

var vkKeyScanEx = user.NewProc("VkKeyScanExW")

// ResolvePunctuationVirtualKey resolves a punctuation character to the virtual
// key that produces it unshifted on the active keyboard layout. Characters that
// require Shift or AltGr on the active layout are rejected so registration
// never binds a different physical key.
func ResolvePunctuationVirtualKey(ch rune) (uint32, bool) {
	layout, _, _ := getKeyboardLayout.Call(0)
	return resolvePunctuationVirtualKey(ch, func(r rune) int16 {
		ret, _, _ := vkKeyScanEx.Call(uintptr(r), layout)
		return int16(ret)
	})
}

func resolvePunctuationVirtualKey(ch rune, scan func(rune) int16) (uint32, bool) {
	if scan == nil {
		return 0, false
	}
	value := scan(ch)
	if value == -1 {
		return 0, false
	}
	vk := uint32(uint16(value) & 0xff)
	shiftState := uint8((uint16(value) >> 8) & 0xff)
	if vk == 0 || shiftState != 0 {
		return 0, false
	}
	return vk, true
}

// RegisterGlobalShortcut uses a private, blocking Win32 message queue. The
// thread exists only for a live registration and never polls or paints.
func RegisterGlobalShortcut(modifiers, key uint32, pressed func()) (func(), error) {
	registerGlobalHotKey := user.NewProc("RegisterHotKey")
	unregisterGlobalHotKey := user.NewProc("UnregisterHotKey")
	peekGlobalHotKeyMessage := user.NewProc("PeekMessageW")
	if key == 0x7b {
		return nil, fmt.Errorf("windows: F12 is reserved for debuggers")
	}
	type ready struct {
		thread uintptr
		err    error
	}
	started := make(chan ready, 1)
	done := make(chan struct{})
	events := make(chan struct{}, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		var msg message
		peekGlobalHotKeyMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
		ok, _, err := registerGlobalHotKey.Call(0, 1, uintptr(modifiers|0x4000), uintptr(key))
		if ok == 0 {
			started <- ready{err: fmt.Errorf("windows: register global shortcut: %w", err)}
			return
		}
		defer unregisterGlobalHotKey.Call(0, 1)
		thread, _, _ := getCurrentThread.Call()
		started <- ready{thread: thread}
		for {
			result, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if result == 0 || int32(result) == -1 {
				return
			}
			if msg.Kind == 0x0312 {
				select {
				case events <- struct{}{}:
				default:
				}
			}
		}
	}()
	r := <-started
	if r.err != nil {
		return nil, r.err
	}
	go func() {
		for {
			select {
			case <-events:
				select {
				case <-done:
					return
				default:
				}
				pressed()
			case <-done:
				return
			}
		}
	}()
	var once sync.Once
	return func() {
		once.Do(func() {
			select {
			case <-done:
				return
			default:
			}
			postThreadMessage.Call(r.thread, 0x0012, 0, 0)
			<-done
		})
	}, nil
}
