package tui

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// The Accepted card's runtime and memory charts: LeetCode's real
// distribution of accepted submissions in your language, one bar per
// bucket, yours in gold, the ones you beat in green, the faster ones grey.

// distBucket is one bar after merging: submissions from lo up to hi (hi
// exclusive; for the last bar, max is the largest value in it).
type distBucket struct {
	lo, hi, max float64
	pct         float64
}

// buckets turns LeetCode's buckets into bars: each runs up to the next
// one's start. Values are divided by scale (memory to MB).
//
// LeetCode sometimes labels runtime buckets by their middle, not their
// start: Two Sum's are 16, 49, 82, … ms, 33 apart, and the first holds the
// 0–33 ms runs (a 1 ms run among them). A first label above zero but below
// the gap can only be a middle, since nothing runs in under 0 ms, so then
// every bar moves down by it and the first starts at 0.
func buckets(in []leetcode.Bucket, scale float64) []distBucket {
	if len(in) >= 2 {
		if gap := in[1].Value - in[0].Value; in[0].Value > 0 && in[0].Value < gap {
			moved := make([]leetcode.Bucket, len(in))
			for i, b := range in {
				b.Value = math.Max(0, b.Value-in[0].Value)
				moved[i] = b
			}
			in = moved
		}
	}
	out := make([]distBucket, len(in))
	for i, b := range in {
		v := b.Value / scale
		hi := v
		if i+1 < len(in) {
			hi = in[i+1].Value / scale
		} else if i > 0 {
			hi = v + (v - in[i-1].Value/scale)
		}
		out[i] = distBucket{lo: v, hi: hi, max: v, pct: b.Percent}
	}
	return out
}

// mergeBuckets joins neighbouring bars until there are at most n: always
// the pair with the smallest share between them, so the long thin tails
// fold together and the crowded middle keeps its detail.
func mergeBuckets(bs []distBucket, n int) []distBucket {
	out := append([]distBucket(nil), bs...)
	for len(out) > max(n, 1) {
		best, bestSum := 0, math.Inf(1)
		for i := 0; i+1 < len(out); i++ {
			// Ties go to the right: the slow tail folds first.
			if s := out[i].pct + out[i+1].pct; s <= bestSum {
				best, bestSum = i, s
			}
		}
		a, b := out[best], out[best+1]
		out[best] = distBucket{lo: a.lo, hi: b.hi, max: math.Max(a.max, b.max), pct: a.pct + b.pct}
		out = append(out[:best+1], out[best+2:]...)
	}
	return out
}

// youIndex is the bar holding value v.
func youIndex(bs []distBucket, v float64) int {
	for i, b := range bs {
		if v < b.hi || i == len(bs)-1 {
			if v < b.lo && i > 0 {
				return i - 1
			}
			return i
		}
	}
	return 0
}

var amountRe = regexp.MustCompile(`[0-9]+(\.[0-9]+)?`)

// parseAmount is the number in "70 ms" or "8.3 MB".
func parseAmount(s string) (float64, bool) {
	m := amountRe.FindString(s)
	if m == "" {
		return 0, false
	}
	f, err := strconv.ParseFloat(m, 64)
	return f, err == nil
}

// memoryScale is what LeetCode's memory buckets divide by to give MB: the
// candidate that puts your own memory inside the buckets' range.
func memoryScale(in []leetcode.Bucket, youMB float64) float64 {
	if len(in) == 0 || youMB <= 0 {
		return 1000
	}
	lo, hi := in[0].Value, in[len(in)-1].Value
	best, bestD := 1000.0, math.Inf(1)
	for _, s := range []float64{1, 1000, 1024, 1e6, 1 << 20} {
		a, b := lo/s, hi/s
		d := 0.0
		switch {
		case youMB < a:
			d = math.Log(a / youMB)
		case youMB > b:
			d = math.Log(youMB / b)
		}
		if d < bestD-1e-9 {
			best, bestD = s, d
		}
	}
	return best
}

// ---- state ----------------------------------------------------------------------

type distMsg struct {
	id    string
	stats *leetcode.SubmissionStats
	err   error
}

// distState is the charts under an Accepted submit.
type distState struct {
	id      string
	loading bool
	err     error
	stats   *leetcode.SubmissionStats
	active  int        // 0 runtime, 1 memory: the chart ←→ inspect
	cursor  [2]float64 // the inspected value per chart (NaN: your bucket)
	shown   [2][]distBucket
}

func fetchDist(b interface {
	SubmissionStats(context.Context, string) (*leetcode.SubmissionStats, error)
}, id string) tea.Cmd {
	return func() tea.Msg {
		st, err := b.SubmissionStats(context.Background(), id)
		return distMsg{id, st, err}
	}
}

func newDist(id string) *distState {
	return &distState{id: id, loading: true, cursor: [2]float64{math.NaN(), math.NaN()}}
}

func (d *distState) ready() bool {
	return d != nil && !d.loading && d.err == nil && d.stats != nil && (len(d.stats.RuntimeDist) > 0 || len(d.stats.MemoryDist) > 0)
}

// key moves the inspect cursor (←→) or switches charts (tab).
func (d *distState) key(msg tea.KeyMsg) bool {
	if !d.ready() {
		return false
	}
	switch msg.String() {
	case "tab":
		d.active = 1 - d.active
		if len(d.shown[d.active]) == 0 {
			d.active = 1 - d.active
		}
		return true
	case "left", "h", "right", "l":
		bs := d.shown[d.active]
		if len(bs) == 0 {
			return false
		}
		i := d.cursorIndex(d.active)
		if msg.String() == "left" || msg.String() == "h" {
			i = max(i-1, 0)
		} else {
			i = min(i+1, len(bs)-1)
		}
		d.cursor[d.active] = (bs[i].lo + math.Min(bs[i].hi, bs[i].max+1e-9)) / 2
		if bs[i].hi <= bs[i].lo {
			d.cursor[d.active] = bs[i].lo
		}
		return true
	}
	return false
}

func (d *distState) cursorIndex(k int) int {
	bs := d.shown[k]
	c := d.cursor[k]
	if math.IsNaN(c) {
		c = d.you(k)
	}
	return youIndex(bs, c)
}

// you is your runtime (ms) or memory (MB).
func (d *distState) you(k int) float64 {
	s := d.stats.Runtime
	if k == 1 {
		s = d.stats.Memory
	}
	v, _ := parseAmount(s)
	return v
}

func (d *distState) raw(k int) []distBucket {
	if k == 0 {
		return buckets(d.stats.RuntimeDist, 1)
	}
	return buckets(d.stats.MemoryDist, memoryScale(d.stats.MemoryDist, d.you(1)))
}

// ---- drawing --------------------------------------------------------------------

func fmtRuntime(v float64) string {
	if v >= 1000 {
		return strconv.FormatFloat(math.Round(v/100)/10, 'f', -1, 64) + "s"
	}
	return strconv.FormatFloat(math.Round(v), 'f', -1, 64)
}

func fmtMB(v float64) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64)
}

func fmtPct(p float64) string {
	if p < 1 {
		return fmt.Sprintf("%.1f%%", p)
	}
	return fmt.Sprintf("%.0f%%", p)
}

type chartColours struct {
	you, beat, slow, cursor, grid, label lipgloss.Style
}

func (v *verdictView) chartColours() chartColours {
	st := v.m.st
	t := st.T
	gold := Color{Light: mix(t.Medium.Light, t.Text.Light, 0.15), Dark: mix(t.Medium.Dark, "#FFFFFF", 0.55)}
	return chartColours{
		you:    st.r.NewStyle().Foreground(gold),
		beat:   st.r.NewStyle().Foreground(dimmed(t, t.Good, 0.75)),
		slow:   st.r.NewStyle().Foreground(dimmed(t, t.Faint, 0.8)),
		cursor: st.r.NewStyle().Foreground(t.Muted),
		grid:   st.r.NewStyle().Foreground(dimmed(t, t.Faint, 0.45)),
		label:  st.Faint,
	}
}

// chartHeader is "Runtime  70 ms ......... beats 1.09%", w wide.
func (v *verdictView) chartHeader(k int, w int, active bool) string {
	st := v.m.st
	d := v.dist
	name, val, p := "Runtime", d.stats.Runtime, d.stats.RuntimePercentile
	if k == 1 {
		name, val, p = "Memory", d.stats.Memory, d.stats.MemoryPercentile
	}
	if p == nil && v.v != nil {
		p = v.v.RuntimePercentile
		if k == 1 {
			p = v.v.MemoryPercentile
		}
	}
	ns := st.Muted
	if active {
		ns = st.Accent
	}
	left := ns.Render(name) + "  " + st.Bold.Render(val)
	right := ""
	if p != nil {
		right = st.Muted.Render("beats ") + st.Good.Bold(true).Render(fmt.Sprintf("%.2f%%", *p))
		if lipgloss.Width(left)+lipgloss.Width(right)+1 > w {
			right = st.Good.Bold(true).Render(fmt.Sprintf("%.2f%%", *p))
		}
	}
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left, w, "…")
	}
	return left + strings.Repeat(" ", gap) + right
}

// chart draws one panel: header, "you ▼", h rows of bars with a % scale,
// and the x labels. n is the most bars; the panel is chartWidth(n) wide.
func (v *verdictView) chart(k, n, h, w int) []string {
	d := v.dist
	cc := v.chartColours()
	bs := mergeBuckets(d.raw(k), n)
	d.shown[k] = bs
	yi := youIndex(bs, d.you(k))
	ci := -1
	if k == d.active {
		ci = d.cursorIndex(k)
	}
	top := 0.0
	for _, b := range bs {
		top = math.Max(top, b.pct)
	}
	top = math.Max(1, math.Ceil(top))
	half := math.Floor(top / 2)
	topL, halfL := fmt.Sprintf("%.0f%%", top), fmt.Sprintf("%.0f%%", half)
	off := max(len(topL), 3) + 1
	xcol := func(i int) int { return off + 2*i }

	out := []string{v.chartHeader(k, w, k == d.active)}
	ux := xcol(yi)
	out = append(out, strings.Repeat(" ", max(ux-1, 0))+cc.you.Render("you"), strings.Repeat(" ", ux)+cc.you.Render("▼"))
	mid := h / 2
	for r := 0; r < h; r++ {
		lab := ""
		switch r {
		case 0:
			lab = topL
		case mid:
			lab = halfL
		}
		grid := r == 0 || r == mid
		var sb strings.Builder
		sb.WriteString(cc.label.Render(fmt.Sprintf("%*s", off-1, lab)) + " ")
		for i, b := range bs {
			lv := b.pct/top*float64(h*8) - float64((h-1-r)*8)
			if r == h-1 && b.pct > 0 {
				floor := 1.0
				if i == yi {
					floor = 3
				}
				lv = math.Max(lv, floor)
			}
			e := int(math.Round(math.Max(0, math.Min(8, lv))))
			col := cc.slow
			switch {
			case i == yi:
				col = cc.you
			case i == ci:
				col = cc.cursor
			case i > yi:
				col = cc.beat
			}
			switch {
			case e > 0:
				sb.WriteString(col.Render(string([]rune(eighths)[e-1])))
			case grid:
				sb.WriteString(cc.grid.Render("┄"))
			default:
				sb.WriteString(" ")
			}
			if i < len(bs)-1 {
				if grid {
					sb.WriteString(cc.grid.Render("┄"))
				} else {
					sb.WriteString(" ")
				}
			}
		}
		out = append(out, sb.String())
	}
	out = append(out, cc.label.Render(v.xLabels(k, bs, off, w)))
	return out
}

// xLabels puts the first bar's value, two in the middle and the last bar's
// real maximum (with the unit) under the bars, skipping any that would
// touch the one before.
func (v *verdictView) xLabels(k int, bs []distBucket, off, w int) string {
	f := fmtRuntime
	unit := " ms"
	if k == 1 {
		f, unit = fmtMB, " MB"
	}
	n := len(bs)
	type lab struct {
		at   int
		text string
	}
	last := f(bs[n-1].max)
	if k == 1 || !strings.HasSuffix(last, "s") {
		last += unit
	}
	labs := []lab{{0, f(bs[0].lo)}}
	for _, i := range []int{n / 3, 2 * n / 3} {
		if i > 0 && i < n-1 {
			labs = append(labs, lab{i, f(bs[i].lo)})
		}
	}
	line := []rune(strings.Repeat(" ", w))
	end := 0
	place := func(x int, s string) bool {
		if x < end || x+len([]rune(s)) > w {
			return false
		}
		copy(line[x:], []rune(s))
		end = x + len([]rune(s)) + 1
		return true
	}
	// The last label first, right-aligned to its bar, so it always shows.
	lx := min(off+2*(n-1)+1-len([]rune(last)), w-len([]rune(last)))
	lx = max(lx, 0)
	for _, l := range labs {
		x := off + 2*l.at
		if x+len([]rune(l.text)) < lx {
			place(x, l.text)
		}
	}
	end = min(end, lx)
	place(lx, last)
	return strings.TrimRight(string(line), " ")
}

// chartWidth is a panel's width for n bars.
func chartWidth(n int) int { return 4 + 2*n }

// inspectLine is "←→ 24% ran in 36–44 ms" for the inspected bar.
func (v *verdictView) inspectLine(w int) string {
	st := v.m.st
	d := v.dist
	bs := d.shown[d.active]
	if len(bs) == 0 {
		return ""
	}
	b := bs[d.cursorIndex(d.active)]
	var s string
	if d.active == 0 {
		hi := b.hi
		if hi <= b.lo {
			hi = b.max
		}
		s = fmt.Sprintf("%s ran in %s–%s ms", fmtPct(b.pct), fmtRuntime(b.lo), fmtRuntime(hi))
		if b.lo >= 1000 || hi >= 1000 {
			s = fmt.Sprintf("%s ran in %s–%s", fmtPct(b.pct), fmtRuntime(b.lo), fmtRuntime(hi))
		}
	} else {
		hi := b.hi
		if hi <= b.lo {
			hi = b.max
		}
		s = fmt.Sprintf("%s used %s–%s MB", fmtPct(b.pct), fmtMB(b.lo), fmtMB(hi))
	}
	other := "memory"
	if d.active == 1 {
		other = "runtime"
	}
	line := st.Key.Render("←→") + " " + st.Muted.Render(s) + st.Faint.Render("  ·  ") + st.Key.Render("tab") + st.KeyDesc.Render(" "+other)
	return ansi.Truncate(line, w, "…")
}

// sparkline is one row of bars, yours in gold.
func (v *verdictView) sparkline(k, n int) string {
	d := v.dist
	cc := v.chartColours()
	bs := mergeBuckets(d.raw(k), n)
	yi := youIndex(bs, d.you(k))
	top := 0.0
	for _, b := range bs {
		top = math.Max(top, b.pct)
	}
	var sb strings.Builder
	for i, b := range bs {
		e := 0
		if b.pct > 0 {
			e = max(1, int(math.Round(b.pct/top*8)))
		}
		col := cc.slow
		if i == yi {
			col = cc.you
		} else if i > yi {
			col = cc.beat
		}
		if e == 0 {
			sb.WriteString(" ")
		} else {
			sb.WriteString(col.Render(string([]rune(eighths)[e-1])))
		}
	}
	return sb.String()
}

// oneLiners is the narrow form: "Runtime 70 ms · beats 1.09%" per metric,
// with a sparkline when it fits.
func (v *verdictView) oneLiners(w int) []string {
	st := v.m.st
	r := v.v
	var texts, sparks []string
	for k := 0; k < 2; k++ {
		name, val, p := "Runtime", r.Runtime, r.RuntimePercentile
		if k == 1 {
			name, val, p = "Memory", r.Memory, r.MemoryPercentile
		}
		if d := v.dist; d != nil && d.stats != nil {
			if s := []string{d.stats.Runtime, d.stats.Memory}[k]; s != "" {
				val = s
			}
			if q := []*float64{d.stats.RuntimePercentile, d.stats.MemoryPercentile}[k]; q != nil {
				p = q
			}
		}
		line := st.Muted.Render(fmt.Sprintf("%-8s", name)) + st.Bold.Render(val)
		if p != nil {
			line += st.Faint.Render(" · ") + st.Muted.Render("beats ") + st.Good.Bold(true).Render(fmt.Sprintf("%.2f%%", *p))
		}
		texts = append(texts, line)
		sp := ""
		if v.dist.ready() && len(v.dist.raw(k)) > 0 {
			sp = v.sparkline(k, 10)
		}
		sparks = append(sparks, sp)
	}
	col := 0
	for _, t := range texts {
		col = max(col, lipgloss.Width(t))
	}
	var out []string
	for k, line := range texts {
		if sparks[k] != "" && col+3+lipgloss.Width(sparks[k]) <= w {
			line += strings.Repeat(" ", col-lipgloss.Width(line)+3) + sparks[k]
		}
		out = append(out, ansi.Truncate(line, w, "…"))
	}
	switch {
	case v.dist == nil:
	case v.dist.loading:
		out = append(out, st.Faint.Render("loading the charts…"))
	case !v.dist.ready():
		out = append(out, st.Faint.Render("chart unavailable"))
	}
	return out
}

// charts lays the two panels out in w×h: side by side with 16 bars, then
// 10, then stacked, then one line each. barRows is the bars' height.
func (v *verdictView) charts(w, h int) []string {
	d := v.dist
	if !d.ready() || v.split {
		return v.oneLiners(w)
	}
	hasR, hasM := len(d.stats.RuntimeDist) > 0, len(d.stats.MemoryDist) > 0
	both := hasR && hasM
	panels := func(n, rows int) []string {
		if !both {
			k := 0
			if hasM {
				k = 1
			}
			return v.chart(k, n, rows, chartWidth(n))
		}
		pw := chartWidth(n)
		a, b := v.chart(0, n, rows, pw), v.chart(1, n, rows, pw)
		return besideLines(padLines(a, pw), padLines(b, pw), 3)
	}
	stacked := func(n, rows int) []string {
		if !both {
			return panels(n, rows)
		}
		pw := chartWidth(n)
		return append(append(v.chart(0, n, rows, pw), ""), v.chart(1, n, rows, pw)...)
	}
	sideW := func(n int) int {
		if both {
			return 2*chartWidth(n) + 3
		}
		return chartWidth(n)
	}
	panelH := func(rows int) int { return rows + 4 }
	var out []string
	for _, rows := range []int{6, 4} {
		for _, n := range []int{16, 10} {
			if out == nil && sideW(n) <= w && panelH(rows)+2 <= h {
				out = panels(n, rows)
			}
		}
	}
	if out == nil {
		for _, rows := range []int{6, 4} {
			for _, n := range []int{16, 10} {
				ph := panelH(rows)
				if both {
					ph = 2*ph + 1
				}
				if out == nil && chartWidth(n) <= w && ph+2 <= h {
					out = stacked(n, rows)
				}
			}
		}
	}
	if out == nil {
		return v.oneLiners(w)
	}
	return append(out, "", v.inspectLine(w))
}

func padLines(ls []string, w int) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l + strings.Repeat(" ", max(w-lipgloss.Width(l), 0))
	}
	return out
}
