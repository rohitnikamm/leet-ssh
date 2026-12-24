package leetcode

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Problem is one row of the problem list.
type Problem struct {
	FrontendID string   `json:"id"`
	Title      string   `json:"title"`
	Slug       string   `json:"slug"`
	Difficulty string   `json:"difficulty"` // Easy, Medium, Hard
	PaidOnly   bool     `json:"paid_only"`
	Status     string   `json:"status"` // "ac", "notac" or ""
	AcRate     float64  `json:"ac_rate"`
	Tags       []string `json:"tags"`
	Frequency  float64  `json:"frequency,omitempty"` // company lists only
	New        bool     `json:"-"`                   // first seen in the last week (leet sets it)
	Queued     bool     `json:"-"`                   // a submit is waiting to be sent (offline; the TUI sets it)
}

// Solved reports whether the problem is accepted.
func (p Problem) Solved() bool { return p.Status == "ac" }

// Num returns the frontend id as a number (0 if it is not one).
func (p Problem) Num() int { n, _ := strconv.Atoi(p.FrontendID); return n }

// Snippet is the starter code for one language.
type Snippet struct {
	Lang     string `json:"lang"`
	LangSlug string `json:"langSlug"`
	Code     string `json:"code"`
}

// Question is a problem with its statement.
type Question struct {
	QuestionID   string    `json:"questionId"` // internal id, used by the judge
	FrontendID   string    `json:"questionFrontendId"`
	Title        string    `json:"title"`
	Slug         string    `json:"titleSlug"`
	Content      string    `json:"content"` // HTML; empty for Premium problems without Premium
	PaidOnly     bool      `json:"isPaidOnly"`
	Difficulty   string    `json:"difficulty"`
	Likes        int       `json:"likes"`
	Dislikes     int       `json:"dislikes"`
	StatsJSON    string    `json:"stats"`
	Examples     []string  `json:"exampleTestcaseList"`
	SampleCase   string    `json:"sampleTestCase"`
	MetaDataJSON string    `json:"metaData"`
	Tags         []TagNode `json:"topicTags"`
	Snippets     []Snippet `json:"codeSnippets"`
	Hints        []string  `json:"hints"`
	Status       string    `json:"status"`
}

// TagNode is a topic tag.
type TagNode struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// Stats is the parsed stats field.
type Stats struct {
	TotalAccepted   string `json:"totalAccepted"`
	TotalSubmission string `json:"totalSubmission"`
	AcRate          string `json:"acRate"`
}

// ParsedStats decodes the stats JSON string.
func (q *Question) ParsedStats() Stats {
	var s Stats
	_ = json.Unmarshal([]byte(q.StatsJSON), &s)
	return s
}

// TagNames lists the topic tag names.
func (q *Question) TagNames() []string {
	out := make([]string, len(q.Tags))
	for i, t := range q.Tags {
		out[i] = t.Name
	}
	return out
}

// Snippet returns the starter code for a language slug.
func (q *Question) Snippet(lang string) (Snippet, bool) {
	for _, s := range q.Snippets {
		if s.LangSlug == lang {
			return s, true
		}
	}
	return Snippet{}, false
}

// TestInput is the sample input sent to Run: every example case, one after another.
func (q *Question) TestInput() string {
	if len(q.Examples) > 0 {
		return strings.Join(q.Examples, "\n")
	}
	return q.SampleCase
}

// URL is the problem's page on leetcode.com.
func (q *Question) URL() string { return ProblemURL(q.Slug) }

// ProblemURL is the page for a slug.
func ProblemURL(slug string) string { return "https://leetcode.com/problems/" + slug + "/" }

// ---- problem list ---------------------------------------------------------

const questionListQuery = `query problemsetQuestionList($categorySlug: String, $limit: Int, $skip: Int, $filters: QuestionListFilterInput) {
  problemsetQuestionList: questionList(categorySlug: $categorySlug, limit: $limit, skip: $skip, filters: $filters) {
    total: totalNum
    questions: data {
      acRate difficulty frontendQuestionId: questionFrontendId paidOnly: isPaidOnly status title titleSlug
      topicTags { name slug }
    }
  }
}`

type listQuestion struct {
	AcRate     float64   `json:"acRate"`
	Difficulty string    `json:"difficulty"`
	FrontendID string    `json:"frontendQuestionId"`
	PaidOnly   bool      `json:"paidOnly"`
	Status     *string   `json:"status"`
	Title      string    `json:"title"`
	TitleSlug  string    `json:"titleSlug"`
	TopicTags  []TagNode `json:"topicTags"`
}

func (l listQuestion) problem() Problem {
	p := Problem{FrontendID: l.FrontendID, Title: l.Title, Slug: l.TitleSlug, Difficulty: l.Difficulty,
		PaidOnly: l.PaidOnly, AcRate: l.AcRate}
	if l.Status != nil {
		p.Status = *l.Status
	}
	for _, t := range l.TopicTags {
		p.Tags = append(p.Tags, t.Name)
	}
	return p
}

type questionListData struct {
	List struct {
		Total     int            `json:"total"`
		Questions []listQuestion `json:"questions"`
	} `json:"problemsetQuestionList"`
}

// PageSize is the most questions LeetCode returns per page.
const PageSize = 100

// ProblemPage fetches one page of the full problem list.
func (c *Client) ProblemPage(ctx context.Context, skip, limit int) (total int, out []Problem, err error) {
	var d questionListData
	err = c.GraphQL(ctx, questionListQuery, map[string]any{
		"categorySlug": "all-code-essentials", "skip": skip, "limit": limit, "filters": map[string]any{},
	}, &d)
	if err != nil {
		return 0, nil, err
	}
	for _, q := range d.List.Questions {
		out = append(out, q.problem())
	}
	return d.List.Total, out, nil
}

// AllProblems fetches the whole problem list, a few pages at a time.
// progress (may be nil) is called with pages done and pages in all.
func (c *Client) AllProblems(ctx context.Context, progress func(done, total int)) ([]Problem, error) {
	total, first, err := c.ProblemPage(ctx, 0, PageSize)
	if err != nil {
		return nil, err
	}
	pages := (total + PageSize - 1) / PageSize
	results := make([][]Problem, pages)
	results[0] = first
	done := 1
	if progress != nil {
		progress(done, pages)
	}
	var (
		mu       sync.Mutex
		firstErr error
		wg       sync.WaitGroup
		sem      = make(chan struct{}, 4)
	)
	for i := 1; i < pages; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			var page []Problem
			var err error
			for attempt := 0; attempt < 3; attempt++ {
				_, page, err = c.ProblemPage(ctx, i*PageSize, PageSize)
				if err == nil {
					break
				}
				time.Sleep(time.Duration(attempt+1) * 500 * time.Millisecond)
			}
			mu.Lock()
			defer mu.Unlock()
			if err != nil && firstErr == nil {
				firstErr = err
			}
			results[i] = page
			done++
			if progress != nil {
				progress(done, pages)
			}
		}(i)
	}
	wg.Wait()
	if firstErr != nil {
		return nil, firstErr
	}
	var all []Problem
	seen := map[string]bool{}
	for _, page := range results {
		for _, p := range page {
			if !seen[p.Slug] {
				seen[p.Slug] = true
				all = append(all, p)
			}
		}
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].Num() < all[j].Num() })
	return all, nil
}

// ---- one question ----------------------------------------------------------

const questionQuery = `query questionData($titleSlug: String!) {
  question(titleSlug: $titleSlug) {
    questionId questionFrontendId title titleSlug content isPaidOnly difficulty likes dislikes stats
    exampleTestcaseList sampleTestCase metaData topicTags { name slug } codeSnippets { lang langSlug code }
    hints status
  }
}`

// Question fetches one problem with its statement and starter code.
func (c *Client) Question(ctx context.Context, slug string) (*Question, error) {
	var d struct {
		Question *Question `json:"question"`
	}
	if err := c.GraphQL(ctx, questionQuery, map[string]any{"titleSlug": slug}, &d); err != nil {
		return nil, err
	}
	if d.Question == nil {
		return nil, fmt.Errorf("LeetCode has no problem called %q", slug)
	}
	return d.Question, nil
}

// ---- the signed-in user --------------------------------------------------

// UserStatus is who the cookies belong to.
type UserStatus struct {
	Username   string `json:"username"`
	IsSignedIn bool   `json:"isSignedIn"`
	IsPremium  *bool  `json:"isPremium"`
}

// Me returns the signed-in user (IsSignedIn false without valid cookies).
func (c *Client) Me(ctx context.Context) (UserStatus, error) {
	var d struct {
		UserStatus UserStatus `json:"userStatus"`
	}
	err := c.GraphQL(ctx, `query { userStatus { username isSignedIn isPremium } }`, nil, &d)
	return d.UserStatus, err
}

// Progress is a user's solved counts and streak.
type Progress struct {
	Username        string         `json:"username"`
	Solved          map[string]int `json:"solved"` // Easy, Medium, Hard, All
	Totals          map[string]int `json:"totals"` // problems on LeetCode per difficulty
	Streak          int            `json:"streak"`
	TotalActiveDays int            `json:"total_active_days"`
	Calendar        map[int64]int  `json:"calendar"` // unix day -> submissions
	Recent          []RecentAC     `json:"recent"`
}

// RecentAC is a recently accepted submission.
type RecentAC struct {
	Title string    `json:"title"`
	Slug  string    `json:"slug"`
	At    time.Time `json:"at"`
}

const progressQuery = `query userProgress($username: String!) {
  matchedUser(username: $username) {
    username
    submitStatsGlobal { acSubmissionNum { difficulty count } }
    userCalendar { streak totalActiveDays submissionCalendar }
  }
  allQuestionsCount { difficulty count }
  recentAcSubmissionList(username: $username, limit: 15) { title titleSlug timestamp }
}`

type progressData struct {
	MatchedUser *struct {
		Username          string `json:"username"`
		SubmitStatsGlobal struct {
			AcSubmissionNum []struct {
				Difficulty string `json:"difficulty"`
				Count      int    `json:"count"`
			} `json:"acSubmissionNum"`
		} `json:"submitStatsGlobal"`
		UserCalendar *struct {
			Streak             int    `json:"streak"`
			TotalActiveDays    int    `json:"totalActiveDays"`
			SubmissionCalendar string `json:"submissionCalendar"`
		} `json:"userCalendar"`
	} `json:"matchedUser"`
	AllQuestionsCount []struct {
		Difficulty string `json:"difficulty"`
		Count      int    `json:"count"`
	} `json:"allQuestionsCount"`
	RecentAc []struct {
		Title     string `json:"title"`
		TitleSlug string `json:"titleSlug"`
		Timestamp string `json:"timestamp"`
	} `json:"recentAcSubmissionList"`
}

func (d progressData) progress() (*Progress, error) {
	if d.MatchedUser == nil {
		return nil, fmt.Errorf("LeetCode has no such user")
	}
	p := &Progress{Username: d.MatchedUser.Username, Solved: map[string]int{}, Totals: map[string]int{}, Calendar: map[int64]int{}}
	for _, n := range d.MatchedUser.SubmitStatsGlobal.AcSubmissionNum {
		p.Solved[n.Difficulty] = n.Count
	}
	for _, n := range d.AllQuestionsCount {
		p.Totals[n.Difficulty] = n.Count
	}
	if cal := d.MatchedUser.UserCalendar; cal != nil {
		p.Streak = cal.Streak
		p.TotalActiveDays = cal.TotalActiveDays
		var raw map[string]int
		if json.Unmarshal([]byte(cal.SubmissionCalendar), &raw) == nil {
			for k, v := range raw {
				if ts, err := strconv.ParseInt(k, 10, 64); err == nil {
					p.Calendar[ts] = v
				}
			}
		}
	}
	for _, r := range d.RecentAc {
		ts, _ := strconv.ParseInt(r.Timestamp, 10, 64)
		p.Recent = append(p.Recent, RecentAC{Title: r.Title, Slug: r.TitleSlug, At: time.Unix(ts, 0)})
	}
	return p, nil
}

// Progress fetches solved counts, streak and recent accepted problems.
func (c *Client) Progress(ctx context.Context, username string) (*Progress, error) {
	var d progressData
	if err := c.GraphQL(ctx, progressQuery, map[string]any{"username": username}, &d); err != nil {
		return nil, err
	}
	p, err := d.progress()
	if err != nil {
		return nil, err
	}
	// The daily streak counter is only there for the signed-in user.
	var s struct {
		StreakCounter *struct {
			StreakCount int `json:"streakCount"`
		} `json:"streakCounter"`
	}
	if c.SignedIn() && c.GraphQL(ctx, `query { streakCounter { streakCount daysSkipped currentDayCompleted } }`, nil, &s) == nil && s.StreakCounter != nil {
		if s.StreakCounter.StreakCount > p.Streak {
			p.Streak = s.StreakCounter.StreakCount
		}
	}
	return p, nil
}

// ---- companies -------------------------------------------------------------

// Company is a company tag.
type Company struct {
	Name          string `json:"name"`
	Slug          string `json:"slug"`
	QuestionCount int    `json:"questionCount"`
}

// Companies lists the company tags (public).
func (c *Client) Companies(ctx context.Context) ([]Company, error) {
	var d struct {
		CompanyTags []Company `json:"companyTags"`
	}
	if err := c.GraphQL(ctx, `query { companyTags { name slug questionCount } }`, nil, &d); err != nil {
		return nil, err
	}
	return d.CompanyTags, nil
}

// Periods are the time windows LeetCode keeps company lists for.
var Periods = []struct{ Slug, Label string }{
	{"thirty-days", "30 days"},
	{"three-months", "3 months"},
	{"six-months", "6 months"},
	{"more-than-six-months", "6+ months"},
	{"all", "All time"},
}

const favoriteListQuery = `query favoriteQuestionList($favoriteSlug: String!, $filter: FavoriteQuestionFilterInput, $skip: Int, $limit: Int) {
  favoriteQuestionList(favoriteSlug: $favoriteSlug, filter: $filter, skip: $skip, limit: $limit) {
    questions { difficulty id paidOnly questionFrontendId status title titleSlug topicTags { name slug } frequency acRate }
    totalLength hasMore
  }
}`

type favoriteQuestion struct {
	Difficulty string    `json:"difficulty"`
	PaidOnly   bool      `json:"paidOnly"`
	FrontendID string    `json:"questionFrontendId"`
	Status     *string   `json:"status"`
	Title      string    `json:"title"`
	TitleSlug  string    `json:"titleSlug"`
	TopicTags  []TagNode `json:"topicTags"`
	Frequency  *float64  `json:"frequency"`
	AcRate     float64   `json:"acRate"`
}

type favoriteListData struct {
	List struct {
		Questions   []favoriteQuestion `json:"questions"`
		TotalLength int                `json:"totalLength"`
		HasMore     bool               `json:"hasMore"`
	} `json:"favoriteQuestionList"`
}

// normDifficulty turns EASY into Easy.
func normDifficulty(d string) string {
	if d == "" {
		return d
	}
	return strings.ToUpper(d[:1]) + strings.ToLower(d[1:])
}

// normStatus maps the newer SOLVED/ATTEMPTED/TO_DO statuses to ac/notac/"".
func normStatus(s *string) string {
	if s == nil {
		return ""
	}
	switch strings.ToUpper(*s) {
	case "SOLVED", "AC":
		return "ac"
	case "ATTEMPTED", "NOTAC":
		return "notac"
	}
	return ""
}

func (d favoriteListData) problems() []Problem {
	var out []Problem
	for _, q := range d.List.Questions {
		p := Problem{FrontendID: q.FrontendID, Title: q.Title, Slug: q.TitleSlug, Difficulty: normDifficulty(q.Difficulty),
			PaidOnly: q.PaidOnly, Status: normStatus(q.Status), AcRate: q.AcRate}
		if p.AcRate > 0 && p.AcRate <= 1 {
			p.AcRate *= 100
		}
		if q.Frequency != nil {
			p.Frequency = *q.Frequency
		}
		for _, t := range q.TopicTags {
			p.Tags = append(p.Tags, t.Name)
		}
		out = append(out, p)
	}
	return out
}

// CompanyProblems fetches a company's list for a period (needs Premium;
// without it LeetCode returns an empty list).
func (c *Client) CompanyProblems(ctx context.Context, company, period string) ([]Problem, error) {
	return c.favoriteProblems(ctx, company+"-"+period)
}

// favoriteProblems reads every page of a list LeetCode keeps by slug (a
// company's, or one of the user's own).
func (c *Client) favoriteProblems(ctx context.Context, slug string) ([]Problem, error) {
	var all []Problem
	for skip := 0; skip < 5000; skip += PageSize {
		var d favoriteListData
		err := c.GraphQL(ctx, favoriteListQuery, map[string]any{
			"favoriteSlug": slug, "filter": map[string]any{}, "skip": skip, "limit": PageSize,
		}, &d)
		if err != nil {
			return nil, err
		}
		all = append(all, d.problems()...)
		if !d.List.HasMore || len(d.List.Questions) == 0 {
			break
		}
	}
	return all, nil
}

// ---- sync ------------------------------------------------------------------

// Submission is one of the user's recent submissions.
type Submission struct {
	ID     string    `json:"id"`
	Slug   string    `json:"slug"`
	Lang   string    `json:"lang"`
	Status string    `json:"status"` // "Accepted", "Wrong Answer", ...
	At     time.Time `json:"at"`
}

// Accepted is whether LeetCode accepted it.
func (s Submission) Accepted() bool { return s.Status == "Accepted" }

// RecentAccepted is the user's latest accepted problems (public, by username).
func (c *Client) RecentAccepted(ctx context.Context, username string, limit int) ([]Submission, error) {
	var d struct {
		List []struct {
			ID        string `json:"id"`
			TitleSlug string `json:"titleSlug"`
			Timestamp string `json:"timestamp"`
		} `json:"recentAcSubmissionList"`
	}
	err := c.GraphQL(ctx, `query recentAc($username: String!, $limit: Int!) {
  recentAcSubmissionList(username: $username, limit: $limit) { id titleSlug timestamp }
}`, map[string]any{"username": username, "limit": limit}, &d)
	if err != nil {
		return nil, err
	}
	out := make([]Submission, 0, len(d.List))
	for _, r := range d.List {
		ts, _ := strconv.ParseInt(r.Timestamp, 10, 64)
		out = append(out, Submission{ID: r.ID, Slug: r.TitleSlug, Status: "Accepted", At: time.Unix(ts, 0)})
	}
	return out, nil
}

// RecentSubmissions is the signed-in user's latest submissions, any verdict.
func (c *Client) RecentSubmissions(ctx context.Context, limit int) ([]Submission, error) {
	var d struct {
		List *struct {
			Submissions []struct {
				ID            string `json:"id"`
				TitleSlug     string `json:"titleSlug"`
				Lang          string `json:"lang"`
				StatusDisplay string `json:"statusDisplay"`
				Timestamp     string `json:"timestamp"`
			} `json:"submissions"`
		} `json:"submissionList"`
	}
	err := c.GraphQL(ctx, `query submissions($offset: Int!, $limit: Int!) {
  submissionList(offset: $offset, limit: $limit) { submissions { id titleSlug lang statusDisplay timestamp } }
}`, map[string]any{"offset": 0, "limit": limit}, &d)
	if err != nil {
		return nil, err
	}
	if d.List == nil {
		return nil, nil
	}
	var out []Submission
	for _, r := range d.List.Submissions {
		ts, _ := strconv.ParseInt(r.Timestamp, 10, 64)
		out = append(out, Submission{ID: r.ID, Slug: r.TitleSlug, Lang: r.Lang, Status: r.StatusDisplay, At: time.Unix(ts, 0)})
	}
	return out, nil
}

// QuestionSubmissions is the signed-in user's submissions for one problem,
// newest first.
func (c *Client) QuestionSubmissions(ctx context.Context, slug string, limit int) ([]Submission, error) {
	var d struct {
		List *struct {
			Submissions []struct {
				ID            string `json:"id"`
				Lang          string `json:"lang"`
				StatusDisplay string `json:"statusDisplay"`
				Timestamp     string `json:"timestamp"`
			} `json:"submissions"`
		} `json:"questionSubmissionList"`
	}
	err := c.GraphQL(ctx, `query submissionList($offset: Int!, $limit: Int!, $questionSlug: String!) {
  questionSubmissionList(offset: $offset, limit: $limit, questionSlug: $questionSlug) {
    submissions { id lang statusDisplay timestamp }
  }
}`, map[string]any{"offset": 0, "limit": limit, "questionSlug": slug}, &d)
	if err != nil {
		return nil, err
	}
	if d.List == nil {
		return nil, nil
	}
	var out []Submission
	for _, r := range d.List.Submissions {
		ts, _ := strconv.ParseInt(r.Timestamp, 10, 64)
		out = append(out, Submission{ID: r.ID, Slug: slug, Lang: r.Lang, Status: r.StatusDisplay, At: time.Unix(ts, 0)})
	}
	return out, nil
}

// SubmissionCode is the code of one of the user's submissions.
func (c *Client) SubmissionCode(ctx context.Context, id string) (code, lang string, err error) {
	n, err := strconv.Atoi(id)
	if err != nil {
		return "", "", fmt.Errorf("submission id %q", id)
	}
	var d struct {
		Details *struct {
			Code string `json:"code"`
			Lang struct {
				Name string `json:"name"`
			} `json:"lang"`
		} `json:"submissionDetails"`
	}
	err = c.GraphQL(ctx, `query submissionDetails($submissionId: Int!) {
  submissionDetails(submissionId: $submissionId) { code lang { name } }
}`, map[string]any{"submissionId": n}, &d)
	if err != nil {
		return "", "", err
	}
	if d.Details == nil {
		return "", "", fmt.Errorf("LeetCode has no submission %s", id)
	}
	return d.Details.Code, d.Details.Lang.Name, nil
}
