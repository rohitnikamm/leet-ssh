# Starred lists (synced with LeetCode)

## Why
Rohit wants to save problems to come back to, inside leet, and have them be
the same lists he sees on leetcode.com. leet should feel like LeetCode's own
lists, not a second, leet-only bookmark system.

## Goals
- `+` (or a click on ☆ / ★) on any problem, in a list or on its page,
  opens a small "Save to a list" card with his LeetCode lists, Favorite
  first. Enter adds or removes; `n` makes a new list; esc closes.
- A ★ shows on a starred problem's row in every list (not in Starred
  itself, where every row is starred), and the problem page's title line
  says which lists hold it: "★ Favorite · Before the onsite".
- A Starred tab (5, between Blind 75 and Companies; Companies, All and
  Settings become 6, 7, 8) in the NeetCode tab's layout: lists on the left
  with progress, the picked list's problems on the right.
- Home gets a fourth card, "★ Starred", with the same dial and counts, when
  any list has a problem. Clicking it opens Starred.
- Offline: a star or unstar applies at once, waits in the background like a
  queued submit and is sent when LeetCode answers. Settings › Save offline
  also saves the starred problems.
- Works by keyboard and by mouse (when mouse is on), survives every size
  down to 60×20, in Ghostty and Terminal.app.

## Non-goals
- Renaming, deleting or reordering lists, public/private switches, other
  people's lists (collected lists). leetcode.com does those.
- A leet-only bookmark store.

## Anti-goals
- Never change his lists without his own keypress or click.
- Never lose a star made offline, never send one twice in a way that
  flips it back.
- No cookies in logs or files beyond config.toml.

## LeetCode requests (checked live, read-only, 2026-12-24)
- Lists: `myCreatedFavoriteList { favorites { slug name isPublicFavorite questionNumber } hasMore totalLength }`
- A list's problems: `favoriteQuestionList(favoriteSlug, filter, skip, limit)` (leet already uses it).
- Add: `addQuestionToFavoriteV2(favoriteSlug: String!, questionSlug: String!) { ok error }`
- Remove: `removeQuestionFromFavoriteV2(favoriteSlug: String!, questionSlug: String!) { ok error }`
- New list: `createEmptyFavorite(favoriteType: NORMAL, name: String!) { ok error favoriteSlug }`
The writes were only checked for their shape (requests rejected before
running). A live add-and-remove needs Rohit's OK before release.

## Approaches
1. **Synced through LeetCode, cached locally with a pending-change log (picked).**
   stars.json keeps the last lists read from LeetCode plus the changes not
   yet sent; leet shows lists = cached + pending. Instant, works offline,
   one source of truth (LeetCode).
2. Live only: every open and every star asks LeetCode. Simple, but no
   offline, and slow to draw.
3. leet-only stars, exported to LeetCode on demand. Rohit chose "Sync with
   LeetCode", so this is out.

## Design
- `leetcode`: `MyLists`, `ListProblems` (shares the company-list paging),
  `AddToList`, `RemoveFromList`, `NewList`. A mutation with `ok: false`
  is an error carrying LeetCode's message.
- `app` (stars.go): stars.json in the config dir, under a lock file like
  queue.json (leet serve and a local leet can share it).
  - `StarLists()`: cached lists with the pending changes applied.
  - `RefreshStars(ctx)`: sends pending changes first, then reads the lists
    and their problems, saves and returns them.
  - `SetStar(list, slug, on)`: records a change (a change undoing a
    pending one cancels it), kicks the queue watcher.
  - `NewStarList(ctx, name)`: online only (LeetCode makes the slug).
  - `PendingStars()`: how many changes wait.
  - The queue watcher (WatchQueue) also sends pending star changes, in
    order. Offline errors stop and retry later; "already in / not in the
    list" counts as done; other errors drop the change and log it.
  - Save offline: a "starred" set, on by default.
- TUI:
  - `tabStarred`, a `starredView` built on `curatedView` (groups = lists,
    key "starred"), with empty states: signed out, fetching, a list with
    nothing in it ("+ on any problem saves it here").
  - The lists load when the tab or Home first needs them, and again on R.
  - `Problem.Starred` (set by the TUI like `Queued`) draws the ★.
  - The save card is a Model-level card like the d card (`m.saver`), with
    rows for each list, "+ New list…" (an inline name field), and
    clickable hints.
  - Home: n cards (3 or 4). Wide: gauges across. Medium: All problems'
    gauge beside a Lists card (one row per list with its bar). Narrower:
    split cards across, then the Lists card. Every card and Lists row
    clicks through to its tab.
  - Signed out: `+` says "Sign in to save problems to your LeetCode lists".

## Left to the builder (my calls)
- Lists are re-read when older than 10 minutes on opening Starred, on R,
  and after a new list is made.
- A list's problems not in leet's problem list (very new) still show, by
  slug.
- "hasMore" lists past the first 100 are read in pages.
