# What is checked

Apps change their previews without saying so, and most publish no limits. Every number lives in one file, [`internal/rules/limits.go`](../internal/rules/limits.go), with a comment on its source. Treat them as commonly cited guidance. The ones marked *heuristic* are cropmark's own judgement.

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

These are notes only and never fail a check: one redirect, a missing `og:site_name`, `og:image:alt` or `theme-color`, several `og:image` tags, `og:` tags written with `name=`, a picture behind a redirect, an `og:url` on another host, and `http` pictures on a local server.

## How each card is built

| App | Reads | Large picture when | Crops the large picture to |
| --- | --- | --- | --- |
| iMessage | `og:`, then the page title | it is at least 600 by 315 | not cropped |
| X | `twitter:`, then `og:` | `twitter:card` is `summary_large_image` | 2:1 |
| LinkedIn | `og:`, then the page title | it is at least 600 by 315 | 1.91:1 |
| Facebook | `og:`, then HTML | it is at least 600 by 315 | 1.91:1 |
| Slack | `og:`, `twitter:`, then HTML | it is at least 600 by 315 | not cropped |
| Discord | `og:`, `twitter:`, then HTML | `twitter:card` is `summary_large_image` | not cropped |

Every app shows small pictures as a square cut from the middle. The lines of text each card keeps are in the same file.

Apps cut text by width, not by counting letters. cropmark estimates the width from the letter widths of Helvetica, so "ILLINI" and "WOMBAT" are treated differently and Japanese text is measured as full-width. The result can be a word off.

The cards are generic drawings with text labels, not screenshots of the apps.

## Known gaps

- JPEGs that rely on an EXIF rotation flag are measured and drawn unrotated.
- AVIF pictures are recognized but not measured.
- Pages that are not UTF-8 are read as if they were.
- Slack prefers oEmbed when a site offers it. cropmark does not read oEmbed.
- A picture over 25 megapixels is measured, but only its outline is drawn.
