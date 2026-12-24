package editor

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/exp/golden"
)

var samples = map[string]string{
	"python3": `from typing import List

class Solution:
    @cache
    def twoSum(self, nums: List[int], target: int) -> List[int]:
        """Return the indices of the two numbers.

        One pass with a dict."""
        seen = {}  # value -> index
        for i, n in enumerate(nums):
            if target - n in seen and True:
                return [seen[target - n], i]
            seen[n] = i
        return [] if None else [-1, 0x1F, 3.5]
`,
	"java": `import java.util.*;

/* Two pointers,
   after sorting. */
class Solution {
    public List<List<Integer>> threeSum(int[] nums) {
        Arrays.sort(nums);
        String s = "a\"b";
        char c = 'x';
        for (int i = 0; i < nums.length; i++) { // each first
            if (i > 0 && nums[i] == nums[i - 1]) continue;
        }
        return new ArrayList<>();
    }
}
`,
	"cpp": `#include <vector>
using namespace std;

class Solution {
public:
    /* sliding
       window */
    int maxArea(vector<int>& height) {
        int l = 0, r = height.size() - 1, best = 0;
        while (l < r) {
            best = max(best, min(height[l], height[r]) * (r - l));
            if (height[l] < height[r]) l++; else r--;
        }
        return best; // done
    }
};
`,
	"golang":     "package main\n\nimport \"sort\"\n\n// twoSum finds two numbers.\nfunc twoSum(nums []int, target int) []int {\n\tseen := map[int]int{}\n\tq := `raw\nstring`\n\tfor i, n := range nums {\n\t\tif j, ok := seen[target-n]; ok {\n\t\t\treturn []int{j, i}\n\t\t}\n\t\tseen[n] = i\n\t}\n\t_ = sort.Ints\n\treturn nil\n}\n",
	"javascript": "/**\n * @param {number[]} nums\n */\nvar twoSum = function(nums, target) {\n    const seen = new Map();\n    let s = `sum ${target}\nline two`;\n    for (let i = 0; i < nums.length; i++) {\n        if (seen.has(target - nums[i])) return [seen.get(target - nums[i]), i];\n        seen.set(nums[i], i); // remember\n    }\n    return null;\n};\n",
	"typescript": "function twoSum(nums: number[], target: number): number[] {\n    const seen = new Map<number, number>();\n    return [];\n}\n",
	"rust":       "impl Solution {\n    pub fn two_sum(nums: Vec<i32>, target: i32) -> Vec<i32> {\n        let s: &'static str = \"x\";\n        vec![]\n    }\n}\n",
	"kotlin":     "class Solution {\n    fun twoSum(nums: IntArray, target: Int): IntArray {\n        val s = \"\"\"multi\n        line\"\"\"\n        return intArrayOf()\n    }\n}\n",
}

func TestHighlightGolden(t *testing.T) {
	for _, lang := range []string{"python3", "java", "cpp", "golang", "javascript", "typescript", "rust", "kotlin"} {
		t.Run(lang, func(t *testing.T) {
			e := New(samples[lang], Options{Lang: lang})
			var b strings.Builder
			for i := range e.buf.lines {
				b.WriteString(dumpLine(e.buf.lines[i], e.hl.tokens(e.buf.lines, i)))
				b.WriteByte('\n')
			}
			golden.RequireEqual(t, []byte(b.String()))
		})
	}
}

// Every language leet knows gets a lexer.
func TestEveryLanguageHasALexer(t *testing.T) {
	for slug, s := range langs {
		h := newHighlighter(s)
		if h.lexer == nil {
			t.Errorf("%s: no chroma lexer %q", slug, s.lexer)
		}
	}
}

// An edit that opens a block comment colours the lines after it, and
// closing it brings them back, without lexing lines that are not drawn.
func TestHighlightCarriesComments(t *testing.T) {
	e, _ := ed(t, "java", "|int a;\nint b;\nint c;")
	kind := func(line int) tok { return e.hl.tokens(e.buf.lines, line)[0] }
	if kind(1) != tType {
		t.Fatalf("int: %v", tokNames[kind(1)])
	}
	typ(e, "/*")
	if kind(1) != tComment || kind(2) != tComment {
		t.Errorf("after /*: %s %s", tokNames[kind(1)], tokNames[kind(2)])
	}
	keys(e, "down", "end")
	typ(e, " */")
	if kind(1) != tComment || kind(2) != tType {
		t.Errorf("after */: %s %s", tokNames[kind(1)], tokNames[kind(2)])
	}
}

// Only the lines drawn are lexed, and an edit lexes only its line again.
func TestHighlightLexesOnlyWhatIsDrawn(t *testing.T) {
	src := strings.Repeat("x = [1, 2, 3]  # a list\n", 500)
	e := New(src, Options{Lang: "python3"})
	e.View(80, 20, true)
	lexed := 0
	for _, l := range e.hl.lines {
		if l.toksOK {
			lexed++
		}
	}
	if lexed > 40 {
		t.Errorf("%d of 500 lines lexed for a 19-line view", lexed)
	}
	e.SetCursor(Pos{5, 0})
	e.View(80, 20, true)
	typ(e, "y")
	e.View(80, 20, true)
	again := 0
	for i, l := range e.hl.lines {
		if l.toksOK && i < 30 {
			again++
		}
	}
	if again < 19 {
		t.Errorf("only %d lines kept their colours", again)
	}
}
