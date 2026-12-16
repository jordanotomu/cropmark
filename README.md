# cropmark

cropmark shows how a link's preview will look in six apps, what gets cropped or cut off, and which tags to change.

![The cropmark page checking jordanotomu.com. The preview picture has a red square drawn on it where apps crop it, beside six small cards and the tags to change.](docs/page.png)

## Try it

Open **[cropmark-alpha.vercel.app](https://cropmark-alpha.vercel.app)** and paste a link.

Or run it yourself. 
You need [Go](https://go.dev/dl/) 1.26 or newer.

```sh
go install github.com/jordanotomu/cropmark/cmd/cropmark@latest
cropmark serve              # open http://127.0.0.1:8097 and paste a link
```

Or stay in the terminal:

```sh
cropmark --fix example.com  # one sentence on what is wrong, and the tags to change
cropmark example.com        # every check
cropmark --dir ./dist       # a site you have built but not published
```

To check a site running on your own machine, use `cropmark serve --allow-private`.

## What it does

- Draws the crop each app makes on your real picture, at scale.
- Gives each card one reason for how it looks, such as "575 wide is under 600".
- Writes the corrected tags for you. It never makes up a value: anything you need to fill in is marked.
- Runs in CI, so a broken preview can stop a deploy.
- Opens only public web addresses when it runs as a server, even if a link redirects or its DNS changes halfway.

The apps are iMessage, X, LinkedIn, Facebook, Slack and Discord. The crops and text limits are close estimates, because most of these apps do not publish theirs.

## Docs

- [Using the command line](docs/USAGE.md): every option, offline checks and CI
- [What is checked](docs/CHECKS.md): each rule and where its number comes from
- [How it works](docs/ARCHITECTURE.md): the design, the safety rules and the choices behind them
- [How it looks](docs/DESIGN.md): colors, type and components
- [Putting it online](docs/DEPLOY.md): Vercel setup

## License

[MIT](LICENSE). The typeface is Schibsted Grotesk, under the [Open Font License](internal/page/assets/OFL.txt).
