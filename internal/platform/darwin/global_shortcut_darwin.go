package darwin

/*
#cgo LDFLAGS: -framework Carbon
#include <Carbon/Carbon.h>
#include <stdint.h>
int32_t viva_global_shortcut_register(uint32_t code, uint32_t modifiers, uint32_t identifier, EventHotKeyRef *reference);
void viva_global_shortcut_unregister(EventHotKeyRef reference);
int32_t viva_global_shortcut_test_event(uint32_t identifier, uint32_t kind);
int32_t viva_global_shortcut_layout_chars(const uint32_t *codes, uint32_t count, int32_t ascii_capable, int32_t shifted, uint32_t *out_chars);
*/
import "C"

import (
	"fmt"
	"strconv"
	"sync"
	"sync/atomic"

	"github.com/vivaui/viva/gfx"
)

type carbonShortcut struct {
	id     uint32
	ref    C.EventHotKeyRef
	events chan struct{}
	stop   chan struct{}
	closed atomic.Bool
	down   bool // main thread only
}

var nextCarbonShortcut atomic.Uint32
var carbonShortcuts sync.Map // uint32 -> *carbonShortcut

// RegisterGlobalShortcut uses the system hotkey API. It does not read other
// keystrokes or need Accessibility or Input Monitoring permissions.
func RegisterGlobalShortcut(modifiers gfx.Modifiers, key string, pressed func()) (func(), error) {
	binding, err := registerCarbonShortcut(modifiers, key, pressed)
	if err != nil {
		return nil, err
	}
	return binding.close, nil
}

func registerCarbonShortcut(modifiers gfx.Modifiers, key string, pressed func()) (*carbonShortcut, error) {
	code, ok := carbonKeycode(key)
	if !ok {
		return nil, fmt.Errorf("darwin: global shortcut key %q is unsupported", key)
	}
	mask := C.uint32_t(0)
	if modifiers&gfx.ModifierShift != 0 {
		mask |= C.shiftKey
	}
	if modifiers&gfx.ModifierControl != 0 {
		mask |= C.controlKey
	}
	if modifiers&gfx.ModifierAlt != 0 {
		mask |= C.optionKey
	}
	if modifiers&gfx.ModifierMeta != 0 {
		mask |= C.cmdKey
	}
	id := nextCarbonShortcut.Add(1)
	binding := &carbonShortcut{id: id, events: make(chan struct{}, 1), stop: make(chan struct{})}
	carbonShortcuts.Store(id, binding)
	var ref C.EventHotKeyRef
	if status := C.viva_global_shortcut_register(code, mask, C.uint32_t(id), &ref); status != 0 {
		carbonShortcuts.Delete(id)
		return nil, fmt.Errorf("darwin: register global shortcut (OSStatus %d)", status)
	}
	binding.ref = ref
	go func() {
		for {
			select {
			case <-binding.stop:
				return
			case <-binding.events:
				select {
				case <-binding.stop:
					return
				default:
				}
				pressed()
			}
		}
	}()
	return binding, nil
}

func (b *carbonShortcut) close() {
	// Do not make the AppKit thread wait for a worker that is itself waiting
	// to unregister on AppKit. Only the first caller performs the release.
	if b.closed.Swap(true) {
		return
	}
	carbonShortcuts.Delete(b.id)
	close(b.stop)
	C.viva_global_shortcut_unregister(b.ref)
}

//export vivaGlobalShortcutEvent
func vivaGlobalShortcutEvent(identifier, kind C.uint32_t) C.int {
	value, ok := carbonShortcuts.Load(uint32(identifier))
	if !ok {
		return 0
	}
	b := value.(*carbonShortcut)
	if kind == C.kEventHotKeyReleased {
		b.down = false
	} else if !b.down {
		b.down = true
		select {
		case b.events <- struct{}{}:
		default:
		}
	}
	return 1
}

// carbonLayoutKeycodes lists main-keyboard physical keycodes (excluding the
// numeric keypad) consulted when resolving a character key against the active
// macOS keyboard layout.
var carbonLayoutKeycodes = [...]C.uint32_t{
	C.kVK_ANSI_A, C.kVK_ANSI_B, C.kVK_ANSI_C, C.kVK_ANSI_D, C.kVK_ANSI_E, C.kVK_ANSI_F,
	C.kVK_ANSI_G, C.kVK_ANSI_H, C.kVK_ANSI_I, C.kVK_ANSI_J, C.kVK_ANSI_K, C.kVK_ANSI_L, C.kVK_ANSI_M,
	C.kVK_ANSI_N, C.kVK_ANSI_O, C.kVK_ANSI_P, C.kVK_ANSI_Q, C.kVK_ANSI_R, C.kVK_ANSI_S, C.kVK_ANSI_T,
	C.kVK_ANSI_U, C.kVK_ANSI_V, C.kVK_ANSI_W, C.kVK_ANSI_X, C.kVK_ANSI_Y, C.kVK_ANSI_Z,
	C.kVK_ANSI_0, C.kVK_ANSI_1, C.kVK_ANSI_2, C.kVK_ANSI_3, C.kVK_ANSI_4,
	C.kVK_ANSI_5, C.kVK_ANSI_6, C.kVK_ANSI_7, C.kVK_ANSI_8, C.kVK_ANSI_9,
	C.kVK_ANSI_Grave, C.kVK_ANSI_Minus, C.kVK_ANSI_Equal,
	C.kVK_ANSI_LeftBracket, C.kVK_ANSI_RightBracket, C.kVK_ANSI_Backslash,
	C.kVK_ANSI_Semicolon, C.kVK_ANSI_Quote,
	C.kVK_ANSI_Comma, C.kVK_ANSI_Period, C.kVK_ANSI_Slash,
	C.kVK_ISO_Section, C.kVK_JIS_Yen, C.kVK_JIS_Underscore,
}

func currentCarbonLayoutChars(asciiCapable, shifted bool) []rune {
	var out [len(carbonLayoutKeycodes)]C.uint32_t
	asciiFlag, shiftFlag := C.int32_t(0), C.int32_t(0)
	if asciiCapable {
		asciiFlag = 1
	}
	if shifted {
		shiftFlag = 1
	}
	if C.viva_global_shortcut_layout_chars(&carbonLayoutKeycodes[0], C.uint32_t(len(carbonLayoutKeycodes)), asciiFlag, shiftFlag, &out[0]) == 0 {
		return nil
	}
	chars := make([]rune, len(out))
	for i, ch := range out {
		chars[i] = rune(ch)
	}
	return chars
}

func carbonKeycode(key string) (C.uint32_t, bool) {
	if code, ok := carbonNamedKeycode(key); ok {
		return code, true
	}
	if _, ok := carbonANSIKeycode(key); !ok {
		return 0, false
	}
	current := currentCarbonLayoutChars(false, false)
	ascii := currentCarbonLayoutChars(true, false)
	if code, ok := resolveCarbonKeycode(key, current, ascii, nil, nil); ok {
		return code, true
	}
	if len(key) == 1 && key[0] >= '0' && key[0] <= '9' {
		return resolveCarbonKeycode(key, current, ascii, currentCarbonLayoutChars(false, true), currentCarbonLayoutChars(true, true))
	}
	return 0, false
}

func resolveCarbonKeycode(key string, current, ascii, currentShifted, asciiShifted []rune) (C.uint32_t, bool) {
	if code, ok := carbonNamedKeycode(key); ok {
		return code, true
	}
	fallback, ok := carbonANSIKeycode(key)
	if !ok {
		return 0, false
	}
	if len(current) == 0 && len(ascii) == 0 {
		return fallback, true
	}
	target := key[0]
	match := func(ch rune) bool {
		if target >= 'A' && target <= 'Z' {
			return ch == rune(target) || ch == rune(target+('a'-'A'))
		}
		return ch == rune(target)
	}
	for _, table := range [][]rune{current, ascii} {
		for i := 0; i < len(table) && i < len(carbonLayoutKeycodes); i++ {
			if match(table[i]) {
				return carbonLayoutKeycodes[i], true
			}
		}
	}
	// Layouts such as French AZERTY place digits on the Shift level of the
	// digit row; punctuation stays unshifted-only so shifted punctuation (such
	// as '/' on German Shift+7) never binds a different physical key.
	if target >= '0' && target <= '9' {
		for _, table := range [][]rune{currentShifted, asciiShifted} {
			for i := 0; i < len(table) && i < len(carbonLayoutKeycodes); i++ {
				if match(table[i]) {
					return carbonLayoutKeycodes[i], true
				}
			}
		}
	}
	return 0, false
}

func carbonNamedKeycode(key string) (C.uint32_t, bool) {
	functions := [...]C.uint32_t{C.kVK_F1, C.kVK_F2, C.kVK_F3, C.kVK_F4, C.kVK_F5, C.kVK_F6, C.kVK_F7,
		C.kVK_F8, C.kVK_F9, C.kVK_F10, C.kVK_F11, C.kVK_F12, C.kVK_F13, C.kVK_F14, C.kVK_F15, C.kVK_F16,
		C.kVK_F17, C.kVK_F18, C.kVK_F19, C.kVK_F20}
	if len(key) > 1 && key[0] == 'F' {
		n, err := strconv.Atoi(key[1:])
		if err == nil && n >= 1 && n <= len(functions) {
			return functions[n-1], true
		}
	}
	switch key {
	case "SPACE":
		return C.kVK_Space, true
	case "ENTER":
		return C.kVK_Return, true
	case "ESCAPE":
		return C.kVK_Escape, true
	case "TAB":
		return C.kVK_Tab, true
	}
	return 0, false
}

func carbonANSIKeycode(key string) (C.uint32_t, bool) {
	letters := [...]C.uint32_t{C.kVK_ANSI_A, C.kVK_ANSI_B, C.kVK_ANSI_C, C.kVK_ANSI_D, C.kVK_ANSI_E, C.kVK_ANSI_F,
		C.kVK_ANSI_G, C.kVK_ANSI_H, C.kVK_ANSI_I, C.kVK_ANSI_J, C.kVK_ANSI_K, C.kVK_ANSI_L, C.kVK_ANSI_M,
		C.kVK_ANSI_N, C.kVK_ANSI_O, C.kVK_ANSI_P, C.kVK_ANSI_Q, C.kVK_ANSI_R, C.kVK_ANSI_S, C.kVK_ANSI_T,
		C.kVK_ANSI_U, C.kVK_ANSI_V, C.kVK_ANSI_W, C.kVK_ANSI_X, C.kVK_ANSI_Y, C.kVK_ANSI_Z}
	digits := [...]C.uint32_t{C.kVK_ANSI_0, C.kVK_ANSI_1, C.kVK_ANSI_2, C.kVK_ANSI_3, C.kVK_ANSI_4,
		C.kVK_ANSI_5, C.kVK_ANSI_6, C.kVK_ANSI_7, C.kVK_ANSI_8, C.kVK_ANSI_9}
	if len(key) == 1 {
		c := key[0]
		if 'A' <= c && c <= 'Z' {
			return letters[c-'A'], true
		}
		if '0' <= c && c <= '9' {
			return digits[c-'0'], true
		}
	}
	switch key {
	case "`":
		return C.kVK_ANSI_Grave, true
	case "-":
		return C.kVK_ANSI_Minus, true
	case "=":
		return C.kVK_ANSI_Equal, true
	case "[":
		return C.kVK_ANSI_LeftBracket, true
	case "]":
		return C.kVK_ANSI_RightBracket, true
	case "\\":
		return C.kVK_ANSI_Backslash, true
	case ";":
		return C.kVK_ANSI_Semicolon, true
	case "'":
		return C.kVK_ANSI_Quote, true
	case ",":
		return C.kVK_ANSI_Comma, true
	case ".":
		return C.kVK_ANSI_Period, true
	case "/":
		return C.kVK_ANSI_Slash, true
	}
	return 0, false
}

// sendCarbonShortcutTestEvent exercises the real application event handler
// without injecting keyboard input into the host desktop.
func sendCarbonShortcutTestEvent(id uint32, down bool) int32 {
	kind := C.uint32_t(C.kEventHotKeyReleased)
	if down {
		kind = C.kEventHotKeyPressed
	}
	return int32(C.viva_global_shortcut_test_event(C.uint32_t(id), kind))
}
