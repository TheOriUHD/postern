# Contributing to Postern

Thanks for taking the time. Postern is an early project run by one person, so small, focused
contributions are the easiest to review.

## Before you start

- **Bugs and ideas:** open an issue first. Say what you did, what you expected and what happened,
  with the Hub version (`postern-hub version`) and the app you used.
- **Security problems:** do not open a public issue. See [SECURITY.md](SECURITY.md).
- **Larger changes:** talk about them in an issue before writing code. It saves both of us time.

## Working on the code

Setup, layout and commands are in [docs/development.md](docs/development.md). Read the developer
contract in [docs/dev/CONTRACT.md](docs/dev/CONTRACT.md) before changing shared code.

Before you open a pull request:

```bash
cd hub && go build ./... && go vet ./... && go test ./...
```

```bash
pnpm typecheck && pnpm -r --if-present test
```

Keep a pull request to one topic, add a test for what you fix, and write user-facing text in plain,
short sentences.

## License of contributions

Postern is source-available under the [PolyForm Noncommercial License 1.0.0](LICENSE.md) with an
Additional Permission. By sending a contribution you agree that it may be distributed under that
license, and that the maintainer may also offer it under other licenses, including commercial ones.
