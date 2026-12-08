# Configuration and security

## The Echo access key

Echo Requests talks to the Echo platform with an **Images & Platform** access key. Create one in the Echo platform under
*Settings → Keys*; the secret is shown once.

| Variable | What it is |
|---|---|
| `ECHO_KEY_NAME` | The key's name. |
| `ECHO_KEY` | The key's secret. |
| `ECHO_API` | The API address. Default `https://api.echohq.com`; you should not need to change it. |
| `ECHO_REQUESTS_NO_UPDATE_CHECK` | Set to any value to stop the page looking for a newer release (same as `--no-update-check`). |

The key's role needs these permissions:

| Permission | Needed for |
|---|---|
| `repositories.read` | Checking: looking up packages and their versions. |
| `image_requests.read` | Seeing what you have already requested, and `status`. |
| `image_requests.write` | Requesting what's missing. |

Without `image_requests.write` the checks still work and requesting fails with a clear message. An access key that
belongs to the whole organization may be refused for operations that act for a user; if requests are refused with
`403`, use a personal key whose role can file requests.

**Keep the secret out of files, shell history and images.** Read it from your secret store or password manager into the
environment of the one command that needs it, rather than exporting it in a profile. For example on macOS, with the key
saved in the Keychain under a name of your choosing:

```sh
ECHO_KEY_NAME=my-key-name ECHO_KEY="$(security find-generic-password -s my-echo-key -w)" echo-requests plan package.json
```

In Docker or CI pass it as a runtime secret or environment variable, never as a build argument.

## The web page

`echo-requests serve` listens on `127.0.0.1:8090` by default, and:

- **Files requests with its own key.** Anyone who can open the page can check packages and request artifacts as that key.
  Keep it on loopback, or put authentication in front of it (a reverse proxy with single sign-on, for example) before
  binding it to a network address. It prints a warning if you do.
- **Never sends the key to the browser.** The browser only talks to the program's own API.
- **Stores nothing.** Uploaded files are read in memory for the one request and discarded. There is no database.
- **Only requests what you click.** Checking never files anything; the Request button sends exactly the list shown.
- **Installs updates only for the machine it runs on.** The update API's install and restart calls are refused when they
  come from another host or through a proxy.
- **Refuses cross-site requests.** Requests must be same-origin, and on loopback the `Host` header must name loopback,
  which stops a web page you visit from reaching the program through DNS rebinding. Behind a TLS-terminating proxy it
  honors `X-Forwarded-Proto` for the link-preview URLs.
- **Serves a strict Content-Security-Policy** and renders everything from your files as text, never as HTML.

## What is sent where

| To | What |
|---|---|
| Echo (`api.echohq.com`) | The key (to get a short-lived token), package names and versions, and, when you request, the `source/name=version` values. |
| GitHub (`api.github.com`, and `github.com` downloads when you choose to update) | A request for the latest release when the program starts and every few hours, with a user agent like `echo-requests/0.2.0`; nothing else. `--no-update-check` turns it off. See [Updating](08-updating.md). |
| The public registries (npm, PyPI, Maven Central, NuGet, the Go proxy) | The package names of **unpinned** dependencies, to find their latest version; and the names **and versions** of dependencies Echo is missing, to confirm they are published (Echo only builds public packages). A private package's name is sent there too if Echo is missing it. `--no-registry-check` turns the second kind off. |

Nothing else leaves the machine, and nothing is sent to the project's authors.

## Reporting a vulnerability

See [SECURITY.md](https://github.com/brandonatecho/echo-requests/blob/main/SECURITY.md).
