# Development

## Prerequisites

- Go (version in `go.mod`): `brew install go`
- [air](https://github.com/air-verse/air) for hot reload: `go install github.com/air-verse/air@latest`
- [ngrok](https://ngrok.com) with a **static domain**, so Slack can reach your machine:
  `brew install ngrok && ngrok config add-authtoken <token>`
- Homebrew (setup.sh installs Redis with it)

## Running locally

1. Run `./setup.sh`. It:
   - copies `.env.example` to `.env` if it's missing
   - installs and starts a local Redis
   - renders `manifest.yaml` from `manifest.yaml.tmpl` using `APP_URL`
2. Fill in `.env`:
   - `APP_URL`: your ngrok static domain
   - `SLACK_CALLBACK_URL`: `$APP_URL/auth/slack/callback`
   - Slack credentials (step 3)
3. Create a **dev** Slack app at <https://api.slack.com/apps>: **Create New App → From a manifest**, and paste `manifest.yaml`. Copy the signing secret, client ID and client secret into `.env`.
4. Run `./start.sh`. It starts ngrok and air together.
5. Install the app in your workspace by opening `$APP_URL/auth/slack`.
6. Try `/psst hello` in Slack.

## Tests

```bash
go test ./...        # uses an in-memory Redis (miniredis); no external services needed
go vet ./...
```

CI (GitHub Actions) runs `go mod verify`, `go vet`, `go build` and `go test -race` on every push to main and every PR.
