# AGENTS.md

deckstrat is a Go CLI that turns one Pokémon TCG card into a tested, legal
deck. `README.md` is the user-facing guide; this file records the things
that are easy to get wrong.

## Build, test, verify

- Run from the repo root. Default paths (`data/tags.json`,
  `data/strat/<format>.json`, `.env.json`) are relative to the working
  directory.
- There is no Makefile, CI, linter config, codegen or migrations. The
  checks are:

  ```sh
  gofmt -l .        # must print nothing
  go vet ./...
  go test ./...
  ```

- The suite is offline: tests use `httptest` and fixtures under
  `testdata/`, plus `internal/catalog/catalogtest.Fake`. Keep new tests
  offline.
- One test: `go test ./internal/tag -run TestName -v`.
- Standard library only: go.mod has no requirements, so the build needs
  no module downloads or vendor/. Keep it that way. Commands parse flags
  with `internal/cli`, a thin layer over `flag` with shorthands, list
  flags and flags after positional arguments.

## Generated and embedded data

- `data/tags.json` is a committed, generated tag store (~5 MB, ~200k
  lines). Do not read it whole; use `go run ./cmd/tag show "<card>"` or
  `jq`. `tag run` rewrites it, preserving human tags and `reviewed`
  entries.
- `data/eval/tags.json` is the hand-checked eval set (15 seed cards). The
  rules were tuned on those seeds, so add unseen cards before trusting
  `tag eval` scores.
- `internal/format/formats/*.json` and `internal/tag/vocab.json` are
  embedded with `go:embed`. A change needs a rebuild (`go run` does it).
  Both decode with `DisallowUnknownFields` and panic at init, so one typo
  breaks every command.
- Formats are data: rotation and ban changes go in
  `internal/format/formats/*.json`, not code. Bans name printings by
  TCGdex ID; reprints of a banned printing are banned too. Update
  `ban_list_checked` when you compare against the source.
- Bump `version` in `internal/tag/vocab.json` when the vocabulary
  changes, then rerun `tag run` so stored tags match.

## Domain model

- A card has three identities: `Name` (copy limits), `FunctionalKey()`
  (reprints, legality, simulation), and `ID` (prices, ownership). Tags are
  keyed by `FunctionalKey`, so reprints share tags; bans are per printing.
- Use `catalog.RuleName` for deck lines and copy limits: it strips catalog
  subtitles such as "(Giovanni)".
- `validate` exits 0 for legal, 1 for illegal or unmatched/unparsed lines,
  2 for usage or catalog errors. Keep those codes.
- Decklists are TCG Live format. Section headers are optional; fractional
  quantities (Limitless averages) are reported as unparsed, not silently
  dropped.

## Config, network, cost

- `.env.json` is gitignored; `.env.example.json` is the template.
  `DECKSTRAT_*` env vars override the file, and `JUSTTCG_API_KEY` is a
  fallback for the JustTCG key.
- TCGdex needs no key. JustTCG needs one.
- `DECKSTRAT_OFFLINE_DIR` points every command at a saved card data
  snapshot (`go run ./cmd/snapshot`, or `--decks` for a copy trimmed to
  some decklists' cards) instead of TCGdex. The mirror in
  `internal/catalog/tcgdex/mirror.go` must answer every request the
  client makes, so a new TCGdex request needs a mirror route and a test.
- HTTP responses are cached under `DECKSTRAT_CACHE_DIR` (default: user
  cache dir). TTLs differ: 24h for `validate`/`search`, 7 days for
  `tag`/`strat`, and the legal pool is cached per day. If results look
  stale, pass `--refresh` to `tag pool` or clear the cache dir.

## Repo notes

- `PLAN.md` is gitignored and untracked; the README references it as the
  roadmap. It will not be in a fresh clone, and it must not be committed.
- `data/tags.json` produces enormous diffs. Avoid running `tag run` unless
  you intend to update it.
