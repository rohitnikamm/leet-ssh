package tui

import (
	"fmt"
	"regexp"
	"strings"

	htmltomarkdown "github.com/JohannesKaufmann/html-to-markdown/v2"
	"github.com/charmbracelet/glamour"
	"github.com/charmbracelet/glamour/ansi"
	gstyles "github.com/charmbracelet/glamour/styles"
	"github.com/charmbracelet/lipgloss"

	"github.com/rohitnikamm/leet/internal/images"
	"github.com/rohitnikamm/leet/internal/leetcode"
)

var (
	reSup   = regexp.MustCompile(`(?s)<sup>(.*?)</sup>`)
	reSub   = regexp.MustCompile(`(?s)<sub>(.*?)</sub>`)
	reBlank = regexp.MustCompile(`\n{3,}`)
)

// ProblemMarkdown turns LeetCode's HTML statement into Markdown.
func ProblemMarkdown(q *leetcode.Question) string {
	if strings.TrimSpace(q.Content) == "" {
		if q.PaidOnly {
			return "**This is a Premium problem.** LeetCode only shows its statement to Premium accounts.\n\n" +
				"Sign in with a Premium account (`leet signin`), or read it on " +
				"[NeetCode](https://neetcode.io/problems) where many have free versions.\n"
		}
		return "_LeetCode sent no statement for this problem._\n"
	}
	h := withImageTokens(q.Content)
	h = reSup.ReplaceAllString(h, "^$1")
	h = reSub.ReplaceAllString(h, "_$1")
	h = strings.ReplaceAll(h, "&nbsp;", " ")
	md, err := htmltomarkdown.ConvertString(h)
	if err != nil {
		md = h
	}
	md = strings.ReplaceAll(md, "\u00a0", " ")
	md = reBlank.ReplaceAllString(md, "\n\n")
	if len(q.Hints) > 0 {
		md += "\n\n---\n\n**Hints** (scroll on only if you want them)\n\n"
		for i, hint := range q.Hints {
			hm, err := htmltomarkdown.ConvertString(hint)
			if err != nil {
				hm = hint
			}
			md += fmt.Sprintf("%d. %s\n", i+1, strings.TrimSpace(strings.ReplaceAll(hm, "\n", " ")))
		}
	}
	return strings.TrimSpace(md) + "\n"
}

// withImageTokens puts a token paragraph where each usable <img> is (the
// problem view swaps it for the picture) and drops the rest.
func withImageTokens(h string) string {
	var b strings.Builder
	last, n := 0, 0
	for _, loc := range images.FindImgTags(h) {
		b.WriteString(h[last:loc[0]])
		if _, ok := images.ParseImg(h[loc[0]:loc[1]]); ok {
			b.WriteString("<p>" + imgToken(n) + "</p>")
			n++
		}
		last = loc[1]
	}
	b.WriteString(h[last:])
	return b.String()
}

func sp(s string) *string { return &s }
func up(u uint) *uint     { return &u }
func bp(b bool) *bool     { return &b }

// glamourStyle is glamour's dark/light style with leet's warm accents and no margins.
func glamourStyle(st Styles) ansi.StyleConfig {
	var c ansi.StyleConfig
	if st.Dark() {
		c = gstyles.DarkStyleConfig
	} else {
		c = gstyles.LightStyleConfig
	}
	c.Document.Margin = up(0)
	c.Document.BlockPrefix = ""
	c.Document.BlockSuffix = ""
	c.Document.Color = sp(st.Hex(st.T.Text))
	c.Heading.Color = sp(st.Hex(st.T.Accent))
	c.H1.BackgroundColor = nil
	c.H1.Color = sp(st.Hex(st.T.Accent))
	c.H1.Prefix = ""
	c.H1.Suffix = ""
	c.Strong.Color = sp(st.Hex(st.T.Accent2))
	c.Strong.Bold = bp(true)
	c.Code.Color = sp(st.Hex(st.T.Code))
	c.Code.BackgroundColor = sp(st.Hex(st.T.CodeBg))
	c.Code.Prefix = ""
	c.Code.Suffix = ""
	c.CodeBlock.Margin = up(2)
	c.CodeBlock.Chroma = nil
	c.CodeBlock.Theme = ""
	c.CodeBlock.Color = sp(st.Hex(st.T.Text))
	c.Link.Color = sp(st.Hex(st.T.Link))
	c.LinkText.Color = sp(st.Hex(st.T.Accent))
	c.HorizontalRule.Color = sp(st.Hex(st.T.Faint))
	c.Item.BlockPrefix = "• "
	return c
}

// RenderMarkdown renders Markdown for the terminal at a width.
func RenderMarkdown(st Styles, r *lipgloss.Renderer, md string, width int) string {
	if width < 20 {
		width = 20
	}
	tr, err := glamour.NewTermRenderer(
		glamour.WithStyles(glamourStyle(st)),
		glamour.WithColorProfile(r.ColorProfile()),
		glamour.WithWordWrap(width),
	)
	if err != nil {
		return md
	}
	out, err := tr.Render(md)
	if err != nil {
		return md
	}
	return strings.Trim(out, "\n")
}
