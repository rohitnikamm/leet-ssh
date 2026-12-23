package shapes

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// ParseError says where a value stops making sense: Col is the column in
// the text (0-based) to underline, Msg the reason in plain words.
type ParseError struct {
	Col, Len int
	Msg      string
}

func (e *ParseError) Error() string { return e.Msg }

// tokens splits a flat list literal "[1,null,2]" into its items. With
// partial (the text is still being typed) a missing "]" and a last item
// that is only begun are left out quietly; a real mistake is an error.
// cols are where each token starts.
func tokens(s string, partial bool) (toks []string, cols []int, closed bool, err *ParseError) {
	t := strings.TrimRight(s, " \t\r")
	lead := len(s) - len(strings.TrimLeft(s, " \t"))
	t = strings.TrimLeft(t, " \t")
	if t == "" {
		if partial {
			return nil, nil, false, nil
		}
		return nil, nil, false, &ParseError{lead, 1, "empty: write a list like [1,2,3]"}
	}
	if t[0] != '[' {
		return nil, nil, false, &ParseError{lead, 1, "a list starts with ["}
	}
	body := t[1:]
	closed = strings.HasSuffix(body, "]")
	if closed {
		body = body[:len(body)-1]
	} else if !partial {
		return nil, nil, false, &ParseError{lead + len(t), 1, "the list needs a closing ]"}
	}
	if i := strings.IndexAny(body, "[]"); i >= 0 {
		what := "the list ends at this ] but more follows"
		if body[i] == '[' {
			what = "a list inside the list: this one holds numbers or null"
		}
		return nil, nil, closed, &ParseError{lead + 1 + i, 1, what}
	}
	if strings.TrimSpace(body) == "" {
		return nil, nil, closed, nil
	}
	col := lead + 1
	parts := strings.Split(body, ",")
	for i, p := range parts {
		tok := strings.TrimSpace(p)
		at := col + len(p) - len(strings.TrimLeft(p, " "))
		last := i == len(parts)-1
		switch {
		case tok == "":
			if last && !closed && partial {
				break // "[1,2," while typing
			}
			return nil, nil, closed, &ParseError{at, 1, fmt.Sprintf("empty value at position %d", i+1)}
		case tok == "null" || isInt(tok):
			toks, cols = append(toks, tok), append(cols, at)
		case last && !closed && partial && (strings.HasPrefix("null", tok) || tok == "-"):
			// still typing it
		default:
			return nil, nil, closed, &ParseError{at, len(tok), fmt.Sprintf("%q is not a number or null (position %d)", tok, i+1)}
		}
		col += len(p) + 1
	}
	return toks, cols, closed, nil
}

func isInt(s string) bool {
	_, err := strconv.ParseInt(s, 10, 64)
	return err == nil
}

// TreeNode is a binary tree node.
type TreeNode struct {
	Val         string
	Left, Right *TreeNode
	Cur         bool // drawn as the node a variable points at
}

// ParseTree reads LeetCode's level-order tree: "[1,2,3,null,4]". With
// partial it draws what is complete so far.
func ParseTree(s string, partial bool) (*TreeNode, error) {
	toks, _, _, err := tokens(s, partial)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 || toks[0] == "null" {
		return nil, nil
	}
	root := &TreeNode{Val: toks[0]}
	q := []*TreeNode{root}
	i := 1
	for len(q) > 0 && i < len(toks) {
		n := q[0]
		q = q[1:]
		for side := 0; side < 2 && i < len(toks); side++ {
			if toks[i] != "null" {
				c := &TreeNode{Val: toks[i]}
				if side == 0 {
					n.Left = c
				} else {
					n.Right = c
				}
				q = append(q, c)
			}
			i++
		}
	}
	return root, nil
}

// NaryNode is a node of an N-ary tree.
type NaryNode struct {
	Val      string
	Children []*NaryNode
}

// ParseNary reads LeetCode's N-ary level order: each node's children
// follow a null, "[1,null,3,2,4,null,5,6]".
func ParseNary(s string, partial bool) (*NaryNode, error) {
	toks, _, _, err := tokens(s, partial)
	if err != nil {
		return nil, err
	}
	if len(toks) == 0 || toks[0] == "null" {
		return nil, nil
	}
	root := &NaryNode{Val: toks[0]}
	q := []*NaryNode{root}
	i := 1
	if i < len(toks) && toks[i] == "null" {
		i++
	}
	for len(q) > 0 && i < len(toks) {
		n := q[0]
		q = q[1:]
		for i < len(toks) && toks[i] != "null" {
			c := &NaryNode{Val: toks[i]}
			n.Children = append(n.Children, c)
			q = append(q, c)
			i++
		}
		i++ // the null that ends n's children
	}
	return root, nil
}

// ParseList reads a flat list of numbers: "[1,2,3]".
func ParseList(s string, partial bool) ([]string, error) {
	toks, _, _, err := tokens(s, partial)
	if err != nil {
		return nil, err
	}
	return toks, nil
}

// ParseJSON reads any other value (nested lists, strings): LeetCode's
// inputs are JSON.
func ParseJSON(s string) (any, error) {
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var v any
	if err := d.Decode(&v); err != nil {
		col := 0
		if se, ok := err.(*json.SyntaxError); ok {
			col = int(se.Offset) - 1
		}
		return nil, &ParseError{max(col, 0), 1, "not a value LeetCode reads: " + strings.TrimPrefix(err.Error(), "json: ")}
	}
	if d.More() {
		return nil, &ParseError{int(d.InputOffset()), 1, "something follows the value"}
	}
	return v, nil
}

// str is a JSON value as LeetCode prints it.
func str(v any) string {
	switch t := v.(type) {
	case nil:
		return "null"
	case string:
		return t
	case json.Number:
		return t.String()
	case bool:
		return strconv.FormatBool(t)
	}
	b, _ := json.Marshal(v)
	return string(b)
}
