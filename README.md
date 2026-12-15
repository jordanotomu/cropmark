# ogpeek

**See how your link will look before you share it.**

ogpeek is a small Go CLI that reads a page's link-preview metadata (Open Graph, Twitter/X cards, title, description, canonical, icons), measures the preview image, flags what will break, and mocks the card in six apps. It works against a live URL or, offline, against a folder of built HTML, so it can gate a deploy in CI.

![ogpeek HTML report: mock preview cards for six apps in Windows 98 style windows, followed by the list of checks](docs/report.png)

<sub>The `--html` report for the two fixture pages in `testdata/site`, served on 127.0.0.1 and captured with headless Chrome.</sub>

## Why

A link preview is often the first thing people see of a page, and it is easy to break without noticing: a relative `og:image`, a portrait photo that gets cropped to a sliver, a `twitter:card` typo, two plugins writing conflicting `og:title`s. Each platform's debugger checks only its own card and only after you deploy. ogpeek checks all of them at once, before you ship.

## Install

```sh
go install github.com/jordanotomu/ogpeek/cmd/ogpeek@latest
```

Or build from source:

```sh
git clone https://github.com/jordanotomu/ogpeek && cd ogpeek
make build        # writes bin/ogpeek
```

Requires Go 1.26 or newer. The only dependency outside the standard library is `golang.org/x/net/html`.

## Usage

```sh
ogpeek example.com                          # check a live page (https:// is assumed)
ogpeek https://a.example https://b.example  # several pages, checked concurrently
ogpeek --html report.html example.com       # also write the HTML report with mock cards
ogpeek --json example.com | jq .summary     # machine-readable output
ogpeek --dir ./dist                         # check built HTML offline
ogpeek --dir ./dist --base https://example.com --strict   # CI gate
```

| Flag | Meaning |
| --- | --- |
| `--dir folder` | Check every `.html` file under a folder without touching the network. |
| `--base url` | Site origin for `--dir`. Defaults to each page's `og:url` or canonical origin. |
| `--json` | Write JSON to stdout. |
| `--html file` | Write a self-contained HTML report (inline CSS, images as `data:` URIs, no external requests). |
| `--strict` | Exit non-zero on warnings as well as failures. |
| `-q`, `--quiet` | Show only warnings and failures. |
| `--no-images` | Skip fetching or reading preview images. |
| `--timeout 15s` | Per-request timeout. |
| `--max-redirects 10` | Redirects to follow before giving up. |
| `--no-color` | Disable colour. `NO_COLOR` is honoured too. |

Exit status: `0` when every check passes, `1` when a check fails (or warns, with `--strict`), `2` for usage or I/O errors. Notes (`INFO`) never affect the exit status.

### Example output

```text
$ ogpeek --dir testdata/site -q
ogpeek  testdata/site/blog/broken/index.html
        offline as https://ogpeek.example/blog/broken/

  Checks
    WARN  og:title length      89 characters; likely truncated after about 70
    FAIL  twitter:card         "large" is not a card type X recognises (summary, summary_large_image, app, player)
    WARN  og:image URL         relative "square.png" (resolves to https://ogpeek.example/blog/broken/square.png); not every scraper resolves relative image URLs
    WARN  og:image dimensions  300×300; under 600×315 many platforms show a small thumbnail (1200×630 recommended)
    FAIL  twitter:image fetch  /missing.jpg not found in testdata/site
    WARN  canonical vs og:url  canonical https://ogpeek.example/blog/broken but og:url https://ogpeek.example/blog/broken/; shares and search may count as different pages
    WARN  og:title             2 conflicting values ("Ten reasons your link previews look broken, and what to do …" vs "Why previews break"); platforms disagree on which wins
    WARN  <title>              2 <title> elements; only the first counts
    WARN  tag placement        1 tag is inside <body> (og:description); some scrapers only read <head>
    WARN  icon                 https://ogpeek.example/favicon.ico: /favicon.ico not found in testdata/site; iMessage and Slack show the site icon

  10 passed · 8 warnings · 2 failed · 4 notes

ogpeek  testdata/site/index.html
        offline as https://ogpeek.example/

  18 passed · 0 warnings · 0 failed · 0 notes

2 targets  28 passed · 8 warnings · 2 failed · 4 notes
```

Without `-q`, each target also gets a **Preview** block (the title, description, image, site and card type a scraper would pick) and every passing check.

### Offline mode (`--dir`)

Each file becomes a page URL: `blog/post/index.html` is checked as `<origin>/blog/post/`. The origin is `--base` if given, otherwise the page's own `og:url` or canonical link, otherwise a placeholder. Relative references resolve exactly as they would once deployed, and image URLs on the site's origin are read from the folder, so `https://example.com/og.png` is checked as `./dist/og.png`. Images on other hosts (a CDN, say) are reported as not checked; run ogpeek against the deployed page to fetch them.

## Use it in CI

```yaml
# .github/workflows/deploy.yml
- uses: actions/setup-go@v5
  with:
    go-version: stable
- name: Check link previews
  run: |
    go install github.com/jordanotomu/ogpeek/cmd/ogpeek@latest
    ogpeek --dir ./dist --base https://example.com --strict --html ogpeek-report.html
- name: Upload preview report
  if: always()
  uses: actions/upload-artifact@v4
  with:
    name: ogpeek-report
    path: ogpeek-report.html
```

The build fails when a check fails (or warns, with `--strict`), and the HTML report with the mock cards is attached to the run either way.

## Checks

Platforms change their unfurlers without notice and most never publish limits. Every number below lives in one table, [`internal/rules/limits.go`](internal/rules/limits.go), with a comment on where it comes from. Treat them as **commonly cited guidance, not official specs**; values marked *heuristic* are ogpeek's own judgement.

| Check | Fails when | Warns when | Basis |
| --- | --- | --- | --- |
| HTTP status | not 2xx | | |
| Content type | | page is not `text/html` | |
| Redirects | | more than 1 hop | heuristic |
| `og:title` | no `og:title` and no `<title>` | only `<title>` is set | Open Graph protocol |
| Title length | | over 70 characters | X card docs have listed 70 |
| `og:description` | | missing with no meta description | |
| Description length | | over 200 characters | X card docs have listed 200 |
| `og:type`, `og:url` | | missing, or `og:url` not absolute | Open Graph protocol lists them as required |
| `twitter:card` | not a type X recognises; large card with no image | missing | X card docs |
| `og:image` | no image tag at all | only `twitter:image` | |
| Image URL | non-http scheme (`data:` etc.) | relative, protocol-relative, or `http` | |
| Image reachable | error or non-2xx | | |
| Image content type | not `image/*` | | |
| Image format | SVG or unreadable | AVIF, ICO or other | X card docs name JPG, PNG, WebP, GIF |
| Image dimensions | under 200×200 | under 600×315, or over 4096 | Facebook sharing guidance; X card docs |
| Image aspect | | large-card image far from 1.91:1 (±0.15) | 1.91:1 commonly cited; tolerance heuristic |
| Image file size | over 8 MiB | over 5 MiB | 8 MB commonly cited for Facebook; 5 MB for X and LinkedIn |
| Declared size | | `og:image:width/height` disagree with the file | |
| Canonical | | differs from `og:url`, or several canonicals | |
| Duplicates | | conflicting values for a single-valued tag, several `<title>`s or meta descriptions | |
| Tag placement | | preview tags inside `<body>` | |
| Icon | | declared or `/favicon.ico` icon unreachable | |

Notes (`INFO`, never fatal): one redirect, missing `og:site_name`, `og:image:alt` or `theme-color`, several `og:image`s, `og:*` tags written with `name=` instead of `property=`, an image behind a redirect, `og:url` on another host, `http` images on a loopback dev server, and the square crop of X's `summary` card.

### Mock previews

The HTML report renders a card for each app, using that app's commonly observed fallback chain (for example X reads `twitter:*` first and falls back to `og:*`), its large-versus-thumbnail rule, and approximate truncation:

| App | Title / description / image | Large image when | Also uses |
| --- | --- | --- | --- |
| iMessage-style | `og:title`, no description, `og:image` | image is at least 600×315 | site icon when there is no image |
| X / Twitter | `twitter:*` then `og:*` | `twitter:card` is `summary_large_image` | |
| LinkedIn | `og:*`, description hidden | image is at least 600×315 | |
| Slack | `og:*` then `twitter:*` then HTML | image is at least 600×315 | site icon |
| Discord | `og:*` then `twitter:*` then HTML | `twitter:card` is `summary_large_image` | `theme-color` accent |
| Facebook | `og:*` then HTML | image is at least 600×315 | |

The cards are generic approximations with text labels only, no logos or brand assets, and are not screenshots of the real apps.

## How it works

```
cmd/ogpeek         flags, exit codes, concurrency across targets
internal/fetch     polite HTTP client: timeouts, body caps, redirect limit, no cookies
internal/imgsize   PNG/JPEG/GIF/WebP/ICO dimensions from headers only
internal/parse     tokenizer-based metadata extraction, relative URL resolution
internal/rules     limits table, checks, per-platform card resolution
internal/inspect   ties it together for live URLs and --dir folders
internal/report    terminal, JSON and HTML output
```

Being a good citizen: every request sends `User-Agent: ogpeek/<version> (+https://github.com/jordanotomu/ogpeek)`, has a 15 s timeout, follows at most 10 redirects, never stores or sends cookies, and reads at most 5 MiB of HTML. Images are probed by decoding only their headers; when the server sends `Content-Length`, ogpeek stops downloading as soon as it knows the dimensions (without it, the rest is streamed and counted, never stored). Only `--html` keeps image bytes, so it can embed them.

## Development

```sh
make test       # go test ./...
make race       # go test -race ./...
make lint       # go vet and a gofmt check
make golden     # rewrite golden files after an intentional output change
make demo       # serve the fixture site on 127.0.0.1:8098 and write report.html
make fixtures   # redraw the fixture PNGs
```

Tests are table-driven and run against `httptest` servers bound to 127.0.0.1 and the HTML fixtures in `testdata/site`. Terminal and JSON output are pinned by golden files in `internal/report/testdata/golden`.

## Roadmap

- `--fetch-remote` in `--dir` mode, to check CDN-hosted images during a CI build
- oEmbed discovery, which Slack and others prefer over meta tags
- Charset detection for pages that are not UTF-8
- EXIF orientation for JPEGs, which can swap width and height
- AVIF dimensions (the `ispe` box)
- `--platform` to limit checks and cards to the apps you care about
- A sitemap mode that checks every URL in `sitemap.xml`
- Prebuilt binaries via the included `.goreleaser.yaml` once the first version is tagged

## License

[MIT](LICENSE) © Jordan Otomu
