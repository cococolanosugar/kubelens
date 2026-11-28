package app

import "github.com/xushc/kubelens/internal/store"

// stateHotbar is the Cluster Hotbar partition of State: contexts pinned to the
// left rail, and the named profiles that group them. It is embedded, so the
// fields stay promoted (s.hotbar, s.hotbarProfiles, and the rest).
//
// Pin, reorder, and profile edits run on the main thread in hotbar.go. The
// Hotbar has no background channel, so State.flush does not drain one for it.
// Health dots on the tiles are written by applyDial from the connection result.
type stateHotbar struct {
	hotbar            []string
	hotbarProfiles    []store.HotbarProfile
	activeHotbar      string
	hotbarProfileOpen bool
	hotbarProfileNew  string
}
