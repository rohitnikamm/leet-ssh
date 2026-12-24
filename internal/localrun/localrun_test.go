package localrun

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// Each problem is solved in every language and run through the toolchain
// on this Mac; a language whose toolchain is missing is skipped.

type problem struct {
	meta, input string
	want        []string
}

var problems = map[string]problem{
	"two-sum": {`{"name":"twoSum","params":[{"name":"nums","type":"integer[]"},{"name":"target","type":"integer"}],"return":{"type":"integer[]","size":2}}`,
		"[2,7,11,15]\n9\n[3,2,4]\n6\n[3,3]\n6", []string{"[0,1]", "[1,2]", "[0,1]"}},
	"reverse-linked-list": {`{"name":"reverseList","params":[{"name":"head","type":"ListNode","dealloc":false}],"return":{"type":"ListNode","dealloc":true}}`,
		"[1,2,3,4,5]\n[1,2]\n[]", []string{"[5,4,3,2,1]", "[2,1]", "[]"}},
	"lru-cache": {`{"classname":"LRUCache","constructor":{"params":[{"type":"integer","name":"capacity"}]},"methods":[{"name":"get","params":[{"type":"integer","name":"key"}],"return":{"type":"integer"}},{"name":"put","params":[{"type":"integer","name":"key"},{"type":"integer","name":"value"}],"return":{"type":"void"}}],"systemdesign":true,"params":[{"name":"inputs","type":"integer[]"},{"name":"inputs","type":"integer[]"}],"return":{"type":"list<String>"}}`,
		`["LRUCache","put","put","get","put","get","put","get","get","get"]` + "\n" + `[[2],[1,1],[2,2],[1],[3,3],[2],[4,4],[1],[3],[4]]`,
		[]string{"[null,null,null,1,null,-1,null,-1,3,4]"}},
	"rotate-image": {`{"name":"rotate","params":[{"name":"matrix","type":"integer[][]"}],"return":{"type":"void"},"output":{"paramindex":0}}`,
		"[[1,2,3],[4,5,6],[7,8,9]]\n[[5,1,9,11],[2,4,8,10],[13,3,6,7],[15,14,12,16]]",
		[]string{"[[7,4,1],[8,5,2],[9,6,3]]", "[[15,13,2,5],[14,3,4,1],[12,6,8,9],[16,7,10,11]]"}},
	"invert-binary-tree": {`{"name":"invertTree","params":[{"name":"root","type":"TreeNode"}],"return":{"type":"TreeNode"}}`,
		"[4,2,7,1,3,6,9]\n[2,1,3]\n[]\n[1,null,2]", []string{"[4,7,2,9,6,3,1]", "[2,3,1]", "[]", "[1,2]"}},
	"median-of-two-sorted-arrays": {`{"name":"findMedianSortedArrays","params":[{"name":"nums1","type":"integer[]"},{"name":"nums2","type":"integer[]"}],"return":{"type":"double"}}`,
		"[1,3]\n[2]\n[1,2]\n[3,4]", []string{"2.00000", "2.50000"}},
	"number-of-islands": {`{"name":"numIslands","params":[{"name":"grid","type":"character[][]"}],"return":{"type":"integer"},"manual":true}`,
		`[["1","1","1","1","0"],["1","1","0","1","0"],["1","1","0","0","0"],["0","0","0","0","0"]]` + "\n" + `[["1","1","0","0","0"],["1","1","0","0","0"],["0","0","1","0","0"],["0","0","0","1","1"]]`,
		[]string{"1", "3"}},
	"linked-list-cycle": {`{"name":"hasCycle","params":[{"name":"head","type":"ListNode"},{"name":"pos","type":"integer"}],"return":{"type":"boolean"},"manual":true}`,
		"[3,2,0,-4]\n1\n[1,2]\n0\n[1]\n-1", []string{"true", "true", "false"}},
	"merge-k-sorted-lists": {`{"name":"mergeKLists","params":[{"name":"lists","type":"ListNode[]","dealloc":false}],"return":{"type":"ListNode","dealloc":true}}`,
		"[[1,4,5],[1,3,4],[2,6]]\n[]\n[[]]", []string{"[1,1,2,3,4,4,5,6]", "[]", "[]"}},
	"implement-trie-prefix-tree": {`{"classname":"Trie","constructor":{"params":[]},"methods":[{"params":[{"type":"string","name":"word"}],"name":"insert","return":{"type":"void"}},{"params":[{"type":"string","name":"word"}],"name":"search","return":{"type":"boolean"}},{"params":[{"type":"string","name":"prefix"}],"name":"startsWith","return":{"type":"boolean"}}],"return":{"type":"boolean"},"systemdesign":true}`,
		`["Trie","insert","search","search","startsWith","insert","search"]` + "\n" + `[[],["apple"],["apple"],["app"],["app"],["app"],["app"]]`,
		[]string{"[null,null,true,false,true,null,true]"}},
	"group-anagrams": {`{"name":"groupAnagrams","params":[{"name":"strs","type":"string[]"}],"return":{"type":"list<list<string>>","dealloc":true}}`,
		`["eat","tea","tan","ate","nat","bat"]` + "\n" + `["a"]`, []string{`[["ate","eat","tea"],["nat","tan"],["bat"]]`, `[["a"]]`}},
}

var solutions = map[string]map[string]string{
	"python3": {
		"two-sum": `class Solution:
    def twoSum(self, nums: List[int], target: int) -> List[int]:
        print("looking", target)
        seen = {}
        for i, n in enumerate(nums):
            if target - n in seen:
                return [seen[target - n], i]
            seen[n] = i
`,
		"reverse-linked-list": `# Definition for singly-linked list.
# class ListNode:
#     def __init__(self, val=0, next=None):
class Solution:
    def reverseList(self, head: Optional[ListNode]) -> Optional[ListNode]:
        prev = None
        while head:
            head.next, prev, head = prev, head, head.next
        return prev
`,
		"lru-cache": `class LRUCache:
    def __init__(self, capacity: int):
        self.c = capacity
        self.d = OrderedDict()

    def get(self, key: int) -> int:
        if key not in self.d:
            return -1
        self.d.move_to_end(key)
        return self.d[key]

    def put(self, key: int, value: int) -> None:
        self.d[key] = value
        self.d.move_to_end(key)
        if len(self.d) > self.c:
            self.d.popitem(last=False)
`,
		"rotate-image": `class Solution:
    def rotate(self, matrix: List[List[int]]) -> None:
        matrix[:] = [list(r)[::-1] for r in zip(*matrix)]
`,
		"invert-binary-tree": `class Solution:
    def invertTree(self, root: Optional[TreeNode]) -> Optional[TreeNode]:
        if root:
            root.left, root.right = self.invertTree(root.right), self.invertTree(root.left)
        return root
`,
		"median-of-two-sorted-arrays": `class Solution:
    def findMedianSortedArrays(self, a: List[int], b: List[int]) -> float:
        m = sorted(a + b)
        n = len(m)
        return m[n // 2] if n % 2 else (m[n // 2 - 1] + m[n // 2]) / 2
`,
		"number-of-islands": `class Solution:
    def numIslands(self, grid: List[List[str]]) -> int:
        def sink(i, j):
            if 0 <= i < len(grid) and 0 <= j < len(grid[0]) and grid[i][j] == "1":
                grid[i][j] = "0"
                for a, b in ((1, 0), (-1, 0), (0, 1), (0, -1)):
                    sink(i + a, j + b)
                return 1
            return 0
        return sum(sink(i, j) for i in range(len(grid)) for j in range(len(grid[0])))
`,
		"linked-list-cycle": `class Solution:
    def hasCycle(self, head: Optional[ListNode]) -> bool:
        s = f = head
        while f and f.next:
            s, f = s.next, f.next.next
            if s is f:
                return True
        return False
`,
		"merge-k-sorted-lists": `class Solution:
    def mergeKLists(self, lists: List[Optional[ListNode]]) -> Optional[ListNode]:
        h = [(n.val, i, n) for i, n in enumerate(lists) if n]
        heapify(h)
        d = t = ListNode()
        while h:
            v, i, n = heappop(h)
            t.next = t = n
            if n.next:
                heappush(h, (n.next.val, i, n.next))
        return d.next
`,
		"implement-trie-prefix-tree": `class Trie:
    def __init__(self):
        self.r = {}

    def insert(self, word: str) -> None:
        n = self.r
        for c in word:
            n = n.setdefault(c, {})
        n["$"] = True

    def search(self, word: str) -> bool:
        n = self._walk(word)
        return bool(n and "$" in n)

    def startsWith(self, prefix: str) -> bool:
        return self._walk(prefix) is not None

    def _walk(self, s):
        n = self.r
        for c in s:
            if c not in n:
                return None
            n = n[c]
        return n
`,
		"group-anagrams": `class Solution:
    def groupAnagrams(self, strs: List[str]) -> List[List[str]]:
        g = defaultdict(list)
        for s in strs:
            g["".join(sorted(s))].append(s)
        return [sorted(v) for v in g.values()]
`,
	},
	"javascript": {
		"two-sum": `/**
 * @param {number[]} nums
 */
var twoSum = function(nums, target) {
    console.log("looking", target);
    const seen = new Map();
    for (let i = 0; i < nums.length; i++) {
        if (seen.has(target - nums[i])) return [seen.get(target - nums[i]), i];
        seen.set(nums[i], i);
    }
};`,
		"reverse-linked-list": `/**
 * Definition for singly-linked list.
 * function ListNode(val, next) {
 */
var reverseList = function(head) {
    let prev = null;
    while (head) { const n = head.next; head.next = prev; prev = head; head = n; }
    return prev;
};`,
		"lru-cache": `var LRUCache = function(capacity) { this.c = capacity; this.m = new Map(); };
LRUCache.prototype.get = function(key) {
    if (!this.m.has(key)) return -1;
    const v = this.m.get(key); this.m.delete(key); this.m.set(key, v); return v;
};
LRUCache.prototype.put = function(key, value) {
    this.m.delete(key); this.m.set(key, value);
    if (this.m.size > this.c) this.m.delete(this.m.keys().next().value);
};`,
		"rotate-image": `var rotate = function(matrix) {
    const n = matrix.length;
    for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) [matrix[i][j], matrix[j][i]] = [matrix[j][i], matrix[i][j]];
    for (const r of matrix) r.reverse();
};`,
		"invert-binary-tree": `var invertTree = function(root) {
    if (!root) return null;
    [root.left, root.right] = [invertTree(root.right), invertTree(root.left)];
    return root;
};`,
		"median-of-two-sorted-arrays": `var findMedianSortedArrays = function(a, b) {
    const m = [...a, ...b].sort((x, y) => x - y), n = m.length;
    return n % 2 ? m[(n - 1) / 2] : (m[n / 2 - 1] + m[n / 2]) / 2;
};`,
		"number-of-islands": `var numIslands = function(grid) {
    const sink = (i, j) => {
        if (i < 0 || j < 0 || i >= grid.length || j >= grid[0].length || grid[i][j] !== "1") return 0;
        grid[i][j] = "0"; sink(i + 1, j); sink(i - 1, j); sink(i, j + 1); sink(i, j - 1); return 1;
    };
    let c = 0;
    for (let i = 0; i < grid.length; i++) for (let j = 0; j < grid[0].length; j++) c += sink(i, j);
    return c;
};`,
		"linked-list-cycle": `var hasCycle = function(head) {
    let s = head, f = head;
    while (f && f.next) { s = s.next; f = f.next.next; if (s === f) return true; }
    return false;
};`,
		"merge-k-sorted-lists": `var mergeKLists = function(lists) {
    const v = [];
    for (let l of lists) while (l) { v.push(l.val); l = l.next; }
    v.sort((a, b) => a - b);
    const d = new ListNode(); let t = d;
    for (const x of v) { t.next = new ListNode(x); t = t.next; }
    return d.next;
};`,
		"implement-trie-prefix-tree": `var Trie = function() { this.r = {}; };
Trie.prototype.insert = function(w) { let n = this.r; for (const c of w) n = n[c] = n[c] || {}; n.$ = true; };
Trie.prototype.walk = function(w) { let n = this.r; for (const c of w) { n = n[c]; if (!n) return null; } return n; };
Trie.prototype.search = function(w) { const n = this.walk(w); return !!(n && n.$); };
Trie.prototype.startsWith = function(p) { return this.walk(p) !== null; };`,
		"group-anagrams": `var groupAnagrams = function(strs) {
    const g = new Map();
    for (const s of strs) { const k = [...s].sort().join(""); if (!g.has(k)) g.set(k, []); g.get(k).push(s); }
    return [...g.values()].map((v) => v.sort());
};`,
	},
	"typescript": {
		"two-sum": `function twoSum(nums: number[], target: number): number[] {
    console.log("looking", target);
    const seen = new Map<number, number>();
    for (let i = 0; i < nums.length; i++) {
        if (seen.has(target - nums[i])) return [seen.get(target - nums[i])!, i];
        seen.set(nums[i], i);
    }
    return [];
};`,
		"reverse-linked-list": `/**
 * class ListNode {
 *     val: number
 */
function reverseList(head: ListNode | null): ListNode | null {
    let prev: ListNode | null = null;
    while (head) { const n = head.next; head.next = prev; prev = head; head = n; }
    return prev;
};`,
		"lru-cache": `class LRUCache {
    private m = new Map<number, number>();
    constructor(private c: number) {}
    get(key: number): number {
        if (!this.m.has(key)) return -1;
        const v = this.m.get(key)!; this.m.delete(key); this.m.set(key, v); return v;
    }
    put(key: number, value: number): void {
        this.m.delete(key); this.m.set(key, value);
        if (this.m.size > this.c) this.m.delete(this.m.keys().next().value!);
    }
}`,
		"rotate-image": `function rotate(matrix: number[][]): void {
    const n = matrix.length;
    for (let i = 0; i < n; i++) for (let j = i + 1; j < n; j++) [matrix[i][j], matrix[j][i]] = [matrix[j][i], matrix[i][j]];
    for (const r of matrix) r.reverse();
};`,
		"invert-binary-tree": `function invertTree(root: TreeNode | null): TreeNode | null {
    if (!root) return null;
    [root.left, root.right] = [invertTree(root.right), invertTree(root.left)];
    return root;
};`,
		"median-of-two-sorted-arrays": `function findMedianSortedArrays(a: number[], b: number[]): number {
    const m = [...a, ...b].sort((x, y) => x - y), n = m.length;
    return n % 2 ? m[(n - 1) / 2] : (m[n / 2 - 1] + m[n / 2]) / 2;
};`,
		"number-of-islands": `function numIslands(grid: string[][]): number {
    const sink = (i: number, j: number): number => {
        if (i < 0 || j < 0 || i >= grid.length || j >= grid[0].length || grid[i][j] !== "1") return 0;
        grid[i][j] = "0"; sink(i + 1, j); sink(i - 1, j); sink(i, j + 1); sink(i, j - 1); return 1;
    };
    let c = 0;
    for (let i = 0; i < grid.length; i++) for (let j = 0; j < grid[0].length; j++) c += sink(i, j);
    return c;
};`,
		"linked-list-cycle": `function hasCycle(head: ListNode | null): boolean {
    let s = head, f = head;
    while (f && f.next) { s = s!.next; f = f.next.next; if (s === f) return true; }
    return false;
};`,
		"merge-k-sorted-lists": `function mergeKLists(lists: Array<ListNode | null>): ListNode | null {
    const v: number[] = [];
    for (let l of lists) while (l) { v.push(l.val); l = l.next; }
    v.sort((a, b) => a - b);
    const d = new ListNode(); let t = d;
    for (const x of v) { t.next = new ListNode(x); t = t.next; }
    return d.next;
};`,
		"implement-trie-prefix-tree": `class Trie {
    private r: Record<string, any> = {};
    constructor() {}
    insert(w: string): void { let n = this.r; for (const c of w) n = n[c] = n[c] || {}; n.$ = true; }
    private walk(w: string): any { let n = this.r; for (const c of w) { n = n[c]; if (!n) return null; } return n; }
    search(w: string): boolean { const n = this.walk(w); return !!(n && n.$); }
    startsWith(p: string): boolean { return this.walk(p) !== null; }
}`,
		"group-anagrams": `function groupAnagrams(strs: string[]): string[][] {
    const g = new Map<string, string[]>();
    for (const s of strs) { const k = [...s].sort().join(""); if (!g.has(k)) g.set(k, []); g.get(k)!.push(s); }
    return [...g.values()].map((v) => v.sort());
};`,
	},
	"golang": {
		"two-sum": `func twoSum(nums []int, target int) []int {
	fmt.Println("looking", target)
	seen := map[int]int{}
	for i, n := range nums {
		if j, ok := seen[target-n]; ok {
			return []int{j, i}
		}
		seen[n] = i
	}
	return nil
}`,
		"reverse-linked-list": `/**
 * Definition for singly-linked list.
 * type ListNode struct {
 */
func reverseList(head *ListNode) *ListNode {
	var prev *ListNode
	for head != nil {
		head.Next, prev, head = prev, head, head.Next
	}
	return prev
}`,
		"lru-cache": `type pair struct{ k, v int }

type LRUCache struct {
	c int
	l *list.List
	m map[int]*list.Element
}

func Constructor(capacity int) LRUCache {
	return LRUCache{capacity, list.New(), map[int]*list.Element{}}
}

func (this *LRUCache) Get(key int) int {
	if e, ok := this.m[key]; ok {
		this.l.MoveToFront(e)
		return e.Value.(pair).v
	}
	return -1
}

func (this *LRUCache) Put(key int, value int) {
	if e, ok := this.m[key]; ok {
		e.Value = pair{key, value}
		this.l.MoveToFront(e)
		return
	}
	this.m[key] = this.l.PushFront(pair{key, value})
	if this.l.Len() > this.c {
		b := this.l.Back()
		this.l.Remove(b)
		delete(this.m, b.Value.(pair).k)
	}
}`,
		"rotate-image": `func rotate(matrix [][]int) {
	n := len(matrix)
	for i := 0; i < n; i++ {
		for j := i + 1; j < n; j++ {
			matrix[i][j], matrix[j][i] = matrix[j][i], matrix[i][j]
		}
	}
	for _, r := range matrix {
		slices.Reverse(r)
	}
}`,
		"invert-binary-tree": `func invertTree(root *TreeNode) *TreeNode {
	if root != nil {
		root.Left, root.Right = invertTree(root.Right), invertTree(root.Left)
	}
	return root
}`,
		"median-of-two-sorted-arrays": `func findMedianSortedArrays(a []int, b []int) float64 {
	m := append(append([]int{}, a...), b...)
	sort.Ints(m)
	n := len(m)
	if n%2 == 1 {
		return float64(m[n/2])
	}
	return float64(m[n/2-1]+m[n/2]) / 2
}`,
		"number-of-islands": `func numIslands(grid [][]byte) int {
	var sink func(i, j int) int
	sink = func(i, j int) int {
		if i < 0 || j < 0 || i >= len(grid) || j >= len(grid[0]) || grid[i][j] != '1' {
			return 0
		}
		grid[i][j] = '0'
		sink(i+1, j); sink(i-1, j); sink(i, j+1); sink(i, j-1)
		return 1
	}
	c := 0
	for i := range grid {
		for j := range grid[i] {
			c += sink(i, j)
		}
	}
	return c
}`,
		"linked-list-cycle": `func hasCycle(head *ListNode) bool {
	s, f := head, head
	for f != nil && f.Next != nil {
		s, f = s.Next, f.Next.Next
		if s == f {
			return true
		}
	}
	return false
}`,
		"merge-k-sorted-lists": `func mergeKLists(lists []*ListNode) *ListNode {
	var v []int
	for _, l := range lists {
		for ; l != nil; l = l.Next {
			v = append(v, l.Val)
		}
	}
	sort.Ints(v)
	d := &ListNode{}
	t := d
	for _, x := range v {
		t.Next = &ListNode{Val: x}
		t = t.Next
	}
	return d.Next
}`,
		"implement-trie-prefix-tree": `type Trie struct {
	kids [26]*Trie
	end  bool
}

func Constructor() Trie { return Trie{} }

func (this *Trie) Insert(word string) {
	n := this
	for _, c := range word {
		if n.kids[c-'a'] == nil {
			n.kids[c-'a'] = &Trie{}
		}
		n = n.kids[c-'a']
	}
	n.end = true
}

func (this *Trie) walk(s string) *Trie {
	n := this
	for _, c := range s {
		if n = n.kids[c-'a']; n == nil {
			return nil
		}
	}
	return n
}

func (this *Trie) Search(word string) bool { n := this.walk(word); return n != nil && n.end }

func (this *Trie) StartsWith(prefix string) bool { return this.walk(prefix) != nil }`,
		"group-anagrams": `func groupAnagrams(strs []string) [][]string {
	g := map[string]int{}
	var out [][]string
	for _, s := range strs {
		b := []byte(s)
		sort.Slice(b, func(i, j int) bool { return b[i] < b[j] })
		k := string(b)
		if i, ok := g[k]; ok {
			out[i] = append(out[i], s)
		} else {
			g[k] = len(out)
			out = append(out, []string{s})
		}
	}
	for _, v := range out {
		sort.Strings(v)
	}
	return out
}`,
	},
	"cpp": {
		"two-sum": `#include <bits/stdc++.h>
class Solution {
public:
    vector<int> twoSum(vector<int>& nums, int target) {
        cout << "looking " << target << endl;
        unordered_map<int, int> seen;
        for (int i = 0; i < (int)nums.size(); i++) {
            auto it = seen.find(target - nums[i]);
            if (it != seen.end()) return {it->second, i};
            seen[nums[i]] = i;
        }
        return {};
    }
};`,
		"reverse-linked-list": `/**
 * Definition for singly-linked list.
 * struct ListNode {
 *     int val;
 * };
 */
class Solution {
public:
    ListNode* reverseList(ListNode* head) {
        ListNode* prev = nullptr;
        while (head) { ListNode* n = head->next; head->next = prev; prev = head; head = n; }
        return prev;
    }
};`,
		"lru-cache": `class LRUCache {
    int c;
    list<pair<int, int>> l;
    unordered_map<int, list<pair<int, int>>::iterator> m;
public:
    LRUCache(int capacity) : c(capacity) {}
    int get(int key) {
        auto it = m.find(key);
        if (it == m.end()) return -1;
        l.splice(l.begin(), l, it->second);
        return it->second->second;
    }
    void put(int key, int value) {
        auto it = m.find(key);
        if (it != m.end()) { it->second->second = value; l.splice(l.begin(), l, it->second); return; }
        l.emplace_front(key, value);
        m[key] = l.begin();
        if ((int)l.size() > c) { m.erase(l.back().first); l.pop_back(); }
    }
};`,
		"rotate-image": `class Solution {
public:
    void rotate(vector<vector<int>>& matrix) {
        int n = matrix.size();
        for (int i = 0; i < n; i++) for (int j = i + 1; j < n; j++) swap(matrix[i][j], matrix[j][i]);
        for (auto& r : matrix) reverse(r.begin(), r.end());
    }
};`,
		"invert-binary-tree": `class Solution {
public:
    TreeNode* invertTree(TreeNode* root) {
        if (!root) return nullptr;
        TreeNode* l = invertTree(root->left);
        root->left = invertTree(root->right);
        root->right = l;
        return root;
    }
};`,
		"median-of-two-sorted-arrays": `class Solution {
public:
    double findMedianSortedArrays(vector<int>& a, vector<int>& b) {
        vector<int> m(a);
        m.insert(m.end(), b.begin(), b.end());
        sort(m.begin(), m.end());
        int n = m.size();
        return n % 2 ? m[n / 2] : (m[n / 2 - 1] + m[n / 2]) / 2.0;
    }
};`,
		"number-of-islands": `class Solution {
    int sink(vector<vector<char>>& g, int i, int j) {
        if (i < 0 || j < 0 || i >= (int)g.size() || j >= (int)g[0].size() || g[i][j] != '1') return 0;
        g[i][j] = '0';
        sink(g, i + 1, j); sink(g, i - 1, j); sink(g, i, j + 1); sink(g, i, j - 1);
        return 1;
    }
public:
    int numIslands(vector<vector<char>>& grid) {
        int c = 0;
        for (int i = 0; i < (int)grid.size(); i++) for (int j = 0; j < (int)grid[0].size(); j++) c += sink(grid, i, j);
        return c;
    }
};`,
		"linked-list-cycle": `class Solution {
public:
    bool hasCycle(ListNode *head) {
        ListNode *s = head, *f = head;
        while (f && f->next) { s = s->next; f = f->next->next; if (s == f) return true; }
        return false;
    }
};`,
		"merge-k-sorted-lists": `class Solution {
public:
    ListNode* mergeKLists(vector<ListNode*>& lists) {
        vector<int> v;
        for (auto l : lists) for (; l; l = l->next) v.push_back(l->val);
        sort(v.begin(), v.end());
        ListNode d, *t = &d;
        for (int x : v) { t->next = new ListNode(x); t = t->next; }
        return d.next;
    }
};`,
		"implement-trie-prefix-tree": `class Trie {
    struct Node { Node* kids[26] = {}; bool end = false; };
    Node* root = new Node();
    Node* walk(const string& s) {
        Node* n = root;
        for (char c : s) { n = n->kids[c - 'a']; if (!n) return nullptr; }
        return n;
    }
public:
    Trie() {}
    void insert(string word) {
        Node* n = root;
        for (char c : word) { if (!n->kids[c - 'a']) n->kids[c - 'a'] = new Node(); n = n->kids[c - 'a']; }
        n->end = true;
    }
    bool search(string word) { Node* n = walk(word); return n && n->end; }
    bool startsWith(string prefix) { return walk(prefix) != nullptr; }
};`,
		"group-anagrams": `class Solution {
public:
    vector<vector<string>> groupAnagrams(vector<string>& strs) {
        unordered_map<string, int> g;
        vector<vector<string>> out;
        for (auto& s : strs) {
            string k = s; sort(k.begin(), k.end());
            auto it = g.find(k);
            if (it == g.end()) { g[k] = out.size(); out.push_back({s}); } else out[it->second].push_back(s);
        }
        for (auto& v : out) sort(v.begin(), v.end());
        return out;
    }
};`,
	},
	"swift": {
		"two-sum": `class Solution {
    func twoSum(_ nums: [Int], _ target: Int) -> [Int] {
        print("looking", target)
        var seen = [Int: Int]()
        for (i, n) in nums.enumerated() {
            if let j = seen[target - n] { return [j, i] }
            seen[n] = i
        }
        return []
    }
}`,
		"reverse-linked-list": `/**
 * Definition for singly-linked list.
 * public class ListNode {
 */
class Solution {
    func reverseList(_ head: ListNode?) -> ListNode? {
        var prev: ListNode? = nil, head = head
        while let h = head { head = h.next; h.next = prev; prev = h }
        return prev
    }
}`,
		"lru-cache": `class LRUCache {
    var c: Int
    var m = [Int: Int]()
    var order = [Int]()
    init(_ capacity: Int) { c = capacity }
    func get(_ key: Int) -> Int {
        guard let v = m[key] else { return -1 }
        order.removeAll { $0 == key }; order.append(key)
        return v
    }
    func put(_ key: Int, _ value: Int) {
        if m[key] != nil { order.removeAll { $0 == key } }
        m[key] = value; order.append(key)
        if order.count > c { m[order.removeFirst()] = nil }
    }
}`,
		"rotate-image": `class Solution {
    func rotate(_ matrix: inout [[Int]]) {
        let n = matrix.count
        for i in 0..<n { for j in (i + 1)..<n { let t = matrix[i][j]; matrix[i][j] = matrix[j][i]; matrix[j][i] = t } }
        for i in 0..<n { matrix[i].reverse() }
    }
}`,
		"invert-binary-tree": `class Solution {
    func invertTree(_ root: TreeNode?) -> TreeNode? {
        guard let r = root else { return nil }
        let l = invertTree(r.left)
        r.left = invertTree(r.right)
        r.right = l
        return r
    }
}`,
		"median-of-two-sorted-arrays": `class Solution {
    func findMedianSortedArrays(_ a: [Int], _ b: [Int]) -> Double {
        let m = (a + b).sorted(), n = m.count
        return n % 2 == 1 ? Double(m[n / 2]) : Double(m[n / 2 - 1] + m[n / 2]) / 2
    }
}`,
		"number-of-islands": `class Solution {
    func numIslands(_ grid: [[Character]]) -> Int {
        var g = grid
        func sink(_ i: Int, _ j: Int) -> Int {
            if i < 0 || j < 0 || i >= g.count || j >= g[0].count || g[i][j] != "1" { return 0 }
            g[i][j] = "0"
            _ = sink(i + 1, j); _ = sink(i - 1, j); _ = sink(i, j + 1); _ = sink(i, j - 1)
            return 1
        }
        var c = 0
        for i in 0..<g.count { for j in 0..<g[0].count { c += sink(i, j) } }
        return c
    }
}`,
		"linked-list-cycle": `class Solution {
    func hasCycle(_ head: ListNode?) -> Bool {
        var s = head, f = head
        while f != nil && f?.next != nil {
            s = s?.next; f = f?.next?.next
            if s === f { return true }
        }
        return false
    }
}`,
		"merge-k-sorted-lists": `class Solution {
    func mergeKLists(_ lists: [ListNode?]) -> ListNode? {
        var v = [Int]()
        for l in lists { var n = l; while let x = n { v.append(x.val); n = x.next } }
        v.sort()
        let d = ListNode(); var t = d
        for x in v { t.next = ListNode(x); t = t.next! }
        return d.next
    }
}`,
		"implement-trie-prefix-tree": `class Trie {
    class Node { var kids = [Character: Node](); var end = false }
    let root = Node()
    init() {}
    func insert(_ word: String) {
        var n = root
        for c in word { if n.kids[c] == nil { n.kids[c] = Node() }; n = n.kids[c]! }
        n.end = true
    }
    private func walk(_ s: String) -> Node? {
        var n = root
        for c in s { guard let k = n.kids[c] else { return nil }; n = k }
        return n
    }
    func search(_ word: String) -> Bool { walk(word)?.end ?? false }
    func startsWith(_ prefix: String) -> Bool { walk(prefix) != nil }
}`,
		"group-anagrams": `class Solution {
    func groupAnagrams(_ strs: [String]) -> [[String]] {
        var g = [String: Int](), out = [[String]]()
        for s in strs {
            let k = String(s.sorted())
            if let i = g[k] { out[i].append(s) } else { g[k] = out.count; out.append([s]) }
        }
        return out.map { $0.sorted() }
    }
}`,
	},
}

// ready reports whether lang's toolchain is here (a generator's error
// says to install it).
func ready(t *testing.T, lang string) bool {
	t.Helper()
	s, _ := ParseSpec(problems["two-sum"].meta)
	c, _ := ParseCases(s, "[1]\n1")
	if _, err := languages[lang].gen(s, c, ""); err != nil {
		t.Skipf("%s isn't installed here: %v", lang, err)
		return false
	}
	return true
}

func run(t *testing.T, lang, slug, code string) *Result {
	t.Helper()
	p := problems[slug]
	s, err := ParseSpec(p.meta)
	if err != nil {
		t.Fatalf("%s: %v", slug, err)
	}
	cases, err := ParseCases(s, p.input)
	if err != nil {
		t.Fatalf("%s: %v", slug, err)
	}
	res, err := Run(context.Background(), lang, code, s, cases, t.TempDir())
	if err != nil {
		t.Fatalf("%s %s: %v", lang, slug, err)
	}
	return res
}

func TestSolutionsInEveryLanguage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds in six languages")
	}
	for lang, sols := range solutions {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			ready(t, lang)
			for slug, code := range sols {
				res := run(t, lang, slug, code)
				if res.Compile != "" {
					t.Errorf("%s: compile error:\n%s", slug, res.Compile)
					continue
				}
				if res.Failed != nil {
					t.Errorf("%s: case %d: %s: %s (line %d)", slug, res.Failed.Case, res.Failed.Status, res.Failed.Msg, res.Failed.Line)
					continue
				}
				want := problems[slug].want
				if len(res.Cases) != len(want) {
					t.Errorf("%s: %d results, want %d", slug, len(res.Cases), len(want))
					continue
				}
				for i, w := range want {
					if got := res.Cases[i].Output; got != w {
						t.Errorf("%s case %d: got %s, want %s", slug, i, got, w)
					}
				}
				if slug == "two-sum" {
					if got := res.Cases[0].Stdout; got != "looking 9" {
						t.Errorf("two-sum stdout: got %q, want %q", got, "looking 9")
					}
					if got := res.Cases[1].Stdout; got != "looking 6" {
						t.Errorf("two-sum case 1 stdout: got %q", got)
					}
				}
			}
		})
	}
}

// Each language's two-sum that crashes on the second case, doesn't build,
// and never stops.
var broken = map[string][3]string{
	"python3": {
		"class Solution:\n    def twoSum(self, nums, target):\n        print('before')\n        if target == 6:\n            return [nums[10]]\n        return [0, 1]\n",
		"class Solution:\n    def twoSum(self, nums, target):\n        return [\n",
		"class Solution:\n    def twoSum(self, nums, target):\n        while True:\n            pass\n",
	},
	"javascript": {
		"var twoSum = function(nums, target) {\n    console.log('before');\n    if (target === 6) return [nums[10].x];\n    return [0, 1];\n};",
		"var twoSum = function(nums, target) {\n    return [;\n};",
		"var twoSum = function(nums, target) {\n    while (true) {}\n};",
	},
	"typescript": {
		"function twoSum(nums: number[], target: number): number[] {\n    console.log('before');\n    if (target === 6) return [(nums[10] as any).x];\n    return [0, 1];\n};",
		"function twoSum(nums: number[], target: number): number[] {\n    return [;\n};",
		"function twoSum(nums: number[], target: number): number[] {\n    while (true) {}\n};",
	},
	"golang": {
		"func twoSum(nums []int, target int) []int {\n\tfmt.Println(\"before\")\n\tif target == 6 {\n\t\treturn []int{nums[10]}\n\t}\n\treturn []int{0, 1}\n}",
		"func twoSum(nums []int, target int) []int {\n\treturn []int{\n}",
		"func twoSum(nums []int, target int) []int {\n\tfor {\n\t}\n}",
	},
	"cpp": {
		"class Solution {\npublic:\n    vector<int> twoSum(vector<int>& nums, int target) {\n        cout << \"before\" << endl;\n        if (target == 6) { int x = INT_MAX; x += nums[0]; return {x}; }\n        return {0, 1};\n    }\n};",
		"class Solution {\npublic:\n    vector<int> twoSum(vector<int>& nums, int target) {\n        return {\n    }\n};",
		"class Solution {\npublic:\n    vector<int> twoSum(vector<int>& nums, int target) {\n        volatile unsigned x = 0;\n        while (true) x++;\n    }\n};",
	},
	"swift": {
		"class Solution {\n    func twoSum(_ nums: [Int], _ target: Int) -> [Int] {\n        print(\"before\")\n        if target == 6 { return [nums[10]] }\n        return [0, 1]\n    }\n}",
		"class Solution {\n    func twoSum(_ nums: [Int], _ target: Int) -> [Int] {\n        return [\n    }\n}",
		"class Solution {\n    func twoSum(_ nums: [Int], _ target: Int) -> [Int] {\n        var x = 0\n        while true { x &+= 1; if x == -1 { print(x) } }\n    }\n}",
	},
}

// crashLine is the line each crash is on (Swift doesn't say).
var crashLine = map[string]int{"python3": 5, "javascript": 3, "typescript": 3, "golang": 4, "cpp": 5, "swift": 0}

func TestFailuresInEveryLanguage(t *testing.T) {
	if testing.Short() {
		t.Skip("builds in six languages")
	}
	old := RunTimeout
	RunTimeout = 3 * time.Second
	defer func() { RunTimeout = old }()
	ext := map[string]string{"python3": "py", "javascript": "js", "typescript": "ts", "golang": "go", "cpp": "cpp", "swift": "swift"}
	for lang, b := range broken {
		t.Run(lang, func(t *testing.T) {
			t.Parallel()
			ready(t, lang)
			res := run(t, lang, "two-sum", b[0])
			switch {
			case res.Compile != "":
				t.Errorf("crash: compile error:\n%s", res.Compile)
			case res.Failed == nil:
				t.Errorf("crash: no failure; cases %v", res.Cases)
			default:
				f := res.Failed
				if f.Case != 1 || f.Status != "Runtime Error" || f.Msg == "" {
					t.Errorf("crash: got case %d %q %q", f.Case, f.Status, f.Msg)
				}
				if len(res.Cases) != 1 || res.Cases[0].Output != "[0,1]" {
					t.Errorf("crash: the first case should have finished: %+v", res.Cases)
				}
				if f.Stdout != "before" {
					t.Errorf("crash: the failing case's prints: %q", f.Stdout)
				}
				if want := crashLine[lang]; f.Line != want {
					t.Errorf("crash: line %d, want %d; msg %q", f.Line, want, f.Msg)
				}
			}

			res = run(t, lang, "two-sum", b[1])
			if res.Compile == "" {
				t.Errorf("compile: no compile error; %+v %+v", res.Cases, res.Failed)
			} else if !strings.Contains(res.Compile, "solution."+ext[lang]) {
				t.Errorf("compile: the message should name solution.%s:\n%s", ext[lang], res.Compile)
			} else if strings.Contains(res.Compile, os.TempDir()) {
				t.Errorf("compile: the message names the build folder:\n%s", res.Compile)
			}

			res = run(t, lang, "two-sum", b[2])
			if res.Failed == nil || res.Failed.Status != "Time Limit Exceeded" || res.Failed.Case != 0 {
				t.Errorf("loop: got %+v %q", res.Failed, res.Compile)
			}
		})
	}
}

func TestParse(t *testing.T) {
	s, err := ParseSpec(problems["linked-list-cycle"].meta)
	if err != nil || s.Pos != 1 || s.Design() {
		t.Fatalf("cycle: pos %d design %v err %v", s.Pos, s.Design(), err)
	}
	if _, err := ParseCases(s, "[1,2]\n0\n[1]"); err == nil {
		t.Error("a case missing a line should be refused")
	}
	d, err := ParseSpec(problems["lru-cache"].meta)
	if err != nil || !d.Design() || len(d.Methods) != 2 {
		t.Fatalf("lru: %+v %v", d, err)
	}
	if _, err := ParseCases(d, `["LRUCache","pop"]`+"\n"+`[[2],[]]`); err == nil || !strings.Contains(err.Error(), "no method pop") {
		t.Errorf("an unknown method: %v", err)
	}
	if _, err := ParseCases(d, `["LRUCache","get"]`+"\n"+`[[2],[1,2]]`); err == nil {
		t.Error("a call with the wrong number of arguments should be refused")
	}
	if _, err := ParseSpec(`{"name":"cloneGraph","params":[{"name":"node","type":"Node"}],"return":{"type":"Node"}}`); err == nil {
		t.Error("a graph Node isn't built yet; it should say so")
	}
	k, err := ParseSpec(`{"classname":"KthLargest","constructor":{"params":[{"type":"integer","name":"k"},{"type":"integer[]","name":"nums"},{"type":"integer","name":"numsSize","lang":"c","value":"size_2"}]},"methods":[{"name":"add","params":[{"type":"integer","name":"val"}],"return":{"type":"integer"}}],"systemdesign":true}`)
	if err != nil || len(k.Ctor) != 2 {
		t.Errorf("C's own parameters are left out: %+v %v", k, err)
	}
	g, _ := ParseSpec(`{"name":"cloneGraph","params":[{"name":"edges","type":"integer[][]"}],"return":{"type":"boolean"},"manual":true}`)
	if g.Check("clone-graph") == nil {
		t.Error("clone-graph's metaData isn't its signature; it should be refused")
	}
	if c, _ := ParseSpec(problems["linked-list-cycle"].meta); c.Check("linked-list-cycle") != nil {
		t.Error("linked-list-cycle runs")
	}
	if Supports("java") || !Supports("golang") || !Supports("python3") {
		t.Error("Supports")
	}
}
