package app

import "github.com/egoist/mygo/ui"

// themeChoice is the appearance the window draws in, named in the settings
// file. Paper is the light preset; Graphite, Slate and Midnight are dark.
type themeChoice string

const (
	themePaper    themeChoice = "paper"
	themeGraphite themeChoice = "graphite"
	themeSlate    themeChoice = "slate"
	themeMidnight themeChoice = "midnight"
)

// themeChoices is the order the settings page offers them in.
var themeChoices = []themeChoice{themePaper, themeGraphite, themeSlate, themeMidnight}

// themeLabel names a preset for the settings page.
func themeLabel(choice themeChoice) string {
	switch choice {
	case themeGraphite:
		return "Graphite"
	case themeSlate:
		return "Slate"
	case themeMidnight:
		return "Midnight"
	default:
		return "Paper"
	}
}

// isDarkTheme reports whether choice is one of the dark presets.
func isDarkTheme(choice themeChoice) bool {
	return choice == themeGraphite || choice == themeSlate || choice == themeMidnight
}

// themeNamed reads the settings file's name, falling back to Paper: a file
// written before themes existed, or one naming a preset this build does not
// have, opens in the light theme.
func themeNamed(name string) themeChoice {
	switch themeChoice(name) {
	case themeGraphite:
		return themeGraphite
	case themeSlate:
		return themeSlate
	case themeMidnight:
		return themeMidnight
	default:
		return themePaper
	}
}

// darkThemeNamed picks the dark preset for FollowSystem: an explicit DarkTheme
// wins, otherwise a dark ThemeChoice, otherwise Graphite.
func darkThemeNamed(dark string, fallback themeChoice) themeChoice {
	if dark != "" {
		if c := themeNamed(dark); isDarkTheme(c) {
			return c
		}
	}
	if isDarkTheme(fallback) {
		return fallback
	}
	return themeGraphite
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
			if isDarkTheme(s.darkChoice) {
				choice = s.darkChoice
			} else {
				choice = themeGraphite
			}
		} else {
			choice = themePaper
		}
	}
	switch choice {
	case themeGraphite:
		return graphiteTheme()
	case themeSlate:
		return slateTheme()
	case themeMidnight:
		return midnightTheme()
	default:
		return paperTheme()
	}
}

// paperTheme is the light preset: crisp cool studio canvas, white cards,
// subtle borders and a clear indigo-blue accent.
func paperTheme() *ui.Theme {
	accent := ui.Hex("#3B5BDB")
	return &ui.Theme{
		Background:     ui.Hex("#F1F2F4"),
		Surface:        ui.Hex("#FFFFFF"),
		SurfaceHover:   ui.Hex("#F4F5F8"),
		SurfacePressed: ui.Hex("#EAECEF"),
		Border:         ui.Hex("#E0E3E9"),
		Text:           ui.Hex("#1A1D24"),
		TextMuted:      ui.Hex("#646C7A"),
		Accent:         accent,
		AccentHover:    ui.Hex("#4C6EF5"),
		AccentPressed:  ui.Hex("#364FC7"),
		AccentText:     ui.Hex("#FFFFFF"),
		InactiveAccent: ui.Hex("#9AA5C4"),
		Danger:         ui.Hex("#B83B37"),
		Warning:        ui.Hex("#A16A12"),
		Success:        ui.Hex("#257A52"),
		Selection:      ui.Hex("#D8E2FE"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#1F232B"),
		InverseText:    ui.Hex("#F5F7FA"),
		Scrollbar:      ui.Hex("#C9CED8"),
		ScrollbarWidth: 6,
		Radius:         6,
	}
}

// graphiteTheme is the neutral dark preset: deep charcoal canvas, elevated
// slate cards, and a brighter periwinkle accent that reads crisply on dark
// surfaces.
func graphiteTheme() *ui.Theme {
	accent := ui.Hex("#7C93E6")
	return &ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#121419"),
		Surface:        ui.Hex("#191C23"),
		SurfaceHover:   ui.Hex("#222630"),
		SurfacePressed: ui.Hex("#2A2F3B"),
		Border:         ui.Hex("#2A2F3B"),
		Text:           ui.Hex("#E6E8EE"),
		TextMuted:      ui.Hex("#959DAE"),
		Accent:         accent,
		AccentHover:    ui.Hex("#8FA4EE"),
		AccentPressed:  ui.Hex("#657AD6"),
		AccentText:     ui.Hex("#0D1017"),
		InactiveAccent: ui.Hex("#3B4357"),
		Danger:         ui.Hex("#E0746F"),
		Warning:        ui.Hex("#D8A657"),
		Success:        ui.Hex("#5FB88B"),
		Selection:      ui.Hex("#2B3759"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#EDEFF3"),
		InverseText:    ui.Hex("#14161B"),
		Scrollbar:      ui.Hex("#383F50"),
		ScrollbarWidth: 6,
		Radius:         6,
	}
}

// slateTheme is the high-contrast neutral dark preset for bright rooms or
// remote desktops: balanced gray surfaces and a crisp teal accent.
func slateTheme() *ui.Theme {
	accent := ui.Hex("#4FD1C5")
	return &ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#1D2126"),
		Surface:        ui.Hex("#252A30"),
		SurfaceHover:   ui.Hex("#2F353D"),
		SurfacePressed: ui.Hex("#383F48"),
		Border:         ui.Hex("#3A414A"),
		Text:           ui.Hex("#F1F4F6"),
		TextMuted:      ui.Hex("#AEB6BE"),
		Accent:         accent,
		AccentHover:    ui.Hex("#68DDD2"),
		AccentPressed:  ui.Hex("#3AB8AC"),
		AccentText:     ui.Hex("#091414"),
		InactiveAccent: ui.Hex("#47585B"),
		Danger:         ui.Hex("#EE7A72"),
		Warning:        ui.Hex("#E0B341"),
		Success:        ui.Hex("#63BE8C"),
		Selection:      ui.Hex("#264B4A"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#EFF3F5"),
		InverseText:    ui.Hex("#181C1F"),
		Scrollbar:      ui.Hex("#444C56"),
		ScrollbarWidth: 6,
		Radius:         6,
	}
}

// midnightTheme is the Lens-inspired deep navy-slate preset: cool ocean dark
// surfaces and a crisp sky-cyan accent.
func midnightTheme() *ui.Theme {
	accent := ui.Hex("#38BDF8")
	return &ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#171B22"),
		Surface:        ui.Hex("#1E242E"),
		SurfaceHover:   ui.Hex("#272F3C"),
		SurfacePressed: ui.Hex("#303948"),
		Border:         ui.Hex("#2E3746"),
		Text:           ui.Hex("#E8EEF5"),
		TextMuted:      ui.Hex("#94A3B8"),
		Accent:         accent,
		AccentHover:    ui.Hex("#5CCBF9"),
		AccentPressed:  ui.Hex("#1CA9EA"),
		AccentText:     ui.Hex("#09131C"),
		InactiveAccent: ui.Hex("#2D4859"),
		Danger:         ui.Hex("#F27474"),
		Warning:        ui.Hex("#E8B84B"),
		Success:        ui.Hex("#52C78E"),
		Selection:      ui.Hex("#1E3A52"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#F1F5F9"),
		InverseText:    ui.Hex("#0F172A"),
		Scrollbar:      ui.Hex("#3B475A"),
		ScrollbarWidth: 6,
		Radius:         6,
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

// selectionTint balances chosen-row visibility across Paper and dark presets.
const selectionTint float32 = 0.20
