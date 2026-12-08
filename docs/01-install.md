# Install

You need the `echo-requests` program and an Echo access key. The program is one binary with the web page built in.

## 1. The program

**Option A: release binary.** Download the archive for your OS and CPU from the
[Releases page](https://github.com/brandonatecho/echo-requests/releases) (linux, macOS and Windows; amd64 and arm64),
verify it, and put `echo-requests` (`echo-requests.exe` on Windows) on your `PATH`. It includes the web page.

```sh
# macOS / Linux example
tar xzf echo-requests_<version>_<os>_<arch>.tar.gz
sudo mv echo-requests /usr/local/bin/
echo-requests version
```

Verify the download before running it (needs [cosign](https://docs.sigstore.dev/cosign/system_config/installation/)):

```sh
cosign verify-blob checksums.txt \
  --bundle checksums.txt.sigstore.json \
  --certificate-identity-regexp 'https://github.com/brandonatecho/echo-requests/\.github/workflows/release\.yml@refs/tags/v.*' \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --ignore-missing -c checksums.txt        # macOS: shasum -a 256 --ignore-missing -c checksums.txt
```

Each archive also has an SBOM (`*.sbom.json`) next to it on the release page.

**macOS: "Apple could not verify "echo-requests" is free of malware."** Browsers mark downloaded files as quarantined, and the
release binary is not yet signed with an Apple Developer ID or notarized, so Gatekeeper refuses to open it the first time.
You have just verified the download with cosign and the checksum, so you can clear the flag yourself:

```sh
xattr -d com.apple.quarantine echo-requests
```

Alternatively, try to open it once, then go to *System Settings → Privacy & Security* and choose **Open Anyway**. Click
**Done** on the warning, not *Move to Trash*. Downloading with `curl` or `gh release download` does not add the flag, so it
avoids the warning.

**Option B: build from source.** You need Go (the version in `go.mod`), Node 26 and pnpm 10.

```sh
git clone https://github.com/brandonatecho/echo-requests
cd echo-requests
make ui build          # builds the web page, then ./dist/echo-requests
./dist/echo-requests version
```

Put `dist/echo-requests` somewhere on your `PATH`. `make build` alone produces a binary without the web page: the
command-line commands work, and the page answers "not built into this binary".

**Option C: Docker.** The image builds the web page and the program from source and runs the web page as an unprivileged
user.

```sh
docker build -t echo-requests .
docker run --rm -p 127.0.0.1:8090:8090 -e ECHO_KEY_NAME -e ECHO_KEY echo-requests
```

Publish the port on `127.0.0.1` as shown. The page files requests with the key it was started with, so do not expose it
to a network without putting authentication in front of it (see [Configuration and security](05-configuration-and-security.md#the-web-page)).

Once it is installed, the web page tells you when a newer version is out and can install it for you; see
[Updating](08-updating.md).

## 2. An Echo access key

Create an **Images & Platform** key in the Echo platform under *Settings → Keys* (the secret is shown once), and read how
to give it to the program in [Configuration and security](05-configuration-and-security.md).

## 3. Check it works

```sh
export ECHO_KEY_NAME=...  ECHO_KEY=...
echo-requests plan --values - <<'LIST'
npm/lodash=4.17.21
LIST
```

You should get an answer for `npm/lodash` at 4.17.21. A `401` means the key name or secret is wrong; a `403` means the
key's role lacks a permission (see [Troubleshooting](06-troubleshooting.md)).
