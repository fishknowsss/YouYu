package main

import (
	"golang.org/x/sys/windows/registry"
	"strings"
)

// Keep the original 1.x registry path for migration. The installation identifier is optional and distinct from the
// account signing seed. Read it only during an explicit activation.
func legacyDeviceKey() string {
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\118 Studio\YouYu`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	value, _, err := key.GetStringValue("DeviceKey")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(value)
}
