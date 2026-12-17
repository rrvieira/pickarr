# Pickarr

Pickarr keeps an eye on the most popular movies and TV shows on [IMDb](https://www.imdb.com/) and recommends the ones that meet your requirements. It sends a [Telegram](https://telegram.org/) summary of the new ones, and you answer each recommendation on its web page: add the title to [Radarr](https://radarr.video/) or [Sonarr](https://sonarr.tv/), leave it for later, or turn it down. Its settings are on that web page too.

<p align="center">
  <img src="docs/pending.png" width="49%" alt="Pending recommendations, each with its poster, rating, streaming services and the buttons to answer it">
  <img src="docs/history.png" width="49%" alt="The history of every recommendation and the answer it got, filtered by kind and by answer">
</p>

## How it works

1. Pickarr checks IMDb's most popular movies and TV shows when it starts, then every day at the times you set, and whenever you press **Check now** on its web page.
2. It picks the titles that are recent enough, have enough votes and a good enough rating, and that it has never come across: neither in Radarr/Sonarr nor recommended before. A title removed from the library is not recommended again.
3. It sends one Telegram message listing the new picks, with a link to its web page:

   > **🍿 4 new recommendations**
   >
   > **🎥 Movies**<br>
   > • The Lighthouse Keeper's Daughter (2026) · 7.4 · by Northlight Pictures · on Netflix<br>
   > • Midnight Circuit (2026) · 6.8 · by Halcyon Studios<br>
   > • Paper Moons (2025) · 6.6 (was 6.1) 🔁 · by Studio Rive Gauche · on Prime Video, Filmin and 1 more
   >
   > **📺 TV Shows**<br>
   > • Saltwater (2026) · 8.4 · by Channel North · on HBO Max
   >
   > 👉 Review 5 pending

4. On the web page, each recommendation shows its poster, synopsis, IMDb rating and votes, popularity rank, genres, original language, main cast, studio or network, and where it streams in your country. It awaits one of three answers:
   - **Add to Radarr/Sonarr**, monitored, with your quality profile and tag, and searched for right away.
   - **Later** puts the decision off. The title comes back, showing how its rating changed, once it has gained the votes set in the settings, or half as many as it had if that is fewer, and at least a week has passed, as long as it still meets the requirements. Pickarr keeps checking it even after it leaves the popularity chart.
   - **Not interested**: it never comes back.
5. The history lists every recommendation and the answer it got. Titles turned down, or blocked by their language, can still be added from there.

Also:

- **Streaming services** come from [JustWatch](https://www.justwatch.com/), through TMDb, for the country set in the settings. Only those where the title comes at no extra cost count: by subscription, with ads or free, not rent or buy. They are looked up when a title is recommended, and again with the ↻ button on its card.
- **Language blacklist:** titles in a blacklisted original language go straight to the history, as blocked.
- **Failures** are reported on Telegram, and the check is tried again within 30 minutes.
- **Self-contained:** a single static binary, web page and SQLite database included, in a small distroless image that runs as non-root and checks its own health.

> [!IMPORTANT]
> The web page has no authentication: it is meant for your local network. To reach it away from home, connect through a VPN rather than exposing it to the internet.

## Getting started

### What you need

- Radarr and Sonarr, v3 or later (Sonarr v4 and v5 included), and their API keys, found in *Settings → General*.
- A [TMDb API key](https://www.themoviedb.org/settings/api), free with a TMDb account.
- A Telegram bot: [@BotFather](https://t.me/BotFather) creates it and gives you its token. To find your chat ID, send the bot a message, then open `https://api.telegram.org/bot<token>/getUpdates` and look for `"chat":{"id":…}`.

### Docker Compose

```yaml
services:
  pickarr:
    image: rrvieir4/pickarr:latest
    container_name: pickarr
    restart: unless-stopped
    user: "1000:1000"
    ports:
      - "7877:7877"
    environment:
      - TZ=Europe/Lisbon
    volumes:
      - ./data:/data
```

```console
docker compose up -d
```

Then open the web page on port 7877, and fill in its settings. Pickarr checks nothing until they are complete.

- `user` must be able to write to the `/data` directory on the host: usually your own user and group IDs (`id -u`, `id -g`).
- `TZ` is the time zone of the times of day IMDb is checked at.

### Docker CLI

```console
docker run -d --name pickarr --restart unless-stopped \
  --user 1000:1000 -p 7877:7877 -v /path/to/pickarr/data:/data \
  -e TZ=Europe/Lisbon \
  rrvieir4/pickarr:latest
```

## Settings

Everything is set on the **Settings** page, and saved in the database in `/data`. Changes apply from the next check on: the recommendations made already, and the history, stay as they are.

- **Requirements**, for movies and TV shows each: the least release year, IMDb votes and rating, and the votes a title left for later must gain to come back (half as many as it had are enough, if fewer). Also the original languages never to recommend, as [ISO 639-1](https://en.wikipedia.org/wiki/List_of_ISO_639-1_codes) codes, e.g. `hi`.
- **Checks:** the times of day to check IMDb at. Pickarr also checks on start.
- **Radarr and Sonarr:** their addresses, API keys and the quality profile of the titles added, which **Test connection** lists. Also the tag given to the titles added, created if missing. Inside Docker, the addresses must be reachable from the container: `http://radarr:7878` when Radarr is a service of the same Compose file, its LAN address otherwise.
- **Streaming services:** the TMDb API key, and the country whose services are shown, as an [ISO 3166-1](https://en.wikipedia.org/wiki/ISO_3166-1_alpha-2) two-letter code.
- **Telegram:** the bot token and chat ID, and the address of the web page that the summaries link to. It must work where you read Telegram: usually the server's LAN address, not `localhost`.

API keys and the bot token are never shown again once saved. Changing the address of Radarr or Sonarr asks for its API key again, so that the page, which anyone on the network can open, can't send the saved key elsewhere.

### Environment variables

Only what the container itself needs:

| Variable        | Default            | Description                                                                                              |
|-----------------|--------------------|----------------------------------------------------------------------------------------------------------|
| `TZ`            | `UTC`              | Time zone of the times of day IMDb is checked at, e.g. `Europe/Lisbon`. Outside the image, the system's  |
| `DATABASE_PATH` | `/data/pickarr.db` | Path of the SQLite database, settings included. Outside the image, `pickarr.db` in the working directory |
| `LOG_LEVEL`     | `info`             | `debug`, `info`, `warn` or `error`                                                                       |

## Upgrading from 2.0

Pickarr 2.0 was configured through environment variables. On its first start, a later version saves them as its settings, the defaults standing in for those not set. From then on, the settings are changed on the web page and the variables are ignored, with a warning in the log until they are removed:

`RADARR_URL`, `RADARR_API_KEY`, `RADARR_QUALITY_PROFILE_NAME`, `SONARR_URL`, `SONARR_API_KEY`, `SONARR_QUALITY_PROFILE_NAME`, `TAG_NAME`, `TMDB_API_KEY`, `WATCH_REGION`, `TELEGRAM_USER_TOKEN`, `TELEGRAM_CHAT_ID`, `ACTION_ADDRESS`, `REFRESH_TIMES`, `LANGUAGE_BLACKLIST`, `MOVIE_MIN_YEAR`, `MOVIE_MIN_VOTES`, `MOVIE_MIN_RATING`, `MOVIE_DELAY_VOTES`, `TV_SHOW_MIN_YEAR`, `TV_SHOW_MIN_VOTES`, `TV_SHOW_MIN_RATING` and `TV_SHOW_DELAY_VOTES`.

## Upgrading from 1.x

Pickarr 2 is a rewrite in Go. The Kotlin version stays on the [`v1`](https://github.com/rrvieira/pickarr/tree/v1) branch, tagged [`v1.0`](https://github.com/rrvieira/pickarr/tree/v1.0).

- **No more MongoDB.** Pickarr keeps its data in an SQLite database in `/data`. The MongoDB data is not migrated, and its files in `/data` can be deleted. On its first check, Pickarr learns what is in Radarr/Sonarr again, so the only titles that can be recommended a second time are the ones recommended before but never added.
- **Answers on the web page.** Telegram gets one summary per check, instead of a message with action links per title.
- **Settings on the web page.** The environment variables of 1.x are imported on the first start, as from 2.0, and can be removed afterwards.
- `PUID`/`PGID` are replaced by Docker's `user`, which must be able to write to `/data`.
- `REFRESH_INTERVAL` is replaced by times of day to check IMDb at. If still set, it is ignored, with a warning in the log.
- Sonarr v4 and v5, which have no language profiles, are supported.

## Development

Requires Go 1.26 or later, and Node for the web page. `make` lists every task. It installs and builds the web page whenever its sources change, since the binary embeds it.

```console
make run                                     # Build and run, with the environment of .env (see .env.example)
make dev                                     # Same, with the web page live-reloading at http://localhost:5173
make test                                    # Go tests
make check                                   # Go tests, go vet, gofmt, golangci-lint, and the web page's type check and lint
make image                                   # Docker image
make push deploy                             # Publish the image, then update the server over SSH (IMAGE, NAS and NAS_DIR in .env)
go test -v -run TestEndToEnd ./cmd/pickarr   # The whole app against fake services, printing the Telegram message
go test -tags integration ./internal/imdb    # Also query the real IMDb API
```

Plain `go` commands need the web page built in `web/dist` first, which `make build` does. Linting needs golangci-lint v2.15 or later.

### Layout

| Path                | Role                                                                                          |
|---------------------|-----------------------------------------------------------------------------------------------|
| `cmd/pickarr`       | Entry point: wires everything, again whenever the settings change, and runs until stopped     |
| `internal/config`   | Configuration from environment variables, and the import of the old settings ones             |
| `internal/settings` | The settings of the web page: defaults, checks, and what they configure                       |
| `internal/media`    | Types shared by the other packages, and the recommendation requirements                       |
| `internal/tracker`  | The scheduled checks that turn popular titles into recommendations                            |
| `internal/imdb`     | IMDb popularity charts, and titles out of them, from its GraphQL API                          |
| `internal/tmdb`     | Original language, cast and streaming services, from TMDb                                     |
| `internal/tvdb`     | IMDb to TheTVDB ID mapping, needed to look series up in Sonarr                                |
| `internal/servarr`  | Radarr and Sonarr clients                                                                     |
| `internal/store`    | SQLite record of the titles never to recommend again, of recommendations, and of the settings |
| `internal/telegram` | Telegram summaries and error reports                                                          |
| `internal/server`   | The web page's JSON API, and the web page itself                                              |
| `internal/httpjson` | Plumbing shared by the JSON API clients                                                       |
| `web`               | The web page (React, TypeScript, Vite), embedded in the binary                                |

## Credits

Streaming availability is provided by [JustWatch](https://www.justwatch.com/), through [TMDb](https://www.themoviedb.org/). This product uses the TMDB API but is not endorsed or certified by TMDB.

The titles in the screenshots are made up.

## License

[MIT](LICENSE)
