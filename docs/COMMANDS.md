---
description: "Reference for every bunker command with examples: backup run, list, verify, restore, retention apply, storage sync, config check and keygen."
---

# Commands

Every command also has built-in help with the same examples:
`bunker <command> --help`.

## Global flags

| Flag | Default | Meaning |
|---|---|---|
| `-c, --config <path>` | `bunker.yaml` | config file to load |
| `-h, --help` | | help for any command |
| `-v, --version` | | print version |
| `--no-hints` | `false` | do not print the suggested next command |

Every command that reads config accepts `-c`. Paths inside the config support
`~` expansion.

### Hints

After `backup run --dry-run`, a single-server `backup run` (or its failed
upload), and a
`retention apply` preview that would delete something, bunker prints one
suggested next command, ready to paste:

```
Next: bunker backup verify my-vps 2026-10-08T13-32-59
```

Hints go to stderr and only appear in an interactive terminal, so cron jobs
and piped output never see them. If you passed `-c`, the hint keeps it. Turn
hints off with `--no-hints` or by setting `BUNKER_NO_HINTS=1`.

---

## Command list

| Command | Purpose |
|---|---|
| [`bunker version`](#version) | print version |
| [<code>bunker keygen [--force &#124; --public]</code>](#keygen) | generate the age encryption identity, or print its public key |
| [`bunker config check [file]`](#config-check) | check bunker.yaml or agent.yaml offline, with the files it points to |
| [`bunker server list`](#server-list) | show configured servers |
| [`bunker backup run [server...]`](#backup-run) | run a backup |
| [`bunker backup list [server...]`](#backup-list) | list stored snapshots |
| [`bunker backup verify <server> <snapshot>`](#backup-verify) | verify a snapshot's checksums, archive integrity and decryption |
| [<code>bunker backup restore &lt;server&gt; &lt;snapshot&#124;latest&gt; --to &lt;dir&gt;</code>](#backup-restore) | decrypt a snapshot into a local folder, or stream one artifact with `--stdout` |
| [`bunker retention apply [server...]`](#retention-apply) | preview, or with `--yes` delete, snapshots the retention policy drops |
| [`bunker storage sync [server...]`](#storage-sync) | upload local snapshots that are missing from S3 |
| [`bunker status [server...]`](#status) | each server's latest snapshot and its agent's last run |
| [`bunker agent run`](#agent-run) | on a server: back it up and push to S3 |
| [`bunker agent check`](#agent-check) | on a server: confirm the agent can reach every database, path and S3 |
| [`bunker agent install`](#agent-install) | on a server: schedule the agent with a systemd timer or cron |
| [`bunker agent uninstall`](#agent-uninstall) | on a server: remove that schedule |
| `bunker completion <shell>` | generate a shell completion script |
| `bunker help [command]` | help for any command |

---

## version

Print the bunker version. Same as `bunker --version`.

```bash
bunker version
```

No flags.

```
bunker v0.7.0
```

---

## keygen

Create the post-quantum age keypair that encrypts every backup.

```bash
# first-time setup
bunker keygen

# print the public key, for encryption.recipient
bunker keygen --public

# switch to a new key, keeping the old one for older snapshots
bunker keygen --rotate

# throw the old key away (old snapshots can no longer be decrypted)
bunker keygen --force
```

| Flag | Default | Meaning |
|---|---|---|
| `--rotate` | `false` | add a new post-quantum key at the top of the file, keeping the older keys |
| `--public` | `false` | print only the public key of the newest key |
| `--force` | `false` | replace the whole file, old keys included |

```
generated age identity at /home/you/.config/bunker/key.txt
public key: age1pq1kq7v3xs4jmz8...(about 1,960 characters)
```

`--public` prints just the key, so you can copy it into `encryption.recipient`.

With `--rotate`:

```
added a new post-quantum key at the top of /home/you/.config/bunker/key.txt
kept 1 older key(s), so older snapshots still verify
public key: age1pq15x3uneqv2wpl...

New backups from this machine use the new key. Agents keep using the old one
until you put this public key in encryption.recipient of each agent.yaml,
and in bunker.yaml if encryption.recipient is set there.
```

Notes:

- New keys are post-quantum (`age1pq1...`), the type age recommends since
  v1.4.0. Their public key is about 1,960 characters, which is normal. Other
  commands print it shortened, like `age1pq1kq7v3xs4j...0wqmhd9l5c`.
- The key file can hold several keys, newest first. New backups use the
  newest one, and `backup verify` picks the key each snapshot was made with.
  See [Post-quantum keys](configuration.md#post-quantum-keys) to switch from a
  classic key.
- Without `--force`, an existing identity is never overwritten. `--force`
  also replaces a key file that cannot be read.
- **`--force` makes every existing snapshot undecryptable.** The private key is
  not stored anywhere else. Use `--rotate` to change keys.
- `keygen` writes to `encryption.identity` from `bunker.yaml`, with mode
  `0600` inside a `0700` directory. Without a `bunker.yaml` it uses the default
  `~/.config/bunker/key.txt`, so the key can be made first. A file named with
  `-c` must exist.

---

## config check

Check a config file before using it, without connecting anywhere.

```bash
# the bunker.yaml in use
bunker config check

# an agent.yaml, before copying it to the server
bunker config check agent.yaml
```

A file with a top-level `agent:` block is checked as an `agent.yaml`, any
other as a `bunker.yaml`. Without a file, the `-c` config is checked.

```
Checking bunker.yaml (bunker.yaml)

  OK    yaml       valid: 3 server(s) (2 over SSH, 1 agent)
  OK    key        ~/.config/bunker/key.txt: 2 key(s), newest post-quantum
  OK    recipient  encrypts to age1pq1kq7v3xs4j...0wqmhd9l5c (post-quantum)
  OK    storage    /var/backups/bunker exists
  WARN  s3         s3://bunker/: AWS_ACCESS_KEY_ID and AWS_SECRET_ACCESS_KEY are not set in this shell, so S3 commands will fail here
  FAIL  db-02      ssh key: open /home/you/.ssh/db02: no such file or directory
  OK    web-01     ssh key bunker_ed25519 readable, 203.0.113.10:22 in known_hosts
  OK    web-02     agent server: its agent.yaml on the server says what to back up

Error: 1 check(s) failed
```

| Check | bunker.yaml | agent.yaml |
|---|---|---|
| yaml | fields and rules | fields and rules |
| key | the identity file exists, parses, and is not readable by others | - |
| recipient | matches a key in the identity file; warns on a classic key | warns on a classic key |
| storage | `storage.dir` exists, or will be created by the first backup | - |
| s3 | credentials are set in the environment | the location |
| each server | its SSH key parses (no passphrase), its host is in known_hosts | - |

Notes:

- **Never connects** over SSH or to S3 and never writes. S3 credentials are
  only checked to be set, not tested.
- Exit code `1` if any check fails; warnings do not fail.
- For an `agent.yaml`, databases, paths and S3 can only be tested on the
  server: run [`agent check`](#agent-check) there.
- A host missing from known_hosts is a warning: connect once with `ssh` to add
  it after checking its fingerprint.

---

## server list

Show every configured server, sorted by name, after defaults are applied.

```bash
bunker server list

# a different config file
bunker -c prod.yaml server list
```

No flags.

```
NAME    HOST          SSH                DB                PATHS
my-vps  203.0.113.10  bunker (port 22)   mydb              /var/www/my-project/uploads
web-01  203.0.113.20  root (port 22)     shop_db, blog_db  -
```

Notes:

- `DB` lists `backup.postgres.dbs`, `PATHS` lists `backup.paths`; `-` means
  none.
- Servers with `agent: true` show `agent` as their host: what they back up is
  in `agent.yaml` on the server.
- Reads the config only and connects to nothing, so it is the first thing to
  run when a config is wrong.

---

## backup run

Take a new snapshot of one or more servers.

```bash
# preview what would be backed up, no SSH
bunker backup run my-vps --dry-run

# back up one server
bunker backup run my-vps

# back up every server (agents back themselves up)
bunker backup run --all
```

| Flag | Default | Meaning |
|---|---|---|
| `--all` | `false` | back up every configured server, except those with `agent: true` |
| `--dry-run` | `false` | print the plan and exit: no SSH, no writes |

Dry run:

```
Backup plan (1 server):
  my-vps (203.0.113.10)
    - postgres/mydb                            pg_dump | zstd | age
    - files/var/www/my-project/uploads         tar | zstd | age

Storage: /home/you/backups
Encrypt to: age1pq1kq7v3xs4j...0wqmhd9l5c (post-quantum, from /home/you/.config/bunker/key.txt)
```

Real run in a terminal: a live table, one row per server, redrawn in place
(on stderr):

```
✓ my-vps       done                        2 artifacts  53.0 MB  8.1s
⟳ web-01       files/var/www/shop/media    2/3                   3.2s
○ web-02       waiting
✗ db-01        failed: ssh: dial tcp 192.0.2.5:22: connection refused  1s
```

Real run from cron or a pipe: one line per event (on stdout), prefixed with the
server, so the log stays readable when servers run in parallel:

```
[my-vps] connecting 203.0.113.10
[web-01] connecting 203.0.113.20
[my-vps] ok postgres/mydb 41.0 MB 6.2s
[db-01] FAILED: ssh: dial tcp 192.0.2.5:22: connection refused
[my-vps] ok files/var/www/my-project/uploads 12.0 MB 1.8s
[my-vps] snapshot 2026-10-17T09-12-03 (53.0 MB) in 8.1s
```

Both end with a summary:

```
3/4 backed up in 12.3s
  ✓ my-vps       2026-10-17T09-12-03  53.0 MB
  ✓ web-01       2026-10-17T09-12-04  20.0 MB
  ✓ web-02       2026-10-17T09-12-09  7.0 MB
  ✗ db-01        ssh: dial tcp 192.0.2.5:22: connection refused
```

Notes:

- On the server bunker only runs `pg_dump -Fc` and `tar -cf -` and reads their
  output. Compression, encryption and the SHA-256 checksums happen on your
  machine.
- Up to `concurrency` servers (from `bunker.yaml`, default 3) are backed up at
  the same time. Within one server, databases go first, then paths, in config
  order.
- Every server is attempted. A failure is reported in the summary and does not
  stop the others.
- A server that does not answer fails after `ssh.connect_timeout` (10s by
  default), and one that freezes mid-backup is dropped after about a minute,
  instead of hanging the run. See [Timeouts](configuration.md#timeouts).
- With `storage.s3` set, each snapshot is uploaded too: streamed straight to
  the bucket when S3 is the only store, or copied after the local snapshot is
  written when both are set. The table shows `uploading to s3 2/3`. See
  [Storage](configuration.md#storage-local-s3-or-both).
- The bucket and credentials are checked before any server is contacted.
- Exit code `0` when every server succeeded, `1` if any failed, so cron or a
  monitor can alert on it. A failed upload also exits `1`, but the local
  snapshot is complete and kept: run `bunker storage sync` to upload it.
- `Ctrl-C` (or SIGTERM) stops at once, even in the middle of a transfer,
  closes the SSH connections and deletes the partial
  snapshots, so a half-written snapshot never looks complete. Servers that had
  not started yet show as `cancelled`.
- Naming the same server twice backs it up once.
- `--all` cannot be combined with server names, and running with neither is an
  error.

---

## backup list

List stored snapshots, newest first. With no server names, every configured
server is listed.

```bash
# every configured server
bunker backup list

# one or more servers
bunker backup list my-vps web-01
```

No flags.

```
my-vps (3 snapshots, 84.0 MB)
  SNAPSHOT             CREATED (UTC)        ARTIFACTS  SIZE    STATUS
  2026-10-17T09-12-03  2026-10-17 09:12:03  2          42.0 MB  complete
  2026-10-16T09-10-00  2026-10-16 09:10:00  2          42.0 MB  complete
  2026-10-15T09-00-11  -                    -          -       no manifest

web-01: no snapshots
```

With both `storage.dir` and `storage.s3`, the STATUS column becomes one column
per store, so you can see where each snapshot is:

```
my-vps (3 snapshots, 126.0 MB)
  SNAPSHOT             CREATED (UTC)        ARTIFACTS  SIZE    LOCAL     S3
  2026-10-17T09-12-03  2026-10-17 09:12:03  2          42.0 MB  complete  complete
  2026-10-16T09-10-00  2026-10-16 09:10:00  2          42.0 MB  complete  -
  2026-10-01T09-00-00  2026-10-01 09:00:00  2          42.0 MB  -         complete
```

| Status | Meaning |
|---|---|
| `complete` | `manifest.json` is present and valid. This does not mean verified; run `bunker backup verify` for that. |
| `no manifest` | the folder has no manifest, usually left by a run that was killed before it finished |
| `bad manifest` | a manifest exists but cannot be read or is missing fields |

Notes:

- Never connects over SSH and needs no key. With S3, it reads the bucket.
- The size in the header adds up complete snapshots only.

---

## backup verify

Prove a stored snapshot is intact and readable.

```bash
# find a snapshot, then verify it
bunker backup list my-vps
bunker backup verify my-vps 2026-10-17T09-12-03

# check the S3 copy instead of the local one
bunker backup verify my-vps 2026-10-17T09-12-03 --remote
```

| Flag | Default | Meaning |
|---|---|---|
| `--remote` | `false` | verify the copy in S3 when storage has both `dir` and `s3` |

```
Verifying my-vps/2026-10-17T09-12-03
  manifest recipient  age1pq1kq7v3xs4j...0wqmhd9l5c (post-quantum)
  local identity      age1pq1kq7v3xs4j...0wqmhd9l5c
  ARTIFACT                                      SIZE    SHA256  DECRYPT
  postgres/mydb.dump.zst.age                    41.0 MB  ok      ok
  files/var-www-my-project-uploads.tar.zst.age  12.0 MB  ok      ok

  verified 2/2 artifact(s) - 2026-10-17T09-12-03 OK
```

Each artifact goes through three checks:

| Check | Meaning |
|---|---|
| size | the file exists and its length matches the manifest |
| SHA-256 | the stored file's hash matches the manifest |
| decrypt | it decrypts with your identity and fully decompresses |

Notes:

- Exit code `0` only when every check passes. Otherwise one reason line is
  printed per failed artifact and the exit code is `1`.
- **`NO KEY` is not corruption.** It means the snapshot was encrypted to a
  different public key than your current identity (for example after
  `keygen --force`). Size and SHA-256 are still checked; only decrypt is
  skipped.
- Reads the local copy, or S3 when it is the only store. An S3 snapshot is
  streamed and checked as it downloads, never saved to disk.
- Every artifact is read once: size, SHA-256 and decryption are checked in the
  same pass.
- Never connects over SSH and never writes anything.

---

## backup restore

Get the data back from a snapshot as plain files.

```bash
# everything from the newest snapshot
bunker backup restore my-vps latest --to ./restore

# one database from a given snapshot
bunker backup list my-vps
bunker backup restore my-vps 2026-10-17T09-12-03 --to ./restore --only postgres/mydb

# the S3 copy instead of the local one
bunker backup restore my-vps latest --to ./restore --remote

# stream one database into a new database on the server
ssh admin@my-vps 'createdb mydb_restored'
bunker backup restore my-vps latest --only postgres/mydb --stdout \
  | ssh admin@my-vps 'pg_restore -d mydb_restored'
```

| Flag | Default | Meaning |
|---|---|---|
| `--to` | | folder to restore into; must not exist or be empty |
| `--stdout` | `false` | stream one artifact (picked with `--only`) to stdout, for a pipe |
| `--only` | all | restore only this artifact ID, for example `postgres/mydb`; repeatable with `--to`, exactly one with `--stdout` |
| `--remote` | `false` | restore the copy in S3 when storage has both `dir` and `s3` |

One of `--to` or `--stdout` is required.

```
Restoring my-vps/2026-10-17T09-12-03 from /var/backups/bunker into ./restore
  OK  postgres/mydb                     41.0 MB  restore/postgres/mydb.dump
  OK  files/var/www/my-project/uploads  12.0 MB  restore/files/var-www-my-project-uploads.tar

Restored 2 of 2 artifact(s). The files are not encrypted: delete them when done.

To put them back, copy them to the server and run there with admin rights:
  pg_restore -d <database> mydb.dump
  sudo tar -xpf var-www-my-project-uploads.tar -C /var/www/my-project
```

| File | What it is |
|---|---|
| `postgres/<db>.dump` | `pg_dump` custom format, for `pg_restore` |
| `files/<path>.tar` | the tar made on the server, not extracted, so owners and permissions survive `tar -xpf` |

### Streaming with --stdout

`--stdout` skips the folder: one artifact is decrypted straight into a pipe,
so no plain file is written anywhere. The admin's own SSH does the writing.

```bash
# a folder, unpacked on the server
bunker backup restore my-vps latest --only files/var/www/my-project/uploads --stdout \
  | ssh admin@my-vps 'sudo tar -xpf - -C /var/www/my-project'

# a quick restore drill on this machine
createdb drill
bunker backup restore my-vps latest --only postgres/mydb --stdout | pg_restore -d drill
```

A stream cannot be checked before it is used. Corrupt data never comes out
(age checks every chunk first), but a failure part way stops the stream after
some data was already sent. bunker then exits `1` and says how much went out.
So:

- restore into a **new** database, not over a live one
- run `verify` first for anything important, or use `--to`
- use `set -o pipefail` so a failed restore fails the whole pipe

Messages go to stderr, so they never mix into the data. bunker refuses
`--stdout` when stdout is a terminal.

Notes:

- **bunker never writes to servers.** Restore gives back files; putting them
  back needs admin rights on the server and is done by a person.
- Each artifact is checked like in `verify` (size, SHA-256, decryption) and
  only kept when every check passes. A failed artifact leaves no file and the
  exit code is `1`.
- The files are not encrypted. The folder is `0700` and the files `0600`;
  delete them when done.
- `latest` is the newest complete snapshot in the store being read.
- `pg_restore -d <database>` leaves the target to you: restoring over a live
  database should be a deliberate choice.
- The SIZE column is the stored, encrypted size, as in `verify` and `list`.
  The restored files are larger.
- Never connects over SSH.

---

## retention apply

Apply the retention policy to stored snapshots.

```bash
# preview every server
bunker retention apply

# delete what the policy drops for one server
bunker retention apply my-vps --yes
```

| Flag | Default | Meaning |
|---|---|---|
| `--yes` | `false` | actually delete; without it nothing is removed |

```
Policy: daily 7, weekly 4, monthly 6

my-vps: keep 4, delete 1
  SNAPSHOT             SIZE    ACTION  WHY
  2026-10-17T18-00-00  42.0 MB  keep    daily 1, weekly 1, monthly 1
  2026-10-17T06-00-00  42.0 MB  delete
  2026-10-16T09-00-00  42.0 MB  keep    daily 2

Preview only: 1 snapshot(s), 42.0 MB would be deleted. Nothing was removed.
```

Notes:

- The newest snapshot is always kept.
- A snapshot without `manifest.json` that is more than a day old is a run that
  never finished (a crash, or an agent that cannot delete its own leftovers)
  and is deleted with `--yes`. A younger one may still be running and is
  shown as `skip`.
- A snapshot whose manifest is corrupt is shown as `skip` and never deleted,
  so you can look at it first.
- With both local and S3 storage, each snapshot is decided once and deleted
  from both. A snapshot that exists in only one place still counts.
- See [Retention](retention.md) for exactly how the policy decides.

---

## storage sync

Upload local snapshots that S3 does not have yet, for example after an upload
failed or after adding `storage.s3` to an existing setup.

```bash
# every configured server
bunker storage sync

# one server
bunker storage sync my-vps
```

No flags.

```
Syncing /home/you/backups -> s3://my-bunker/prod/

my-vps
  SNAPSHOT             SIZE    ACTION
  2026-10-17T09-12-03  42.0 MB  uploaded
  2026-10-16T09-10-00  42.0 MB  already in s3
  2026-10-15T09-00-11  -       skip (local no manifest)

Uploaded 1 snapshot(s), 42.0 MB.
```

Notes:

- Needs both `storage.dir` and `storage.s3`.
- Artifacts are uploaded first and `manifest.json` last, so a copy only counts
  once it is whole. A failed copy is removed from S3.
- Snapshots without a valid local manifest are skipped.
- Exit code `1` if any upload failed.

---

## status

One row per server: its newest complete snapshot, and for servers with
`agent: true` the result of the agent's last run, read from S3. Nothing on the
servers is contacted.

```bash
# every server
bunker status

# some servers
bunker status web-01 db-02
```

| Flag | Default | Meaning |
|---|---|---|
| `--notify` | `false` | send a message when a server's state changes; see [notifications](notifications.md) |

```
SERVER  MODE   LAST SNAPSHOT        AGE       SIZE       LAST RUN
db-02   pull   2026-11-22T09-12-03  20m       42.0 MB    -
web-01  agent  2026-11-22T03-00-00  6h        161.6 MB   ok 6h ago
web-02  agent  2026-11-19T03-00-00  3d6h !    80.0 MB    ok 3d6h ago

Error: 1 server(s) need attention: web-02 (no snapshot newer than 36h)
```

Notes:

- Exit code `1` when a server needs attention: it has no complete snapshot,
  its newest one is older than `max_age` (default `36h`, marked `!` under
  `AGE`), or its agent's last run failed. The error line names each server and
  why. Run it from cron to get told.
- Set `max_age` per server for ones backed up less often; see
  [configuration](configuration.md#status).
- `no report yet` means the agent has not finished a run.
- Pull servers show `-` under `LAST RUN`: the snapshot age says it all.
- With `--notify`, a failed send is only a warning: the exit code stays the
  same.

---

## agent run

![](assets/images/agent-cat.webp) Runs on the server itself: back up the databases and paths in `agent.yaml`,
encrypt with the public key and upload the snapshot to S3. It runs once and
exits: schedule it with a systemd timer or cron on the server. See
[Agent mode](agent.md) to set it up.

```bash
# one backup now (config: /etc/bunker/agent.yaml)
bunker agent run

# another config file
bunker agent run -c ./agent.yaml
```

No flags.

```
2026-11-22T03:00:00Z web-01: backup started
2026-11-22T03:00:00Z web-01: [1/2] postgres/shop-postgres/app
2026-11-22T03:00:04Z web-01: [1/2] postgres/shop-postgres/app done, 41.2 MB in 3.9s
2026-11-22T03:00:04Z web-01: [2/2] files/data/shop/uploads
2026-11-22T03:00:09Z web-01: [2/2] files/data/shop/uploads done, 120.4 MB in 5.1s
2026-11-22T03:00:09Z web-01: snapshot 2026-11-22T03-00-00 complete: 2 artifact(s), 161.6 MB in 9.2s
```

Notes:

- The agent needs `encryption.recipient` and `storage.s3`. It refuses a
  private key and local storage.
- After every run it writes `<name>/status.json` to S3 with the result.
- Verify, retention and restore run on your laptop, never on the agent.
- Exit code `1` if the backup failed.

---

## agent check

![](assets/images/agent-cat.webp) Confirms a server is ready for the agent, without taking a backup. Run it as
the same user, or in the same container, as the agent, so it reads the same
`agent.env`.

```bash
# host agent: as the bunker user, with agent.env
sudo systemd-run --pipe --wait -p User=bunker \
  -p EnvironmentFile=/etc/bunker/agent.env /usr/local/bin/bunker agent check

# container agent, in /opt/bunker-agent
docker compose run --rm bunker-agent agent check
```

No flags.

```
Checking /etc/bunker/agent.yaml (agent web-01)

  OK    config    valid; encrypts to age1pq1kq7v3xs4j...0wqmhd9l5c (post-quantum)
  OK    user      bunker (uid 997)
  OK    pg_dump   pg_dump (PostgreSQL) 18.1
  OK    postgres  shop-postgres/app
  FAIL  postgres  blog-db/app: pg_dump exit 1: password authentication failed for user "bunker"
  WARN  pgpass    /run/secrets/pgpass is readable by others (0644): pg_dump ignores it; chmod 600 /run/secrets/pgpass
  OK    path      /data/shop/uploads (1203 file(s))
  OK    s3        uploaded s3://my-bunker/prod/web-01/check.json
  OK    notify    test message sent to telegram

Error: 1 check(s) failed
```

| Check | What it does |
|---|---|
| config | `agent.yaml` is valid; shows the public key backups are encrypted to |
| user | warns when running as root |
| pg_dump | found on `PATH`, with its version |
| postgres | logs in to each database with `pg_dump --schema-only`: same login as a backup, no data read |
| pgpass | when `PGPASSFILE` or `~/.pgpass` is used: warns if others can read it, since `pg_dump` then ignores it |
| path | every file under the path can be read |
| s3 | uploads `<name>/check.json`, proving the upload key works |
| notify | when `BUNKER_NOTIFY_URL` is set: sends a test message. A problem is a warning, never a failure |

Notes:

- Exit code `1` if any check fails. Warnings do not fail.
- `check.json` is overwritten by the next check. The agent's upload-only key
  cannot delete it, and bunker ignores it everywhere else.

---

## agent install

![](assets/images/agent-cat.webp) Schedules the agent, and does nothing else: it writes a systemd service and
timer (host agent) or a cron file (container agent). Users, permissions,
`agent.yaml` and `agent.env` are yours to set up first; see
[Agent mode](agent.md).

```bash
# host agent, every day at 03:00
sudo bunker agent install

# another time, and see the files first
sudo bunker agent install --at 01:30 --dry-run

# container agent in /opt/bunker-agent
sudo bunker agent install --docker /opt/bunker-agent
```

| Flag | Default | Meaning |
|---|---|---|
| `--at` | `03:00` | daily time, server local time |
| `--user` | `bunker` | user the backup runs as (host agent); must exist |
| `--docker` | | schedule the container agent in this folder with cron |
| `--dry-run` | `false` | print the files and commands, change nothing |
| `--force` | `false` | replace an existing service, timer or cron file |

```
Config /etc/bunker/agent.yaml: ok (agent web-01)
wrote /etc/systemd/system/bunker-agent.service
wrote /etc/systemd/system/bunker-agent.timer
ran systemctl daemon-reload
ran systemctl enable --now bunker-agent.timer

NEXT                        LEFT     LAST  PASSED  UNIT                ACTIVATES
Tue 2026-11-24 03:04:12 UTC 9h left  -     -       bunker-agent.timer  bunker-agent.service

Run one now to test: sudo systemctl start bunker-agent && journalctl -u bunker-agent
```

| Mode | Writes | Runs |
|---|---|---|
| host | `/etc/systemd/system/bunker-agent.service` and `.timer` | `systemctl daemon-reload`, `systemctl enable --now bunker-agent.timer` |
| `--docker <dir>` | `/etc/cron.d/bunker-agent` | nothing |

Notes:

- `agent.yaml` is checked first (`-c`, or `/etc/bunker/agent.yaml`; with
  `--docker`, `<dir>/agent.yaml`). A broken config writes nothing.
- The service runs this bunker binary with that config and reads `agent.env`
  from the same folder.
- The timer adds up to 10 minutes of random delay, so servers do not all
  upload at once, and catches up on a run missed while the server was off.
- The files are plain systemd and cron files. Edit them for any other
  schedule.
- Needs root, except with `--dry-run`. Hosts without systemd: use cron (see
  [Agent mode](agent.md)).

---

## agent uninstall

![](assets/images/agent-cat.webp) Undoes `agent install`: disables the timer and removes
`bunker-agent.service`, `bunker-agent.timer` and `/etc/cron.d/bunker-agent`,
whichever exist.

```bash
sudo bunker agent uninstall

# see what it would remove
bunker agent uninstall --dry-run
```

| Flag | Default | Meaning |
|---|---|---|
| `--dry-run` | `false` | print what would be removed, change nothing |

Notes:

- `agent.yaml`, `agent.env` and the snapshots in S3 are not touched.
- Running it again when nothing is installed is fine.
- Needs root, except with `--dry-run`.
