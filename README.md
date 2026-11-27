# Pickarr

Pickarr keeps an eye on the most popular movies and TV shows on [IMDb](https://www.imdb.com/) and recommends the ones that meet your requirements. It sends a [Telegram](https://telegram.org/) summary of the new ones, and you answer each recommendation on its web page: add the title to [Radarr](https://radarr.video/) or [Sonarr](https://sonarr.tv/), leave it for later, or turn it down.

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
   - **Later** puts the decision off. The title comes back, showing how its rating changed, once it has gained `MOVIE_DELAY_VOTES`/`TV_SHOW_DELAY_VOTES` more votes and at least a week has passed, as long as it still meets the requirements.
   - **Not interested**: it never comes back.
5. The history lists every recommendation and the answer it got. Titles turned down, or blocked by their language, can still be added from there.

Also:

- **Streaming services** come from [JustWatch](https://www.justwatch.com/), through TMDb, for the country in `WATCH_REGION`. Only those where the title comes at no extra cost count: by subscription, with ads or free, not rent or buy. They are looked up when a title is recommended, and again with the ↻ button on its card.
- **Language blacklist:** titles in a language of `LANGUAGE_BLACKLIST` go straight to the history, as blocked.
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
      - RADARR_URL=http://radarr:7878
      - RADARR_API_KEY=<radarr api key>
      - RADARR_QUALITY_PROFILE_NAME=Ultra-HD
      - SONARR_URL=http://sonarr:8989
      - SONARR_API_KEY=<sonarr api key>
      - SONARR_QUALITY_PROFILE_NAME=Ultra-HD
      - TMDB_API_KEY=<tmdb api key>
      - TELEGRAM_USER_TOKEN=<telegram bot token>
      - TELEGRAM_CHAT_ID=<telegram chat id>
      - ACTION_ADDRESS=http://192.168.1.10:7877
      - WATCH_REGION=PT
      - REFRESH_TIMES=09:00,21:00
    volumes:
      - ./data:/data
```

```console
docker compose up -d
```

Then open the web page on port 7877.

- `user` must be able to write to the `/data` directory on the host: usually your own user and group IDs (`id -u`, `id -g`).
- `radarr` and `sonarr` resolve when they are services in the same Compose file. Otherwise, use their addresses.
- `ACTION_ADDRESS` is where the Telegram message leads, so it must work on the device you read Telegram on: usually the server's LAN address, not `localhost`.

### Docker CLI

```console
docker run -d --name pickarr --restart unless-stopped \
  --user 1000:1000 -p 7877:7877 -v /path/to/pickarr/data:/data \
  -e TZ=Europe/Lisbon \
  -e RADARR_URL=http://192.168.1.10:7878 \
  -e RADARR_API_KEY=<radarr api key> \
  -e RADARR_QUALITY_PROFILE_NAME=Ultra-HD \
  -e SONARR_URL=http://192.168.1.10:8989 \
  -e SONARR_API_KEY=<sonarr api key> \
  -e SONARR_QUALITY_PROFILE_NAME=Ultra-HD \
  -e TMDB_API_KEY=<tmdb api key> \
  -e TELEGRAM_USER_TOKEN=<telegram bot token> \
  -e TELEGRAM_CHAT_ID=<telegram chat id> \
  -e ACTION_ADDRESS=http://192.168.1.10:7877 \
  rrvieir4/pickarr:latest
```

## Configuration

Pickarr is configured through environment variables. It refuses to start when one is missing or invalid, and lists every problem at once.

### Required

| Variable                      | Description                                                                                  |
|-------------------------------|----------------------------------------------------------------------------------------------|
| `RADARR_URL`                  | Radarr's address                                                                             |
| `RADARR_API_KEY`              | Radarr's API key                                                                             |
| `RADARR_QUALITY_PROFILE_NAME` | Quality profile of the movies added, exactly as named in Radarr                              |
| `SONARR_URL`                  | Sonarr's address                                                                             |
| `SONARR_API_KEY`              | Sonarr's API key                                                                             |
| `SONARR_QUALITY_PROFILE_NAME` | Quality profile of the TV shows added, exactly as named in Sonarr                            |
| `TMDB_API_KEY`                | [TMDb](https://www.themoviedb.org/) API key                                                  |
| `TELEGRAM_USER_TOKEN`         | Token of the Telegram bot that sends the messages                                            |
| `TELEGRAM_CHAT_ID`            | Chat the messages are sent to                                                                |
| `ACTION_ADDRESS`              | Address of the web page, as reached from where you read the Telegram messages, which link to it |

### Requirements

A title is recommended when it meets them all. Movies and TV shows each have their own.

| Variable                                    | Default         | Description                                                                                                                                                                                      |
|---------------------------------------------|-----------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `MOVIE_MIN_YEAR` / `TV_SHOW_MIN_YEAR`       | `2021` / `2021` | Minimum release year                                                                                                                                                                             |
| `MOVIE_MIN_VOTES` / `TV_SHOW_MIN_VOTES`     | `3000` / `3000` | Minimum number of IMDb votes                                                                                                                                                                     |
| `MOVIE_MIN_RATING` / `TV_SHOW_MIN_RATING`   | `5.7` / `7.5`   | Minimum IMDb rating                                                                                                                                                                              |
| `LANGUAGE_BLACKLIST`                        | *none*          | Original languages never to recommend, as comma-separated [ISO 639-1](https://en.wikipedia.org/wiki/List_of_ISO_639-1_codes) codes, e.g. `hi,ta,te`. Such titles go to the history as blocked |
| `MOVIE_DELAY_VOTES` / `TV_SHOW_DELAY_VOTES` | `3000` / `3000` | Votes a title left for later must gain before it is recommended again, at least a week later                                                                                                    |

### Other settings

| Variable        | Default            | Description                                                                                                                       |
|-----------------|--------------------|-----------------------------------------------------------------------------------------------------------------------------------|
| `TZ`            | `UTC`              | Time zone of `REFRESH_TIMES`, e.g. `Europe/Lisbon`. Outside the image, the system's                                               |
| `REFRESH_TIMES` | `09:00`            | Times of day to check IMDb at, as comma-separated `HH:MM`. Pickarr also checks on start                                         |
| `WATCH_REGION`  | `PT`               | Country whose streaming services are shown, as an [ISO 3166-1](https://en.wikipedia.org/wiki/ISO_3166-1_alpha-2) two-letter code |
| `TAG_NAME`      | `pickarr`          | Radarr/Sonarr tag given to the titles added, created if missing                                                                   |
| `DATABASE_PATH` | `/data/pickarr.db` | Path of the SQLite database. Outside the image, `pickarr.db` in the working directory                                             |
| `LOG_LEVEL`     | `info`             | `debug`, `info`, `warn` or `error`                                                                                                |

## Upgrading from 1.x

Pickarr 2 is a rewrite in Go. The Kotlin version stays on the [`v1`](https://github.com/rrvieira/pickarr/tree/v1) branch, tagged [`v1.0`](https://github.com/rrvieira/pickarr/tree/v1.0).

- **No more MongoDB.** Pickarr keeps its data in an SQLite database in `/data`. The MongoDB data is not migrated, and its files in `/data` can be deleted. On its first check, Pickarr learns what is in Radarr/Sonarr again, so the only titles that can be recommended a second time are the ones recommended before but never added.
- **Answers on the web page.** Telegram gets one summary per check, instead of a message with action links per title. `ACTION_ADDRESS` keeps its meaning: the address of Pickarr, which the summary links to.
- `PUID`/`PGID` are replaced by Docker's `user`, which must be able to write to `/data`.
- `REFRESH_INTERVAL` is replaced by `REFRESH_TIMES`: IMDb is checked at set times of day rather than at intervals. If still set, it is ignored, with a warning in the log.
- New settings: `WATCH_REGION`, `MOVIE_DELAY_VOTES`, `TV_SHOW_DELAY_VOTES`, `DATABASE_PATH` and `LOG_LEVEL`.
- Sonarr v4 and v5, which have no language profiles, are supported.

## Development

Requires Go 1.26 or later, and Node for the web page. `make` lists every task. It installs and builds the web page whenever its sources change, since the binary embeds it.

```console
make run                                     # Build and run, configured by .env (see .env.example)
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

| Path                | Role                                                                          |
|---------------------|-------------------------------------------------------------------------------|
| `cmd/pickarr`       | Entry point: loads the configuration, wires everything and runs until stopped |
| `internal/config`   | Configuration from environment variables                                      |
| `internal/media`    | Types shared by the other packages, and the recommendation requirements       |
| `internal/tracker`  | The scheduled checks that turn popular titles into recommendations            |
| `internal/imdb`     | IMDb popularity charts, from its GraphQL API                                  |
| `internal/tmdb`     | Original language, cast and streaming services, from TMDb                     |
| `internal/tvdb`     | IMDb to TheTVDB ID mapping, needed to look series up in Sonarr                |
| `internal/servarr`  | Radarr and Sonarr clients                                                     |
| `internal/store`    | SQLite record of the titles never to recommend again, and of recommendations  |
| `internal/telegram` | Telegram summaries and error reports                                          |
| `internal/server`   | The web page's JSON API, and the web page itself                              |
| `internal/httpjson` | Plumbing shared by the JSON API clients                                       |
| `web`               | The web page (React, TypeScript, Vite), embedded in the binary                |

## Credits

Streaming availability is provided by [JustWatch](https://www.justwatch.com/), through [TMDb](https://www.themoviedb.org/). This product uses the TMDB API but is not endorsed or certified by TMDB.

The titles in the screenshots are made up.

## License

[MIT](LICENSE)
