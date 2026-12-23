# leet: a private LeetCode client over SSH

Approved by Rohit on 2026-12-23. Just for him: no public hosting, no other users.

## What it is
`ssh leet` opens a TUI with the real LeetCode problems, organised as NeetCode 150 (by pattern), Blind 75,
company lists, and All. Run and Submit go to LeetCode's real judge through his own account, so verdicts and
progress match leetcode.com.

## Approaches considered
- **Real judge through his account (picked).** Exact problems and verdicts, progress syncs with leetcode.com,
  company lists straight from LeetCode if his account has Premium. Needs the internet and leans on LeetCode's
  unofficial GraphQL / submit endpoints, which can change.
- Offline runner with hand-written tests: works anywhere, but needs tests for every problem and a sandbox on
  the Mac, and company lists only from community lists. Rejected.

## Decisions
- Go, Charm stack: Wish (SSH server), Bubble Tea, Lip Gloss, Bubbles, Glamour (problem text).
- Runs on his Mac as a launchd LaunchAgent, port 23234. `~/.ssh/config` gets `Host leet` → 127.0.0.1:23234.
  Remote use (phone/iPad) needs Tailscale or similar; not installed yet.
- Auth: SSH public key only; allowed keys = his keys (`~/.ssh/id_ed25519.pub`, plus github.com/rohitnikamm.keys).
- LeetCode login: `leet signin` reads the `LEETCODE_SESSION` and `csrftoken` cookies from Chrome's cookie
  store (decrypted with the "Chrome Safe Storage" Keychain password; macOS asks once) into
  `~/.config/leet/config.toml`, and the server reads Chrome again when LeetCode stops accepting them
  (at most once a minute). Hand-pasting stays as a fallback (`cookie_source = "manual"`). Claude never
  handles the cookie; the values are never logged or printed. Added 2026-12-23 at Rohit's request.
- Problem text, lists, company tags: fetched from LeetCode at runtime and cached locally (never committed).
  NeetCode 150 / Blind 75 are lists of problem slugs grouped by pattern, kept in the repo.
- Editing: `e` opens the solution file in his terminal editor ($EDITOR, default vim) through the SSH PTY.
  Solutions live in `~/leet/solutions/<slug>.<ext>`, one file per problem; default language Python 3.
- Keys: `r` run sample cases, `s` submit; verdict card with runtime/memory percentiles and failing case.
- Home screen: streak, solved counts, per-list progress bars.

## Left to the builder
Exact layout and colours (calm, readable, a warm palette is fine), caching format, how to page long lists,
language switching.
