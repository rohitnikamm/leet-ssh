package tui

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/images"
)

// Statement images: ProblemMarkdown puts a token paragraph where each <img>
// was; render swaps the token's line for the picture.
//
//   - blocks: coloured half-block characters, in a frame (works everywhere);
//   - kitty: Unicode placeholder cells; the image goes to the terminal once,
//     out of band, and the terminal draws it wherever the cells are, so it
//     scrolls and clears with the text;
//   - iterm2 and sixel: the rows hold the half-block picture, with a marker
//     on each row. Model.View finds the markers, takes them out, and adds the
//     crisp image, cropped to the rows on screen, at the end of the last line.
//     Bubble Tea writes changed lines top to bottom, so whenever those rows
//     are redrawn, the image is drawn over them in the same frame; when they
//     scroll or another screen replaces them, plain text overwrites it.

func imgToken(n int) string { return "LEETIMG" + strconv.Itoa(n) + "Z" }

var reImgToken = regexp.MustCompile(`LEETIMG(\d+)Z`)

// imagesMsg brings the fetched images of a problem.
type imagesMsg struct {
	slug string
	imgs []*images.Image
}

// placed is how big image n was drawn.
type placed struct{ cols, rows int }

func (p *problemView) loadImages() tea.Cmd {
	if len(p.refs) == 0 || p.m.o.Images == images.Off {
		return nil
	}
	p.imgLoading = true
	b, slug, refs := p.m.o.Backend, p.slug, p.refs
	return func() tea.Msg {
		return imagesMsg{slug, b.Images(context.Background(), refs)}
	}
}

// protocol is the session's image method; kitty needs a way to send.
func (p *problemView) protocol() images.Protocol {
	pr := p.m.o.Images
	if pr == images.Kitty && p.m.o.Send == nil {
		return images.Blocks
	}
	if pr == images.Sixel && (p.m.o.CellW <= 0 || p.m.o.CellH <= 0) {
		return images.Blocks
	}
	return pr
}

// placeImages swaps each token line of the rendered statement for its image.
func (p *problemView) placeImages(rendered string, width int) string {
	if !strings.Contains(rendered, "LEETIMG") {
		return rendered
	}
	var out []string
	for _, line := range strings.Split(rendered, "\n") {
		loc := reImgToken.FindStringSubmatchIndex(line)
		if loc == nil {
			out = append(out, line)
			continue
		}
		n, _ := strconv.Atoi(line[loc[2]:loc[3]])
		before, after := line[:loc[0]], line[loc[1]:]
		indent := ""
		if s := ansi.Strip(before); strings.TrimSpace(s) == "" {
			indent = s
		} else {
			out = append(out, before+"\x1b[0m")
		}
		for _, l := range p.imageBlock(n, width-lipgloss.Width(indent)) {
			out = append(out, indent+l)
		}
		if strings.TrimSpace(ansi.Strip(after)) != "" {
			out = append(out, after)
		}
	}
	return strings.Join(out, "\n")
}

func (p *problemView) imageLabel(n int) string {
	if n < len(p.imgs) && p.imgs[n] != nil {
		return p.imgs[n].Label(n + 1)
	}
	if n < len(p.refs) && p.refs[n].Alt != "" {
		return p.refs[n].Alt
	}
	return fmt.Sprintf("image %d", n+1)
}

// imageBlock is the lines that stand for image n.
func (p *problemView) imageBlock(n, width int) []string {
	st := p.m.st
	note := func(s string) []string {
		return []string{st.Muted.Render(ansi.Truncate("▣ "+s, width, "…"))}
	}
	label := p.imageLabel(n)
	if p.m.o.Images == images.Off {
		return note(label + " · o opens it")
	}
	if n >= len(p.imgs) || p.imgs[n] == nil {
		if p.imgLoading {
			return note(label + " · loading…")
		}
		return note(label)
	}
	im := p.imgs[n]
	switch {
	case im.Err != nil:
		return note(label + " · could not load it (" + im.Err.Error() + ")")
	case im.SVG:
		return note(label + " (SVG; o opens it)")
	case im.Img == nil:
		return note(label)
	}
	proto := p.protocol()
	maxRows := max(p.vp.Height*6/10, 4)
	if proto == images.Kitty {
		maxRows = min(maxRows, images.KittyMaxRows)
	}
	cols, rows := images.Fit(im.Img, im.Ref, width-2, maxRows)
	if cols < 1 || rows < 1 {
		return note(label)
	}
	p.placed[n] = placed{cols, rows}
	var body []string
	switch proto {
	case images.Kitty:
		id := kittyID(im.URL)
		if p.kittySent[id] != (placed{cols, rows}) {
			p.m.o.Send(images.KittyTransmit(id, im.Img, cols, rows))
			p.kittySent[id] = placed{cols, rows}
		}
		body = images.KittyPlaceholders(id, cols, rows)
	default:
		body = images.HalfBlocks(im.Img, cols, rows, p.m.o.TrueColor)
		if proto == images.ITerm2 || proto == images.Sixel {
			for r := range body {
				body[r] = rowMarker(n, r) + body[r]
			}
		}
	}
	frame := st.Faint
	out := []string{frame.Render("╭" + strings.Repeat("─", cols) + "╮")}
	for _, l := range body {
		out = append(out, frame.Render("│")+l+frame.Render("│"))
	}
	out = append(out, frame.Render("╰"+strings.Repeat("─", cols)+"╯"))
	return out
}

// kittyID is an image id for the kitty protocol (24 bits, never 0), stable per URL.
func kittyID(url string) uint32 {
	h := fnv.New32a()
	_, _ = h.Write([]byte(url))
	id := h.Sum32() & 0xffffff
	if id == 0 {
		id = 1
	}
	return id
}

// closeImages frees kitty images when the problem closes.
func (p *problemView) closeImages() {
	if p.m.o.Send == nil {
		return
	}
	for id := range p.kittySent {
		p.m.o.Send(images.KittyDelete(id))
	}
	p.kittySent = map[uint32]placed{}
}

// rowMarker tags row r of image n for Model.View. Terminals ignore unknown
// OSC numbers, and View removes these anyway.
func rowMarker(n, r int) string { return fmt.Sprintf("\x1b]7777;i=%d;r=%d\x07", n, r) }

var reRowMarker = regexp.MustCompile(`\x1b\]7777;i=(\d+);r=(\d+)\x07`)

type span struct {
	y, x   int // screen row and column of the first row on screen
	r0, r1 int
}

// imageOverlay takes the row markers out of the screen lines and returns
// the escape sequences that draw the crisp images over those rows.
func (m *Model) imageOverlay(lines []string) string {
	spans := map[int]*span{}
	for y, l := range lines {
		if !strings.Contains(l, "\x1b]7777;") {
			continue
		}
		for {
			loc := reRowMarker.FindStringSubmatchIndex(l)
			if loc == nil {
				break
			}
			n, _ := strconv.Atoi(l[loc[2]:loc[3]])
			r, _ := strconv.Atoi(l[loc[4]:loc[5]])
			x := ansi.StringWidth(l[:loc[0]])
			l = l[:loc[0]] + l[loc[1]:]
			if s, ok := spans[n]; !ok {
				spans[n] = &span{y: y, x: x, r0: r, r1: r}
			} else if r == s.r1+1 {
				s.r1 = r
			}
		}
		lines[y] = l
	}
	p := m.prob
	if len(spans) == 0 || p == nil || p.modal != modalNone || m.showHelp || m.picker != nil {
		return ""
	}
	var b strings.Builder
	hash := sha256.New()
	for n := 0; n < len(p.imgs); n++ {
		s, ok := spans[n]
		if !ok || p.imgs[n] == nil || p.imgs[n].Img == nil {
			continue
		}
		pl := p.placed[n]
		key := fmt.Sprint(n, pl.cols, pl.rows, s.r0, s.r1)
		seq, ok := p.overlayCache[key]
		if !ok {
			crop := images.Crop(p.imgs[n].Img, pl.rows, s.r0, s.r1)
			h := s.r1 - s.r0 + 1
			if p.protocol() == images.Sixel {
				seq = images.SixelImage(crop, pl.cols*m.o.CellW, h*m.o.CellH)
			} else {
				seq = images.ITerm2Image(crop, pl.cols, h)
			}
			p.overlayCache[key] = seq
		}
		for y := s.y; y < s.y+s.r1-s.r0+1 && y < len(lines); y++ {
			hash.Write([]byte(lines[y]))
		}
		fmt.Fprintf(&b, "\x1b7\x1b[%d;%dH%s\x1b8", s.y+1, s.x+1, seq)
	}
	if b.Len() == 0 {
		return ""
	}
	// The hash makes this line change whenever the rows under the images do,
	// so the images are drawn again in the same frame.
	return fmt.Sprintf("\x1b]7777;h=%x\x07", binary.BigEndian.Uint64(hash.Sum(nil))) + b.String()
}

// openImages is the o key: one image opens in Preview at once; several get a list.
func (p *problemView) openImages() tea.Cmd {
	var paths []int
	for i, im := range p.imgs {
		if im != nil && im.Path != "" {
			paths = append(paths, i)
		}
	}
	switch {
	case len(paths) == 0:
		return nil
	case len(paths) == 1 && len(p.imgs) == 1:
		return p.openImage(paths[0])
	}
	p.imgCursor = 0
	p.modal = modalImages
	return nil
}

func (p *problemView) openImage(n int) tea.Cmd {
	im := p.imgs[n]
	if err := p.m.o.Backend.OpenFile(im.Path); err != nil {
		return p.m.setFlash("Could not open the image: "+err.Error(), true)
	}
	return p.m.setFlash("Opened "+p.imageLabel(n)+" in Preview", false)
}

// imagesCard lists the statement's images and the leetcode.com link.
func (p *problemView) imagesCard() string {
	st := p.m.st
	rows := []string{st.Section.Render("Images in this problem"), st.Muted.Render("enter opens it in Preview · esc close"), ""}
	for i := 0; i <= len(p.imgs); i++ {
		line := "   The problem on leetcode.com"
		if i < len(p.imgs) {
			line = fmt.Sprintf("%d  %s", i+1, p.imageLabel(i))
			if p.imgs[i] == nil || p.imgs[i].Path == "" {
				line += " (not loaded)"
			}
		}
		if i == p.imgCursor {
			rows = append(rows, st.Accent.Render("▌ ")+st.Bold.Render(line))
		} else {
			rows = append(rows, "  "+st.Text.Render(line))
		}
	}
	return st.Card.Padding(1, 2).Render(strings.Join(rows, "\n"))
}

func (p *problemView) imagesKey(msg tea.KeyMsg) tea.Cmd {
	switch k := msg.String(); k {
	case "esc", "q", "o":
		p.modal = modalNone
	case "up", "k":
		p.imgCursor = max(p.imgCursor-1, 0)
	case "down", "j":
		p.imgCursor = min(p.imgCursor+1, len(p.imgs))
	case "enter":
		p.modal = modalNone
		if p.imgCursor == len(p.imgs) {
			url := p.q.URL()
			return p.m.setFlash("Open in your browser: "+ansi.SetHyperlink(url)+url+ansi.ResetHyperlink(), false)
		}
		if p.imgs[p.imgCursor] != nil && p.imgs[p.imgCursor].Path != "" {
			return p.openImage(p.imgCursor)
		}
	default:
		if n, err := strconv.Atoi(k); err == nil && n >= 1 && n <= len(p.imgs) && p.imgs[n-1] != nil && p.imgs[n-1].Path != "" {
			p.modal = modalNone
			return p.openImage(n - 1)
		}
	}
	return nil
}
