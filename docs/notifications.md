---
description: "Get a message when a backup fails or stops, from the agent or from bunker status, with the notify URL kept secret and never printed."
---

# Notifications

bunker can send a message, to Telegram for now, when a backup fails or stops.
It is optional: without `BUNKER_NOTIFY_URL` nothing is sent, and a failed send never
fails a backup or changes an exit code.

| Sent by | When |
|---|---|
| the agent | right after a failed run |
| `bunker status --notify` | a server gets a new problem, once a day while it stays, and when it is OK again |

![The agent sends a message right after a failed run. bunker status --notify, run hourly from cron on an always-on machine, sends one for a new problem, a daily reminder while it stays, and when it is OK again.](assets/images/notify.webp)

## :fontawesome-brands-telegram: Set up Telegram

1. In Telegram, open **@BotFather** and send `/newbot`. It replies with a
   token like `123456:ABC-DEF...`. Make a bot only for bunker.
2. Send your new bot any message.
3. Open `https://api.telegram.org/bot<token>/getUpdates` in a browser and copy
   the number under `chat` → `id`.
4. Put both in one URL:

    ```bash
    BUNKER_NOTIFY_URL=https://api.telegram.org/bot<token>/sendMessage?chat_id=<id>
    ```

## From the agent

Add the line to `agent.env`, next to the S3 key. Then check it the way the
agent runs, so `agent.env` is read (see [Agent mode](agent.md)):

```bash
# host agent
sudo systemd-run --pipe --wait -p User=bunker \
  -p EnvironmentFile=/etc/bunker/agent.env /usr/local/bin/bunker agent check

# container agent, in /opt/bunker-agent
docker compose run --rm bunker-agent agent check
```

The check sends a test message and prints:

```
  OK    notify  test message sent to telegram
```

A failed run sends:

```
bunker: backup of web-01 failed
pg_dump exit 1: connection to server at "shop-postgres" failed
2026-12-11 04:00 UTC
```

## From bunker status

On a machine that is always on, run status from cron. Cron does not read
your shell's environment, so set the URL at the top of the crontab
(`crontab -e`), together with the S3 keys if `storage.s3` is set. Cron also
has a short `PATH`, so call bunker by its full path:

```bash
BUNKER_NOTIFY_URL=https://api.telegram.org/bot<token>/sendMessage?chat_id=<id>
AWS_ACCESS_KEY_ID=...
AWS_SECRET_ACCESS_KEY=...
0 * * * *  /usr/local/bin/bunker -c /etc/bunker/bunker.yaml status --notify
```

The crontab then holds secrets: keep it to your own user, and use S3 keys
that can only read.

```
bunker: 2 server(s) need attention
- web-01: last agent run failed: FAILED 3h ago: pg_dump exit 1, newest snapshot 1d3h old
- db-02: no snapshot newer than 36h, newest snapshot 2d4h old
```

When a problem clears:

```
bunker: OK again: db-02
```

What was sent is kept in `~/.local/state/bunker/notify.json` (under
`$XDG_STATE_HOME` if that is set), so an hourly run does not repeat the same
message. This also catches an agent that
stopped running, which the agent itself cannot report.

## Keep the URL secret

- It holds the bot token: anyone with it can post to your chat and read
  messages sent to the bot.
- Set it only in the environment (`agent.env`, or the crontab), never in
  `bunker.yaml` or `agent.yaml`. bunker never prints it, not even in errors.
- If a server holding it is compromised, revoke the token in @BotFather
  (`/revoke`) and put the new one in the URL.
- Messages hold server names and short errors only.

## Limits

- Only Telegram for now. Discord, Slack and plain text (ntfy) are planned.
- An agent cannot report a run that never started (server down, timer
  removed): `status --notify` on another machine catches that.
- A status message comes as late as the cron interval.
