---
description: "Every bunker.yaml field: servers, PostgreSQL databases, paths, SSH, local and S3 storage, age encryption keys, retention and validation rules."
---

# Configuring bunker.yaml

bunker reads one YAML file that describes your servers, what to back up from
each of them, and where the encrypted snapshots go.

- By default it loads `bunker.yaml` from the current directory. Use
  `-c <path>` (or `--config <path>`) on any command to load a different file.
- A leading `~` in any path field is expanded to your home directory.
- Unknown keys are an error. A typo such as `dbz:` or `known_host:` stops
  bunker with a parse error instead of being silently ignored.
- `bunker config check` checks a file without connecting anywhere: the YAML,
  the key file, SSH keys and `known_hosts`.
- ![](assets/images/agent-cat.webp) Servers in [agent mode](agent.md) have their own `agent.yaml` on the server.
- Secrets never go in this file: they come from
  [environment variables](#environment-variables).
- IPs in these docs (`192.0.2.x`, `198.51.100.x`, `203.0.113.x`) are reserved
  documentation addresses ([RFC 5737](https://datatracker.ietf.org/doc/html/rfc5737)),
  not real servers.

![bunker.yaml lives on your laptop and holds servers, storage, encryption, retention and status. agent.yaml lives on a server in agent mode and holds agent, backup, encryption.recipient and storage.s3. Secrets such as the S3 keys and BUNKER_NOTIFY_URL come from environment variables, never from either file.](assets/images/config.webp)

## Full example

Two servers, every field set or left to its default:

```yaml
servers:
  web-01:                          # the name used in commands
    host: 203.0.113.10
    ssh:
      user: bunker
      port: 22
      key: ~/.ssh/bunker_ed25519
      known_hosts: ~/.ssh/known_hosts
      connect_timeout: 10s         # give up on a host that does not answer
      keepalive_interval: 15s      # drop a server that freezes mid-backup
    backup:
      postgres:
        dbs: [shop_db, blog_db]    # several databases on one server
      paths:                       # several folders on one server
        - /var/www/shop/media
        - /var/www/blog/uploads
        - /etc/nginx

  db-01:
    host: db.example.com
    # no ssh block: every ssh field uses its default
    backup:
      postgres:
        dbs: [analytics]
        user: bunker_backup        # pg_dump -U bunker_backup
        host: 127.0.0.1            # pg_dump -h 127.0.0.1 (TCP, not the socket)
        port: 5432                 # pg_dump -p 5432

storage:
  dir: ~/backups                   # local copy
  s3:                              # offsite copy (optional)
    endpoint: https://s3.eu-central-1.amazonaws.com
    bucket: my-bunker
    region: eu-central-1           # optional
    prefix: prod/                  # optional

encryption:
  identity: ~/.config/bunker/key.txt
  # recipient: age1pq1...          # optional: back up with the public key only

retention:
  daily: 7
  weekly: 4
  monthly: 6

status:
  max_age: 36h                     # older than this, bunker status flags it

concurrency: 3
```

## Field reference

### servers

`servers` is a map. Each key is the server's name, which you pass to commands
such as `bunker backup run <name>` and `bunker backup verify <name> <snapshot>`.
It is also the folder name under `storage.dir`.

| Field | Type | Default | Notes |
|---|---|---|---|
| `host` | string |  | **required**; IP address or hostname to SSH into |
| `agent` | bool | `false` | ![](assets/images/agent-cat.webp) the server backs itself up with `bunker agent run`; see below |
| `ssh.user` | string | `root` | SSH login user |
| `ssh.port` | int | `22` | must be between 1 and 65535 |
| `ssh.key` | path | `~/.ssh/id_ed25519` | private key used to log in |
| `ssh.known_hosts` | path | `~/.ssh/known_hosts` | the server's host key must already be in this file |
| `ssh.connect_timeout` | duration | `10s` | how long to wait for the server to answer, for the TCP connect and again for the SSH handshake; write it with a unit (`30s`, `1m`), at least `1s` |
| `ssh.keepalive_interval` | duration | `15s` | how often a connected server is checked; after 3 checks in a row go unanswered the server is dropped; at least `1s` |
| `backup.postgres.dbs` | list of strings |  | databases to dump with `pg_dump -Fc`; see below |
| `backup.postgres.user` | string |  | passed as `pg_dump -U` |
| `backup.postgres.host` | string |  | passed as `pg_dump -h`; leave empty to use the local socket |
| `backup.postgres.port` | int |  | passed as `pg_dump -p` |
| `backup.paths` | list of paths |  | absolute folders or files on the server to archive with `tar`; see below |
| `max_age` | duration | `status.max_age` | overrides `status.max_age` for this server, e.g. `8d` for weekly backups |

Each server needs at least one entry in `backup.postgres.dbs` or in
`backup.paths`. It can have both.

`ssh.user` defaults to `root`. A dedicated user with read-only access, as in
[Getting Started](getting-started.md#3-set-up-a-dedicated-user-on-the-server),
is safer: set `ssh.user` to it.

A server that backs itself up with `bunker agent run` is only a name:

```yaml
servers:
  web-01:
    agent: true
```

It takes no `host`, `ssh` or `backup`: its `agent.yaml` on the server says what
to back up. `backup run` skips it (`--all` too), while `backup list`,
`backup verify`, `retention apply` and `status` read its snapshots from S3, so
`storage.s3` must point at the same bucket and prefix as its `agent.yaml`.

When `postgres.user`, `host` and `port` are left out, `pg_dump` connects
through the local Unix socket as the SSH user (peer auth). Set them when the
database role differs from the SSH user or listens only on TCP; the password
then comes from `~/.pgpass` on the server.

### storage

| Field | Type | Default | Notes |
|---|---|---|---|
| `storage.dir` | path | `~/backups` when no `storage` is set | local folder for snapshots; a relative path is resolved against the directory you run bunker from |
| `storage.s3.endpoint` | URL |  | **required** with `s3`; starts with `https://`, or `http://` for a local MinIO; no path |
| `storage.s3.bucket` | string |  | **required** with `s3`; must already exist; bunker never creates or deletes buckets |
| `storage.s3.region` | string | detected | only if your provider needs it |
| `storage.s3.prefix` | string | none | put snapshots under a folder, e.g. `prod/`, to share a bucket |

Where you set a location is where snapshots go. See [Storage](#storage-local-s3-or-both).

### encryption

| Field | Type | Default | Notes |
|---|---|---|---|
| `encryption.identity` | path | `~/.config/bunker/key.txt` | private key from `bunker keygen`; verify decrypts with it. Without `recipient`, its public key also encrypts backups. Can hold several keys, newest first (see `keygen --rotate`) |
| `encryption.recipient` | string | none | age public key: `age1pq1...` (post-quantum) or a classic `age1...` key. Backups are encrypted to it, so the private key is not needed on this machine. See [Public key only](#back-up-with-the-public-key-only) |

### retention

| Field | Type | Default | Notes |
|---|---|---|---|
| `retention.daily` | int | `7` | days to keep the newest snapshot of |
| `retention.weekly` | int | `4` | weeks (Monday to Sunday) to keep the newest snapshot of |
| `retention.monthly` | int | `6` | months to keep the newest snapshot of |

These are used by `bunker retention apply`. Setting a value to `0` means "use the
default". See [Retention](retention.md) for exactly how the policy decides.

### status

| Field | Type | Default | Notes |
|---|---|---|---|
| `status.max_age` | duration | `36h` | how old a server's newest snapshot may be before `bunker status` flags it |

A duration in days, hours or minutes, for example `36h`, `8d` or `1d12h`.
At the top it applies to every server; a server's own `max_age` wins:

```yaml
status:
  max_age: 36h        # every server: backed up daily

servers:
  archive-01:
    agent: true
    max_age: 8d       # this one: weekly
```

### concurrency

| Field | Type | Default | Notes |
|---|---|---|---|
| `concurrency` | int | `3` | how many servers `backup run` backs up at the same time; must be 1 or more |

## Multiple servers

Add one key per server under `servers`. Each server has its own SSH settings
and its own backup list:

```yaml
servers:
  web-01:
    host: 203.0.113.10
    ssh:
      user: bunker
    backup:
      paths: [/var/www/shop/media]

  web-02:
    host: 203.0.113.20
    ssh:
      user: bunker
    backup:
      postgres:
        dbs: [crm_db]
```

Back up one, several, or all of them:

```bash
bunker backup run web-01
bunker backup run web-01 web-02
bunker backup run --all
```

`--all` goes through the servers in alphabetical order by name. Use
`bunker server list` to see what is configured.

## Multiple paths on one server

List as many paths as you need under `backup.paths`. Each path becomes its own
encrypted archive in the snapshot, named after the path with `/` replaced by
`-`:

```yaml
backup:
  paths:
    - /var/www/shop/media
    - /var/www/blog/uploads
    - /etc/nginx
```

| Path on the server | File in the snapshot |
|---|---|
| `/var/www/shop/media` | `files/var-www-shop-media.tar.zst.age` |
| `/var/www/blog/uploads` | `files/var-www-blog-uploads.tar.zst.age` |
| `/etc/nginx` | `files/etc-nginx.tar.zst.age` |

On the server bunker runs `tar -C <parent> -cf - -- <name>`, so the archive
contains the folder itself (for example `media/...`), not the full path.

Things to watch for:

- Use absolute paths without a trailing slash: `/var/www/shop/media`, not
  `/var/www/shop/media/`.
- The SSH user needs read permission on every file inside each path.
- Two paths that differ only in `/` versus `-` map to the same file name
  (`/srv/a-b/c` and `/srv/a/b-c` both become `files/srv-a-b-c.tar.zst.age`),
  so the second would overwrite the first. Avoid listing both.

## Multiple databases on one server

Put every database in `dbs`. Each one is dumped separately to
`postgres/<db>.dump.zst.age`:

```yaml
backup:
  postgres:
    dbs: [shop_db, blog_db, analytics]
```

All databases on one server share the same `user`, `host` and `port`
overrides.

## Timeouts

A host that does not exist by name fails at once (`no such host`), and a
machine with port 22 closed fails at once (`connection refused`). A wrong IP,
a machine that is down, or a firewall that silently drops packets never
answers at all, so bunker waits `ssh.connect_timeout` (10s by default) and then
reports:

```
ssh root@203.0.113.99:22: no response after 10s (host down, wrong IP, or a firewall dropping packets)
```

The same timeout covers the SSH handshake: a port that accepts the connection
but has no SSH server behind it fails with `no SSH handshake within 10s`
instead of hanging. Other servers in the same run are not held up, and
`Ctrl-C` stops a pending connect immediately.

Raise it for servers on slow or distant links:

```yaml
servers:
  far-away:
    host: 198.51.100.7
    ssh:
      connect_timeout: 30s
```

### A server that freezes mid-backup

Once connected, bunker checks every `ssh.keepalive_interval` (15s by default)
that the server is still there. If 3 checks in a row get no answer, about a
minute with the default, the server is dropped, its partial snapshot is
deleted, and the run reports:

```
ssh root@203.0.113.10:22: server stopped responding (no answer for 45s)
```

A command that is simply slow, like `pg_dump` working through a large table,
is never cut off: the server answers the checks while the command is busy.
Only a host that has stopped answering (power loss, network gone) is dropped.

## Storage: local, S3 or both

| You set | Snapshots go to |
|---|---|
| `dir` | local disk |
| `s3` | S3 only, streamed straight to the bucket with no temp files |
| `dir` and `s3` | local disk, then uploaded to S3 |
| nothing | local disk, `~/backups` |

```yaml
storage:
  dir: ~/backups
  s3:
    endpoint: https://s3.eu-central-1.amazonaws.com
    bucket: my-bunker
```

Both copies use the same layout:

```
<dir>/<server>/<snapshot>/...
s3://<bucket>/<prefix><server>/<snapshot>/...
```

`manifest.json` is always written last, so a snapshot that stopped half way
never counts as complete, locally or in S3.

### S3 providers

Any S3-compatible service works:

| Provider | endpoint |
|---|---|
| AWS S3 | `https://s3.<region>.amazonaws.com` |
| Cloudflare R2 | `https://<account-id>.r2.cloudflarestorage.com` |
| Backblaze B2 | `https://s3.<region>.backblazeb2.com` |
| MinIO | `http://localhost:9000` |

### Credentials

Credentials never go in `bunker.yaml`. bunker reads them from the
environment:

```bash
export AWS_ACCESS_KEY_ID=...
export AWS_SECRET_ACCESS_KEY=...
export AWS_SESSION_TOKEN=...   # only for temporary credentials
```

For cron, put the `export` lines above in a file only you can read
(`chmod 600`), for example `~/.config/bunker/s3.env`, and load it in the job.
Cron starts in your home folder with a short `PATH`, so the job also changes to
the folder with `bunker.yaml` and calls bunker by its full path:

```bash
0 3 * * * cd ~/bunker && . ~/.config/bunker/s3.env && /usr/local/bin/bunker backup run --all
```

The key needs these permissions on the bucket: list, read and write objects,
and delete objects for `retention apply`. On AWS:

```json
{
  "Version": "2012-10-17",
  "Statement": [
    { "Effect": "Allow", "Action": ["s3:ListBucket", "s3:ListBucketMultipartUploads"], "Resource": "arn:aws:s3:::my-bunker" },
    { "Effect": "Allow", "Action": ["s3:GetObject", "s3:PutObject", "s3:DeleteObject", "s3:AbortMultipartUpload"], "Resource": "arn:aws:s3:::my-bunker/*" }
  ]
}
```

### If an upload fails

With `dir` and `s3`, the local snapshot is written first. If the upload to S3
then fails, the local snapshot is still complete and kept, the run exits with
code `1` so cron notices, and `bunker storage sync` uploads it later.

### Limits

- One artifact (one database dump or one path) can be up to 320 GiB in S3.
  Uploads are sent in 32 MiB parts, and bunker holds one part in memory per
  upload in progress.
- Add a lifecycle rule to the bucket that aborts incomplete multipart uploads
  after a day. bunker cleans up after a failed upload, but a crash or a lost
  network can leave parts behind, and providers charge for them.

## Back up with the public key only

The private key can read every backup. To keep it off the machine that runs
backups:

1. Run `bunker keygen` on your laptop. It prints the public key (`age1pq1...`).
   `bunker keygen --public` prints it again later.
2. On the backup machine, set only that:
   ```yaml
   encryption:
     recipient: age1pq1...
   ```
3. Run `backup verify` on the laptop, where the private key is. With S3 this
   is `backup verify <server> <snapshot> --remote`.

If the identity file also exists on the backup machine, it must contain a key
matching `recipient`, or `backup run` stops before connecting.

## Post-quantum keys

Since v0.6.0, `bunker keygen` creates post-quantum keys (`age1pq1...`).
Classic keys (`age1...`, without `pq`) still work, but a future quantum
computer could break them, and backups are kept for a long time. bunker warns
when it encrypts to one:

```
Encrypt to: age1ql3z7hjy54pw...n9aqmcac8p (classic, not post-quantum, from ~/.config/bunker/key.txt)
Warning: encrypting to a classic age key, which a future quantum computer could break: run 'bunker keygen --rotate' to switch to a post-quantum key
```

To switch:

1. On the machine with the private key: `bunker keygen --rotate`. It adds a
   new key and keeps the old one, so older snapshots still verify.
2. Copy the new public key (`bunker keygen --public`) into
   `encryption.recipient` of every `agent.yaml`, and of `bunker.yaml` if it
   is set there.
3. Run `bunker agent check` on each agent: the `WARN key` line is gone.

Old snapshots stay encrypted to the old key and are removed by retention as
usual. Keep the old key in the file until then.

## Environment variables

Settings that are secret, or belong to one shell rather than the file:

| Variable | Used for | See |
|---|---|---|
| `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY` | the S3 key | [Credentials](#credentials) |
| `AWS_SESSION_TOKEN` | only for temporary S3 credentials | [Credentials](#credentials) |
| `BUNKER_NOTIFY_URL` | where notifications go; it holds a token, so never in YAML | [Notifications](notifications.md) |
| `BUNKER_NO_HINTS` | `1` turns off the suggested next command | [Hints](COMMANDS.md#hints) |

## Validation rules

`bunker config check` reports all of these without running anything. bunker
refuses to start when:

- `servers` is empty
- a server has no `host`
- `ssh.port` is outside 1 to 65535
- `ssh.connect_timeout` or `ssh.keepalive_interval` is less than `1s`, or a
  number without a unit
- a server has neither `postgres.dbs` nor `paths`
- a database name or a path is an empty string
- `concurrency` is less than 1
- `max_age` (top or per server) is not more than zero, or not written like
  `36h` or `8d`
- `storage.s3` has no `endpoint` or `bucket`, or the endpoint has no
  `https://` / `http://` or contains a path
- `encryption.recipient` is not an age public key (`age1pq1...` or `age1...`)
- a server with `agent: true` also has `host`, `ssh` or `backup`, or
  `storage.s3` is not set
- the file contains a key bunker does not know
