# leet

LeetCode in the terminal, over SSH. `ssh leet` opens a TUI with every LeetCode problem, the
NeetCode 150 grouped by pattern, the Blind 75 by category, company lists (with Premium) and the full
problem set. You write solutions in your own editor; Run and Submit go to LeetCode's real judge through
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

Needs Go 1.27 (`brew install go`).

```sh
cd ~/Developer/leet-ssh
go build -o bin/leet ./cmd/leet
./bin/leet install        # LaunchAgent + "Host leet" in ~/.ssh/config
ssh leet
```

`leet install`:

- writes `~/Library/LaunchAgents/com.rohit.leet.plist` (starts at login, restarted if it stops,
  logs to `~/Library/Logs/leet.log`) and loads it with `launchctl`;
- adds this to `~/.ssh/config`, unless a `Host leet` entry is already there:

  ```
  Host leet
    HostName 127.0.0.1
    Port 23234
    User rohit
    IdentityFile ~/.ssh/id_ed25519
    RequestTTY yes
  ```

`leet uninstall` unloads and deletes the LaunchAgent and removes that block (only the block leet added,
between its `# >>> leet` markers).

The first `ssh leet` asks you to trust the server's host key; say yes. The key lives in
`~/.config/leet/host_ed25519` and stays the same across restarts.

Other commands:

| command      | what it does                                              |
|--------------|-----------------------------------------------------------|
| `leet`       | run the TUI right here, no SSH (handy for a quick look)   |
| `leet serve` | run the SSH server in the foreground (what launchd runs)  |

After rebuilding, restart the agent: `launchctl kickstart -k gui/$(id -u)/com.rohit.leet`.

## Sign in to LeetCode (once every few weeks)

Browsing works without signing in. Run, Submit, your progress, and company lists need two cookies from
your browser. They go in `~/.config/leet/config.toml`, which leet created with empty values on first run
(mode 0600, so only you can read it). leet reads the file again for each new session, so there is no
restart.

**Chrome**

1. Open <https://leetcode.com> and sign in.
2. View › Developer › Developer Tools (⌥⌘I).
3. Open the **Application** tab, then in the sidebar **Storage › Cookies › https://leetcode.com**.
4. Find the row `LEETCODE_SESSION`. Double-click its **Value**, copy it, and paste it between the quotes
   of `leetcode_session = ""`.
5. Same for the row `csrftoken`, into `csrftoken = ""`.

**Safari**

1. Safari › Settings › Advanced: tick **Show features for web developers**.
2. Open <https://leetcode.com> and sign in.
3. Develop › Show Web Inspector (⌥⌘I), then the **Storage** tab › **Cookies** › leetcode.com.
4. Copy the values of `LEETCODE_SESSION` and `csrftoken` into the file as above.

The file then looks like this (values shortened):

```toml
leetcode_session = "eyJ0eXAiOiJKV1Qi…"
csrftoken = "Xc3…"
```

When leet says your cookies were refused, or Run says you are signed out, they have expired: copy them
again. Treat the file like a password; never commit or share it.

## Using it

Tabs: **1** Home · **2** NeetCode 150 · **3** Blind 75 · **4** Companies · **5** All (or `tab` /
`shift+tab`).

| key            | where          | does                                                       |
|----------------|----------------|------------------------------------------------------------|
| `↑↓` / `j k`   | lists          | move                                                       |
| `enter` / `→`  | lists          | open a pattern, a company, or a problem                    |
| `←` / `esc`    | lists          | back to the patterns / companies                           |
| `/`            | lists          | search (by words in the title or number)                   |
| `d` / `f`      | All            | cycle the difficulty / status filter                       |
| `[` `]`        | a company      | switch period: 30 days, 3 months, 6 months, 6+ months, all |
| `R`            | anywhere       | refresh from LeetCode (ignores the cache)                  |
| `e`            | problem        | edit the solution in `$EDITOR`                             |
| `r`            | problem        | run the sample cases (or your custom input)                |
| `i`            | problem        | edit the custom input (`esc` saves, `ctrl+r` resets)       |
| `s`            | problem        | submit                                                     |
| `l`            | problem        | pick the language (remembered per problem)                 |
| `o`            | problem        | show the leetcode.com link (clickable in most terminals)   |
| `?`            | anywhere       | all keys                                                   |
| `q`            | anywhere       | back; quits from Home                                      |
| `ctrl+c`       | anywhere       | quit                                                       |

**Solutions** are files in `~/leet/solutions/<slug>.<ext>`, e.g. `~/leet/solutions/3sum.py`. The first
`e` writes LeetCode's starter code for the chosen language (Python 3 unless you pick another), with the
problem's number, title and link as a comment on top. `r` and `s` send that file as it is.

**Editor**: `editor` in config.toml if set; otherwise `$EDITOR` if your SSH client sends it (add
`SendEnv EDITOR` to the `Host leet` block); otherwise the server's `$EDITOR`; otherwise `vim`. It runs on
the Mac in the SSH session's terminal and hands the screen back to leet when you quit it. If the
connection drops while the editor is open, leet hangs up on it.

**Verdicts** show in a card: Accepted with runtime and memory and how many submissions they beat,
Wrong Answer with input, output and expected, Runtime Error and Compile Error with the message,
Time Limit Exceeded with the last input. Run results show each sample case.

## Files

| path                              | what                                                    |
|-----------------------------------|---------------------------------------------------------|
| `~/.config/leet/config.toml`      | cookies, port, editor, default language (yours to edit) |
| `~/.config/leet/host_ed25519`     | the server's SSH host key (made on first start)         |
| `~/.config/leet/authorized_keys`  | extra public keys allowed in (optional)                 |
| `~/.config/leet/github_keys`      | cached copy of github.com/rohitnikamm.keys              |
| `~/.config/leet/cache/`           | problems, statements, lists (refetched after 7 days)    |
| `~/.config/leet/state.json`       | language and custom input per problem                   |
| `~/leet/solutions/`               | your solutions                                          |
| `~/Library/Logs/leet.log`         | server log when run by launchd                          |

Keys allowed in: `~/.ssh/id_ed25519.pub`, anything in `~/.config/leet/authorized_keys`, and your GitHub
keys (set `github_keys_user = ""` in config.toml to turn that off). Every other key, and any password, is
refused.

The lists are in `internal/lists/data/*.json` as LeetCode slugs. `go test -tags live ./internal/lists`
checks every slug against LeetCode.

## Troubleshooting

- **`ssh leet` says Connection refused.** The agent is not running:
  `launchctl print gui/$(id -u)/com.rohit.leet | head`, and read `~/Library/Logs/leet.log`. Port taken?
  Change `listen` in config.toml and the `Port` in `~/.ssh/config`.
- **Permission denied (publickey).** The key ssh offers is not one of the allowed ones. Check
  `ssh -v leet` for which key it tries; add its `.pub` line to `~/.config/leet/authorized_keys`.
- **REMOTE HOST IDENTIFICATION HAS CHANGED.** The host key was regenerated (you deleted
  `~/.config/leet/host_ed25519`). Remove the old entry: `ssh-keygen -R "[127.0.0.1]:23234"`.
- **"Requires an active PTY".** Something ran ssh without a terminal; use `ssh leet` (the config block
  sets `RequestTTY yes`) or `ssh -t`.
- **Run/Submit: "LeetCode refused the request" / "did not accept your cookies".** Copy the two cookies
  again (they expire, and signing out of leetcode.com ends them).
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
