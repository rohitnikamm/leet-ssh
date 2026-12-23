package leetcode

import (
	"math"
	"os"
	"testing"
)

// The fixture is in the shape LeetCode's submissionDetails returns:
// distributions as JSON strings of [value, percent] pairs.
func TestParseSubmissionStats(t *testing.T) {
	b, err := os.ReadFile("testdata/submission_details.json")
	if err != nil {
		t.Fatal(err)
	}
	s, err := ParseSubmissionStats(b)
	if err != nil {
		t.Fatal(err)
	}
	if s.Runtime != "70 ms" || s.Memory != "8.3 MB" || s.RuntimePercentile == nil || *s.RuntimePercentile <= 0 {
		t.Errorf("stats %+v", s)
	}
	for name, d := range map[string][]Bucket{"runtime": s.RuntimeDist, "memory": s.MemoryDist} {
		sum := 0.0
		for i, b := range d {
			sum += b.Percent
			if i > 0 && b.Value <= d[i-1].Value {
				t.Errorf("%s not sorted at %d", name, i)
			}
		}
		if math.Abs(sum-100) > 0.1 {
			t.Errorf("%s sums to %.2f", name, sum)
		}
	}
	if s.RuntimeDist[0].Value != 28 || s.RuntimeDist[len(s.RuntimeDist)-1].Value != 2468 {
		t.Errorf("runtime range %v..%v", s.RuntimeDist[0], s.RuntimeDist[len(s.RuntimeDist)-1])
	}
}

func TestParseDistribution(t *testing.T) {
	_, b, err := ParseDistribution(`{"lang":"cpp","distribution":[["8",0.5],[4,0.5]]}`)
	if err != nil || len(b) != 2 || b[0].Value != 4 || b[0].Percent != 50 {
		t.Errorf("fractions and numbers: %v %v", b, err)
	}
	if _, b, err := ParseDistribution(""); err != nil || b != nil {
		t.Error("empty")
	}
	if _, _, err := ParseDistribution(`{"distribution":[["x",1]]}`); err == nil {
		t.Error("bad value accepted")
	}
}
