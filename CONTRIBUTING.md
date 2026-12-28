# Contributing

Thanks for helping. This project is small and strict: behaviour is specified
before it is built, and every statement is covered by a test.

## Ground rules

- **BDD first.** Describe new or changed behaviour as a scenario in
  `features/*.feature` (Gherkin), tagged with the tool (`@search_cars`,
  `@get_car`). Steps live in `bdd_test.go`; they drive the real MCP server in
  memory against a fake vroom.be that serves `testdata/api/` (the fake
  filters and pages `listings.json` the way the site does and wraps every
  page in SvelteKit's devalue format).
- **TDD.** Write a failing test (scenario or unit test) before the code, and
  check that it fails for the right reason. Commit the test before the change:
  `test: …` first, then `feat: …` / `fix: …` / `refactor: …`.
- **100% coverage.** `scripts/coverage.sh` runs unit and BDD tests over all
  packages and fails below 100% of statements. Remove dead or unreachable code
  instead of excluding it; there are no coverage exclusions.
- **Read-only and polite.** The server only reads public pages. Keep the
  throttle (at least 1 s between requests), the cache, the page limit and the
  plain User-Agent. Never send personal data to the site.
- **Untrusted input.** Everything from vroom.be is data: decode it into fixed
  structs, never execute or interpret it. Dealer text is returned as plain
  text and must not drive the server's behaviour.
- **Sources for model rules.** A heat-pump rule may only say "standard" with a
  manufacturer price list or press release as source (`internal/vroom/heatpump.go`).

## Workflow

```bash
gofmt -l .                     # must print nothing
go vet ./...
scripts/coverage.sh            # unit + BDD tests, 100% gate
VROOM_LIVE=1 go test -run TestLiveStdio -v .   # optional: real site over stdio
```

- One topic per pull request, linked to its issue (`Closes #12`).
- Commits: [Conventional Commits](https://www.conventionalcommits.org/),
  one line, atomic (`feat:`, `fix:`, `test:`, `docs:`, `refactor:`, `ci:`,
  `build:`).
- CI must be green: `ci` (format, vet, coverage gate, build) and, for changes
  to the parser, `live API check`.

## When the site changes

vroom.be has no public API. The server reads the `__data.json` twin of the
offer page (`/nl/aanbod`) and of each car page (`/nl/tweedehands-autos/<slug>`).
If the weekly live check opens an `api-check` issue, fetch both pages, decode
them (`internal/devalue`), compare the fields with `internal/vroom/site.go`,
update the structs and fixtures, and add a scenario for what changed.

## Releasing

Releases follow [Semantic Versioning](https://semver.org/). Maintainers
release from `main` once CI is green:

```bash
git tag -a v1.2.3 -m "v1.2.3"
git push origin v1.2.3
```

The `release` workflow runs the full test gate again and then GoReleaser,
which publishes a GitHub release with binaries for Linux, macOS and Windows
and sets the version the server reports.
