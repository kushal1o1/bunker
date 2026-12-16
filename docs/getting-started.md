---
description: "Install bunker, create an encryption key, set up a read-only server user, then take, verify and restore your first encrypted backup."
---

# Getting Started

## 1. Install

bunker is a single binary with no dependencies. It runs on your machine and
pulls from your servers over SSH, so nothing is installed on them. A server can
also run it as an [agent](agent.md) and back up on its own.

### Prebuilt binary

Every [release](https://github.com/kushal1o1/bunker/releases) has these files:

| System | File |
|---|---|
| :fontawesome-brands-linux: Linux, x86_64 | `bunker-linux-amd64` |
| :fontawesome-brands-linux: Linux, ARM64 (Raspberry Pi 4/5, Graviton) | `bunker-linux-arm64` |
| :fontawesome-brands-apple: macOS, Intel | `bunker-darwin-amd64` |
| :fontawesome-brands-apple: macOS, Apple Silicon (M1 and later) | `bunker-darwin-arm64` |
| :fontawesome-brands-windows: Windows, x86_64 | `bunker-windows-amd64.exe` |

Not sure which one? Run `uname -sm`: `x86_64` means amd64, `aarch64` or
`arm64` means arm64.

**:fontawesome-brands-linux: Linux**

```bash
FILE=bunker-linux-amd64    # or bunker-linux-arm64
curl -LO https://github.com/kushal1o1/bunker/releases/latest/download/$FILE
curl -LO https://github.com/kushal1o1/bunker/releases/latest/download/checksums.txt
sha256sum --check --ignore-missing checksums.txt    # must print: OK
chmod +x $FILE
sudo mv $FILE /usr/local/bin/bunker
```

**:fontawesome-brands-apple: macOS**

```bash
FILE=bunker-darwin-arm64   # or bunker-darwin-amd64 on Intel
curl -LO https://github.com/kushal1o1/bunker/releases/latest/download/$FILE
curl -LO https://github.com/kushal1o1/bunker/releases/latest/download/checksums.txt
shasum -a 256 --check --ignore-missing checksums.txt    # must print: OK
chmod +x $FILE
xattr -d com.apple.quarantine $FILE 2>/dev/null    # let macOS run a downloaded binary
sudo mv $FILE /usr/local/bin/bunker
```

**:fontawesome-brands-windows: Windows**

Download `bunker-windows-amd64.exe` from the
[latest release](https://github.com/kushal1o1/bunker/releases/latest), rename it
to `bunker.exe`, and run it from PowerShell:

```powershell
.\bunker.exe version
```

Always check the checksum. If the check fails, or a "binary" is only a few
bytes long, the download went wrong: delete it and download again.

### :fontawesome-brands-golang: With Go

Go 1.27 or newer:

```bash
go install github.com/kushal1o1/bunker/cmd/bunker@latest
```

`@latest` installs the newest stable release and skips pre-releases such as
`v0.7.0-dev.4`. To get a specific version, name it:

```bash
go install github.com/kushal1o1/bunker/cmd/bunker@v0.7.0
```

### :fontawesome-brands-git-alt: From source

```bash
git clone https://github.com/kushal1o1/bunker.git
cd bunker
go build -o bunker ./cmd/bunker
```

### Check it worked

```bash
bunker version
```

```
bunker v0.7.0
```

If the shell says `command not found`, `/usr/local/bin` (or `$(go env GOPATH)/bin`
for `go install`) is not on your `PATH`.

## 2. Create the encryption key

```bash
bunker keygen
```

This writes the private identity to `~/.config/bunker/key.txt` (the default)
and prints the public key. No `bunker.yaml` is needed yet.

!!! warning "Keep this file safe"
    Every backup is encrypted to this key. If you lose the file, your backups
    are unreadable forever. Keep a copy somewhere other than this machine,
    such as a password manager.

## 3. Set up a dedicated user on the server

!!! note "What bunker backs up today"
    **PostgreSQL** databases and **files**. Other databases, such as MySQL,
    are not supported yet: see the [roadmap](roadmap.md).

bunker logs in with an SSH key, by default `~/.ssh/id_ed25519` on your
machine. If you do not have one yet, create it without a passphrase, since
backups run unattended:

```bash
ssh-keygen -t ed25519
```

Create a system user on each VPS, for example `bunker`, and add your SSH public
key (`~/.ssh/id_ed25519.pub`) to its `authorized_keys`. The user needs:

- **Postgres**: a login role with read-only access (on PostgreSQL 14+ simply
  `GRANT pg_read_all_data TO <role>`)
- **Files**: read permission on the folders you want to back up

No password is required: peer auth over the local socket is enough when the
role name matches the SSH user.

??? example "Example on Ubuntu or Debian"
    On the server, as an admin:

    ```bash
    # the user, with your public key
    sudo useradd --system --create-home --shell /bin/bash bunker
    sudo install -d -m 700 -o bunker -g bunker /home/bunker/.ssh
    echo 'ssh-ed25519 AAAA... you@laptop' | sudo tee /home/bunker/.ssh/authorized_keys
    sudo chown bunker:bunker /home/bunker/.ssh/authorized_keys
    sudo chmod 600 /home/bunker/.ssh/authorized_keys

    # a Postgres role with the same name, read-only
    sudo -u postgres createuser bunker
    sudo -u postgres psql -c 'GRANT pg_read_all_data TO bunker'

    # check both: each must work without a password
    sudo -u bunker pg_dump -Fc mydb > /dev/null && echo postgres ok
    sudo -u bunker ls /var/www/my-project/uploads
    ```

    If the folder cannot be read, give the user read access to it, for
    example with `sudo setfacl -R -m u:bunker:rX /var/www/my-project/uploads`.

Then, on your machine, connect once to add the server to `known_hosts`.
bunker only connects to servers listed there, so a changed or fake server is
refused. Check the fingerprint and accept it:

```bash
ssh bunker@203.0.113.10 exit
```

## 4. Configure bunker.yaml

Minimal config for one server:

```yaml
servers:
  my-vps:
    host: 203.0.113.10
    ssh:
      user: bunker
    backup:
      postgres:
        dbs: [mydb]
      paths:
        - /var/www/my-project/uploads

storage:
  dir: ~/backups

encryption:
  identity: ~/.config/bunker/key.txt
```

See [Configuring bunker.yaml](configuration.md) for every field, multiple
servers and multiple paths.

Check it before the first backup. This connects to nothing, and reports a
missing key, a host not yet in `known_hosts` or a typo in the file:

```bash
bunker config check
```

## 5. Take a backup

```bash
bunker backup run my-vps
```

The snapshot is written to `~/backups/my-vps/<timestamp>/`. Each snapshot is a
directory; nothing is ever overwritten. List your snapshots with:

```bash
bunker backup list my-vps
```

## 6. Verify a snapshot

```bash
bunker backup verify my-vps 2026-10-08T13-32-59
```

Use the snapshot name that `backup run` or `backup list` printed. This
re-checks every artifact size, SHA-256, and decryption. Exit code `0` means the
snapshot is fully readable.

## 7. Restore a snapshot

```bash
bunker backup restore my-vps latest --to ./restore
```

This decrypts the snapshot into `./restore`, checking every file like
`verify`, and prints the commands to put the data back on the server:

```
restore/postgres/mydb.dump                    for pg_restore
restore/files/var-www-uploads.tar             for tar -xpf
```

bunker never writes to your servers: copying the files back and running
`pg_restore` or `tar` needs admin rights and is up to you. The restored files
are not encrypted, so delete them when done. See
[backup restore](COMMANDS.md#backup-restore) for `--only` and `--remote`.

To skip the local files, stream one artifact straight to the server with
`--stdout`, for example into `ssh admin@my-vps 'pg_restore -d newdb'`. See
[streaming](COMMANDS.md#streaming-with-stdout).

## 8. Next steps

**Run it on a schedule.** A backup that runs once is not a backup. For example,
every night at 3:00 from cron (`crontab -e`), followed by pruning old
snapshots:

```bash
0 3 * * * cd ~/bunker && /usr/local/bin/bunker backup run --all && /usr/local/bin/bunker retention apply --yes
```

Cron starts in your home folder with a short `PATH`, so the job changes to the
folder with `bunker.yaml` and calls bunker by its full path. For S3, cron also
needs the keys: see [S3 credentials](configuration.md#credentials).

Then:

- [Retention](retention.md): how many snapshots are kept
- [Notifications](notifications.md): a message when a backup fails or stops
- ![](assets/images/agent-cat.webp) [Agent mode](agent.md): servers that back up on their own schedule
