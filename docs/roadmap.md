---
description: "Where bunker has been and where it is going: every release so far, what comes next, the databases planned, and what is not planned and why."
---

# Roadmap

Where bunker has been and where it is going. The road is drawn from the
[GitHub releases](https://github.com/kushal1o1/bunker/releases), so every new
release adds a sign by itself.

<div id="release-road"
  data-next="--json|more notify services|resumable uploads"
  data-later="MySQL · MongoDB|Redis · SQLite"
  data-not="own archive or crypto format|a web UI|arbitrary commands on servers">
<p>Loading the releases from GitHub. If nothing shows up, see the
<a href="https://github.com/kushal1o1/bunker/releases">releases on GitHub</a>.</p>
</div>

## Next

1. `--json`, more notify services (Discord, Slack, ntfy)
2. Resumable uploads: skip artifacts already in S3

## More databases

Today bunker backs up :simple-postgresql:{ .db-logo .pg } PostgreSQL and files.
Next in line, each with its own standard dump tool:

- :simple-mysql:{ .db-logo .mysql } :simple-mariadb:{ .db-logo .mariadb } **MySQL / MariaDB** with `mysqldump`
- :simple-mongodb:{ .db-logo .mongo } **MongoDB** with `mongodump`
- :simple-redis:{ .db-logo .redis } **Redis** with `redis-cli --rdb`
- :simple-sqlite:{ .db-logo .sqlite } **SQLite** with `sqlite3 .backup`

## Not planned

Some roads stay closed on purpose:

- :material-close-octagon:{ .no-logo } **Our own archive, compression or crypto format.**
  Snapshots are plain `tar`, `pg_dump`, zstd and age, so they open with
  standard tools, even without bunker.
- :material-close-octagon:{ .no-logo } **A web UI.** A CLI is smaller to secure
  and easy to script; `bunker status --notify` already tells you when
  something is wrong.
- :material-close-octagon:{ .no-logo } **Arbitrary commands on servers or inside containers.**
  bunker only runs `pg_dump` and `tar` there, and only reads: the less it can
  run, the less a stolen key can do.

Ideas welcome as [GitHub issues](https://github.com/kushal1o1/bunker/issues).
