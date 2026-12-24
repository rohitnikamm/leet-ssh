package editor

import (
	"testing"
	"time"
)

func TestMouseClickAndDrag(t *testing.T) {
	e, c := ed(t, "python3", "|alpha beta\ngamma delta\nepsilon")
	e.View(40, 10, true) // gutter: 4 cells (" 1  ")
	g := e.gutterWidth()
	// A click places the cursor on release, not on press.
	e.Mouse(MousePress, g+6, 1, false)
	want(t, e, "|alpha beta\ngamma delta\nepsilon")
	e.Mouse(MouseRelease, g+6, 1, false)
	want(t, e, "alpha beta\ngamma |delta\nepsilon")
	// Drag selects as it goes.
	c.add(time.Second)
	e.Mouse(MousePress, g+2, 0, false)
	e.Mouse(MouseDrag, g+3, 1, false)
	want(t, e, "al[pha beta\ngam|]ma delta\nepsilon")
	e.Mouse(MouseRelease, g+3, 1, false)
	want(t, e, "al[pha beta\ngam|]ma delta\nepsilon")
	// Past the end of a line: its end. In the gutter: its start.
	c.add(time.Second)
	e.Mouse(MousePress, 39, 2, false)
	e.Mouse(MouseRelease, 39, 2, false)
	want(t, e, "alpha beta\ngamma delta\nepsilon|")
	c.add(time.Second)
	e.Mouse(MousePress, 0, 1, false)
	e.Mouse(MouseRelease, 0, 1, false)
	want(t, e, "alpha beta\n|gamma delta\nepsilon")
	// Shift+click extends.
	c.add(time.Second)
	e.Mouse(MousePress, g+5, 2, true)
	e.Mouse(MouseRelease, g+5, 2, true)
	want(t, e, "alpha beta\n[gamma delta\nepsil|]on")
	// Below the last line: the end of the text.
	c.add(time.Second)
	e.Mouse(MousePress, g, 7, false)
	e.Mouse(MouseRelease, g, 7, false)
	want(t, e, "alpha beta\ngamma delta\nepsilon|")
}

func TestMouseDoubleTripleClick(t *testing.T) {
	e, c := ed(t, "python3", "|x = foo_bar(1)\nnext")
	e.View(40, 10, true)
	g := e.gutterWidth()
	click := func() {
		e.Mouse(MousePress, g+6, 0, false)
		e.Mouse(MouseRelease, g+6, 0, false)
		c.add(100 * time.Millisecond)
	}
	click()
	want(t, e, "x = fo|o_bar(1)\nnext")
	click()
	want(t, e, "x = [foo_bar|](1)\nnext")
	click()
	want(t, e, "[x = foo_bar(1)\n|]next")
	// Slower clicks start again.
	c.add(time.Second)
	click()
	want(t, e, "x = fo|o_bar(1)\nnext")
}

func TestMouseDragScrolls(t *testing.T) {
	e, _ := ed(t, "python3", "|"+longFile())
	e.View(40, 10, true)
	g := e.gutterWidth()
	e.Mouse(MousePress, g, 2, false)
	for i := 0; i < 5; i++ {
		e.Mouse(MouseDrag, g, 20, false) // below the editor
	}
	if e.top != 5 {
		t.Errorf("top %d after dragging below 5 times", e.top)
	}
	e.Mouse(MouseRelease, g, 20, false)
	if e.Selection() == "" {
		t.Error("no selection")
	}
	// The wheel scrolls; the cursor stays where it was.
	cur := e.Cursor()
	e.Scroll(3)
	if e.top != 8 || e.Cursor() != cur {
		t.Errorf("wheel: top %d cursor %v", e.top, e.Cursor())
	}
	// A click on the bar does nothing.
	e.Mouse(MousePress, 3, 9, false)
	e.Mouse(MouseRelease, 3, 9, false)
	if e.Cursor() != cur {
		t.Error("the bar moved the cursor")
	}
}
