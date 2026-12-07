# Command line and CI

## The commands

Flags may come before or after the file names.

```sh
echo-requests plan   requirements.txt package.json      # what Echo has; files nothing
echo-requests submit requirements.txt package.json      # the same, then request what is missing
echo-requests plan   --values list.txt                  # a plain list; "-" reads standard input
echo-requests plan   --json go.mod                      # machine-readable
echo-requests plan   --fail-on-missing pom.xml          # exit 1 if anything is missing (CI)
echo-requests plan   --no-registry-check go.mod         # don't confirm on the public registries that missing versions exist

echo-requests list                                      # library values you have already requested
echo-requests status 123                                # progress of a request that submit filed

echo-requests serve [--addr 127.0.0.1:8090]             # the web page
echo-requests docs                                      # list these guides; `echo-requests docs install` prints one
```

`plan` and `submit` take the same inputs: any [supported file](03-supported-files.md), a CycloneDX SBOM, and `--values`
lists (repeatable). Several files are checked together.

`plan` never files anything. `submit` files only what `plan` would list as missing, minus what you have already requested.
Values you already requested are listed with where they stand (including Echo's reason if it is not adding them), and
`submit` prints who the request is filed for before it says what it filed.

## Reading the output

```text
Checked 3 dependencies from 1 files.
    2  Echo does not have it
    1  Echo has it, with a patched build

Echo does not have it (2):
  pypi     flask        3.1.3 (latest)   Echo does not carry this package
  pypi     left-pad-py  1.3.0            Echo does not carry this package

Would request from Echo (2): pypi/flask=3.1.3, pypi/left-pad-py=1.3.0
Nothing was filed. Run `echo-requests submit` with the same inputs to file these.
```

The answers are the ones in [Using the web page](02-using-the-web-page.md#2-read-the-answers). `submit` prints the request
id; `echo-requests status ID` shows each value as *received, waiting for Echo's review*, *accepted, not in the Echo Store
yet*, *in the Echo Store*, or *Echo is not adding it* with the reason.

## Exit codes

`0` on success, including when dependencies are missing. `1` on an error, or with `--fail-on-missing` when anything is
missing. `2` for a usage mistake.

## In CI

Check on every pull request and fail when a new dependency isn't available through Echo. A GitHub Actions sketch (adapt
the names, and store the key as a secret):

```yaml
jobs:
  echo-coverage:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v4
      - name: Install echo-requests
        run: |
          git clone --depth 1 https://github.com/brandonatecho/echo-requests /tmp/echo-requests
          cd /tmp/echo-requests && go build -o /usr/local/bin/echo-requests ./cmd/echo-requests
      - name: Is everything we depend on available through Echo?
        env:
          ECHO_KEY_NAME: ${{ secrets.ECHO_KEY_NAME }}
          ECHO_KEY: ${{ secrets.ECHO_KEY }}
        run: echo-requests plan --fail-on-missing package-lock.json requirements.txt
```

The binary built this way has no web page, which CI doesn't need. To request instead of failing, use `submit` on a branch
you trust (for example `main`), not on pull requests from forks. Keep the key in your CI secret store and never print it.
Checking only needs read permissions, so an organization-wide key is a good fit for `plan`; requesting acts for a user, so
`submit` may need a personal key (see [Configuration and security](05-configuration-and-security.md#the-echo-access-key)).
