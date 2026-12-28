# vroom-mcp

Read-only MCP server (stdio) for [vroom.be](https://www.vroom.be), a Belgian
marketplace where dealers advertise new and used cars (about 1,900 electric
cars at the end of 2026). It reads the same page data the vroom.be website
loads and never runs anything from it.

[![ci](https://github.com/gjoris/vroom-mcp/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/gjoris/vroom-mcp/actions/workflows/ci.yml?query=branch%3Amain)
[![live API check](https://github.com/gjoris/vroom-mcp/actions/workflows/live-check.yml/badge.svg?branch=main)](https://github.com/gjoris/vroom-mcp/actions/workflows/live-check.yml?query=branch%3Amain)
[![coverage](https://img.shields.io/badge/coverage-100%25-brightgreen)](scripts/coverage.sh)
[![release](https://img.shields.io/github/v/release/gjoris/vroom-mcp)](https://github.com/gjoris/vroom-mcp/releases/latest)
[![Go version](https://img.shields.io/github/go-mod/go-version/gjoris/vroom-mcp)](go.mod)
[![license](https://img.shields.io/github/license/gjoris/vroom-mcp)](LICENSE)

Not affiliated with vroom.be. Use it for personal searches and keep the
built-in throttle.

## Tools

| Tool | What it does |
|------|--------------|
| `search_cars` | Filters: `make`, `model`, `fuel`, `query` (free text on make, model and version), `price_min`/`price_max` (EUR incl. VAT), `year_min`/`year_max` (first registration), `km_min`/`km_max`, `condition` (`used`, `new`, `all`), `include_private`, `postcode` + `radius_km`, `sort` (`price`, `km`, `year`, `distance`, `newest`), `limit` (1-100, default 25), `offset`. Returns per car: id, URL, title, version, price and previous price, km, first registration, power, fuel, body, colour, condition, certified programme (e.g. My Way, Audi Approved :plus), Car-Pass link, dealer (name, postcode, city, phone), straight-line `distance_km` and dedup keys. |
| `get_car` | By URL, slug or id (an id once a search has returned it): VIN, equipment checklist, `heat_pump` / `tow_hitch` / `camera_360` as `yes`, `no` or `unknown` with `basis` and `source`, battery capacity and state of health and warranty as far as the listing mentions them, price excl. VAT, price history, dealer address, phone and VAT number, the dealer's description (untrusted text), images and the listing URL. |

Fuel keys: `electric`, `petrol`, `diesel`, `hybrid` (includes plug-in
hybrids), `cng`, `hydrogen`; Dutch and French names work too (`elektrisch`,
`benzine`, `hybride`, ...). Makes are matched without regard to case, accents
or punctuation, and common aliases such as `Mercedes-Benz`, `VW` or
`Lynk & Co` resolve to the site's own names.

### Matching the same car on other sites

vroom.be shows many cars that are also on AutoScout24, Gocar or the brand
sites. Every car carries `dedup` keys:

- `vin` (from `get_car`) and `carpass_id` (the Car-Pass report id, also in
  search results) identify one car;
- `key` is `make|model|first registration month|km|price|dealer postcode` in
  lower case, for sites without VIN. Identical new stock at one dealer can
  share a key; then `shared_by` says how many cars have it, and you should
  match on `vin` or `carpass_id` instead.

### Equipment flags

`basis: listing` means the dealer's equipment checklist or text says so (a
negation such as "zonder trekhaak" gives `no`). `basis: model rule` means the
listing is silent and a manufacturer source says the item is standard on that
model and year, or that it is optional (status stays `unknown`, with a note
to ask the dealer). The rules and their sources are in
[`internal/vroom/heatpump.go`](internal/vroom/heatpump.go).

## Install

Download a binary for your platform from the
[latest release](https://github.com/gjoris/vroom-mcp/releases/latest), or
install with Go:

```bash
go install github.com/gjoris/vroom-mcp/cmd/vroom-mcp@latest
```

Register it with Claude Code (or any MCP client that speaks stdio):

```bash
claude mcp add --scope user vroom -- "$(go env GOPATH)/bin/vroom-mcp"
```

## Configuration

| Variable | Default | Meaning |
|----------|---------|---------|
| `VROOM_MIN_INTERVAL` | `1.1s` | Time between requests to vroom.be; at least `1s`. |
| `VROOM_CACHE_TTL` | `15m` | How long pages are cached in memory; `0` turns the cache off. |
| `VROOM_MAX_PAGES` | `30` | Result pages (100 cars each) one search may read, 1-100. |

## Behaviour

- **Server-side filters:** fuel, make (the brand page), price, km and
  condition go to the site, so a narrow search reads few pages. Model, year,
  free text, seller type and distance are filtered locally on the cars read.
- **Paging:** the site returns 100 cars per page; one search reads at most
  `VROOM_MAX_PAGES` pages and sets `truncated` with a note when there were
  more. All electric cars (about 19 pages) take some 20 s the first time and
  come from the cache afterwards.
- **Distance:** a straight line between the centroid of your postcode and the
  centroid of the dealer's postcode ([GeoNames](https://www.geonames.org/),
  CC BY 4.0), so it can be off by a few km.
- **Politeness:** one request at a time, at least 1 s apart, plain browser
  User-Agent, no cookies, no personal data.
- **Untrusted data:** pages are decoded from JSON into fixed structs;
  control characters are stripped from dealer text, which is returned as
  plain data and never interpreted.

## Terms of use and limits

- **Personal use only.** The [vroom.be terms](https://www.vroom.be/nl/gebruiksvoorwaarden)
  forbid using automated systems to extract data for commercial purposes and
  collecting information at large scale. This server is meant for one person's
  own car search: it is throttled, cached and capped per search. Do not use
  it to copy or republish the site's stock. `robots.txt` allows the pages it
  reads (`/nl/aanbod`, `/nl/tweedehands-autos/`).
- **Only professional sellers.** vroom.be lists dealer stock; every one of
  the 1,900 electric listings checked on 2026-12-28 had a company as seller.
  `include_private` exists for completeness and only matters if the site ever
  shows listings without a seller company.
- **Sellers without a showroom** (online sellers with home delivery, such as
  Autohero) have no postcode, so they get no `distance_km` and a radius search
  leaves them out (counted in `excluded_without_address`).
- **Ids need a search first.** The site has no lookup by listing id
  (`/nl/tweedehands-autos/<id>` answers HTTP 410), so `get_car` accepts an id
  only after `search_cars` returned it in the same session; the URL or slug
  always works.
- **Equipment and battery come from dealers.** The equipment checklist is
  often incomplete, vroom.be has no battery or warranty fields for most cars,
  and state of health or warranty are only found when the dealer writes them
  in the description. `unknown` means "not stated", not "absent".
- **Year filter is local.** The site's own age filter has undocumented
  semantics, so `year_min`/`year_max` are applied to the cars read.

## Development

```bash
gofmt -l .
go vet ./...
scripts/coverage.sh                            # unit + BDD tests, 100% gate
VROOM_LIVE=1 go test -run TestLiveStdio -v .   # real site over stdio
```

`VROOM_LIVE_POSTCODE` picks the postcode of the live test (default `2800`).
See [CONTRIBUTING.md](CONTRIBUTING.md) for the TDD/BDD rules and the release
process.

## Fragile parts

- vroom.be has no public API. The server reads the SvelteKit `__data.json`
  twin of `/nl/aanbod` and `/nl/tweedehands-autos/<slug>` and decodes the
  devalue format in [`internal/devalue`](internal/devalue). Field names come
  from those pages (`internal/vroom/site.go`); the weekly
  [live check](.github/workflows/live-check.yml) opens an issue when they
  change.
- Query parameters (`fuel_type`, `budget_min`/`budget_max`,
  `mileage_min`/`mileage_max`, `vehicle_status`, `per_page`, `page`) were read
  from the site's own links and tested by hand; they are not documented.

## License

[MIT](LICENSE). Postcode centroids in `internal/geo/be_postcodes.tsv` come
from GeoNames (CC BY 4.0).
