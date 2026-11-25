package shell

import (
	"bytes"
	"image"
	"image/png"
	"testing"
)

// TestTrayIconIsAPNGTheDesktopCanShow checks the icon drawn for the tray: a
// 32x32 image with transparent corners, the accent fill and a white K in it.
func TestTrayIconIsAPNGTheDesktopCanShow(t *testing.T) {
	raw := trayIcon()
	if len(raw) == 0 {
		t.Fatal("the tray icon is empty")
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("the tray icon is not a PNG: %v", err)
	}
	if got := img.Bounds(); got != image.Rect(0, 0, 32, 32) {
		t.Fatalf("the icon is %v, want 32x32 pixels", got)
	}
	if _, _, _, alpha := img.At(0, 0).RGBA(); alpha != 0 {
		t.Errorf("the corner has alpha %d, want the rounded corner cut away", alpha)
	}
	if r, _, _, alpha := img.At(4, 16).RGBA(); alpha != 0xffff || r == 0xffff {
		t.Errorf("the left edge is %v, want the accent fill", img.At(4, 16))
	}
	white := 0
	for y := 0; y < 32; y++ {
		for x := 0; x < 32; x++ {
			if r, g, b, a := img.At(x, y).RGBA(); a == 0xffff && r == 0xffff && g == 0xffff && b == 0xffff {
				white++
			}
		}
	}
	if white == 0 {
		t.Error("the icon has no white K in it")
	}
}

// TestTrayThatTheDesktopRefusedKeepsTheClose checks that a desktop without a
// tray icon falls back to the plain close: the app must not become unreachable.
func TestTrayThatTheDesktopRefusedKeepsTheClose(t *testing.T) {
	tray := &windowTray{missing: true}
	if tray.closesToTray() {
		t.Error("a window whose tray the desktop refused still closes to nothing")
	}
}
