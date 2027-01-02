package darwin

import (
	"os"
	"testing"
	"time"

	"github.com/vivaui/viva/gfx"
)

func TestCarbonPunctuationKeycodes(t *testing.T) {
	// The kVK_ANSI codes in HIToolbox/Events.h.
	for key, want := range map[string]uint32{
		"`": 0x32, "-": 0x1b, "=": 0x18, "[": 0x21, "]": 0x1e, "\\": 0x2a,
		";": 0x29, "'": 0x27, ",": 0x2b, ".": 0x2f, "/": 0x2c,
	} {
		if code, ok := carbonANSIKeycode(key); !ok || uint32(code) != want {
			t.Errorf("carbonANSIKeycode(%q) = %#x, %v, want %#x", key, uint32(code), ok, want)
		}
	}
}

func TestResolveCarbonKeycodeUsesActiveLayout(t *testing.T) {
	layoutWith := func(overrides map[uint32]rune) []rune {
		chars := make([]rune, len(carbonLayoutKeycodes))
		for i, code := range carbonLayoutKeycodes {
			if ch, ok := overrides[uint32(code)]; ok {
				chars[i] = ch
			}
		}
		return chars
	}
	// German QWERTZ: Z is on kVK_ANSI_Y (0x10), Y is on kVK_ANSI_Z (0x06),
	// '-' is on kVK_ANSI_Slash (0x2c), '7' is on kVK_ANSI_7 (0x1a), and '/'
	// is only produced with Shift+7 (not unshifted on any key).
	german := layoutWith(map[uint32]rune{
		0x10: 'z', 0x06: 'y', 0x2c: '-', 0x1a: '7', 0x1b: 'ß',
	})
	germanShifted := layoutWith(map[uint32]rune{
		0x1a: '/', 0x1b: '?', 0x2c: '_',
	})
	for _, tc := range []struct {
		key    string
		want   uint32
		wantOK bool
	}{
		{"7", 0x1a, true},
		{"-", 0x2c, true},
		{"Z", 0x10, true},
		{"Y", 0x06, true},
		{"/", 0, false},
		{"\\", 0, false},
		{"SPACE", 0x31, true},
	} {
		code, ok := resolveCarbonKeycode(tc.key, german, german, germanShifted, germanShifted)
		if ok != tc.wantOK || uint32(code) != tc.want {
			t.Errorf("german resolveCarbonKeycode(%q) = (%#x, %v), want (%#x, %v)", tc.key, uint32(code), ok, tc.want, tc.wantOK)
		}
	}

	// French AZERTY: digit row places non-ASCII 'è' unshifted on kVK_ANSI_7
	// (0x1a) and '7' on Shift; ';' is unshifted on 0x29 with '.' on Shift.
	french := layoutWith(map[uint32]rune{0x1a: 'è', 0x29: ';'})
	frenchShifted := layoutWith(map[uint32]rune{0x1a: '7', 0x29: '.'})
	for _, tc := range []struct {
		key    string
		want   uint32
		wantOK bool
	}{
		{"7", 0x1a, true},
		{";", 0x29, true},
		{".", 0, false},
	} {
		code, ok := resolveCarbonKeycode(tc.key, french, french, frenchShifted, frenchShifted)
		if ok != tc.wantOK || uint32(code) != tc.want {
			t.Errorf("french resolveCarbonKeycode(%q) = (%#x, %v), want (%#x, %v)", tc.key, uint32(code), ok, tc.want, tc.wantOK)
		}
	}

	// Non-Latin layout (e.g. Russian) falls back to the ASCII-capable layout.
	russian := layoutWith(map[uint32]rune{0x08: 'с', 0x2a: 'ё'})
	us := layoutWith(map[uint32]rune{0x08: 'c', 0x2a: '\\', 0x2c: '/'})
	if code, ok := resolveCarbonKeycode("\\", russian, us, nil, nil); !ok || uint32(code) != 0x2a {
		t.Errorf("russian->us resolveCarbonKeycode(\"\\\\\") = (%#x, %v), want (0x2a, true)", uint32(code), ok)
	}
	if code, ok := resolveCarbonKeycode("C", russian, us, nil, nil); !ok || uint32(code) != 0x08 {
		t.Errorf("russian->us resolveCarbonKeycode(\"C\") = (%#x, %v), want (0x08, true)", uint32(code), ok)
	}
	// Verify the live macOS layout query resolves standard keys without error.
	for _, key := range []string{"A", "7", "SPACE", "F1"} {
		if _, ok := carbonKeycode(key); !ok {
			t.Errorf("carbonKeycode(%q) failed on active macOS layout", key)
		}
	}
}

func TestNativeCarbonGlobalShortcut(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_GLOBAL_SHORTCUT_TEST") != "1" {
		t.Skip("requires a macOS desktop session")
	}
	const modifiers = gfx.ModifierControl | gfx.ModifierAlt | gfx.ModifierShift
	calls := make(chan struct{}, 2)
	binding, err := registerCarbonShortcut(modifiers, "G", func() { calls <- struct{}{} })
	if err != nil {
		t.Fatal(err)
	}
	defer binding.close()
	if other, err := registerCarbonShortcut(modifiers, "G", func() {}); err == nil {
		other.close()
		t.Fatal("Carbon accepted a conflicting binding")
	}
	send := func(down bool) {
		t.Helper()
		if status := sendCarbonShortcutTestEvent(binding.id, down); status != 0 {
			t.Fatalf("dispatch Carbon hotkey event: OSStatus %d", status)
		}
	}
	wait := func() {
		t.Helper()
		select {
		case <-calls:
		case <-time.After(2 * time.Second):
			t.Fatal("Carbon event did not deliver its callback")
		}
	}
	send(true)
	wait()
	send(true)
	select {
	case <-calls:
		t.Fatal("repeated press retriggered callback")
	default:
	}
	send(false)
	send(true)
	wait()
	select {
	case <-calls:
		t.Fatal("repeated press retriggered callback")
	default:
	}
	binding.close()
	binding.close()
	if status := sendCarbonShortcutTestEvent(binding.id, true); status == 0 {
		t.Fatal("stopped binding still claims the event")
	}
	again, err := registerCarbonShortcut(modifiers, "G", func() {})
	if err != nil {
		t.Fatalf("stop did not release Carbon hotkey: %v", err)
	}
	again.close()
}
