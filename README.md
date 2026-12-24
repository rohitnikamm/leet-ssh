# leet

LeetCode in the terminal, over SSH. `ssh leet` opens a TUI with every LeetCode problem, the
NeetCode 150 grouped by pattern, the Blind 75 by category, company lists (with Premium) and the full
problem set. You write solutions in leet's own colour-coded editor (or vim, or yours); Run and Submit go to LeetCode's real judge through
your account, so verdicts and progress match leetcode.com.

It is a private tool: it listens on 127.0.0.1 only and lets in your own SSH keys and no one else.
The design is in [docs/design.md](docs/design.md).

```
 leet   Home  NeetCode 150  Blind 75  Companies  All                    ● rohit
────────────────────────────────────────────────────────────────────────────────
╭────────────────────────────╮ ╭───────────────────────────────────────────────╮
│ NeetCode 150        41/150 │ │ Two Pointers  3 of 5 solved                   │
│ ━━━━━━━━━━━━━━━━━━━━━━━━━━ │ │   ✓   125  Valid Palindrome           Easy    │
│   Arrays & Hashing     9/9 │ │   ✓   167  Two Sum II - Input Array … Medium  │
│ ▌ Two Pointers         3/5 │ │ ▌ ◐    15  3Sum                       Medium  │
│   Sliding Window       4/6 │ │   ✓    11  Container With Most Water  Medium  │
│   …                        │ │   ·    42  Trapping Rain Water        Hard    │
```

## Install

With Homebrew:

```sh
brew install rohitnikamm/tap/leet
brew services start leet  # the SSH server, now and at every login
leet install              # adds "Host leet" to ~/.ssh/config
ssh leet
```

`brew services` keeps the server running (label `sh.brew.leet`, log
`/opt/homebrew/var/log/leet.log`). After `brew upgrade leet`, run `brew services restart leet`.

`leet install` adds this to `~/.ssh/config`, unless a `Host leet` entry is already there:

```
Host leet
  HostName 127.0.0.1
  Port 23234
  User rohit
  IdentityFile ~/.ssh/id_ed25519
  RequestTTY yes
```

`leet uninstall` removes that block (only the block leet added, between its `# >>> leet` markers);
`brew services stop leet` and `brew uninstall leet` remove the rest.

From source instead (Go 1.27, `brew install go`):

```sh
git clone https://github.com/rohitnikamm/leet-ssh && cd leet-ssh
go build -o bin/leet ./cmd/leet
./bin/leet install        # LaunchAgent + "Host leet" in ~/.ssh/config
```

Built from source, `leet install` also writes `~/Library/LaunchAgents/com.rohit.leet.plist` (starts at
login, restarted if it stops, logs to `~/Library/Logs/leet.log`) and loads it with `launchctl`, and
`leet uninstall` unloads and deletes it. After rebuilding, restart it:
`launchctl kickstart -k gui/$(id -u)/com.rohit.leet`. (A Homebrew install never writes the
LaunchAgent; if an old one is there, `leet install` says how to remove it.)

The first `ssh leet` asks you to trust the server's host key; say yes. The key lives in
`~/.config/leet/host_ed25519` and stays the same across restarts.

Other commands:

| command      | what it does                                              |
|--------------|-----------------------------------------------------------|
| `leet`       | run the TUI right here, no SSH (handy for a quick look)   |
| `leet serve` | run the SSH server in the foreground (what brew services / launchd run) |
| `leet signin`| read your LeetCode sign-in from Chrome (see below); also `ssh leet signin` |
| `leet sync`  | send the submits you queued offline; `--offline` first saves problems for offline (see Offline) |

## Sign in

Browsing works without signing in. Run, Submit, your progress, and company lists need your LeetCode
sign-in, which leet reads from Chrome. Sign in to <https://leetcode.com> in Chrome; plain `ssh leet` then
signs in by itself the first time it needs to (the home screen's header turns from *○ signed out* to your
name). To do it on purpose and see the result:

```sh
ssh leet signin        # runs on the server, prints the line below, exits
leet signin            # the same, straight from a terminal on the Mac
```

```
Signed in as rohit from Chrome (Default profile), session cookie expires Jan 6, 2027.
```

- **The one Keychain prompt.** Chrome encrypts its cookies with a password kept in your login Keychain
  ("Chrome Safe Storage"). The first `leet signin` makes macOS ask whether `security` may read it: type
  your Mac password and choose **Always Allow**. After that leet reads it silently, from the terminal and
  from the SSH server alike. (Always Allow lets the `/usr/bin/security` tool read that one item without
  asking; choose **Allow** instead if you would rather be asked each time leet reads Chrome.)
- **What it does.** leet copies Chrome's cookie file, takes the `LEETCODE_SESSION` and `csrftoken` cookies
  for leetcode.com, checks them with LeetCode, and writes them into `~/.config/leet/config.toml`
  (mode 0600). It never prints or logs the values. When to expect a refresh (the session cookie's expiry
  date, the profile it came from) goes in `~/.config/leet/signin.json`, without the values.
- **Profiles.** leet looks at every Chrome profile (`Default`, `Profile 1`, …) and uses the one signed in
  to leetcode.com whose session lasts longest. To pick one: `leet signin --profile "Profile 1"`, or
  `chrome_profile = "Profile 1"` in config.toml.
- **Auto refresh.** The session cookie lasts about two weeks. When the cookies are missing, have passed
  their expiry date, or LeetCode refuses them (signed out, 401/403, CSRF failure), leet reads Chrome
  again by itself, retries the request once, and says *Refreshed sign-in from Chrome* in the status line.
  It reads Chrome at most once a minute, unless Chrome's cookie file changed in between.
- **Signed out of Chrome too?** Run and Submit show *Not signed in: Sign in to leetcode.com in Chrome,
  then press r again.* Do that and press `r`; no restart needed.
- **If the SSH server cannot reach the Keychain** (the card says macOS could not show its prompt), run
  `leet signin` once in a terminal and choose Always Allow.
- **Brave, Edge, Arc or Chromium** keep cookies the same way: set `cookie_source = "brave"` (or `edge`,
  `arc`, `chromium`) in config.toml. Only Chrome has been tried.

**Pasting the cookies by hand (fallback).** Set `cookie_source = "manual"` in config.toml; leet then uses
the values in the file as they are and never reads a browser. To copy them:

1. Chrome: open <https://leetcode.com>, sign in, View › Developer › Developer Tools (⌥⌘I), the
   **Application** tab, **Storage › Cookies › https://leetcode.com**. Safari: Settings › Advanced › tick
   **Show features for web developers**, then Develop › Show Web Inspector (⌥⌘I), **Storage** › **Cookies**.
2. Copy the value of `LEETCODE_SESSION` between the quotes of `leetcode_session = ""`, and `csrftoken`
   into `csrftoken = ""`.

```toml
cookie_source = "manual"
leetcode_session = "eyJ0eXAiOiJKV1Qi…"
csrftoken = "Xc3…"
```

leet reads config.toml again for each new session, so there is no restart. Treat the file like a
password; never commit or share it.

## Using it

Tabs: **1** Home · **2** Review · **3** NeetCode 150 · **4** Blind 75 · **5** Companies · **6** All ·
**7** Settings (or `tab` / `shift+tab`).

| key            | where          | does                                                       |
|----------------|----------------|------------------------------------------------------------|
| `↑↓` / `j k`   | lists          | move                                                       |
| `enter` / `→`  | lists          | open a pattern, a company, or a problem                    |
| `←` / `esc`    | lists          | back to the patterns / companies                           |
| `/`            | lists          | search the list (words in the title, or the number; `#tag`) |
| `/` `ctrl+f`   | Home / anywhere| search every problem (opens All with no filters)           |
| `D` / `f`      | All            | cycle the difficulty / status filter (status includes New) |
| `d`            | lists, problem | rate the problem for Review (how hard it was)              |
| `d`            | Home           | rate your solved problems that are not in Review yet       |
| `p`            | Review         | start a session of everything due                          |
| `A`            | problem        | your earlier attempts at it, with the code                 |
| `a`            | problem, split | ask the tutor (Claude or ChatGPT) about this problem; `esc` closes |
| `t`            | lists          | pick tags: problems must have every tag picked             |
| `T`            | lists          | clear the tags                                             |
| `[` `]`        | a company      | switch period: 30 days, 3 months, 6 months, 6+ months, all |
| `[` `]`        | problem        | the previous / next problem in the list you opened it from |
| `L`            | problem        | that list in a side panel (search, filters, sort)          |
| `~`            | problem        | a random unsolved problem from that list                   |
| `P`            | anywhere       | call the snowplow (while it snows)                         |
| `Q`            | anywhere       | the submits queued offline (`x` cancels one, `enter` opens it) |
| `R`            | anywhere       | refresh from LeetCode (ignores the cache) and look for new problems |
| `e`            | problem        | edit the solution in the split view (the editor beside the statement; see below) |
| `E`            | problem        | edit the solution with the editor full screen              |
| `r`            | problem        | run the sample cases (or your custom input)                |
| `i`            | problem        | edit the custom input (`esc` saves, `ctrl+r` resets)       |
| `ctrl+t`       | custom input   | a heap problem's array as a tree, and back                 |
| `v`            | problem, split | visualize your code (Python) on the test cases             |
| `H` `S` `D`    | problem, split | the Hints / Solutions / Discussion tab over the statement (again: back) |
| `ctrl+←` `→`   | problem, split | the previous / next statement tab                          |
| `space`        | Hints          | show the next hint                                         |
| `enter`        | Solutions      | read NeetCode's write-up, or play the focused video        |
| `← →`          | a write-up     | the previous / next approach                               |
| `y`            | Solutions      | copy NeetCode's solution into your file (asks first over your code) |
| `w` / `W`      | Solutions      | watch NeetCode's video in the browser / in a small mpv window |
| `/`            | Solutions      | search the community's solutions (`enter` searches, `esc` cancels) |
| `O`            | Solutions, Discussion | most votes / newest first                           |
| `t`            | Solutions      | the community's solutions in your language / in every language |
| `enter`        | Discussion     | a comment with its replies (`esc` back)                    |
| `s`            | problem        | submit                                                     |
| `l`            | problem        | pick the language (remembered per problem)                 |
| `o`            | problem        | open the statement's images in Preview (a list if several); with none, show the leetcode.com link |
| `*`            | anywhere       | snow on or off                                             |
| `,`            | anywhere       | Settings (also the last tab); `,` or `esc` goes back       |
| `?`            | anywhere       | all keys                                                   |
| `q`            | anywhere       | back; quits from Home                                      |
| `ctrl+c`       | anywhere       | quit                                                       |

**Tags.** `t` on All, NeetCode 150, Blind 75 or a company's list opens a picker with every LeetCode topic
tag in that list and how many problems have it. Type to narrow it (`dfs`, `hash`, `dp` …), `space` to
pick, `enter` to apply, `esc` to cancel; the top row clears them. With several tags picked, a problem has
to have all of them. The tags show as chips in the list's header, work together with the difficulty and
status filters and with `/`, and each list remembers its own tags between sessions. On NeetCode 150 and
Blind 75 the filter applies to the open pattern, and patterns with no match are dimmed.

**Test cases, drawn.** The custom input (`i`) draws the case your cursor is in next to the text
(under it in narrower windows), the way LeetCode does: a `TreeNode` as a tree, a `ListNode` as
`1 → 2 → 3 → ∅` (with `pos`, an arc back to the node the tail points at), N-ary trees, a grid of
"1"/"0" as land and water, any other 2-D array as a table, intervals as bars on a number line, an
adjacency or edge list as a graph, arrays and short strings with their indices, `ListNode[]` as a
stack of chains; heap problems can show their array as a tree (`ctrl+t`). It redraws as you type,
showing what's complete so far; a mistake is underlined and explained ("empty value at position
4") with the last good drawing dimmed behind it. Big values show their top levels or corner and
say how much is left out. The drawings are text, so they look the same in every terminal.

**Visualizer.** `v` (on a problem, in the split view's statement, or `ctrl+\ v` from the editor) runs
your Python solution on the first test case under a tracer and replays it a line at a time. The
left pane shows what the variables hold: arrays and strings as joined cells with their indices and
the pointer variables (`i`, `j`, `l`, `r`, `mid`, `slow`, `fast`…) under their cells, linked lists
as boxed nodes with the variables pointing at them, trees with the current node lit, dicts as a
key → value table, sets as a row, and the call stack once there's recursion; a line under it says
what just changed ("r moved to 4; seen now holds 7"). The right pane is your code with the line
about to run marked ▶. `space` plays and pauses, `←` `→` step, `home` `end` jump, `+` `-` change the
speed, `1`–`9` pick a test case (your custom input if you have one), `r` runs it again after you
edit, `esc` goes back. The trace stops at 2,000 steps or 10 seconds and keeps at most 64 KB of
state per step. Your code runs on the machine leet runs on (macOS: in a sandbox with no network
and no writes outside a temporary folder) and is never sent anywhere. It needs Python 3
(Homebrew's, or set `LEET_PYTHON`); other languages aren't traced yet.

**Hints and solutions.** A problem's statement pane has tabs: Description · Hints · Solutions ·
Discussion (`H`, `S`, `D`, or `ctrl+←` `→`; `esc` comes back). Hints show one at a time, `space` for the next, so
they never spoil more than you ask for: NeetCode's when it has them, else LeetCode's own. Solutions
pins NeetCode's write-up first, marked "NeetCode · recommended": its pattern, every approach from
brute force to the best with its time and space, and `enter` reads them one approach at a time
(`←` `→`) with the code in your language (Python when NeetCode has no other). `y` puts NeetCode's
code in your solution file; if the file holds code of yours it asks first and keeps yours as an
attempt (`A`). Below it is NeetCode's video, with its thumbnail and title: `enter` on it or `w`
opens it in your browser on the Mac leet runs on (the link is printed too, clickable in terminals
that support links), and with mpv installed (`brew install mpv`) `W` plays it in a small window that
stays on top. Problems NeetCode doesn't cover say so. Solutions come from NeetCode's open-source
repository: **Solution from NeetCode ([neetcode-gh/leetcode](https://github.com/neetcode-gh/leetcode), MIT)**.
leet fetches them from GitHub when you first open the tab, pinned to one commit of the repository,
and keeps them under `~/.config/leet/cache/neetcode/`; it looks for a newer commit once a day, and
`R` on the tab looks now.

**New problems.** `leet serve` looks once a day (and `R` looks now) for problems LeetCode added to
its list and for a new commit of NeetCode's repository: new problems, new NeetCode write-ups, and
problems joining or leaving the NeetCode 150 or Blind 75 (the NeetCode 150 and Blind 75 tabs follow
those changes). New problems' statements are fetched ahead into the cache. A toast says what it
found ("3 new problems"), new problems carry a **new** badge in every list for a week, and the All
tab's status filter (`f`) has **New**. The first look only learns what there is, so nothing is new
until the next one. What it remembers is in `~/.config/leet/cache/new.json`.

**Community.** Under NeetCode's cards the Solutions tab lists LeetCode's community solutions, most
votes first (`O` for newest), cut to the ones tagged with your language (`t` for every language);
`/` searches them and `enter` reads one in the pane. The Discussion tab is the problem's comments,
top first (`O` for newest), with their votes and reply counts; `enter` opens a comment with its
replies. Both come from leetcode.com with your session (they work signed out too), 15 solutions or
20 comments a page as you scroll, and are kept for a few hours under `~/.config/leet/cache/`. If
LeetCode asks leet to slow down it waits a minute and shows what it already has.

**Offline.** When LeetCode can't be reached, a **☁ Offline** pill shows at the top ("your work is
saved and will sync") and leet keeps going. Problems saved for offline open as usual; `r` runs your
solution on this Mac against the statement's examples, marked "tested on your Mac — not judged by
LeetCode". It runs Python, JavaScript, TypeScript, Go, C++ and Swift, design problems (a class with
several methods) included, with the toolchain this Mac already has: Python 3, Node 22.7 or newer
for JavaScript and TypeScript, Go, and Apple's command line tools for C++ and Swift (leet says what
to install when one is missing). A crash, a compile error or a case that runs past 10 seconds shows
as it would on LeetCode, with the line in your code. Other languages, and outside Python the few
problems LeetCode runs with its own driver (Clone Graph, Copy List with Random Pointer, Lowest
Common Ancestor of a BST, Serialize and Deserialize Binary Tree), need the network to run; and `s`
keeps the submit, code as it is, in a queue, with a ⧗ beside the problem in every list. Once LeetCode answers again the queue goes
out in order, a few seconds apart, and each verdict arrives as a toast; `leet serve` sends it even
with leet closed, and `leet sync` sends it from a terminal. Only LeetCode's Accepted marks a problem
solved, on the day it's judged: a queue sent after midnight counts for the next day's streak. `Q`
(or Settings › Queue) lists what's waiting and `x` cancels one. A submit is never sent twice: one
that was being sent when leet stopped is checked against your latest LeetCode submissions first.
What opens offline is saved by `leet serve` once a day, by Settings › Save offline, or by
`leet sync --offline`: NeetCode 150, Blind 75, the problems you have code for and your Review deck
(`offline_lists` in `config.toml`), with their statements, examples, hints, templates, images and
NeetCode's write-ups. Settings shows how many are saved and the cache's size.

**Ask.** `a` in a problem (`ctrl+\ a` from the editor) opens a tutor beside it: a column on the right in
wide windows (a third one in the split view), in the statement's place in narrow ones. It already
knows the problem, your code and language, your last Run or Submit and where you are in the list;
`tab` shows exactly what it sees, read fresh with every question. It never gives you the solution:
it is told to answer with hints and questions, and leet hides any code block longer than two lines
or whole function it writes anyway ("hidden — leet's tutor doesn't show solution code"). It doesn't
see NeetCode's or the community's solutions. Pick a starter (`1`-`4`: why is my answer wrong, a
hint, which pattern fits, the complexity of my code) or type your own; `enter` sends, `ctrl+c` stops
an answer, `ctrl+l` clears the conversation, which is otherwise kept per problem in
`~/.config/leet/ask/`. Claude is the default and goes through the `claude` app on your Mac with your
own sign-in (install Claude Code from claude.com/claude-code, then run `claude` once to sign in); `p` switches to
ChatGPT, through OpenAI's `codex` (`brew install codex`, then `codex login`). leet never handles an
API key: each runs signed in your way, with its tools off, in an empty folder. Settings › Tutor
(`ask_provider`) picks the default; `ask_model` in `config.toml` picks a model.

**Mouse.** Off by default, because when leet takes the mouse your trackpad scrolls leet instead of the
terminal's history, and selecting text takes Option (Shift in some terminals) while you drag. Turn it
on in Settings (Problems › Mouse, or `mouse = "on"`) and the statement tabs, the next hint, the
solution and video cards, a write-up's approaches, community solutions and their switches, comments, the list header's buttons, the 🎄 and the Settings
rows all click, and the wheel scrolls the pane under the pointer. A click on a list row does what
`enter` does there: a problem opens (from a tab, a search, Recently solved, Review, the queue or
the `L` panel), a pattern or a company shows its problems, a tag in the picker turns on or off,
and a language or theme is picked. In leet's editor a click places the cursor, a drag selects
(scrolling past the edge), a double click selects a word and a triple click a line; the wheel
scrolls it, and a click on the statement or the editor moves the focus there. With
`editor = "vim"` leet lets go of the mouse while the split editor is open, so selecting text in vim
works as before. Every click has a key.

**Working through a list.** Open a problem from a filtered list (say All with the Depth-First
Search tag and Easy) and the header becomes that list: "▦ Depth-First Search · Easy ▾ ‹ › ⤨ 2 / 39".
`[` and `]` go to the previous and next problem in it (a NeetCode or Blind section runs on into the
next section), `~` picks a random unsolved one, and after an Accepted `n` opens the next unsolved
one. `L` opens the list in a panel over the left of the screen (the whole screen below 100
columns): ✓ solved, ↻ due for review, ⚿ Premium, ▶ the one you're on. `/` searches it, `x` drops
its last filter, `s` sorts by list order, number, difficulty or acceptance, `enter` opens, `L` or
`esc` closes. The panel is solid; set `panel_backdrop = "frosted"` to let the page glow through it as a soft blur. With the mouse on, the
header's buttons click. leet remembers the list, so `]` carries on after a restart.

**Search.** In `/`, plain words match the title or number; words starting with `#` match tags:
`#hash`, `#two-pointers`, `#dp #bit`. Short names: `#dfs` `#bfs` `#dp` `#bst` `#ll` (linked list), `#uf`
(union find), `#bit` (bit manipulation). `/` on Home or `ctrl+f` anywhere jumps to All with the search
open over every problem (it clears All's filters first).

**Home.** A dial for each of All problems, NeetCode 150 and Blind 75: one arc per difficulty, as
long as its share of the problems and lit as far as you have solved, around your count in big
digits. They sweep up when Home first shows your progress. In a narrower or shorter window the
lists (or all three) become split bars, one bar in three parts, and the NeetCode 150, Blind 75 and
All tabs carry the same split bar in their headers.

**In step with leetcode.com.** Solve something on the website and its ✓ shows up in leet within
about two minutes: leet reads your latest submissions when a session starts and every two minutes
after (Settings' Sync row, `sync_interval`, makes that 1, 5 or 15 minutes, or off), and fetches every problem's status again once a day in the background (or now, with `R`).
After an Accepted from leet the Home counts and calendar refresh at once. Opening a problem you have
submitted before, in a language you have no file for yet, fills the file with your last submission
from LeetCode (it never touches a file that is there).

**Settings.** `,` (or the Settings tab, `7`) shows the settings you'd otherwise edit in config.toml:
theme, background and animations; snow, snow sweep and the advent tree; the language problems open
in, the editor `e` uses, how images are drawn, how the list panel covers a problem and the mouse; how often leet
syncs with leetcode.com (1, 2, 5 or 15 minutes, or off); and the sign-in. `↑` `↓` pick a row, `←` `→`
change it, and the change is written to config.toml at once (one line, the rest of the file as it
was, the cookies included) and shows straight away, except images, which apply from your next
session. A line under the list says what the selected setting does. The sign-in row says where your
cookies come from and until when (never the cookies themselves); `s` reads them from the browser
again, which may make macOS ask the Mac running leet for Keychain access.

**Themes.** `enter` on Settings' Theme row opens the theme list (`←` `→` on the row step through it); moving through it recolours the whole screen at once, `enter`
keeps the theme (saved as `theme = "…"` in config.toml, so `ssh leet` uses it next time), `esc` goes
back. Built in: leet (warm, the default), Rosé Pine (`rose-pine`, `rose-pine-moon`, `rose-pine-dawn`),
Tokyo Night (`tokyo-night`, `tokyo-night-storm`), Catppuccin (`catppuccin-mocha`, `catppuccin-latte`),
`gruvbox-dark`, `nord`, `kanagawa` and `everforest`, each from its published palette, with Easy, Medium
and Hard on the palette's green, yellow and red. The background is your terminal's own (see-through,
like a transparent Neovim); `b` in the list or `background = "theme"` in config.toml paints the
theme's base colour instead, and on `auto` (the default) leet paints it only when a light theme meets
a dark terminal or the other way round. `leet --theme NAME` tries one for a single local run.
Terminals without 24-bit colour get the nearest of the 256 colours.

**Advent tree.** In December, Home grows a pixel-art Christmas tree (beside your activity when the
window is wide enough, otherwise `t` opens it): a bulb for every day from the 1st to the 24th on
which LeetCode accepted something of yours, and the star for Christmas Day. The day a bulb lights
it flashes on (once; `r` on the tree plays it again), and the Accepted card says "Day N's bulb is
lit on your tree". Solve one on the 25th and the star bursts alight, a wave of light runs down the
tree and the presents open. Days before leet started keeping track count from LeetCode's
submission calendar. `advent = "off"` in config.toml takes the tree away; `animations = "off"`
shows it without the animations.

**Snow.** From December 1 to January 6 a light snow drifts over the empty parts of the screen
(never over text, inside a box, the statement or the editor) and settles on the tops of the boxes.
`*` (or a click on the 🎄 beside your name, when leet has the mouse) turns it off or on and
config.toml remembers: `snow = "off"`, `"auto"` (the season) or `"on"` (all year). The 🎄 is grey
▲ while the snow is off. `animations = "off"` stops it too. It costs a few kilobytes a second over ssh.

When the snow on a box gets deep (three quarters of a row on average), a little snowplow drives in
at the box's left end and clears it: the snow piles up ahead of its blade into a mound no taller
than the plow, the excess sprays over the blade, and at the far end the mound tips off and falls,
onto a box below or off the bottom of the screen. Snow settles on its roof as it works. One box a
pass, then it rests a few minutes; `P` calls it now. In Ghostty, kitty and WezTerm it is a small
picture with a flashing beacon; in Terminal.app and others it is drawn in half blocks. It never
comes onto the problem screen or while you type, and with `animations = "off"` deep snow melts
away slowly instead.

Hover to sweep snow: turn on Snow sweep in Settings (`snow_sweep = "on"`) and the mouse carves a path through settled snow
as wide as the pointer. Part of it is pushed ahead into a little heap that slumps into a slope; the
rest is thrown in the direction you moved, as fast as you moved, and arcs down under gravity. It
lands on the next box and its drift grows, or it falls through the gaps and off the bottom of the
screen. No snow just vanishes. With `animations = "off"` nothing is thrown: the path is carved and
the heap pushed. That needs mouse reporting, so while it snows your trackpad scrolls through leet (a line per
notch, a swipe's momentum capped at three lines) rather than the terminal, and selecting text takes
Option (iTerm2, Terminal, Ghostty, WezTerm) or Shift (most others) while you drag. With it off (the
default) leet leaves the mouse to the terminal.

**Images.** Tree, graph and grid diagrams in a statement are drawn where they are in the text, as
wide as the pane allows and at most about 60% of its height. How depends on the terminal, which leet
asks when the session starts: Ghostty and kitty show crisp images with the kitty graphics protocol,
iTerm2 and WezTerm with iTerm2 inline images, other sixel terminals with sixel. Everywhere else,
Terminal.app included, they are drawn with coloured blocks (`▀`, two pixels a cell) in a frame, which
is enough to read a tree's shape but not small labels; press `o` to open the picture in Preview on the
Mac (the server runs there). The status line shows how many images a problem has. PNG, JPEG, GIF
(first frame) and WebP are drawn; SVG shows its alt text and opens with `o`. Set `images = "blocks"`
(or `kitty`, `iterm2`, `sixel`, `off`) in config.toml to override the detection.

**Solutions** are files in `~/leet/solutions/<slug>.<ext>`, e.g. `~/leet/solutions/3sum.py`. The first
`e` writes LeetCode's starter code for the chosen language (Python 3 unless you pick another), with the
problem's number, title and link as a comment on top. `r` and `s` send that file as it is.

**Split view.** `e` opens the editor inside leet's screen, like the LeetCode website: the statement
on the left (45%), the editor on the right on the solution file, and the run/submit result in a strip
under the editor. `E` opens the same editor full screen. While the editor has focus, every key goes
to it (ctrl+c and q included) except `ctrl+\`, which takes one more key:

| `ctrl+\` then | does                                                    |
|---------------|---------------------------------------------------------|
| `tab`         | move to the statement (scroll it with the usual keys)   |
| `r` / `s`     | save, then run / submit                                 |
| `v` / `a`     | visualize / ask                                         |
| `x`           | close the result strip                                  |
| `q`           | hide the editor (`e` brings it back where you were)     |
| `<` `>`       | narrower / wider statement                              |
| `?`           | all keys                                                |
| `ctrl+\`      | send one `ctrl+\` to vim                                |

In the statement, `tab` or `e` goes back to the editor, `r`/`s` run and submit, `<` `>` resize, `J`/`K`
scroll the result, `x` closes it, `q` hides the editor. The split follows window resizes; below 100
columns the focused pane fills the screen. One editor per session.

**leet's editor** is the default. It is modeless, like the LeetCode website's or VS Code's: type to
insert, and

| key                              | does                                                   |
|----------------------------------|--------------------------------------------------------|
| arrows, Home/End, PgUp/PgDn      | move; `ctrl`/`alt+← →` by word, `ctrl+Home`/`End` to the ends |
| `shift` + any move, `ctrl+a`     | select; select all                                     |
| `ctrl+c` / `ctrl+x` / `ctrl+v`   | copy / cut / paste (no selection: the whole line)      |
| `ctrl+z` / `ctrl+y`              | undo / redo (`ctrl+shift+z` too where the terminal tells it apart) |
| `tab` / `shift+tab`              | indent / dedent (the line, or every selected line)     |
| `ctrl+/`                         | comment or uncomment the line or selection             |
| `ctrl+f`                         | find: `enter`/`↓` next, `↑` previous, `esc` closes     |
| `ctrl+g`                         | go to line (`12` or `12:5`)                            |
| `ctrl+s`                         | save                                                   |
| `ctrl+d` / `ctrl+k`              | duplicate / delete the line                            |
| `esc`                            | clear the selection, close find                        |

Code is coloured in the theme's palette (every language leet has), with line numbers, the current
line and the bracket matching the one at the cursor lit. Enter keeps the indent and adds a level after
`:` in Python and after `{ ( [`; a closing bracket typed on a blank line steps back out; brackets and
quotes close themselves, and typing the closer steps over it. Indents are the language's (a tab in Go,
two spaces in Ruby, four elsewhere) unless the file already uses others. Long lines scroll sideways.
Copying also puts the text on your Mac's clipboard through the terminal (OSC 52: Ghostty, iTerm2,
kitty, WezTerm; Terminal.app ignores it, and `ctrl+v` in leet still pastes it). `cmd+v` pastes as one
undo step, without auto-indent. While the editor has focus leet turns on the kitty keyboard protocol
in terminals that have it (Ghostty, kitty, WezTerm), so `ctrl+a` and Ghostty's `cmd+←` (which sends
the same byte as `ctrl+a` otherwise) are told apart: `cmd+←` `cmd+→` go to the line's start and end,
`cmd+⌫` deletes to its start, and `ctrl+shift+z` redoes. In Terminal.app `ctrl+a` selects all.

It saves before every run, submit and visualize, when hidden, when you close the problem or quit, and
if the SSH connection drops; a save writes a temporary file and renames it over, so a crash never
leaves half a file. If the file changed on disk since it was opened (another editor, a `git checkout`),
it asks before writing: `y` keeps yours, `r` loads the disk's (undo brings yours back). If the
connection drops in that state, yours goes to `<file>.unsaved` beside it.

**Editor**: Settings › Problems › Editor, or `editor` in config.toml: empty or `"leet"` is leet's editor;
`"vim"` (or `"nvim"`, `"hx"`, any command) runs that in the pane; `"$EDITOR"` uses `$EDITOR` if your SSH
client sends it (add `SendEnv EDITOR` to the `Host leet` block), then the server's `$EDITOR`, then
`vim`. A program runs on the Mac in a terminal of its own inside the pane (`E` runs it full screen and
hands the screen back when you quit). Before a run or submit, leet asks vim or Neovim to save
(`:update`, only if the buffer changed) and waits until it has; other editors are not asked, so save
first. Closing the problem, quitting leet or a dropped SSH connection asks vim to save and quit
(`:wall | qa!`), so nothing is lost and no swap file is left. Any other key after `ctrl+\` goes to vim
as typed, so vim's `ctrl+\ ctrl+n` still works. A vim with no vimrc of its own gets `syntax on` and
`filetype on`, so it shows colours too. Below 100 columns, `e` with no program running opens it full
screen.

**Verdicts** show in a card with a pixel-art badge for each outcome:

- **Accepted** (green check): testcases, and when you came from a list, "3/5 in Two Pointers · n
  next: Trapping Rain Water" (`n` opens it). After a submit, two charts show LeetCode's real runtime
  and memory distribution for your language: your bar in gold under "you ▼", the submissions you
  beat in green, the faster ones grey, with "beats N%" on top. The long tails are folded into fewer
  bars (the last one labelled with the real maximum, e.g. "2.5s"). `←` `→` inspect a bar ("24% ran
  in 36–44 ms"), `tab` switches chart. Narrower cards use 10 bars, then stack the charts, then show
  one line per metric with a small sparkline; if LeetCode doesn't send the distribution the card
  says "chart unavailable" and keeps the plain numbers. Runs have no percentiles, so no charts.
- **Wrong Answer** (red X): the failing input, your output and the expected one; when the answer
  is a tree, the expected tree and yours side by side with the nodes that differ in red. `i` puts
  that input in the custom input so you can run it.
- **Runtime / Compile Error** (purple bolt): the error and your code around the line it names.
- **Time / Memory / Output Limit** (amber hourglass): testcases passed and the last input; huge
  inputs are shortened ("[0,1,2, … ]  (100k numbers)").
- **Can't reach LeetCode** (blue cloud): your code is saved, and leet tries again by itself after
  5, 10, 20, 40, then every 60 seconds; `r` retries now, `esc` stops.
- **Signed out** (gold padlock): what to do to sign in again.

The badge pops in, error cards give one small shake, and the judging card spins while LeetCode
works. `animations = "off"` (or reduced motion) shows each card as it ends up, with no ticks.

**Review (spaced repetition).** After an Accepted submit the card asks "How hard was it for you?":
`1` Again, `2` Hard, `3` Good, `4` Easy, each showing when the problem comes back. leet suggests one
from how long you took and how many submissions it needed (`enter` takes it, `s` skips). Ratings are
scheduled with FSRS, the algorithm Anki uses now (go-fsrs, retention 0.9 by default:
`review_retention` in config.toml), except that Again always brings a problem back tomorrow. Your
code is kept as `attempt-N` beside the solution, and `A` on the problem shows earlier attempts.

The **Review** tab (2, with a gold count of what is due) groups your deck by pattern: NeetCode 150's
section for problems in it, otherwise the problem's first LeetCode topic, plus the technique most of
them share ("Trees · DFS"). Weakest patterns come first; the memory bar is how likely you are to
solve the pattern's problems today. `enter` practises a problem again in a fresh file (the old one is
kept as an attempt), and `p` starts a session through everything due ("Review session · 2 of 4"),
moving on after each rating; leaving one unrated asks whether to rate it Again. `d` anywhere rates a
problem you solved elsewhere, and `d` on Home walks through every solved problem not in Review yet.
The deck lives in `~/.config/leet/review.json` (with a `.bak` of the last good copy).

## Files

| path                              | what                                                    |
|-----------------------------------|---------------------------------------------------------|
| `~/.config/leet/config.toml`      | cookies, port, editor, default language (yours to edit) |
| `~/.config/leet/signin.json`      | where the cookies came from and when they expire        |
| `~/.config/leet/host_ed25519`     | the server's SSH host key (made on first start)         |
| `~/.config/leet/authorized_keys`  | extra public keys allowed in (optional)                 |
| `~/.config/leet/github_keys`      | cached copy of github.com/rohitnikamm.keys              |
| `~/.config/leet/cache/`           | problems, statements, lists (refetched after 7 days)    |
| `~/.config/leet/cache/img/`       | statement images (refetched after 7 days)               |
| `~/.config/leet/state.json`       | language and custom input per problem, tag filters      |
| `~/.config/leet/ask/`             | the tutor conversations, one file per problem           |
| `~/.config/leet/queue.json`       | submits waiting for LeetCode (offline), with their code |
| `~/leet/solutions/`               | your solutions                                          |
| `/opt/homebrew/var/log/leet.log`  | server log under brew services                          |
| `~/Library/Logs/leet.log`         | server log under the source install's LaunchAgent       |
| `~/.config/leet/leet.log`         | log of `leet` run in a terminal (not over SSH)          |

Keys allowed in: `~/.ssh/id_ed25519.pub`, anything in `~/.config/leet/authorized_keys`, and your GitHub
keys (set `github_keys_user = ""` in config.toml to turn that off). Every other key, and any password, is
refused.

The lists are in `internal/lists/data/*.json` as LeetCode slugs. `go test -tags live ./internal/lists`
checks every slug against LeetCode.

## Troubleshooting

- **`ssh leet` says Connection refused.** The agent is not running:
  `brew services info leet` and `/opt/homebrew/var/log/leet.log` (from source:
  `launchctl print gui/$(id -u)/com.rohit.leet | head` and `~/Library/Logs/leet.log`). Port taken?
  Change `listen` in config.toml and the `Port` in `~/.ssh/config`.
- **Permission denied (publickey).** The key ssh offers is not one of the allowed ones. Check
  `ssh -v leet` for which key it tries; add its `.pub` line to `~/.config/leet/authorized_keys`.
- **REMOTE HOST IDENTIFICATION HAS CHANGED.** The host key was regenerated (you deleted
  `~/.config/leet/host_ed25519`). Remove the old entry: `ssh-keygen -R "[127.0.0.1]:23234"`.
- **"Requires an active PTY".** Something ran ssh without a terminal; use `ssh leet` (the config block
  sets `RequestTTY yes`) or `ssh -t`.
- **Run/Submit: "Not signed in".** Sign in to leetcode.com in Chrome and press `r` again, or run
  `leet signin` in a terminal to see what is wrong (Chrome profile, Keychain, cookie file).
- **"The macOS Keychain did not let leet read Chrome's cookies".** Run `leet signin` in a terminal and
  choose Always Allow. If you once chose Deny: Keychain Access › login › "Chrome Safe Storage" › Access
  Control, and add `/usr/bin/security` (or remove it from the denied list).
- **"LeetCode refused the request" / "did not accept your cookies"** with `cookie_source = "manual"`: copy
  the two cookies again (they expire, and signing out of leetcode.com ends them).
- **Images look wrong or leave junk on screen.** Force another method in config.toml: `images = "blocks"`
  works in every terminal (`off` shows only the alt text). leet writes `images=…` for each session to
  the log, so you can see what it picked.
- **Statements look stale.** Press `R` on the problem, or delete `~/.config/leet/cache`.
- **No colours, or odd colours.** leet assumes at least 256 colours. Make sure `TERM` is something like
  `xterm-256color`.
- **Company lists are empty.** They need LeetCode Premium on the signed-in account. LeetCode's company
  endpoints are unofficial and change; if Premium is active and lists stay empty, the query in
  `internal/leetcode/queries.go` (`favoriteQuestionList`) probably needs updating.
- **Editor not found.** launchd's PATH is `/opt/homebrew/bin:/usr/local/bin:/usr/bin:/bin:…`; give a full
  path in `editor = "…"` for anything elsewhere.
- **Using it from the iPad or phone.** The server only listens on 127.0.0.1. That needs Tailscale (or
  similar) and `listen` set to the Tailscale address; not set up yet.

## Development

```sh
go vet ./...
go test ./...                              # unit + teatest screens (goldens in internal/tui/testdata)
go test ./internal/tui -update             # rewrite the golden screens after a deliberate UI change
go test -tags live ./internal/lists        # check the list slugs against leetcode.com
```

LeetCode's GraphQL and judge endpoints are the ones the website uses, not a public API; they can change
without notice. The judge is never called by the tests (they use a fake server with recorded responses).

## Credits

Hints, write-ups, code and video links in the Solutions and Hints tabs are
**Solution from NeetCode ([neetcode-gh/leetcode](https://github.com/neetcode-gh/leetcode), MIT)**,
copyright neetcode-gh, used under the MIT licence kept in
[third_party/neetcode/LICENSE](third_party/neetcode/LICENSE). leet is not affiliated with NeetCode or
LeetCode.
