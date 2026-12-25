package biz

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
)

const petFileName = "pet-position.json"

type PetPreferences struct {
	X          int    `json:"X"`
	Y          int    `json:"Y"`
	Hidden     bool   `json:"Hidden,omitempty"`
	Display    string `json:"Display,omitempty"`
	ScreenKey  string `json:"ScreenKey,omitempty"`
	WorkX      int    `json:"WorkX,omitempty"`
	WorkY      int    `json:"WorkY,omitempty"`
	WorkWidth  int    `json:"WorkWidth,omitempty"`
	WorkHeight int    `json:"WorkHeight,omitempty"`
}

// The desktop loop owns this file. A hidden pet needs no loaded artwork
// or window, even when a previous position is unreadable.
type PetSettings struct {
	path    string
	current *PetPreferences
	damaged bool
}

func decodePet(data []byte) (*PetPreferences, error) {
	var prefs *PetPreferences
	if json.Unmarshal(data, &prefs) != nil || prefs == nil {
		return nil, errors.New("无法读取桌宠偏好")
	}
	return prefs, nil
}

func (p *PetSettings) Load(dir string) (*PetPreferences, error) {
	*p = PetSettings{path: filepath.Join(dir, petFileName)}
	data, err := regularFile(p.path, 64<<10)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err == nil {
		p.current, err = decodePet(data)
	}
	p.damaged = err != nil
	return p.current, err
}

func (p *PetSettings) Save(value PetPreferences) error {
	if p.path == "" {
		return nil
	}
	if p.current != nil && *p.current == value {
		return nil
	}
	if p.damaged {
		// Only a deliberate action can reach here. Keep the old file before
		// atomically replacing it. Never write through a link or a directory.
		data, err := regularFile(p.path, 64<<10)
		if err == nil {
			if _, err = decodePet(data); err == nil {
				return errors.New("桌宠偏好已变化，请重新启动")
			}
			if err = os.Link(p.path, p.path+".damaged-"+randomHex(6)); err != nil {
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		p.damaged = false
	}
	if err := writeJSONAtomic(p.path, value); err != nil {
		return err
	}
	p.current = &value
	return nil
}
