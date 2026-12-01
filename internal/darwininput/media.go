package darwininput

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// NX_KEYTYPE_* from IOKit/hidsystem/ev_keymap.h. Play and pause are the
// same transport button; ownership follows its NX code, not its spelling.
var mediaKeyCodes = map[string]uint16{
	"audio_vol_up": 0, "audio_vol_down": 1, "lights_mon_up": 2, "lights_mon_down": 3,
	"audio_mute": 7, "audio_play": 16, "audio_pause": 16, "audio_next": 17, "audio_prev": 18,
	"lights_kbd_up": 21, "lights_kbd_down": 22, "lights_kbd_toggle": 23,
}

type mediaHold struct {
	code uint16
	up   uintptr // Owned, prepared release event; belongs to backend.system.
}

func (backend *Backend) mediaKey(event KeyEvent, code uint16) error {
	if event.PID != 0 {
		return fmt.Errorf("%w: macOS media keys do not target individual processes", ErrUnsupported)
	}
	for _, modifier := range event.Modifiers {
		if !strings.EqualFold(modifier, "none") {
			return fmt.Errorf("%w: macOS media keys do not support modifiers", ErrUnsupported)
		}
	}
	backend.mu.Lock()
	defer backend.mu.Unlock()
	system, err := backend.keyboardReadyLocked()
	if err != nil {
		return err
	}
	held := slices.IndexFunc(backend.ownedMedia, func(h mediaHold) bool { return h.code == code })
	if !event.Tap && !event.Down {
		if held < 0 {
			return fmt.Errorf("%w: media key %q was not pressed by this backend", ErrOwnership, event.Key)
		}
		return backend.releaseMediaLocked(system, held)
	}
	if held >= 0 {
		return fmt.Errorf("%w: media key %q is already held by RobotGo", ErrOwnership, event.Key)
	}
	flags, err := system.ModifierFlags()
	if err != nil {
		return err
	}
	if (flags|backend.ownedModifierFlagsLocked())&keyboardShortcutFlags != 0 {
		return fmt.Errorf("%w: release active keyboard modifiers before posting a media key", ErrOwnership)
	}
	// NX codes cannot be queried with CGEventSourceKeyState: those are
	// unrelated physical keycodes. Only release holds created by this backend.
	down, err := system.createMediaEvent(code, true)
	if err != nil {
		return err
	}
	defer system.releaseMediaEvent(down)
	up, err := system.createMediaEvent(code, false)
	if err != nil {
		return err // No down is ever posted without an owned matching up.
	}
	if err := system.postMediaEvent(down); err != nil {
		system.releaseMediaEvent(up)
		return err
	}
	backend.ownedMedia = append(backend.ownedMedia, mediaHold{code, up})
	if event.Tap {
		i := len(backend.ownedMedia) - 1
		if err := backend.releaseMediaLocked(system, i); err != nil {
			// Retry the failed tap release. If retry also fails, Close or an
			// explicit up can use the retained event from the same source.
			return errors.Join(err, backend.releaseMediaLocked(system, i))
		}
	}
	return nil
}

func (backend *Backend) releaseMediaLocked(system inputSystem, index int) error {
	event := backend.ownedMedia[index].up
	if err := system.postMediaEvent(event); err != nil {
		return err
	}
	system.releaseMediaEvent(event)
	backend.ownedMedia = slices.Delete(backend.ownedMedia, index, index+1)
	return nil
}
