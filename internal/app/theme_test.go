package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/store"
)

func TestThemeFollowSystemRemembersPreferredDarkPreset(t *testing.T) {
	s := settingsState(t)
	s.useSettings(store.Config{
		Theme:        "light",
		DarkTheme:    "midnight", // legacy name still maps to Dark
		FollowSystem: new(true),
	})
	if s.darkChoice != themeDark {
		t.Fatalf("darkChoice = %q, want dark", s.darkChoice)
	}
	light := s.currentTheme(false)
	dark := s.currentTheme(true)
	if light.Dark || light.Background != lightModernTheme().Background {
		t.Errorf("light system theme did not use Light Modern")
	}
	if !dark.Dark || dark.Background != darkModernTheme().Background {
		t.Errorf("dark system theme did not use Dark Modern: got %v", dark.Background)
	}
}

func TestThemeNamedMapsLegacyPresets(t *testing.T) {
	cases := map[string]themeChoice{
		"light": themeLight, "paper": themeLight,
		"dark": themeDark, "graphite": themeDark, "slate": themeDark, "midnight": themeDark,
		"": themeLight, "unknown": themeLight,
	}
	for name, want := range cases {
		if got := themeNamed(name); got != want {
			t.Errorf("themeNamed(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestPickingDarkThemeInSettingsUpdatesDarkChoiceAndPersists(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.openSettings()
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Dark"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.themeChoice != themeDark || s.darkChoice != themeDark {
		t.Fatalf("themeChoice=%q darkChoice=%q, want dark", s.themeChoice, s.darkChoice)
	}
	if s.followSystem {
		t.Errorf("followSystem stayed true after manual preset pick")
	}
	if len(*kept) == 0 || (*kept)[len(*kept)-1].DarkTheme != "dark" {
		t.Errorf("DarkTheme not persisted: %+v", *kept)
	}
}

func TestStatusPillAndSelectedSurfaceUseThemeTokens(t *testing.T) {
	for _, choice := range themeChoices {
		s := settingsState(t)
		s.followSystem = false
		s.themeChoice = choice
		th := s.currentTheme(false)
		bg, fg := statusPillColors(th, "CrashLoopBackOff")
		if fg != th.Danger {
			t.Errorf("%s CrashLoopBackOff fg = %v, want Danger %v", choice, fg, th.Danger)
		}
		if bg == th.Surface {
			t.Errorf("%s CrashLoopBackOff bg stayed flat Surface", choice)
		}
		if sel := selectedSurface(th); sel == th.Surface {
			t.Errorf("%s selectedSurface stayed flat Surface", choice)
		}
	}
}
