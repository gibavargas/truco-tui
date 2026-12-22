# Third-Party Attribution

## List of Dirty, Naughty, Obscene, and Otherwise Bad Words (LDNOOBW)

- **Source:** https://github.com/LDNOOBW/List-of-Dirty-Naughty-Obscene-and-Otherwise-Bad-Words
- **Commit:** `5faf2ba42d7b1c0977169ec3611df25a3c08eb13`
- **License:** Creative Commons Attribution 4.0 International (CC-BY-4.0) — see [`LICENSE`](./LICENSE).
- **Origin:** Originally compiled and released by Shutterstock, Inc. and maintained by the LDNOOBW community across 28 languages.
- **Modifications:** The raw language word lists in `lists/*.txt` are preserved verbatim from upstream. False-positive exclusions, diacritic-sensitive matching rules, and Truco domain allowlists are applied programmatically at runtime in `internal/chatguard/multilingual.go`.

## go-away

- **Source:** https://github.com/TwiN/go-away (`v1.8.0`, declared in `go.mod`)
- **License:** MIT License
- **Usage:** Used in `internal/chatguard/multilingual.go` for leetspeak and special-character evasion detection alongside Unicode multilingual moderation.
