# the-log

A personal, all-purpose, append-only log.

One chronological stream for anything you want to remember—errands, purchases, thoughts, work notes, links, whatever happened. No folders, no tags, no database, no accounts, no formatting rules, no dependencies. Just capture → append → timestamp → persist.

## The file

Everything lives in one plain-text JSON Lines file at `~/the-log.jsonl` (override with `THE_LOG_FILE`), one entry per line:

```json
{"ts":"2026-10-20T19:07:41+05:30","text":"bought new shoes"}
```

Entries are only ever appended. The file is never rewritten.

## Terminal (`the-log.sh`)

Plain bash, `date`, and `awk`—nothing to install. Source it from `~/.bashrc`:

```bash
source ~/Projects/the-log/the-log.sh
```

Write:

```bash
tlog bought new shoes             # append an entry
tlog                              # open a prompt (safe for quotes and globs)
echo "piped note" | _the_log_write
```

Read:

```bash
tlogs                             # today
tlogs 7d                          # last 7 days
tlogs 2026-10                     # a month (any timestamp prefix works)
tlogs 2026-10-01..2026-10-15      # date range
tlogs shoes                       # search (case-insensitive)
tlogs -20                         # last 20 matching entries
tlogs --raw                       # raw JSONL for jq or scripts
tlogs --help                      # all filters
```

## Web UI (`main.go`)

An optional single-binary local web app using only the Go standard library, with static assets embedded and loopback-only access by default. It reads and appends to the exact same `~/the-log.jsonl` file as `the-log.sh`.

```bash
go build && ./the-log
```

Open `http://127.0.0.1:8484` (override the listen address with `-addr`).

To keep it running from login with the included systemd user unit (`the-log.service`):

```bash
go install
systemctl --user enable --now ~/Projects/the-log/the-log.service
```
