//go:build windows

package windows

import (
	"os"
	"testing"
)

func TestResolvePunctuationVirtualKeyUsesLayout(t *testing.T) {
	// German layout: '-' is unshifted VK_OEM_MINUS (0xbd), '/' requires Shift
	// on '7' (0x0137), and '\' requires AltGr on VK_OEM_4 (0x06db).
	german := map[rune]int16{
		'-':  0x00bd,
		'/':  0x0137,
		'\\': 0x06db,
	}
	scan := func(r rune) int16 {
		if v, ok := german[r]; ok {
			return v
		}
		return -1
	}
	if vk, ok := resolvePunctuationVirtualKey('-', scan); !ok || vk != 0xbd {
		t.Errorf("resolve '-' = (%#x, %v), want (0xbd, true)", vk, ok)
	}
	for _, ch := range []rune{'/', '\\', '['} {
		if vk, ok := resolvePunctuationVirtualKey(ch, scan); ok {
			t.Errorf("resolve %q = (%#x, true), want unavailable", ch, vk)
		}
	}
}

func TestNativeGlobalShortcutRegistration(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_GLOBAL_SHORTCUT_TEST") != "1" {
		t.Skip("opt in to native desktop hotkey registration")
	}
	// Ctrl+Alt+Shift+F22 avoids common application and debugger shortcuts.
	stop, err := RegisterGlobalShortcut(7, 0x85, func() {})
	if err != nil {
		t.Fatal(err)
	}
	defer stop()
	if duplicate, err := RegisterGlobalShortcut(7, 0x85, func() {}); err == nil {
		duplicate()
		t.Fatal("OS accepted a conflicting registration")
	}
	stop()
	stop()
	replacement, err := RegisterGlobalShortcut(7, 0x85, func() {})
	if err != nil {
		t.Fatalf("stop did not release OS registration: %v", err)
	}
	replacement()
}
