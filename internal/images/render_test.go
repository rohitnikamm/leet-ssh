package images

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestSpriteKeepsTransparencyAndHardPixels(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.Set(1, 0, color.RGBA{255, 200, 0, 255}) // (0,0) stays transparent
	out := Enlarge(src, 4)
	if out.Bounds().Dx() != 8 || out.Bounds().Dy() != 4 {
		t.Fatalf("size %v, want 8×4", out.Bounds())
	}
	if a := out.NRGBAAt(3, 3).A; a != 0 {
		t.Fatalf("transparent pixel has alpha %d, want 0 (no white box)", a)
	}
	if c := out.NRGBAAt(4, 0); c != (color.NRGBA{255, 200, 0, 255}) {
		t.Fatalf("enlarged pixel %v, want the source colour unblended", c)
	}
	if !bytes.Contains(KittyTransmitSprite(7, src, 1, 1, 4), []byte("i=7,c=1,r=1")) {
		t.Fatal("sprite not sent as image 7 in a 1×1 box")
	}
}
