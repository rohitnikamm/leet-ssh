package leetcode

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
)

// Bucket is one bar of a distribution: submissions whose runtime (ms) or
// memory (as LeetCode reports it) starts at Value, and their share in
// percent of all accepted submissions in that language.
type Bucket struct {
	Value   float64
	Percent float64
}

// SubmissionStats is how an accepted submission compares with everyone
// else's in the same language.
type SubmissionStats struct {
	Lang              string
	Runtime           string // "70 ms"
	Memory            string // "8.3 MB"
	RuntimePercentile *float64
	MemoryPercentile  *float64
	RuntimeDist       []Bucket
	MemoryDist        []Bucket
}

// ParseDistribution reads LeetCode's distribution field, a JSON string
// {"lang": "python3", "distribution": [["28", 49.1], ["36", 24.0], ...]}.
// Buckets come back sorted by value, shares in percent (a list that sums
// to about 1 is taken as fractions and scaled up).
func ParseDistribution(s string) (lang string, out []Bucket, err error) {
	if s == "" || s == "null" {
		return "", nil, nil
	}
	var d struct {
		Lang         string              `json:"lang"`
		Distribution [][]json.RawMessage `json:"distribution"`
	}
	if err := json.Unmarshal([]byte(s), &d); err != nil {
		return "", nil, fmt.Errorf("distribution: %w", err)
	}
	num := func(raw json.RawMessage) (float64, error) {
		var str string
		if json.Unmarshal(raw, &str) == nil {
			return strconv.ParseFloat(str, 64)
		}
		var f float64
		err := json.Unmarshal(raw, &f)
		return f, err
	}
	sum := 0.0
	for _, pair := range d.Distribution {
		if len(pair) != 2 {
			return "", nil, fmt.Errorf("distribution: a bucket of %d values", len(pair))
		}
		v, err := num(pair[0])
		if err != nil {
			return "", nil, fmt.Errorf("distribution value: %w", err)
		}
		p, err := num(pair[1])
		if err != nil {
			return "", nil, fmt.Errorf("distribution share: %w", err)
		}
		out = append(out, Bucket{v, p})
		sum += p
	}
	if sum > 0 && sum < 1.5 {
		for i := range out {
			out[i].Percent *= 100
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Value < out[j].Value })
	return d.Lang, out, nil
}

// SubmissionStats fetches the runtime and memory distributions of one of
// the user's submissions (signed in only).
func (c *Client) SubmissionStats(ctx context.Context, id string) (*SubmissionStats, error) {
	if !c.SignedIn() {
		return nil, ErrSignedOut
	}
	n, err := strconv.Atoi(id)
	if err != nil {
		return nil, fmt.Errorf("submission id %q", id)
	}
	var d struct {
		Details *submissionStatsJSON `json:"submissionDetails"`
	}
	err = c.GraphQL(ctx, `query submissionDetails($submissionId: Int!) {
  submissionDetails(submissionId: $submissionId) {
    runtimeDisplay runtimePercentile runtimeDistribution
    memoryDisplay memoryPercentile memoryDistribution
    lang { name }
  }
}`, map[string]any{"submissionId": n}, &d)
	if err != nil {
		return nil, err
	}
	if d.Details == nil {
		return nil, fmt.Errorf("LeetCode has no submission %s", id)
	}
	return d.Details.parse()
}

type submissionStatsJSON struct {
	RuntimeDisplay      string   `json:"runtimeDisplay"`
	RuntimePercentile   *float64 `json:"runtimePercentile"`
	RuntimeDistribution string   `json:"runtimeDistribution"`
	MemoryDisplay       string   `json:"memoryDisplay"`
	MemoryPercentile    *float64 `json:"memoryPercentile"`
	MemoryDistribution  string   `json:"memoryDistribution"`
	Lang                struct {
		Name string `json:"name"`
	} `json:"lang"`
}

func (j *submissionStatsJSON) parse() (*SubmissionStats, error) {
	s := &SubmissionStats{
		Lang: j.Lang.Name, Runtime: j.RuntimeDisplay, Memory: j.MemoryDisplay,
		RuntimePercentile: j.RuntimePercentile, MemoryPercentile: j.MemoryPercentile,
	}
	var err error
	if _, s.RuntimeDist, err = ParseDistribution(j.RuntimeDistribution); err != nil {
		return nil, err
	}
	if _, s.MemoryDist, err = ParseDistribution(j.MemoryDistribution); err != nil {
		return nil, err
	}
	return s, nil
}

// ParseSubmissionStats reads a submissionDetails GraphQL response body
// (tests and fixtures).
func ParseSubmissionStats(body []byte) (*SubmissionStats, error) {
	var d struct {
		Data struct {
			Details *submissionStatsJSON `json:"submissionDetails"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &d); err != nil {
		return nil, err
	}
	if d.Data.Details == nil {
		return nil, fmt.Errorf("no submissionDetails")
	}
	return d.Data.Details.parse()
}
