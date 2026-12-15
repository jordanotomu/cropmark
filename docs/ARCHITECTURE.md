# How it works

```
cmd/cropmark         options, exit codes, `cropmark serve`
api, hosted        the Vercel function and its settings
internal/web       the page's HTTP handler: what may be checked, how often, how long
internal/guard     network access for links from strangers
internal/fetch     HTTP client with time, size and redirect limits, no cookies
internal/imgsize   picture dimensions from file headers
internal/parse     tags out of HTML
internal/rules     every limit, every check, and what each app's card contains
internal/inspect   runs the above for a live link or a folder
internal/proof     the sentence, the crops, the reasons and the tags to change
internal/thumb     redraws pictures before they are shown
internal/page      HTML templates, styles and the small script
internal/report    terminal, JSON and HTML output
```

A check goes in one direction: `inspect` fetches and parses, `rules` judges, `proof` decides what to say, and `page` or `report` prints it. `proof` is plain computation with no network and no HTML, so `cropmark --fix`, the report and the web page cannot give different answers.

## Choices

**One template for the web page and the report.** Both are drawn on the server from `internal/page`. The page works with scripts turned off. `app.js` only keeps the page in place while a check runs and adds copy buttons. A front-end framework would have meant a second copy of the drawing code for the report.

**Crops are numbers, not CSS.** `rules.CropTo` gives a rectangle in picture pixels. The proof draws that rectangle, and each card uses the same rectangle as an SVG `viewBox` on the same picture. The mark and the card cannot drift apart.

**Text is cut on the server.** CSS can hide extra lines but cannot say where it stopped, and the page has to mark that spot. `proof/measure.go` estimates line breaks, and a browser test checks that the estimate fits the card.

**New tags hold only known values.** A value in a new tag is copied from the page, measured, or a marked placeholder. A test enforces this for every case.

## How pictures reach the browser

The server fetches the picture, redraws it at up to 1120 pixels, and puts it inside the page as a `data:` address.

| | Through the server (chosen) | Straight from the site, no referrer |
| --- | --- | --- |
| Privacy | The site sees the server. | The site sees each visitor's address. |
| Hotlink blocking | Apps fetch from servers too, so a block here is a fair warning. | A block would look like a broken preview that is really fine, or the reverse. |
| Accuracy | The picture shown is the one that was measured. | The site could send a browser something else. |
| Abuse | The server spends bandwidth and memory. | None. |

The usual risk of fetching for others is becoming an open image proxy. Here there is no address that returns someone else's picture: it exists only inside a result. Redrawing also means no stranger's bytes are passed along. The exception is a site icon in `.ico` format, which Go cannot redraw. It is passed through when it is under 64 KB and its header is valid.

The cost is response size, about 50 to 400 KB for most pages and capped near 2 MB.

## Safety

The public server opens links that strangers paste. These are the rules, where each is enforced, and what tests it.

| Rule | Where | Test |
| --- | --- | --- |
| Only `http` and `https`, ports 80 and 443, no user name in the link | `guard.CheckURL`, on every request and every redirect | `TestCheckURL`, `TestRedirectsAreChecked` |
| No private, loopback, link-local or metadata address | `guard.Public`, after the name is looked up. One bad answer refuses the name. | `TestPublic`, `TestRefusesPrivateAnswers` |
| A name that changes its answer gains nothing | The name is looked up once and the checked address is dialed. The socket is checked again as it connects. | `TestDNSRebinding`, `TestControlRefusesAtConnectTime` |
| Pictures and icons follow the same rules | Same client | `TestRefusesUnsafePictures` |
| 3 MB of HTML, 10 MB of picture, counted after decompression | `fetch`, set in `web` | `TestPageSizeCap` |
| 10 seconds per request, 20 per check, 5 redirects, 8 checks at once | `web` | `TestTimeCap`, `TestRedirects`, `TestConcurrencyCap` |
| 25 megapixels, checked before decoding | `thumb` | `TestRefusesBombs` |
| 20 checks at once per visitor, then 10 a minute. 30 per site, then 20 a minute. | `web/limit.go` | `TestClientLimit`, `TestTargetLimit` |
| Page text is never returned. Tag values are shortened. | `proof`, `page` | `TestNeverReturnsTheBody`, `TestPageSizeCap` |
| Errors do not say what a private name points to | `proof.Explain` | `TestExplainNeverLeaks`, `TestRefusesUnsafeLinks` |
| Other sites cannot start checks with an image, frame or script | `web.source` | `TestOnlyVisitsStartChecks` |
| cropmark does not check itself in a loop | `web.source` | `TestOnlyVisitsStartChecks` |
| Tag values cannot become markup | `html/template`, and a policy that allows no inline code | `TestHostileTagsAreEscaped` |

`--allow-private` lifts the address and port rules for loopback and private networks. Metadata and link-local addresses stay refused. A server on a loopback address also refuses requests that name any other host, so a hostile site cannot point its own name at it (`TestLoopbackHost`).

### What this does not cover

- The rate limits are kept in memory. A serverless host can run several copies, and each counts alone, so add a firewall rule as well. See [DEPLOY.md](DEPLOY.md).
- The per-site limit counts host names. Someone with many names for one server can exceed it.
- The link is part of the page address, so that results can be shared. That puts it in browser history and in the host's request logs. Do not paste a link that is itself a secret.
