package tui

import (
	"context"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/list"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/rohitnikamm/leet/internal/leetcode"
)

// companiesView lists companies; enter shows a company's problems by period.
type companiesView struct {
	m       *Model
	clist   list.Model
	plist   list.Model
	loaded  bool
	loading bool
	err     error

	company *leetcode.Company
	period  int
	probs   map[string][]leetcode.Problem // key: company/period
	perr    error
	pload   bool
	raw     []leetcode.Problem // the open company's list before the tag filter
	tags    []string
	w, h    int
	hits    hits // the rows, as last drawn
}

type companiesMsg struct {
	cs  []leetcode.Company
	err error
}

type companyProblemsMsg struct {
	key string
	ps  []leetcode.Problem
	err error
}

func newCompaniesView(m *Model) *companiesView {
	c := &companiesView{m: m, probs: map[string][]leetcode.Problem{}, period: len(leetcode.Periods) - 1}
	c.clist = list.New(nil, companyDelegate{&m.st}, 40, 10)
	styleList(m.st, &c.clist)
	c.clist.SetStatusBarItemName("company", "companies")
	c.plist = m.newProblemList(nil, 40, 10, true)
	c.plist.SetDelegate(problemDelegate{st: &m.st, showRate: true, showFreq: true, starred: m.isStarred})
	c.tags = m.o.Backend.TagFilter("companies")
	return c
}

func (c *companiesView) setTags(sel []string) {
	c.tags = sel
	c.m.o.Backend.SetTagFilter("companies", sel)
	c.setProblems(c.raw)
}

func (c *companiesView) enter() tea.Cmd {
	if c.loaded || c.loading {
		return nil
	}
	return c.load(false)
}

func (c *companiesView) load(force bool) tea.Cmd {
	c.loading = true
	b := c.m.o.Backend
	return tea.Batch(c.m.startSpin(), func() tea.Msg {
		cs, err := b.Companies(context.Background(), force)
		return companiesMsg{cs, err}
	})
}

func (c *companiesView) refresh() tea.Cmd {
	if c.company != nil {
		return c.loadProblems(true)
	}
	return c.load(true)
}

func (c *companiesView) key() string {
	return c.company.Slug + "/" + leetcode.Periods[c.period].Slug
}

func (c *companiesView) premium() bool {
	return c.m.profile != nil && c.m.profile.Premium
}

func (c *companiesView) loadProblems(force bool) tea.Cmd {
	if c.company == nil {
		return nil
	}
	k := c.key()
	if ps, ok := c.probs[k]; ok && !force {
		c.setProblems(ps)
		return nil
	}
	if !c.premium() {
		return nil
	}
	c.pload = true
	c.perr = nil
	b := c.m.o.Backend
	slug, period := c.company.Slug, leetcode.Periods[c.period].Slug
	return tea.Batch(c.m.startSpin(), func() tea.Msg {
		ps, err := b.CompanyProblems(context.Background(), slug, period, force)
		return companyProblemsMsg{k, ps, err}
	})
}

func (c *companiesView) setProblems(ps []leetcode.Problem) {
	c.raw = make([]leetcode.Problem, 0, len(ps))
	var items []list.Item
	for _, p := range ps {
		if known, ok := c.m.bySlug[p.Slug]; ok {
			if p.Status == "" {
				p.Status = known.Status
			}
			if len(p.Tags) == 0 {
				p.Tags = known.Tags
			}
		}
		c.raw = append(c.raw, p)
		if hasAllTags(p, c.tags) {
			items = append(items, problemItem{p})
		}
	}
	c.plist.SetItems(items)
	c.plist.Select(0)
}

func (c *companiesView) update(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case companiesMsg:
		c.loading = false
		c.err = msg.err
		if msg.err == nil {
			c.loaded = true
			items := make([]list.Item, len(msg.cs))
			for i, co := range msg.cs {
				items[i] = companyItem{co}
			}
			return c.clist.SetItems(items)
		}
	case companyProblemsMsg:
		c.pload = false
		if msg.err != nil {
			c.perr = msg.err
			return nil
		}
		c.probs[msg.key] = msg.ps
		if c.company != nil && msg.key == c.key() {
			c.setProblems(msg.ps)
		}
	}
	return nil
}

// passMsg hands background list messages (filter results) to the visible list.
func (c *companiesView) passMsg(msg tea.Msg) tea.Cmd {
	if c.company != nil {
		return updateList(&c.plist, msg)
	}
	return updateList(&c.clist, msg)
}

func (c *companiesView) resize(w, h int) {
	c.w, c.h = w, h
	c.clist.SetSize(w-4, h-3)
	c.plist.SetSize(w-4, h-5)
}

func (c *companiesView) typing() bool {
	if c.company != nil {
		return c.plist.SettingFilter()
	}
	return c.clist.SettingFilter()
}

func (c *companiesView) handleKey(msg tea.KeyMsg) tea.Cmd {
	if c.company == nil {
		if !c.clist.SettingFilter() {
			switch msg.String() {
			case "enter", "right":
				if it, ok := c.clist.SelectedItem().(companyItem); ok {
					co := it.c
					c.company = &co
					c.plist.SetItems(nil)
					c.raw = nil
					return c.loadProblems(false)
				}
				return nil
			case "q":
				c.m.tab = tabHome
				return nil
			case "esc":
				if !c.clist.IsFiltered() {
					c.m.tab = tabHome
					return nil
				}
			}
		}
		var cmd tea.Cmd
		c.clist, cmd = c.clist.Update(msg)
		return cmd
	}
	if !c.plist.SettingFilter() {
		switch msg.String() {
		case "[", "left", "h":
			c.period = (c.period + len(leetcode.Periods) - 1) % len(leetcode.Periods)
			c.plist.SetItems(nil)
			c.raw = nil
			return c.loadProblems(false)
		case "]", "right", "l":
			c.period = (c.period + 1) % len(leetcode.Periods)
			c.plist.SetItems(nil)
			c.raw = nil
			return c.loadProblems(false)
		case "t":
			c.m.picker = newTagPicker(c.m, c.company.Name, c.raw, c.tags, func(sel []string) tea.Cmd {
				c.setTags(sel)
				return nil
			})
			return nil
		case "T":
			c.setTags(nil)
			return nil
		case "enter":
			if it, ok := c.plist.SelectedItem().(problemItem); ok {
				crumb := "Companies › " + c.company.Name + " › " + leetcode.Periods[c.period].Label
				pl := c.playlist()
				return func() tea.Msg { return openProblemMsg{it.p.Slug, crumb, pl} }
			}
			return nil
		case "q":
			c.company = nil
			return nil
		case "esc":
			if !c.plist.IsFiltered() {
				c.company = nil
				return nil
			}
		}
	}
	var cmd tea.Cmd
	c.plist, cmd = c.plist.Update(msg)
	return cmd
}

func (c *companiesView) view() string {
	st := c.m.st
	pane := st.PaneFocused.Width(c.w - 2).Height(c.h - 2)
	c.hits = nil
	enter := func() tea.Cmd { return c.handleKey(tea.KeyMsg{Type: tea.KeyEnter}) }
	if c.company == nil {
		var head string
		if c.clist.FilterState() != list.Unfiltered {
			head = filterHead(st, c.clist)
		} else {
			head = st.Section.Render("Companies") + st.Muted.Render(fmt.Sprintf("  %d", len(c.clist.Items())))
			note := ""
			if !c.premium() {
				note = st.Muted.Render("company lists need LeetCode Premium")
			}
			head += spaces(c.w-4-lipgloss.Width(head)-lipgloss.Width(note)) + note
		}
		body := c.clist.View()
		rowHits(&c.hits, &c.clist, 2, 1+linesAt(head, c.w-4), enter) // under the border and the heading
		switch {
		case c.loading && len(c.clist.Items()) == 0:
			body = "\n  " + c.m.spin.View() + st.Muted.Render(" Fetching companies from LeetCode…")
		case c.err != nil && len(c.clist.Items()) == 0:
			body = "\n  " + st.FlashErr.Render("Could not fetch companies: "+c.err.Error()) + "\n  " + st.Muted.Render("Press R to try again.")
		}
		return pane.Render(head + "\n" + body)
	}

	// One company: period chips, then its problems.
	head := st.Section.Render(c.company.Name) + st.Muted.Render(fmt.Sprintf("  %d problems tagged", c.company.QuestionCount))
	if c.plist.FilterState() != list.Unfiltered {
		head = filterHead(st, c.plist)
	}
	var chips []string
	for i, p := range leetcode.Periods {
		if i == c.period {
			chips = append(chips, st.ChipActive.Render(p.Label))
		} else {
			chips = append(chips, st.Chip.Render(p.Label))
		}
	}
	chipLine := st.Muted.Render("[ ") + strings.Join(chips, " ") + st.Muted.Render(" ]")
	if c.premium() {
		tc := tagChips(st, c.tags, c.w-4-lipgloss.Width(chipLine)-2)
		chipLine += spaces(c.w-4-lipgloss.Width(chipLine)-lipgloss.Width(tc)) + tc
	}
	var body string
	switch {
	case !c.premium() && c.m.profileLoading && c.m.o.Backend.SignedIn():
		body = "\n" + c.m.spin.View() + st.Muted.Render(" Checking whether your account has Premium…")
	case !c.premium():
		who := "You are not signed in."
		if c.m.o.Backend.SignedIn() {
			who = "Your LeetCode account does not have Premium."
		}
		body = "\n" + st.Text.Render("LeetCode only shares company problem lists with Premium accounts.") + "\n" +
			st.Muted.Render(who) + "\n\n" +
			st.Muted.Render("NeetCode 150 and Blind 75 cover the most-asked patterns (press 3 or 4).")
	case c.pload:
		body = "\n" + c.m.spin.View() + st.Muted.Render(" Fetching "+c.company.Name+" · "+leetcode.Periods[c.period].Label+"…")
	case c.perr != nil:
		body = "\n" + st.FlashErr.Render("Could not fetch the list: "+c.perr.Error())
	case len(c.plist.Items()) == 0 && len(c.raw) > 0:
		body = "\n" + st.Muted.Render("No problems in this list have all of those tags. t to change them, T to clear.")
	case len(c.plist.Items()) == 0:
		body = "\n" + st.Muted.Render("LeetCode returned no problems for this period.")
	default:
		cols := st.Faint.Render(fmt.Sprintf("%9s  %s", "#", "Title"))
		right := st.Faint.Render("freq diff    acc ")
		cols += spaces(c.w-4-lipgloss.Width(cols)-lipgloss.Width(right)) + right
		body = cols + "\n" + c.plist.View()
		// Under the border, the heading, the periods and the column names.
		rowHits(&c.hits, &c.plist, 2, 1+linesAt(head, c.w-4)+linesAt(chipLine, c.w-4)+linesAt(cols, c.w-4), enter)
	}
	return pane.Render(head + "\n" + chipLine + "\n" + body)
}
