package app

import "github.com/egoist/mygo/ui"

// themeChoice is the appearance the window draws in, named in the settings
// file. Paper is the light preset, Graphite and Slate are dark: Slate keeps a
// neutral grey with more contrast for a remote desktop or a bright room.
type themeChoice string

const (
	themePaper    themeChoice = "paper"
	themeGraphite themeChoice = "graphite"
	themeSlate    themeChoice = "slate"
)

// themeChoices is the order the settings page offers them in.
var themeChoices = []themeChoice{themePaper, themeGraphite, themeSlate}

// themeLabel names a preset for the settings page.
func themeLabel(choice themeChoice) string {
	switch choice {
	case themeGraphite:
		return "Graphite"
	case themeSlate:
		return "Slate"
	default:
		return "Paper"
	}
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
	default:
		return themePaper
	}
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

// currentTheme is the theme this frame draws in: the chosen preset, or the one
// the system's appearance asks for while the window follows it. systemDark is
// the default theme's Dark, read before the window's theme is replaced.
func (s *State) currentTheme(systemDark bool) *ui.Theme {
	choice := s.themeChoice
	if s.followSystem {
		if systemDark {
			choice = themeGraphite
		} else {
			choice = themePaper
		}
	}
	switch choice {
	case themeGraphite:
		return graphiteTheme()
	case themeSlate:
		return slateTheme()
	default:
		return paperTheme()
	}
}

// paperTheme is the light preset: a warm page, white cards, hairlines and a
// muted indigo accent, so that a chosen row is a tint rather than a block of
// saturated blue.
func paperTheme() *ui.Theme {
	accent := ui.Hex("#4C5A8A")
	return &ui.Theme{
		Background:     ui.Hex("#F3F3F0"),
		Surface:        ui.Hex("#FFFFFF"),
		SurfaceHover:   ui.Hex("#F6F6F8"),
		SurfacePressed: ui.Hex("#EDEDF1"),
		Border:         ui.Hex("#E2E2E6"),
		Text:           ui.Hex("#1C1E22"),
		TextMuted:      ui.Hex("#6B7280"),
		Accent:         accent,
		AccentHover:    ui.Hex("#57669A"),
		AccentPressed:  ui.Hex("#414E79"),
		AccentText:     ui.Hex("#FFFFFF"),
		InactiveAccent: ui.Hex("#9AA1B5"),
		Danger:         ui.Hex("#B4433E"),
		Warning:        ui.Hex("#A6721C"),
		Success:        ui.Hex("#2F7D57"),
		Selection:      ui.Hex("#C9D3EC"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#23262C"),
		InverseText:    ui.Hex("#F5F6F8"),
	}
}

// graphiteTheme is the dark preset: a near-black page with a cold cast, one
// step of lift for cards, and an accent dull enough that a whole row of it
// does not glare.
func graphiteTheme() *ui.Theme {
	accent := ui.Hex("#7483B8")
	return &ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#14161A"),
		Surface:        ui.Hex("#1B1E24"),
		SurfaceHover:   ui.Hex("#23262E"),
		SurfacePressed: ui.Hex("#2A2E38"),
		Border:         ui.Hex("#2A2F39"),
		Text:           ui.Hex("#E6E8EE"),
		TextMuted:      ui.Hex("#98A0AE"),
		Accent:         accent,
		AccentHover:    ui.Hex("#8592C2"),
		AccentPressed:  ui.Hex("#647099"),
		AccentText:     ui.Hex("#0F1115"),
		InactiveAccent: ui.Hex("#3A4152"),
		Danger:         ui.Hex("#D9706B"),
		Warning:        ui.Hex("#D0A059"),
		Success:        ui.Hex("#63B189"),
		Selection:      ui.Hex("#2C3550"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#EDEFF3"),
		InverseText:    ui.Hex("#15171B"),
	}
}

// slateTheme is the neutral dark preset for a bright room or a remote desktop:
// grey rather than blue-black, and a teal accent that survives a washed-out
// screen.
func slateTheme() *ui.Theme {
	accent := ui.Hex("#4FB3A4")
	return &ui.Theme{
		Dark:           true,
		Background:     ui.Hex("#202428"),
		Surface:        ui.Hex("#272C31"),
		SurfaceHover:   ui.Hex("#31363C"),
		SurfacePressed: ui.Hex("#3A4047"),
		Border:         ui.Hex("#3B424A"),
		Text:           ui.Hex("#F1F4F6"),
		TextMuted:      ui.Hex("#AEB6BE"),
		Accent:         accent,
		AccentHover:    ui.Hex("#5FC2B3"),
		AccentPressed:  ui.Hex("#3E8F84"),
		AccentText:     ui.Hex("#0B1417"),
		InactiveAccent: ui.Hex("#4A555E"),
		Danger:         ui.Hex("#EE7A72"),
		Warning:        ui.Hex("#E0B341"),
		Success:        ui.Hex("#63BE8C"),
		Selection:      ui.Hex("#2C4A47"),
		Focus:          accent,
		FocusRingWidth: 2,
		Inverse:        ui.Hex("#EFF3F5"),
		InverseText:    ui.Hex("#181C1F"),
	}
}

// tint blends accent into base, for a chosen row that reads as selected
// without the whole row taking the accent: the light theme's Paper cards stay
// cards, and the dark themes' rows stay one step above the page.
func tint(base, accent ui.Color, amount float32) ui.Color {
	return base.Mix(accent, amount)
}

// selectionTheme is the theme the table's own subtree draws in (ui.Themed): a
// copy of t whose accent is a tint of itself, because the list paints the row
// it chose in the accent, whole, and mygo v0.10.0 has no per-row hook (a
// table's CellsStyle paints chosen rows only while it chooses cells, which
// would take the row clicks and keys the window relies on).
//
// So the row a person chose reads as a tint rather than as a block of
// saturated colour, and the text on it keeps the ordinary text colour. The
// focus ring keeps the real accent, since a tinted ring would disappear; the
// sort arrow and the column edge take the tint, because they share the accent
// field, which is the trade this version's API leaves.
func selectionTheme(t *ui.Theme) *ui.Theme {
	sel := *t
	sel.Accent = tint(t.Surface, t.Accent, selectionTint)
	sel.AccentHover = tint(t.Surface, t.Accent, selectionTint+0.06)
	sel.AccentPressed = tint(t.Surface, t.Accent, selectionTint+0.12)
	sel.AccentText = t.Text
	sel.InactiveAccent = tint(t.Surface, t.Accent, selectionTint/1.7)
	sel.Focus = t.Accent
	return &sel
}

// selectionTint is how much of the accent fills a chosen row: enough that the
// row reads as chosen at a glance, little enough that the name stays in its
// own colour on Paper and the dark presets.
const selectionTint float32 = 0.26
