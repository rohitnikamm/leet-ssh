package leetcode

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeLists answers the list requests like LeetCode does.
type fakeLists struct {
	mu    sync.Mutex
	calls []string         // the request's operation, e.g. "addQuestionToFavoriteV2"
	vars  []map[string]any // its variables
	reply map[string]string
}

func (f *fakeLists) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req gqlRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		f.mu.Lock()
		defer f.mu.Unlock()
		for op, body := range f.reply {
			if strings.Contains(req.Query, op) {
				f.calls = append(f.calls, op)
				f.vars = append(f.vars, req.Variables)
				w.Write([]byte(body))
				return
			}
		}
		http.Error(w, "unknown "+req.Query, 400)
	})
}

func TestMyLists(t *testing.T) {
	f := &fakeLists{reply: map[string]string{"myCreatedFavoriteList": `{"data":{"myCreatedFavoriteList":{"favorites":[
		{"slug":"oiooe5ev","name":"Favorite","isPublicFavorite":false,"questionNumber":2},
		{"slug":"abc123","name":"Before the onsite","isPublicFavorite":true,"questionNumber":8}],"hasMore":false,"totalLength":2}}}`}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	ls, _, err := testClient(srv.URL).MyLists(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []List{{Slug: "oiooe5ev", Name: "Favorite", Count: 2}, {Slug: "abc123", Name: "Before the onsite", Public: true, Count: 8}}
	if len(ls) != 2 || ls[0] != want[0] || ls[1] != want[1] {
		t.Errorf("lists = %+v", ls)
	}
}

func TestListProblems(t *testing.T) {
	f := &fakeLists{reply: map[string]string{"favoriteQuestionList": `{"data":{"favoriteQuestionList":{"questions":[
		{"difficulty":"MEDIUM","paidOnly":false,"questionFrontendId":"15","status":"SOLVED","title":"3Sum","titleSlug":"3sum","topicTags":[{"name":"Array","slug":"array"}],"acRate":0.52}],
		"totalLength":1,"hasMore":false}}}`}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	ps, err := testClient(srv.URL).ListProblems(context.Background(), "oiooe5ev")
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 1 || ps[0].Slug != "3sum" || ps[0].Difficulty != "Medium" || ps[0].Status != "ac" {
		t.Errorf("problems = %+v", ps)
	}
	if f.vars[0]["favoriteSlug"] != "oiooe5ev" {
		t.Errorf("vars = %v", f.vars[0])
	}
}

func TestAddAndRemove(t *testing.T) {
	f := &fakeLists{reply: map[string]string{
		"addQuestionToFavoriteV2":      `{"data":{"addQuestionToFavoriteV2":{"ok":true,"error":null}}}`,
		"removeQuestionFromFavoriteV2": `{"data":{"removeQuestionFromFavoriteV2":{"ok":true,"error":null}}}`,
	}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := testClient(srv.URL)
	if err := c.AddToList(context.Background(), "oiooe5ev", "two-sum"); err != nil {
		t.Fatal(err)
	}
	if err := c.RemoveFromList(context.Background(), "oiooe5ev", "two-sum"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, ",") != "addQuestionToFavoriteV2,removeQuestionFromFavoriteV2" {
		t.Errorf("calls = %v", f.calls)
	}
	for _, v := range f.vars {
		if v["favoriteSlug"] != "oiooe5ev" || v["questionSlug"] != "two-sum" {
			t.Errorf("vars = %v", v)
		}
	}
}

func TestListMutationRefused(t *testing.T) {
	f := &fakeLists{reply: map[string]string{
		"addQuestionToFavoriteV2":      `{"data":{"addQuestionToFavoriteV2":{"ok":false,"error":"Question already in the list"}}}`,
		"removeQuestionFromFavoriteV2": `{"data":{"removeQuestionFromFavoriteV2":{"ok":false,"error":"Favorite does not exist"}}}`,
	}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := testClient(srv.URL)
	err := c.AddToList(context.Background(), "x", "two-sum")
	if err == nil || !strings.Contains(err.Error(), "already in the list") || !IsAlreadyDone(err) {
		t.Errorf("add err = %v", err)
	}
	err = c.RemoveFromList(context.Background(), "x", "two-sum")
	if err == nil || IsAlreadyDone(err) {
		t.Errorf("remove err = %v", err)
	}
	if IsAlreadyDone(errors.New("Question already in the list")) {
		t.Error("a plain error is not LeetCode's refusal")
	}
}

func TestNewList(t *testing.T) {
	f := &fakeLists{reply: map[string]string{
		"createEmptyFavorite": `{"data":{"createEmptyFavorite":{"ok":true,"error":null,"favoriteSlug":"q9x8"}}}`,
	}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	l, err := testClient(srv.URL).NewList(context.Background(), "Graphs to redo")
	if err != nil {
		t.Fatal(err)
	}
	if l != (List{Slug: "q9x8", Name: "Graphs to redo"}) {
		t.Errorf("list = %+v", l)
	}
	if f.vars[0]["name"] != "Graphs to redo" {
		t.Errorf("vars = %v", f.vars[0])
	}
}

func TestListsSignedOut(t *testing.T) {
	c := New("", "")
	if _, _, err := c.MyLists(context.Background()); err != ErrSignedOut {
		t.Errorf("MyLists: %v", err)
	}
	if err := c.AddToList(context.Background(), "a", "b"); err != ErrSignedOut {
		t.Errorf("AddToList: %v", err)
	}
	if _, err := c.NewList(context.Background(), "a"); err != ErrSignedOut {
		t.Errorf("NewList: %v", err)
	}
}

// A reply with errors and no answer for the change is LeetCode failing,
// not refusing: the change is tried again later, not dropped.
func TestListChangeNoAnswer(t *testing.T) {
	f := &fakeLists{reply: map[string]string{
		"addQuestionToFavoriteV2": `{"data":{"addQuestionToFavoriteV2":null},"errors":[{"message":"internal error"}]}`,
		"createEmptyFavorite":     `{"data":{"createEmptyFavorite":{"ok":true,"error":null,"favoriteSlug":""}}}`,
	}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := testClient(srv.URL)
	err := c.AddToList(context.Background(), "x", "two-sum")
	var le *ListError
	if err == nil || errors.As(err, &le) {
		t.Errorf("add err = %v, want a plain error", err)
	}
	if _, err := c.NewList(context.Background(), "Graphs"); err == nil {
		t.Error("a new list with no slug is not a list")
	}
}

// LeetCode's real answer to a change already made: no answer, and an
// error saying so (seen live on 2026-12-25). It counts as done. With some
// other error, the list is read: the problem already where it should be
// is done too.
func TestListChangeAlreadySo(t *testing.T) {
	f := &fakeLists{reply: map[string]string{
		"removeQuestionFromFavoriteV2": `{"data":{"removeQuestionFromFavoriteV2":null},"errors":[{"message":"🐸☕question not in list"}]}`,
		"addQuestionToFavoriteV2":      `{"data":{"addQuestionToFavoriteV2":null},"errors":[{"message":"something new"}]}`,
		"favoriteQuestionList":         `{"data":{"favoriteQuestionList":{"questions":[{"difficulty":"EASY","questionFrontendId":"1","title":"Two Sum","titleSlug":"two-sum","topicTags":[],"acRate":50}],"totalLength":1,"hasMore":false}}}`,
	}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	c := testClient(srv.URL)
	if err := c.RemoveFromList(context.Background(), "fav", "lru-cache"); !IsAlreadyDone(err) || strings.Contains(err.Error(), "🐸") {
		t.Errorf("remove: %v", err)
	}
	if err := c.AddToList(context.Background(), "fav", "two-sum"); !IsAlreadyDone(err) {
		t.Errorf("add, already in the list read back: %v", err)
	}
	if IsAlreadyDone(&ListError{Msg: "list not exists"}) { // LeetCode's answer for a deleted list
		t.Error("a missing list is not a change already made")
	}
	err := c.AddToList(context.Background(), "fav", "3sum")
	var le *ListError
	if err == nil || IsAlreadyDone(err) || errors.As(err, &le) || !strings.Contains(err.Error(), "something new") {
		t.Errorf("add, not in the list read back: %v", err)
	}
}

// LeetCode sends one page of lists and has no way to ask for the next;
// MyLists says how many it left out.
func TestMyListsMore(t *testing.T) {
	f := &fakeLists{reply: map[string]string{"myCreatedFavoriteList": `{"data":{"myCreatedFavoriteList":{"favorites":[
		{"slug":"oiooe5ev","name":"Favorite","isPublicFavorite":false,"questionNumber":2}],"hasMore":true,"totalLength":121}}}`}}
	srv := httptest.NewServer(f.handler())
	defer srv.Close()
	ls, more, err := testClient(srv.URL).MyLists(context.Background())
	if err != nil || len(ls) != 1 || more != 120 {
		t.Errorf("lists %v, more %d, err %v; want 1 list and 120 more", ls, more, err)
	}
}
