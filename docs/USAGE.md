# Using the command line

```sh
ogpeek example.com                          # https:// is assumed
ogpeek https://a.example https://b.example  # several pages at once
ogpeek --fix example.com                    # what is wrong, and the tags to change
ogpeek --html report.html example.com       # the same page as the web version, in one file
ogpeek --json example.com | jq .summary
ogpeek --dir ./dist --base https://example.com --strict
```

## Options

| Option | Meaning |
| --- | --- |
| `--fix` | Print one sentence and the tags to change, in place of the list of checks. Not with `--json`. |
| `--html file` | Write a report as one self-contained file. |
| `--json` | Write JSON to stdout. |
| `--dir folder` | Check every `.html` file in a folder without using the network. |
| `--base url` | The site's address, for `--dir`. The default is each page's own `og:url` or canonical link. |
| `--strict` | Fail on warnings too. |
| `-q`, `--quiet` | Show only warnings and failures. |
| `--no-images` | Do not fetch pictures. |
| `--timeout 15s` | Time allowed for each request. |
| `--max-redirects 10` | Redirects to follow. |
| `--no-color` | Plain output. `NO_COLOR` works too. |

The exit status is `0` when every check passes, `1` when one fails (or warns, with `--strict`), and `2` for a bad option or a file that cannot be read or written. Notes never change it.

## The web page on your machine

```sh
ogpeek serve                     # public sites only, like the hosted version
ogpeek serve --allow-private     # also localhost and your own network, on any port
ogpeek serve --addr 127.0.0.1:9000
```

`--allow-private` is refused unless the server listens on a loopback address. Otherwise anyone who could reach it could use it to look around your network.

## Checking a built site

Each file becomes a page URL: `blog/post/index.html` is checked as `<origin>/blog/post/`. The origin is `--base` if given, otherwise the page's own `og:url` or canonical link, otherwise a placeholder. Relative references resolve exactly as they would once deployed, and image URLs on the site's origin are read from the folder, so `https://example.com/og.png` is checked as `./dist/og.png`. Images on other hosts (a CDN, say) are reported as not checked; run ogpeek against the deployed page to fetch them.

## In CI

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

The build fails when a check fails, and the report is attached either way.
