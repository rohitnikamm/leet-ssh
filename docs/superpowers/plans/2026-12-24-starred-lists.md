# Starred lists Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Star problems into the user's LeetCode lists from leet, see them in a Starred tab and on Home, offline included.

**Architecture:** `leetcode` gets the five list requests; `app` keeps stars.json (lists read from LeetCode + pending changes) and sends pending changes from the queue watcher; the TUI adds a Starred tab built on `curatedView`, a ★ on rows via `Problem.Starred`, a save card like the d card, and a fourth Home card.

**Tech Stack:** Go, bubbletea, lipgloss, bubbles (list, textinput).

**Spec:** docs/superpowers/specs/2026-12-24-starred-lists-design.md

## Global Constraints
- Tab order: Home, Review, NeetCode 150, Blind 75, Starred, Companies, All, Settings (keys 1-8).
- `+` opens the save card; `*` stays the snow toggle.
- Never log or print cookies; stars.json holds no secrets, mode 0600.
- Every screen works from 60×20 up; mouse stays off by default.
- Copy: card title "Save to a list", subtitle "Your lists on LeetCode", row "+ New list…", hints "enter add / remove · n new list · esc done"; signed out flash "Sign in to save problems to your LeetCode lists"; empty list "Nothing here yet · + on any problem saves it here".

## Review Focus
- A star then unstar while offline: no change is sent at all (pending cancels).
- LeetCode says "already in the list" / "not in the list" while replaying: the change counts as done, not an error loop.
- The user has zero lists, or Starred is opened before the lists load: no panic, a clear message.
- A list deleted on leetcode.com while a change for it is pending: the change is dropped after one try, the queue keeps moving.
- Terminal 60×20 with 4 Home cards: Home still draws and every card/row still clicks to its tab.

---

### Task 1: LeetCode list requests
**Files:** Create `internal/leetcode/favorites.go`, `internal/leetcode/favorites_test.go`; Modify `internal/leetcode/queries.go` (paging shared by CompanyProblems).

**Interfaces — Produces:**
- `type List struct { Slug, Name string; Public bool; Count int }`
- `(c *Client) MyLists(ctx) ([]List, error)`
- `(c *Client) ListProblems(ctx, slug string) ([]Problem, error)` (same paging as CompanyProblems via `favoriteProblems(ctx, slug)`)
- `(c *Client) AddToList(ctx, list, slug string) error`, `RemoveFromList(ctx, list, slug string) error`
- `(c *Client) NewList(ctx, name string) (List, error)` (favoriteType NORMAL)
- `IsAlreadyDone(err) bool`: an "already"/"not in" message from a mutation.

- [ ] Tests against an httptest server (pattern in leetcode_test.go): MyLists parses `{"myCreatedFavoriteList":{"favorites":[{"slug":"oiooe5ev","name":"Favorite","isPublicFavorite":false,"questionNumber":2}]}}`; AddToList sends variables favoriteSlug/questionSlug; `{ok:false,error:"..."}` becomes an error with that message; NewList returns the slug.
- [ ] Implement; `go test ./internal/leetcode`. Commit.

### Task 2: stars.json and sending changes
**Files:** Create `internal/app/stars.go`, `internal/app/stars_test.go`; Modify `internal/app/service.go` (Backend), `internal/app/queue.go` (generic lock, watcher sends stars), `internal/app/offline.go` + `internal/config/config.go` ("starred" offline set, default on).

**Interfaces — Produces:**
- `type StarList struct { Slug, Name string; Slugs []string }`
- Backend: `StarLists() []StarList`, `RefreshStars(ctx) ([]StarList, error)`, `SetStar(list, slug string, on bool) error`, `NewStarList(ctx, name string) (StarList, error)`, `PendingStars() int`.
- `(s *Service) ReplayStars(ctx) (int, error)` called from `tryQueue`.

- [ ] Tests (fake LeetCode server as in queue tests): SetStar then StarLists shows it at once; SetStar on then off leaves no pending; ReplayStars sends in order and empties pending; offline error keeps it; "already" counts as done; other error drops it; RefreshStars sends pending before reading; offlineSlugs includes starred slugs.
- [ ] Implement; `go test ./internal/app ./internal/config`. Commit.

### Task 3: Starred tab and ★ marks
**Files:** Create `internal/tui/starred.go`, `internal/tui/starred_test.go`; Modify `model.go` (tabStarred, load msg, R, selectedProblem, resize, view), `list.go` (★, `hideStar` delegate flag), `leetcode/queries.go` (`Starred bool json:"-"`), `keys.go` (help/footers), `curated.go` (allow zero-slug groups), test fake in `tui_test.go`, tests that press 5/6/7.

**Interfaces — Produces:** `starredView` with `view() string`, `handleKey(tea.KeyMsg) tea.Cmd`, `hits`; `(m *Model) applyStars(ls []app.StarList)`; `(m *Model) loadStars(force bool) tea.Cmd` → `starsMsg{lists []app.StarList, err error}`; `m.starsOf(slug) []string` (list names).

- [ ] Tests: tab 5 is Starred and draws lists + rows; zero lists signed out shows the sign-in line; empty list shows the empty copy; rows in NeetCode show ★ for a starred slug and Starred's rows don't; 60×20 draws without panic.
- [ ] Implement; `go test ./internal/tui`. Commit.

### Task 4: Save card, problem title, Home card
**Files:** Create `internal/tui/saver.go`, `internal/tui/saver_test.go`; Modify `model.go` (`m.saver`, key `+`, overlay), `problem.go` (title line ★ names, click target), `mouse.go` (cardHits/covered), `dial.go` + `home.go` (n cards, Lists rows, cardTab gets tabStarred), `art.go` comment (dial slot 3).

**Interfaces — Produces:** `(m *Model) openSaver(slug string)`; `saver.key(m, msg) tea.Cmd`; `saver.view(m) string`; `saver.hits`.

- [ ] Tests: `+` on a row opens the card with Favorite first and its ticks; enter calls SetStar(list, slug, on) and the row's ★ appears; `n`, typing a name, enter calls NewStarList then SetStar; esc closes; signed out `+` flashes the sign-in copy; clicks on a row/hint do the same as keys; Home at 7 sizes with a starred problem: 4 cards drawn, card/row clicks open tabStarred; problem title shows "★ Favorite".
- [ ] Implement; `go test ./internal/tui`. Commit.

### Task 5: Whole check and release
- [ ] `gofmt -l .`, `go vet ./...`, `go test -count=1 ./...` all clean.
- [ ] Ghostty: offline test home with a fake stars.json — Home, Starred, `+` card, resize to 80×24 and 60×20; screenshots.
- [ ] With Rohit's OK only: one live add+remove on his Favorite list.
- [ ] Release v0.4.27 by the release flow.
