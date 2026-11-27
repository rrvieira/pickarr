# pickarr

Pickarr is a service (distributed in a docker image) that keeps an eye on trending movies/tvshows on [IMDb](https://www.imdb.com/) and recommends the ones that might be of interest, according to some user defined criteria.

After each check, a [Telegram](https://telegram.org/) message lists the new recommendations, with their rating, studio/network and streaming services, and links to pickarr's web page. There, each recommendation shows:
- Title and year of release
- Studio/network
- Streaming services it is on in your country (`WATCH_REGION`), when it is on any, as listed by [JustWatch](https://www.justwatch.com/). They are looked up when the movie/tvshow is recommended, and again at the press of a button
- Synopsis
- IMDb rating and number of votes
- Popularity ranking
- Original language
- Genres
- Most popular actors
- Poster image

and awaits an answer:
- Add to [Radarr](https://github.com/Radarr/Radarr)/[Sonarr](https://github.com/Sonarr/Sonarr)
- Later: put off the decision. The movie/tvshow is recommended again, with its previous rating and votes, once it has gained `MOVIE_DELAY_VOTES`/`TV_SHOW_DELAY_VOTES` votes, no sooner than a week after, provided it still meets the requirements
- Not interested: it is never recommended again

The history lists every recommendation along with the answer it got, and still allows adding the ones turned down.

The popular lists are checked on start, then every day at the times set by `REFRESH_TIMES`. The web page tells when they were last checked and when they will be next, and can check them right away, which sends a Telegram message too when there is anything new.

The web page is meant for the local network, and has no authentication: reach it from elsewhere through a VPN rather than exposing it.

This is the Go port of the [original Kotlin service](https://github.com/rrvieira/pickarr/tree/v1.0). It is a single static binary, web page included: titles already dealt with, and the recommendations along with the answers they got, are kept in an embedded SQLite database, so there is no MongoDB to run anymore.

# Usage

Here are some example snippets to show how one can get started creating a container.

## Starting the container

The image runs as a non-root user. When `/data` is a bind mount, set `user` to the owner of the host directory. The web page is served on port 7877, and the image checks its own health.

### docker-compose

`docker-compose.yml`
```yaml
services:
  pickarr:
    container_name: pickarr
    image: rrvieir4/pickarr:latest
    restart: always
    user: "1000:1000"
    ports:
      - "7877:7877"
    environment:
      - TZ=Europe/Lisbon
      - RADARR_URL=http://127.0.0.1:7878
      - RADARR_API_KEY=<your radarr api key>
      - RADARR_QUALITY_PROFILE_NAME=Ultra-HD
      - SONARR_URL=http://127.0.0.1:8989
      - SONARR_API_KEY=<your sonarr api key>
      - SONARR_QUALITY_PROFILE_NAME=Ultra-HD
      - TMDB_API_KEY=<your tmdb api key>
      - WATCH_REGION=PT
      - MOVIE_MIN_YEAR=2021
      - MOVIE_MIN_VOTES=3000
      - MOVIE_MIN_RATING=5.7
      - TV_SHOW_MIN_YEAR=2021
      - TV_SHOW_MIN_VOTES=3000
      - TV_SHOW_MIN_RATING=7.5
      - MOVIE_DELAY_VOTES=3000
      - TV_SHOW_DELAY_VOTES=3000
      - LANGUAGE_BLACKLIST=hi,ta,te
      - TAG_NAME=pickarr
      - REFRESH_TIMES=09:00,21:00
      - ACTION_ADDRESS=http://127.0.0.1:7877
      - TELEGRAM_USER_TOKEN=<your telegram user token>
      - TELEGRAM_CHAT_ID=<your telegram chat id>
    volumes:
      - /your/path/to/pickarr/data:/data
```

Launch:
```console
foo@bar:~$ docker compose --file docker-compose.yml up -d --remove-orphans
```

### docker cli

```console
docker run -d \
  --name=pickarr \
  --user 1000:1000 \
  -e TZ=Europe/Lisbon \
  -e RADARR_URL='http://127.0.0.1:7878' \
  -e RADARR_API_KEY=<your radarr api key> \
  -e RADARR_QUALITY_PROFILE_NAME=Ultra-HD \
  -e SONARR_URL='http://127.0.0.1:8989' \
  -e SONARR_API_KEY=<your sonarr api key> \
  -e SONARR_QUALITY_PROFILE_NAME=Ultra-HD \
  -e TMDB_API_KEY=<your tmdb api key> \
  -e WATCH_REGION=PT \
  -e MOVIE_MIN_YEAR=2021 \
  -e MOVIE_MIN_VOTES=3000 \
  -e MOVIE_MIN_RATING=5.7 \
  -e TV_SHOW_MIN_YEAR=2021 \
  -e TV_SHOW_MIN_VOTES=3000 \
  -e TV_SHOW_MIN_RATING=7.5 \
  -e MOVIE_DELAY_VOTES=3000 \
  -e TV_SHOW_DELAY_VOTES=3000 \
  -e LANGUAGE_BLACKLIST='hi,ta,te' \
  -e TAG_NAME=pickarr \
  -e REFRESH_TIMES='09:00,21:00' \
  -e ACTION_ADDRESS='http://127.0.0.1:7877' \
  -e TELEGRAM_USER_TOKEN=<your telegram user token> \
  -e TELEGRAM_CHAT_ID=<your telegram chat id> \
  -p 7877:7877 \
  -v /your/path/to/pickarr/data:/data \
  --restart unless-stopped \
  rrvieir4/pickarr:latest
```

### Parameters

Pickarr refuses to start, listing every problem, when a required parameter is missing or a parameter is invalid.

| Name                        | Optional? | Default                                  | Description                                                                                                                                                                                                                                    |
|-----------------------------|-----------|------------------------------------------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| RADARR_URL                  | No        | N/A                                      | Radarr address                                                                                                                                                                                                                                 |
| RADARR_API_KEY              | No        | N/A                                      | Radarr API Key                                                                                                                                                                                                                                 |
| RADARR_QUALITY_PROFILE_NAME | No        | N/A                                      | Radarr quality profile name (case-sensitive) for the movies added by pickarr                                                                                                                                                                   |
| SONARR_URL                  | No        | N/A                                      | Sonarr address                                                                                                                                                                                                                                 |
| SONARR_API_KEY              | No        | N/A                                      | Sonarr API Key                                                                                                                                                                                                                                 |
| SONARR_QUALITY_PROFILE_NAME | No        | N/A                                      | Sonarr quality profile name (case-sensitive) for the tvshows added by pickarr                                                                                                                                                                  |
| TMDB_API_KEY                | No        | N/A                                      | [TMDb](https://www.themoviedb.org/) API Key                                                                                                                                                                                                    |
| WATCH_REGION                | Yes       | PT                                       | Country whose streaming services are shown, as an [ISO 3166-1](https://en.wikipedia.org/wiki/ISO_3166-1_alpha-2) two-letter code. Only services where the title comes at no extra cost count: by subscription, with ads or free                |
| TAG_NAME                    | Yes       | pickarr                                  | Tag name for the movies/tvshows added by pickarr                                                                                                                                                                                               |
| REFRESH_TIMES               | Yes       | 09:00                                    | Times of day, as HH:MM in the `TZ` time zone and separated by commas, at which the popular lists are checked, besides on start. After a failure, pickarr tries again in 30 minutes                                                             |
| ACTION_ADDRESS              | No        | N/A                                      | pickarr address, as reachable from where the Telegram messages are opened: they link to its web page                                                                                                                                           |
| TELEGRAM_USER_TOKEN         | No        | N/A                                      | Your telegram user token                                                                                                                                                                                                                       |
| TELEGRAM_CHAT_ID            | No        | N/A                                      | Your telegram chat id                                                                                                                                                                                                                          |
| MOVIE_MIN_YEAR              | Yes       | 2021                                     | Movie's minimum release year to be eligible for recommendation                                                                                                                                                                                 |
| MOVIE_MIN_VOTES             | Yes       | 3000                                     | Movie's minimum number of votes to be eligible for recommendation                                                                                                                                                                              |
| MOVIE_MIN_RATING            | Yes       | 5.7                                      | Movie's minimum rating to be eligible for recommendation                                                                                                                                                                                       |
| TV_SHOW_MIN_YEAR            | Yes       | 2021                                     | Tvshow's minimum release year to be eligible for recommendation                                                                                                                                                                                |
| TV_SHOW_MIN_VOTES           | Yes       | 3000                                     | Tvshow's minimum number of votes to be eligible for recommendation                                                                                                                                                                             |
| TV_SHOW_MIN_RATING          | Yes       | 7.5                                      | Tvshow's minimum rating to be eligible for recommendation                                                                                                                                                                                      |
| MOVIE_DELAY_VOTES           | Yes       | 3000                                     | Votes a delayed movie must gain, since it was last recommended, to be recommended again (no sooner than a week after)                                                                                                                          |
| TV_SHOW_DELAY_VOTES         | Yes       | 3000                                     | Votes a delayed tvshow must gain, since it was last recommended, to be recommended again (no sooner than a week after)                                                                                                                         |
| LANGUAGE_BLACKLIST          | Yes       | _empty_                                  | Movies/TV Shows with an original language contained in this list are not recommended. This list consists in a [ISO 639-1](https://en.wikipedia.org/wiki/List_of_ISO_639-1_codes) two-letter language code separated by comma (e.g: _hi,ta,te_) |
| DATABASE_PATH               | Yes       | `pickarr.db` (`/data/pickarr.db` in the image) | Path of the SQLite database                                                                                                                                                                                                         |
| LOG_LEVEL                   | Yes       | info                                     | One of `debug`, `info`, `warn` or `error`                                                                                                                                                                                                      |

### Migrating from the Kotlin version

- The MongoDB data is not migrated. Pickarr remembers what is in Radarr/Sonarr again on its first run, so the only titles that can be recommended a second time are the ones recommended before but never added.
- `PUID`/`PGID` are replaced by docker's own `user` setting.
- `REFRESH_INTERVAL` is replaced by `REFRESH_TIMES`: the lists are checked at set times of day rather than at intervals.
- Sonarr v4, which has no language profiles, is supported.

# Development

Requires Go 1.26 or later, and Node for the web page. `make` lists every task; it installs and builds the web page whenever its sources change, since the binary embeds it.

```console
make run                                        # Build and run pickarr, configured by .env (see .env.example)
make dev                                        # Same, with a live-reloading web page at http://localhost:5173
make test                                       # Run the Go tests
make check                                      # Run the tests, go vet, gofmt, golangci-lint and the web page type check and lint
make image                                      # Build the image
go test -v -run TestEndToEnd ./cmd/pickarr      # Run pickarr against fake services, showing the message it sends
go test -tags integration ./internal/imdb       # Also query the real IMDb API
```

Plain `go` commands need the web page built in `web/dist`: `make build`, or `npm run build` in `web`, builds it.

### Layout

| Package               | Role                                                                           |
|-----------------------|--------------------------------------------------------------------------------|
| `cmd/pickarr`         | Entry point: loads the configuration, wires everything and runs until stopped  |
| `internal/config`     | Configuration from environment variables                                       |
| `internal/media`      | Types shared by the other packages, and the recommendation requirements        |
| `internal/tracker`    | The periodic loop that turns popular titles into recommendations               |
| `internal/imdb`       | IMDb popularity charts (GraphQL API)                                           |
| `internal/tmdb`       | TMDb original language and cast                                                |
| `internal/tvdb`       | IMDb to TheTVDB ID mapping, needed to look series up in Sonarr                 |
| `internal/servarr`    | Radarr and Sonarr clients                                                      |
| `internal/store`      | SQLite record of the titles never to recommend again, and of recommendations   |
| `internal/telegram`   | Telegram summaries and error reports                                           |
| `internal/server`     | The web page and its JSON API                                                  |
| `internal/httpjson`   | Plumbing shared by the JSON API clients                                        |
| `web`                 | The web page (React, TypeScript, Vite), embedded in the binary                 |
