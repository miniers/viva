//go:build windows

package app

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	windowsplatform "github.com/vivaui/viva/internal/platform/windows"
)

func nativeRegisterGlobalShortcutWithResult(s GlobalShortcut, pressed func(), completed func(GlobalShortcutResult)) (func(), error) {
	stop, err := nativeRegisterGlobalShortcut(s, pressed)
	if err == nil && completed != nil {
		completed(GlobalShortcutResult{Status: GlobalShortcutBound})
	}
	return stop, err
}

const globalShortcutPunctuation = "`-=[]\\;',./"

func nativeRegisterGlobalShortcut(s GlobalShortcut, pressed func()) (func(), error) {
	var modifiers uint32
	if s.Modifiers&gfx.ModifierAlt != 0 {
		modifiers |= 1
	}
	if s.Modifiers&gfx.ModifierControl != 0 {
		modifiers |= 2
	}
	if s.Modifiers&gfx.ModifierShift != 0 {
		modifiers |= 4
	}
	if s.Modifiers&gfx.ModifierMeta != 0 {
		modifiers |= 8
	}
	key := uint32(0)
	if len(s.Key) == 1 && strings.IndexByte(globalShortcutPunctuation, s.Key[0]) >= 0 {
		virtualKey, ok := windowsplatform.ResolvePunctuationVirtualKey(rune(s.Key[0]))
		if !ok {
			return nil, fmt.Errorf("windows: global shortcut key %q is unavailable on the active keyboard layout", s.Key)
		}
		key = virtualKey
	} else if len(s.Key) == 1 {
		key = uint32(s.Key[0])
	} else if s.Key[0] == 'F' {
		n, _ := strconv.Atoi(s.Key[1:])
		key = uint32(0x70 + n - 1)
	} else {
		switch s.Key {
		case "SPACE":
			key = 0x20
		case "ENTER":
			key = 0x0d
		case "ESCAPE":
			key = 0x1b
		case "TAB":
			key = 9
		}
	}
	return windowsplatform.RegisterGlobalShortcut(modifiers, key, pressed)
}
