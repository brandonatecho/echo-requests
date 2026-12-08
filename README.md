<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/brand/echo-logo-dark.svg">
    <img alt="Echo" src="docs/brand/echo-logo-light.svg" height="32">
  </picture>
</p>

# Echo Requests

Check your dependencies against [Echo](https://echohq.com), and request the ones it doesn't have.

Upload a `requirements.txt`, `package.json`, `go.mod`, `pom.xml` or a similar file. Echo Requests looks at every
dependency at the version the file pins, or at its latest version when the file doesn't pin one, and tells you which
ones Echo already has. For the rest it can file an artifact request with Echo for you.

```
 requirements.txt, package.json,     Echo Requests      Echo
 go.mod, pom.xml, .csproj, SBOMs ──► (web page or CLI) ──► has it / patched / under review / blocked / missing
                                            │
                                            └─► request the missing versions (only when you say so)
```

- **Per version, not per package.** Echo serves libraries version by version, so the answer is for the exact version you
  use (or the latest, if you don't pin one).
- **Nothing is requested until you ask.** A check only reads. Requesting is a separate step, and anything you have
  already requested is left out.
- **Plain answers.** Has it, has it patched, under review, blocked, missing, or could not be checked, each with the
  reason.

## Quick start

1. **Install** it: [Install](docs/01-install.md).
2. **Create an Echo access key** (Echo platform, *Settings → Keys*) and give the program its name and secret:
   [Configuration and security](docs/05-configuration-and-security.md).
3. **Run it** and drop in your files:

```sh
export ECHO_KEY_NAME=...  ECHO_KEY=...
echo-requests serve                                  # open http://127.0.0.1:8090
echo-requests plan requirements.txt package.json     # or from a terminal; files nothing
```

## Documentation

These guides are built into the app: open the **Docs** tab on the web page, or run `echo-requests docs` in a terminal.

| Guide | What it covers |
|---|---|
| [Install](docs/01-install.md) | Building the program, or running it in Docker |
| [Using the web page](docs/02-using-the-web-page.md) | Adding files, reading the answers, requesting what's missing |
| [Supported files](docs/03-supported-files.md) | Every file type, how versions are read, and what is left out |
| [Command line and CI](docs/04-command-line-and-ci.md) | `plan`, `submit`, `list`, `status`, and a CI example |
| [Configuration and security](docs/05-configuration-and-security.md) | The access key, its permissions, environment variables, and the security model |
| [Troubleshooting](docs/06-troubleshooting.md) | Symptoms and fixes |
| [Use it as a Go library](docs/07-go-library.md) | The packages you can import |
| [Updating](docs/08-updating.md) | The update prompt, skipping a version, and what installing does |

## Development

See [CONTRIBUTING.md](CONTRIBUTING.md). `make ui build test`. The guides in `docs/` and this README are embedded in the
binary at build time, so edit them there.

License: [Apache-2.0](LICENSE).

"Echo" and the Echo logo are trademarks of Echo. The Apache-2.0 license covers the code, not the Echo name or logo
(`docs/brand/`, `ui/src/assets/echo-logo-*.svg`, `ui/public/favicon.svg`); forks should replace them.
