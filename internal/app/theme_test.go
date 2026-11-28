package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"github.com/xushc/kubelens/internal/store"
)

func TestThemeFollowSystemRemembersPreferredDarkPreset(t *testing.T) {
	s := settingsState(t)
	s.useSettings(store.Config{
		Theme:        "paper",
		DarkTheme:    "midnight",
		FollowSystem: new(true),
	})
	if s.darkChoice != themeMidnight {
		t.Fatalf("darkChoice = %q, want midnight", s.darkChoice)
	}
	light := s.currentTheme(false)
	dark := s.currentTheme(true)
	if light.Dark || light.Background != paperTheme().Background {
		t.Errorf("light system theme did not use Paper")
	}
	if !dark.Dark || dark.Background != midnightTheme().Background {
		t.Errorf("dark system theme did not use Midnight: got %v", dark.Background)
	}
}

func TestPickingDarkThemeInSettingsUpdatesDarkChoiceAndPersists(t *testing.T) {
	s := settingsState(t)
	kept := keepSettings(s)
	s.openSettings()
	tt := ui.NewTester(s.View, 1440, 900)
	if err := tt.Click("Midnight"); err != nil {
		t.Fatal(err)
	}
	tt.Frame()
	if s.themeChoice != themeMidnight || s.darkChoice != themeMidnight {
		t.Fatalf("themeChoice=%q darkChoice=%q, want midnight", s.themeChoice, s.darkChoice)
	}
	if s.followSystem {
		t.Errorf("followSystem stayed true after manual preset pick")
	}
	if len(*kept) == 0 || (*kept)[len(*kept)-1].DarkTheme != "midnight" {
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
