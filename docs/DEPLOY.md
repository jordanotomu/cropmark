# Putting it online

The repository is ready for Vercel. `vercel.json` sends every request to one Go function, `api/index.go`, which runs the same handler as `cropmark serve`. Nothing has been deployed yet.

1. In Vercel, import the GitHub repository. Leave the framework as "Other" and change no build settings.
2. Keep "Automatically expose System Environment Variables" on. The page uses the production address for its own preview tags.
3. Deploy, then open the site and check a link. Also confirm that `/page.css` loads, which shows that requests reach the function with their original path.
4. In Firewall, add a rate limit rule for `/` with a query containing `url=`: 30 requests a minute per IP address. The limits inside the function are per copy of the function, so this is the one that holds under load.
5. Add a spend limit.

No secrets or other variables are needed.

Deploy from Git. A build made on a Mac with `vercel build` compiles, but its output names the wrong processor type.

`public/` holds only `robots.txt`, which asks crawlers not to open results. Vercel serves that folder as is, and its presence keeps the source files from being published as static files.

## Another host

`cropmark serve --addr 0.0.0.0:8080` works anywhere Go runs. It limits visitors by the address of the connection. Behind a proxy, every visitor would share one limit, so either limit at the proxy or set `ClientIP` in `internal/web` to read the header your proxy sets.
