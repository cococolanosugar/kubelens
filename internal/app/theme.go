package app

import "github.com/egoist/mygo/ui"

// themeChoice is the appearance the window draws in, named in the settings
// file. Only two presets remain: VS Code Light Modern and Dark Modern.
type themeChoice string

const (
	themeLight themeChoice = "light"
	themeDark  themeChoice = "dark"
)

// themeChoices is the order the settings page offers them in.
var themeChoices = []themeChoice{themeLight, themeDark}

// themeLabel names a preset for the settings page.
func themeLabel(choice themeChoice) string {
	if isDarkTheme(choice) {
		return "Dark"
	}
	return "Light"
}

// isDarkTheme reports whether choice is the dark preset.
func isDarkTheme(choice themeChoice) bool {
	return choice == themeDark
}

// themeNamed reads the settings file's name. Legacy Paper / Graphite / Slate /
// Midnight names map onto Light / Dark so older config.json still opens.
func themeNamed(name string) themeChoice {
	switch themeChoice(name) {
	case themeDark, "graphite", "slate", "midnight":
		return themeDark
	default:
		return themeLight
	}
}

// darkThemeNamed picks the dark preset for FollowSystem. There is only one
// dark theme now; any legacy dark name still resolves to it.
func darkThemeNamed(dark string, fallback themeChoice) themeChoice {
	if dark != "" {
		if c := themeNamed(dark); isDarkTheme(c) {
			return c
		}
	}
	if isDarkTheme(fallback) {
		return fallback
	}
	return themeDark
}

// themeIndex is the preset's place in themeChoices, for the settings page's
// segmented control.
func themeIndex(choice themeChoice) int {
	for i, c := range themeChoices {
		if c == choice {
			return i
		}
	}
	return 0
}

// currentTheme is the theme this frame draws in: the chosen preset, or the
// matching light/dark preset while following the system's appearance.
func (s *State) currentTheme(systemDark bool) *ui.Theme {
	choice := s.themeChoice
	if s.followSystem {
		if systemDark {
			choice = themeDark
		} else {
			choice = themeLight
		}
	}
	if isDarkTheme(choice) {
		return darkModernTheme()
	}
	return lightModernTheme()
}

// lightModernTheme matches VS Code Light Modern: cool gray canvas, white
// panels, and the Windows/VS blue accent.
func lightModernTheme() *ui.Theme {
	accent := ui.Hex("#005FB8")
	return &ui.Theme{
		Background:     ui.Hex("#F3F3F3"),
		Surface:        ui.Hex("#FFFFFF"),
		SurfaceHover:   ui.Hex("#E8E8E8"),
		SurfacePressed: ui.Hex("#DADADA"),
		Border:         ui.Hex("#E5E5E5"),
		Text:           ui.Hex("#3B3B3B"),
		TextMuted:      ui.Hex("#616161"),
		Accent:         accent,
		AccentHover:    ui.Hex("#0C71C3"),
		AccentPressed:  ui.Hex("#004E99"),
		AccentText:     ui.Hex("#FFFFFF"),
		InactiveAccent: ui.Hex("#8AABB8"),
		Danger:         ui.Hex("#C72E0F"),
		Warning:        ui.Hex("#9D6D00"),
		Success:        ui.Hex("#388A34"),
		Selection:      ui.Hex("#CDE6F7"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#1F1F1F"),
		InverseText:    ui.Hex("#F3F3F3"),
		Scrollbar:      ui.Hex("#C2C2C2"),
		ScrollbarWidth: 6,
		Radius:         4,
	}
}

// darkModernTheme matches VS Code Dark Modern: near-black chrome, slightly
// raised editor surface, and #0078D4 accent.
func darkModernTheme() *ui.Theme {
	accent := ui.Hex("#0078D4")
	return &ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#181818"),
		Surface:        ui.Hex("#1F1F1F"),
		SurfaceHover:   ui.Hex("#2A2A2A"),
		SurfacePressed: ui.Hex("#323232"),
		Border:         ui.Hex("#2B2B2B"),
		Text:           ui.Hex("#CCCCCC"),
		TextMuted:      ui.Hex("#9D9D9D"),
		Accent:         accent,
		AccentHover:    ui.Hex("#1F8AE3"),
		AccentPressed:  ui.Hex("#0066B5"),
		AccentText:     ui.Hex("#FFFFFF"),
		InactiveAccent: ui.Hex("#3A4A5C"),
		Danger:         ui.Hex("#F14C4C"),
		Warning:        ui.Hex("#CCA700"),
		Success:        ui.Hex("#89D185"),
		Selection:      ui.Hex("#04395E"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#F3F3F3"),
		InverseText:    ui.Hex("#181818"),
		Scrollbar:      ui.Hex("#5A5A5A"),
		ScrollbarWidth: 6,
		Radius:         4,
	}
}

// tint blends accent into base.
func tint(base, accent ui.Color, amount float32) ui.Color {
	return base.Mix(accent, amount)
}

// selectedSurface returns the unified tinted surface color for active sidebar
// items and selected list rows across all themes.
func selectedSurface(t *ui.Theme) ui.Color {
	return tint(t.Surface, t.Accent, 0.16)
}

// subtleSurface returns a subtle neutral pill/badge surface over t.Surface.
func subtleSurface(t *ui.Theme) ui.Color {
	return tint(t.Surface, t.Text, 0.05)
}

// statusPillColors returns the tinted pill background and foreground color for a
// resource status string.
func statusPillColors(t *ui.Theme, status string) (bg, fg ui.Color) {
	fg = statusColor(t, status)
	bg = tint(t.Surface, fg, 0.12)
	return bg, fg
}

// selectionTheme is the theme the table's own subtree draws in (ui.Themed): a
// copy of t whose accent is a tint of itself, because the list paints the row
// it chose in the accent, whole, and mygo v0.10.0 has no per-row hook.
func selectionTheme(t *ui.Theme) *ui.Theme {
	sel := *t
	sel.Accent = tint(t.Surface, t.Accent, selectionTint)
	sel.AccentHover = tint(t.Surface, t.Accent, selectionTint+0.05)
	sel.AccentPressed = tint(t.Surface, t.Accent, selectionTint+0.10)
	sel.AccentText = t.Text
	sel.InactiveAccent = tint(t.Surface, t.Accent, selectionTint*0.6)
	sel.Focus = t.Accent
	return &sel
}

// selectionTint balances chosen-row visibility across Light and Dark Modern.
const selectionTint float32 = 0.20
