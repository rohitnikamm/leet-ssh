# leet's tracer: runs a LeetCode Python solution on one test case and
# records, for each line it runs, the line, the call stack and the
# variables. Reads a JSON job on stdin, writes a JSON trace on stdout.
# It runs locally only; nothing here touches the network.
import sys, json, io, traceback

job = json.loads(sys.stdin.read())
MAX_STEPS = job.get("maxSteps", 2000)
MAX_BYTES = job.get("maxBytes", 65536)
FN = "<solution>"
real_out = sys.stdout

# What LeetCode's Python has in scope.
import collections, heapq, math, bisect, itertools, functools, string, re, random, operator
from typing import *
from collections import *
from heapq import *
from bisect import *
from functools import *
from itertools import *
from math import inf

class ListNode:
    def __init__(self, val=0, next=None):
        self.val = val
        self.next = next

class TreeNode:
    def __init__(self, val=0, left=None, right=None):
        self.val = val
        self.left = left
        self.right = right

class Node:
    def __init__(self, val=0, children=None, neighbors=None, next=None, random=None, left=None, right=None):
        self.val = val
        self.children = children if children is not None else []
        self.neighbors = neighbors if neighbors is not None else []
        self.next = next
        self.random = random
        self.left = left
        self.right = right

def build_tree(vals):
    if not vals or vals[0] is None:
        return None
    root = TreeNode(vals[0]); q = collections.deque([root]); i = 1
    while q and i < len(vals):
        n = q.popleft()
        if i < len(vals) and vals[i] is not None:
            n.left = TreeNode(vals[i]); q.append(n.left)
        i += 1
        if i < len(vals) and vals[i] is not None:
            n.right = TreeNode(vals[i]); q.append(n.right)
        i += 1
    return root

def build_list(vals, pos=-1):
    head = cur = None; nodes = []
    for v in vals:
        n = ListNode(v); nodes.append(n)
        if cur: cur.next = n
        else: head = n
        cur = n
    if 0 <= pos < len(nodes):
        nodes[-1].next = nodes[pos]
    return head

def build(param, raw, pos):
    t = param["type"].replace(" ", "").lower()
    v = json.loads(raw)
    if t == "treenode":
        return build_tree(v)
    if t == "listnode":
        return build_list(v, pos)
    if t in ("listnode[]", "list<listnode>"):
        return [build_list(x) for x in v]
    return v

# ---- encoding values -----------------------------------------------------------

NODE_IDS = {}  # id(node) -> a number that stays the same across steps
KEEP = []      # the nodes, kept alive so their ids aren't reused

class Enc:
    def __init__(self):
        self.heap = {}
    def nid(self, o):
        k = id(o)
        if k not in NODE_IDS:
            NODE_IDS[k] = len(NODE_IDS) + 1
            KEEP.append(o)
        return NODE_IDS[k]
    def node(self, o):
        i = self.nid(o)
        if i in self.heap or len(self.heap) >= 300:
            return ["node", i]
        if isinstance(o, TreeNode):
            self.heap[i] = {"t": "tree"}
            self.heap[i].update(val=self.val(o.val, 2), left=self.ref(o.left), right=self.ref(o.right))
        else:
            self.heap[i] = {"t": "list"}
            self.heap[i].update(val=self.val(o.val, 2), next=self.ref(getattr(o, "next", None)))
        return ["node", i]
    def ref(self, o):
        if o is None:
            return None
        return self.node(o)[1]
    def val(self, v, depth=0):
        if v is None:
            return ["none"]
        if isinstance(v, bool):
            return ["bool", v]
        if isinstance(v, int):
            return ["int", str(v)]
        if isinstance(v, float):
            return ["float", repr(v)]
        if isinstance(v, str):
            return ["str", v[:500]]
        if isinstance(v, (ListNode, TreeNode)):
            return self.node(v)
        if depth > 3:
            return ["more", type(v).__name__]
        if isinstance(v, (list, tuple, collections.deque)):
            kind = "tuple" if isinstance(v, tuple) else "list"
            return [kind, [self.val(x, depth + 1) for x in list(v)[:200]], len(v)]
        if isinstance(v, (set, frozenset)):
            items = list(v)
            try:
                items.sort()
            except Exception:
                pass
            return ["set", [self.val(x, depth + 1) for x in items[:100]], len(v)]
        if isinstance(v, dict):
            return ["dict", [[self.val(k, depth + 1), self.val(x, depth + 1)] for k, x in list(v.items())[:100]], len(v)]
        if callable(v):
            return None
        return ["obj", type(v).__name__ + ": " + repr(v)[:60]]

# ---- tracing ---------------------------------------------------------------------

steps = []
stopped = False

class Stop(BaseException):
    pass

def frames(frame):
    out = []
    while frame is not None and frame.f_code.co_filename == FN and frame.f_code.co_name != "<module>":
        out.append(frame)
        frame = frame.f_back
    return out[::-1]

def short(enc, v):
    e = enc.val(v)
    if e is None:
        return "…"
    k = e[0]
    if k in ("int", "float"):
        return e[1]
    if k == "str":
        return json.dumps(e[1])[:20]
    if k == "bool":
        return "True" if e[1] else "False"
    if k == "none":
        return "None"
    if k == "node":
        h = enc.heap.get(e[1], {})
        val = h.get("val") or ["none"]
        return str(val[1]) if len(val) > 1 else "None"
    return "[…]" if k in ("list", "tuple") else "…"

def record(frame, event, arg):
    global stopped
    if len(steps) >= MAX_STEPS:
        stopped = True
        raise Stop()
    enc = Enc()
    fs = frames(frame)
    stack = []
    for f in fs:
        code = f.f_code
        names = code.co_varnames[:code.co_argcount]
        args = [n + "=" + short(enc, f.f_locals.get(n)) for n in names if n != "self" and n in f.f_locals]
        stack.append({"fn": code.co_name, "line": f.f_lineno, "args": ", ".join(args)[:60]})
    loc = []
    for k, v in list(frame.f_locals.items()):
        if k == "self" or k.startswith("__"):
            continue
        e = enc.val(v)
        if e is not None:
            loc.append([k, e])
    # Nodes reachable from the outer frames too, so a tree shows whole.
    for f in fs[:-1]:
        for k, v in list(f.f_locals.items()):
            if isinstance(v, (ListNode, TreeNode)):
                enc.node(v)
    st = {"line": frame.f_lineno, "event": event, "stack": stack, "locals": loc, "heap": {str(k): v for k, v in enc.heap.items()}}
    if event == "return":
        r = enc.val(arg)
        st["ret"] = r if r is not None else ["none"]
        st["heap"] = {str(k): v for k, v in enc.heap.items()}
    if len(json.dumps(st)) > MAX_BYTES:
        st = {"line": frame.f_lineno, "event": event, "stack": stack, "locals": [], "heap": {}, "big": True}
    steps.append(st)

def tracer(frame, event, arg):
    if frame.f_code.co_filename != FN:
        return None
    if event in ("line", "return"):
        record(frame, event, arg)
    return tracer

# lc is a value the way LeetCode prints it: a ListNode as its list, a
# TreeNode in level order (trailing nulls dropped), tuples and sets as lists.
def lc(x, depth=0):
    if depth > 50:
        return "…"
    if isinstance(x, ListNode):
        out, seen = [], set()
        while x is not None and id(x) not in seen and len(out) < 100000:
            seen.add(id(x)); out.append(lc(x.val, depth + 1)); x = x.next
        return out
    if isinstance(x, TreeNode):
        out, q, i = [], [x], 0
        while i < len(q) and len(q) < 200000:
            n = q[i]; i += 1
            if n is None:
                out.append(None); continue
            out.append(lc(n.val, depth + 1)); q.append(n.left); q.append(n.right)
        while out and out[-1] is None:
            out.pop()
        return out
    if isinstance(x, (list, tuple, set, frozenset, collections.deque)):
        return [lc(v, depth + 1) for v in x]
    if isinstance(x, dict):
        return {str(k): lc(v, depth + 1) for k, v in x.items()}
    if isinstance(x, float) and (x != x or x in (float("inf"), float("-inf"))):
        return str(x)
    if x is None or isinstance(x, (bool, int, float, str)):
        return x
    return repr(x)

def lcjson(x):
    try:
        return json.dumps(lc(x), separators=(",", ":"), ensure_ascii=False)
    except Exception:
        return json.dumps(repr(x))

out = {"steps": steps, "stopped": False, "error": None, "errorLine": 0, "result": None, "stdout": "", "json": "", "arg0": ""}
buf = io.StringIO()
try:
    g = {"__name__": "__leet__"}
    g.update({k: v for k, v in globals().items() if not k.startswith("_") and k not in ("job", "steps", "out", "buf", "g", "NODE_IDS", "KEEP")})
    sys.stdout = buf
    exec(compile(job["code"], FN, "exec"), g)
    sol = g["Solution"]()
    meth = getattr(sol, job["method"]) if job.get("method") else None
    if meth is None:
        names = [n for n in dir(sol) if not n.startswith("_") and callable(getattr(sol, n))]
        meth = getattr(sol, names[0])
    params = job["params"]
    raws = job["args"]
    args = []
    pos = -1
    for p, r in zip(params, raws):
        if p["name"] == "pos" and any(q["type"].lower() == "listnode" for q in params):
            pos = json.loads(r)
    for p, r in zip(params, raws):
        if p["name"] == "pos" and pos >= -1 and any(q["type"].lower() == "listnode" for q in params):
            continue
        args.append(build(p, r, pos))
    argc = meth.__func__.__code__.co_argcount - 1
    args = args[:argc]
    if not job.get("noTrace"):
        sys.settrace(tracer)
    try:
        res = meth(*args)
    finally:
        sys.settrace(None)
    out["result"] = Enc().val(res)
    out["json"] = lcjson(res)
    if args:
        out["arg0"] = lcjson(args[0])
except Stop:
    sys.settrace(None)
    out["stopped"] = True
except BaseException as e:
    sys.settrace(None)
    tb = traceback.extract_tb(e.__traceback__)
    line = 0
    for fr in tb:
        if fr.filename == FN:
            line = fr.lineno
    out["error"] = "".join(traceback.format_exception_only(type(e), e)).strip()[:500]
    out["errorLine"] = line
finally:
    sys.stdout = real_out
out["stdout"] = buf.getvalue()[:4000]
real_out.write(json.dumps(out))
