# deckstrat

deckstrat turns one card into a tested, rated, tournament-ready deck.

Today it can look up cards and prices, check a TCG Live decklist against
Standard, Expanded or Gym Leader Challenge with a reason for every problem,
build a first deck around a starter Pokémon, and work out a deck's draw
odds.

## Setup

Requires Go 1.24+. deckstrat uses only the Go standard library, so it
builds with no module downloads.

Card data comes from [TCGdex](https://tcgdex.dev), which needs no key.
Prices come from [JustTCG](https://justtcg.com), which needs an API key.
Copy `.env.example.json` to `.env.json` and add your key:

```json
{
  "development": {
    "just_tcg_api_key": "tcg_..."
  }
}
```

Any setting can also come from an environment variable, which overrides the
file:

| Variable                     | Purpose                                        |
| ---------------------------- | ---------------------------------------------- |
| `DECKSTRAT_JUST_TCG_API_KEY` | JustTCG API key                                |
| `JUSTTCG_API_KEY`            | JustTCG API key, if the above is unset         |
| `DECKSTRAT_CACHE_DIR`        | Catalog cache (default: user cache dir)        |
| `DECKSTRAT_ENV`              | Section of the config file (`development`)     |
| `DECKSTRAT_CONFIG`           | Config file path (default `.env.json`)         |
| `DECKSTRAT_OFFLINE_DIR`      | Saved card data to use instead of TCGdex       |

TCGdex responses are cached on disk for 24 hours.

### Running offline

deckstrat can run with no network, from a saved copy of the card data.
Save the copy while you have network:

```sh
go run ./cmd/snapshot                  # writes data/tcgdex
go run ./cmd/snapshot --series sv,me   # only some series
```

By default it saves the Black & White through Mega Evolution series,
which every supported format draws from. Then point deckstrat at it:

```sh
export DECKSTRAT_OFFLINE_DIR=data/tcgdex
go run ./cmd/validate testdata/decks/lucario_standard.txt
```

With `DECKSTRAT_OFFLINE_DIR` set, every command reads card data from the
copy and never calls TCGdex. A card that is not in the copy is reported
as not found. JustTCG prices still need the network.

A full copy is over 15,000 files. For a smaller copy, trim a saved one
to the cards in some decklists, in every printing. This needs no network:

```sh
go run ./cmd/snapshot --decks testdata/decks/*.txt   # writes data/tcgdex-decks
export DECKSTRAT_OFFLINE_DIR=data/tcgdex-decks
```

A card that no decklist names is then reported as not found.

## Commands

Search the card catalog:

```sh
go run ./cmd/search --name "Mega Lucario ex"
go run ./cmd/search --set MEG --number 77        # TCG Live set code and number
```

Search prices:

```sh
go run ./cmd/search --source justtcg --name "Mega Lucario ex"
```

Validate a decklist exported from TCG Live:

```sh
go run ./cmd/validate testdata/decks/lucario_standard.txt
go run ./cmd/validate --format glc --export deck.txt
pbpaste | go run ./cmd/validate -
```

`validate` exits 0 when the deck is legal, 1 when it is not and 2 on errors.

`--export` writes the deck back in TCG Live's format. Lines that came in
with a set code are kept as written; lines without one get a printing from
the catalog. Both kinds import into TCG Live and the Limitless deck
builder (checked 2026-11-05 with a 60-card Standard list).

Show a deck's draw odds:

```sh
go run ./cmd/odds testdata/decks/lucario_standard.txt
go run ./cmd/odds --need "Riolu, Buddy-Buddy Poffin" --need "2 Basic {F} Energy" deck.txt
```

`odds` prints the mulligan chance and, for each card, the chance to have at
least one in the opening hand and by each turn (`--turns`, default 4), plus
the chance it is prized. Each `--need` is `[count] name[, name...]`, where
the names are interchangeable outs. With several needs it also shows the
chance to meet all of them. Add `--json` for machine-readable output.

Every figure is exact, not simulated, and assumes a playable opening hand.
Turn N counts that turn's draw, which is the same going first or second
because the player going first draws on turn 1. Only the deck's own draws
count: list search cards such as Ultra Ball as outs to include them.

### Building from a starter

```sh
go run ./cmd/strat "Dragapult ex TWM 130"
```

`strat` prints the starter's needs, every pick with the reason it is
there, Pokémon worth testing as partners, the format check and a TCG Live
export. It is v1 of the strat engine:

- Picks come from card **tags**: needs and provides terms from a fixed
  vocabulary (`internal/tag/vocab.json`). A Stage 2 needs evolution
  acceleration, so Rare Candy goes in; Phantom Dive costs Fire and
  Psychic, so Fire and Psychic Energy and acceleration go in.
- Role counts and staples are hand-set in `data/strat/standard.json`
  until tournament co-occurrence data exists. Staples are checked against
  the legal pool, so a rotated card is skipped with a note.
- Only Pokémon starters are supported, and one engine Pokémon line is
  added from the config's list. Tech Pokémon are left to you; the
  partner list is where to start.

### Tags

```sh
go run ./cmd/tag pool                      # build today's legal pool (cached)
go run ./cmd/tag run                       # tag the pool with rules into data/tags.json
go run ./cmd/tag show "Ultra Ball MEG 131" # a card's tags and why
go run ./cmd/tag eval                      # score against data/eval/tags.json
```

The rules tagger reads stats and text patterns, and every tag quotes what
matched. Human tags win over rule tags, and entries marked `reviewed` are
never changed. Tags attach to the functional card, so reprints share them.

`data/eval/tags.json` is the hand-checked eval set. It has 15 seed cards;
the plan is about 200, and the rules were tuned on the seed cards, so add
unseen ones before trusting the scores.

### Tagging from card images

`tag images` indexes a directory of card photos and tags the cards it
recognises. Filenames are read as `NNN - Name Set Name Code Number.jpg`,
and each image is matched to a catalog card by set code, collector number
and name.

```sh
go run ./cmd/tag images --dir /path/to/images --format expanded --dry-run
go run ./cmd/tag images --dir /path/to/images --format expanded
```

Cards are tagged from their catalog text. Images the catalog cannot match
are skipped. The image index is cached, so a second run skips indexing.
`--dry-run` reports what would be tagged and exits. Card images are not
part of this repository.

## Layout

| Path                      | What it holds                                         |
| ------------------------- | ----------------------------------------------------- |
| `internal/catalog`        | Card model and the `Catalog` interface                |
| `internal/catalog/tcgdex` | TCGdex catalog client, snapshot and offline mirror    |
| `internal/price`          | Price quotes and the `price.Source` interface         |
| `internal/price/justtcg`  | JustTCG price client                                  |
| `internal/format`         | Format records (`formats/*.json`) and deck validation |
| `internal/deck`           | TCG Live decklist parsing, resolution and export      |
| `internal/odds`           | Exact mulligan, draw and prize odds                   |
| `internal/config`         | Config loading                                        |
| `internal/cli`            | Flag parsing on top of the standard `flag` package    |
| `internal/httpcache`      | On-disk HTTP cache                                    |
| `internal/pool`           | A format's legal cards, one printing per card         |
| `internal/tag`            | Tag vocabulary, rules tagger, eval                    |
| `internal/cardimg`        | Card image index: filename to catalog card            |
| `internal/strat`          | The strat engine: starter to deck                     |

Formats are data. A rotation or ban is an edit to
`internal/format/formats/*.json`, not a code change.

- Bans list specific printings by TCGdex ID, because different cards share
  names (only two of Lost Thunder's Unown are banned in Expanded).
  Reprints of a banned printing are banned with it. A ban with no
  printings covers every card with that name.
- Standard and Expanded bans come from pokemon.com's banned card list,
  GLC bans from gymleaderchallenge.com. `ban_list_checked` records when
  each list was last compared with its source.
- A set becomes legal 14 days after its release date
  (`set_legal_delay_days`). Earlier, cards from it are reported as
  `not-yet-legal`.

## Tests

```sh
go test ./...
```

Tests use recorded API responses and make no network calls.

## Card data

Card data comes from TCGdex, whose database is under the MIT License.
deckstrat is not produced, endorsed, supported or affiliated with Nintendo
or The Pokémon Company. The repository holds no card images.

The MIT License covers deckstrat's own code and docs. It does not cover
Pokémon card names, text or other Pokémon content, which are © Pokémon and
© Nintendo/Creatures Inc./GAME FREAK inc. No copyright or trademark
infringement is intended.

## License

MIT. See [LICENSE](LICENSE).
