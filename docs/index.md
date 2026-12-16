---
description: "Open-source backup tool for your servers: encrypted, verified PostgreSQL and file backups over SSH or from an agent, to local disk or S3."
---

<p align="center">
  <img src="assets/images/bunker-black.png#only-light" alt="bunker logo" width="160">
  <img src="assets/images/bunker-white.png#only-dark" alt="bunker logo" width="160">
</p>

# bunker

**A backup orchestrator for your fleet of servers.** One binary on your machine
pulls encrypted, verified backups from all of them over SSH. Nothing to install
on the servers: an [agent](agent.md) is optional.

![bunker pulls databases and files from many servers to one machine, then compresses, encrypts and checksums them](assets/images/cover.webp)

bunker backs up your databases and files from every server in one run. It does
not reinvent backup tools. It orchestrates them and handles the rest: many
servers in parallel, timeouts, encryption, verification and retention.

By default bunker pulls from your servers over SSH. Optionally, a server can
run bunker as an [agent](agent.md) and push to S3 by itself:
nothing logs in, and no machine of yours has to be on. A failed or stopped
backup can notify you: see [notifications](notifications.md).

## What you get

- **Backup:** every server in one run, with read-only access, or by an agent ![](assets/images/agent-cat.webp) on the server
- **Storage:** local disk, any S3-compatible bucket, or both
- **Encryption:** post-quantum, before anything is stored
- **Verify:** proof each backup opens, not just that it exists
- **Restore:** your data back as files, or streamed into the server
- **Notify:** a message when a backup fails or stops
- **Retention:** old backups pruned daily, weekly and monthly

## How it works

1. Run a read-only command on the server (`pg_dump -Fc` or `tar`).
2. Stream it through zstd and age into a file on your machine.
3. Record each file's SHA-256 in `manifest.json`. Without it, the snapshot is
   incomplete.

```
~/backups/
  my-vps/
    2026-10-17T09-12-03/
      manifest.json
      postgres/mydb.dump.zst.age
      files/var-www-uploads.tar.zst.age
```

## Quickstart

```bash
bunker keygen                       # create the encryption key once
# edit bunker.yaml: one server, a database or a path
bunker config check                 # check it, offline
bunker backup run my-vps            # take a snapshot
bunker backup verify my-vps 2026-10-17T09-12-03   # prove it is readable
bunker backup restore my-vps latest --to ./restore  # get the data back
```

Today: PostgreSQL and files, to local disk, S3 or both, with notifications
when a backup fails or stops. Next: more databases.

## Docs

- [Getting Started](getting-started.md) - install and your first backup
- [Configuration](configuration.md) - every `bunker.yaml` field
- [Retention](retention.md) - pruning old snapshots
- [Agent mode](agent.md) - servers that back up on their own
- [Notifications](notifications.md) - a message when a backup fails or stops
- [Commands](COMMANDS.md) - full command reference
- [Roadmap](roadmap.md) - what is done and what is next
