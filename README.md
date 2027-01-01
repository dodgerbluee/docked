# Docked

See which Docker containers have a newer image, across all your machines, and update them from one page.

![The containers page, grouped by stack, with one update available](docs/img/containers.png)

## What it does

- Lists the containers of every machine you connect and checks their images on Docker Hub, GitHub, GitLab and other registries.
- Updates one container or many. It pulls the new image, recreates the container with the same settings, and puts the old one back if the new one does not start.
- Runs updates by itself on rules you write, called intents. An intent can run on a schedule or when an update appears, and has a dry run.
- Follows releases of GitHub and GitLab projects and Docker Hub images, even ones you do not run.
- Finds and deletes images that nothing uses.
- Sends Discord messages about new versions and finished updates.
- Has accounts, an admin page and single sign-on.

Docked reaches each machine through [dockhand](https://github.com/dockedapp/dockhand), a small agent that talks to Docker there. Docked itself does not need the Docker socket.

## Install

Save this as `docker-compose.yml`, then run `docker compose up -d`.

```yaml
services:
  docked:
    image: ghcr.io/dodgerbluee/docked:latest
    restart: unless-stopped
    # Lets a running container update finish before Docked stops.
    stop_grace_period: 4m
    ports:
      - "3001:3001"
    environment:
      TZ: America/Chicago
      # The address the other machines use to reach Docked.
      # DOCKED_URL: https://docked.example.com
    volumes:
      - docked-data:/data

volumes:
  docked-data:
```

An existing folder works too: use `./data:/data`. Docked runs as user 10001. When it starts, the container gives that user ownership of the files Docked writes in `/data`, and of the folder itself if that user cannot write to it. Other files and folders in it keep their owner. If it may not do that, for example with `cap_drop: ALL`, Docked runs as root and says so in its log. To avoid that, set `user: "10001:10001"` and make that user the owner of the folder. Do the same if you add `cap_drop: ALL` later: the files then belong to user 10001 already, and root without capabilities cannot write to them.

## First run

1. Open <http://localhost:3001> and create the first account. It asks for a registration code, which only someone who can read the container's log can see: run `docker compose logs docked` and copy the line below `FIRST USER REGISTRATION CODE`. This account becomes the instance admin. After that, only an admin can add people, unless **Admin > Sign-in > Open sign-up** is on.
2. Open **Settings > Sources**, press **Add source** and run the command it shows on the machine you want to watch.
3. Open **Containers**. Press **Check for updates** to look for newer images at once.

## Settings

Nearly everything is set in the app. These environment variables are optional.

| Variable                | What it does                                                                                                                                                                                                                                               |
| ----------------------- | ---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `PORT`                  | Port inside the container. Default `3001`.                                                                                                                                                                                                                 |
| `ADDR`                  | Full listen address, such as `127.0.0.1:3001`. Wins over `PORT`.                                                                                                                                                                                           |
| `DATA_DIR`              | Folder for the database and keys. Default `/data`.                                                                                                                                                                                                         |
| `DATABASE_PATH`         | Database file, when it is not `users.db` in `DATA_DIR`. The keys and backups are then kept beside it.                                                                                                                                                      |
| `DOCKED_URL`            | Address that sources use to reach Docked, when the one in your browser will not do.                                                                                                                                                                        |
| `TRUSTED_PROXIES`       | Addresses or networks of your reverse proxy, such as `172.18.0.0/16`. Set it when you use one: only then is the visitor's address certain. Unset, many failed sign-ins through the proxy slow everyone behind it down, except where they signed in before. |
| `DOCKED_ENCRYPTION_KEY` | Encrypts saved tokens and keys. Made on first start and kept in `encryption_key` beside the database when unset. Keep it the same: with another one, saved tokens have to be entered again.                                                                |
| `JWT_SECRET`            | Signs sessions. Made on first start and kept in `jwt_secret` beside the database when unset.                                                                                                                                                               |
| `GITHUB_TOKEN`          | Raises the GitHub limit for release checks.                                                                                                                                                                                                                |
| `OAUTH_*`               | Single sign-on from the environment, as in [.env.example](.env.example). **Admin > Sign-in** does the same without a restart. The one set here stays beside those saved there, unless a saved one has the same name.                                       |

## Back up and upgrade

Stop the container and copy the whole `/data` folder. It holds the database, `encryption_key` and, if you did not set your own, `jwt_secret`. Saved tokens and keys are encrypted with `encryption_key`: without it, everything else still works but you enter them again. If you set `DOCKED_ENCRYPTION_KEY`, keep that value with the backup instead.

To upgrade, run `docker compose pull && docker compose up -d`. A version that changes the database first saves a copy in `/data/backups`, named after the database version it came from, such as `docked-v19-…`. It keeps one for each of the last three versions. Have free space for three times the size of `users.db`: one part for the copy and two while the file is rewritten. If the copy does not fit, Docked does not start and changes nothing. A copy from before tokens were encrypted still holds them as plain text, so treat it as secret and delete it once you are happy with the new version.

To go back, stop the app, replace `users.db` with the copy, delete `users.db-wal` and `users.db-shm`, and start the earlier version. An earlier version cannot read a database that a newer one has changed.

The account menu shows the running version, linked to the [releases](https://github.com/dodgerbluee/docked/releases), and links to the repository.

### Failed sign-ins

After 20 failed sign-ins to one account within 15 minutes, every further attempt takes a second longer. One address has 20 attempts per account, and all unknown addresses together have 200. A browser or address that signed in since the last password change has its own limit, which nobody else can use up.

So someone who guesses from many addresses can still keep you out at a new device for up to 15 minutes at a time. Use a browser that is signed in already or single sign-on, or wait. Right after upgrading from a version without these limits no device is known yet: open Docked once in each browser that is still signed in.

## Development

Needs Node.js 25 and Go 1.26 or later.

```bash
npm run install-all
npm run dev
```

The app opens at <http://localhost:3002> and passes requests to the Go server on port 4000. Run the checks with:

```bash
npm run format:check
(cd client && npx eslint src --max-warnings=0)
npm --prefix client test
(cd backend && go vet ./... && go test ./...)
```

Commits follow [Conventional Commits](https://www.conventionalcommits.org/). Please report faults and ideas as [issues](https://github.com/dodgerbluee/docked/issues).

## Licence

[PolyForm Noncommercial 1.0.0](LICENSE): free to use, change and share for noncommercial purposes.
Versions published before this change were offered under the MIT license.
