package viz

import (
	"context"
	"strings"
	"testing"
	"time"
)

func need(t *testing.T) {
	t.Helper()
	if _, err := Python(); err != nil {
		t.Skip(err)
	}
}

func trace(t *testing.T, code, method string, params []Param, args ...string) *Trace {
	t.Helper()
	tr, err := Run(context.Background(), Job{Code: code, Method: method, Params: params, Args: args}, 0)
	if err != nil {
		t.Fatal(err)
	}
	return tr
}

const twoSumII = `class Solution:
    def twoSum(self, numbers: List[int], target: int) -> List[int]:
        l, r = 0, len(numbers) - 1
        while l < r:
            s = numbers[l] + numbers[r]
            if s == target:
                return [l + 1, r + 1]
            if s < target:
                l += 1
            else:
                r -= 1
`

func TestTraceTwoPointers(t *testing.T) {
	need(t)
	tr := trace(t, twoSumII, "twoSum", []Param{{"numbers", "integer[]"}, {"target", "integer"}}, "[2,7,11,15]", "9")
	if tr.Error != "" || tr.Result == nil || tr.Result.String() != "[1, 2]" {
		t.Fatalf("result %v, error %q", tr.Result, tr.Error)
	}
	if tr.Steps[0].Line != 3 || tr.Steps[0].Stack[0].Fn != "twoSum" {
		t.Errorf("first step: %+v", tr.Steps[0])
	}
	var r Value
	for _, s := range tr.Steps {
		if v, ok := s.Var("r"); ok {
			r = v
		}
	}
	if r.Text != "1" {
		t.Errorf("r ends at %q", r.Text)
	}
}

func TestTraceSandbox(t *testing.T) {
	need(t)
	tr := trace(t, `import os
class Solution:
    def f(self, x):
        open(os.path.expanduser("~/../leet-viz-escape"), "w")
        return x
`, "f", []Param{{"x", "integer"}}, "1")
	if !strings.Contains(tr.Error, "Error") {
		t.Errorf("writing outside its directory should fail, got %q", tr.Error)
	}
	tr = trace(t, `import socket
class Solution:
    def f(self, x):
        socket.create_connection(("1.1.1.1", 80), timeout=2)
        return x
`, "f", []Param{{"x", "integer"}}, "1")
	if tr.Error == "" {
		t.Error("the network should be closed")
	}
}

func TestTraceStepCap(t *testing.T) {
	need(t)
	tr := trace(t, `class Solution:
    def f(self, n):
        while True:
            n += 1
`, "f", []Param{{"n", "integer"}}, "0")
	if !tr.Stopped || len(tr.Steps) != MaxSteps {
		t.Errorf("stopped %v after %d steps", tr.Stopped, len(tr.Steps))
	}
}

func TestTraceBigState(t *testing.T) {
	need(t)
	tr, err := Run(context.Background(), Job{Code: `class Solution:
    def f(self, n):
        a = ["x" * 400] * 200
        return len(a)
`, Method: "f", Params: []Param{{"n", "integer"}}, Args: []string{"0"}, Bytes: 4096}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if last := tr.Steps[len(tr.Steps)-1]; !last.Big || len(last.Locals) != 0 {
		t.Errorf("a step over the byte cap should be marked big: %+v", last)
	}
}

func TestTraceTimeout(t *testing.T) {
	need(t)
	_, err := Run(context.Background(), Job{Code: `import time
class Solution:
    def f(self, n):
        time.sleep(5)
`, Method: "f", Params: []Param{{"n", "integer"}}, Args: []string{"0"}}, 500*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "ran for more than") {
		t.Errorf("err = %v", err)
	}
}

func TestTraceErrorAndStdout(t *testing.T) {
	need(t)
	tr := trace(t, `class Solution:
    def f(self, nums):
        print("hi", nums[0])
        return nums[5]
`, "f", []Param{{"nums", "integer[]"}}, "[1,2]")
	if !strings.HasPrefix(tr.Error, "IndexError") || tr.ErrorLine != 4 || tr.Stdout != "hi 1\n" {
		t.Errorf("error %q at %d, stdout %q", tr.Error, tr.ErrorLine, tr.Stdout)
	}
}

func TestTraceNodes(t *testing.T) {
	need(t)
	tr := trace(t, `class Solution:
    def maxDepth(self, root):
        if not root:
            return 0
        return 1 + max(self.maxDepth(root.left), self.maxDepth(root.right))
`, "maxDepth", []Param{{"root", "TreeNode"}}, "[3,9,20,null,null,15,7]")
	if tr.Result.Text != "3" {
		t.Fatalf("result %v (%s)", tr.Result, tr.Error)
	}
	deep := 0
	for _, s := range tr.Steps {
		deep = max(deep, len(s.Stack))
		if len(s.Stack) > 1 && len(s.Heap) != 5 {
			t.Fatalf("a deep step should see the whole tree, has %d nodes", len(s.Heap))
		}
	}
	if deep != 4 {
		t.Errorf("deepest stack %d, want 4", deep)
	}
	// A cycle (pos) is built, and node ids hold across steps.
	tr = trace(t, `class Solution:
    def hasCycle(self, head):
        slow = fast = head
        while fast and fast.next:
            slow, fast = slow.next, fast.next.next
            if slow is fast:
                return True
        return False
`, "hasCycle", []Param{{"head", "ListNode"}, {"pos", "integer"}}, "[3,2,0,-4]", "1")
	if tr.Result.Text != "True" {
		t.Fatalf("hasCycle = %v (%s)", tr.Result, tr.Error)
	}
	first, _ := tr.Steps[1].Var("slow")
	if n := tr.Steps[len(tr.Steps)-1].Heap[first.ID]; n == nil || n.Val.Text != "3" {
		t.Errorf("node %d should still be 3 at the end", first.ID)
	}
}

// NoTrace runs without steps and gives the result as LeetCode prints it.
func TestNoTraceJSON(t *testing.T) {
	need(t)
	run := func(code, method string, params []Param, args ...string) *Trace {
		t.Helper()
		tr, err := Run(context.Background(), Job{Code: code, Method: method, Params: params, Args: args, NoTrace: true, Steps: 5}, 0)
		if err != nil {
			t.Fatal(err)
		}
		return tr
	}
	// More lines than Steps: without tracing nothing stops it.
	tr := run(twoSumII, "twoSum", []Param{{"numbers", "integer[]"}, {"target", "integer"}}, "[2,7,11,15]", "9")
	if len(tr.Steps) != 0 || tr.Stopped || tr.JSON != "[1,2]" {
		t.Fatalf("steps %d stopped %v json %q", len(tr.Steps), tr.Stopped, tr.JSON)
	}
	rev := "class Solution:\n    def reverseList(self, head):\n        prev = None\n        while head:\n            head.next, prev, head = prev, head, head.next\n        return prev\n"
	if tr := run(rev, "reverseList", []Param{{"head", "ListNode"}}, "[1,2,3]"); tr.JSON != "[3,2,1]" {
		t.Fatalf("list %q", tr.JSON)
	}
	inv := "class Solution:\n    def invertTree(self, root):\n        if root:\n            root.left, root.right = self.invertTree(root.right), self.invertTree(root.left)\n        return root\n"
	if tr := run(inv, "invertTree", []Param{{"root", "TreeNode"}}, "[4,2,7,1,3,null,9]"); tr.JSON != "[4,7,2,9,null,3,1]" {
		t.Fatalf("tree %q", tr.JSON)
	}
	inPlace := "class Solution:\n    def sortColors(self, nums):\n        nums.sort()\n"
	if tr := run(inPlace, "sortColors", []Param{{"nums", "integer[]"}}, "[2,0,1]"); tr.JSON != "null" || tr.Arg0 != "[0,1,2]" {
		t.Fatalf("in place %q %q", tr.JSON, tr.Arg0)
	}
	if tr := run("class Solution:\n    def f(self, s):\n        return s[::-1] == s\n", "f", []Param{{"s", "string"}}, `"aba"`); tr.JSON != "true" {
		t.Fatalf("bool %q", tr.JSON)
	}
}
