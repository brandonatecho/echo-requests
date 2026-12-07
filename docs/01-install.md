# Install

You need the `echo-requests` program and an Echo access key. The program is one binary with the web page built in.

## 1. The program

**Option A: build from source.** You need Go (the version in `go.mod`), Node 24 and pnpm 10.

```sh
git clone https://github.com/brandonatecho/echo-requests
cd echo-requests
make ui build          # builds the web page, then ./dist/echo-requests
./dist/echo-requests version
```

Put `dist/echo-requests` somewhere on your `PATH`. `make build` alone produces a binary without the web page: the
command-line commands work, and the page answers "not built into this binary".

**Option B: Docker.** The image builds the web page and the program from source and runs the web page as an unprivileged
user.

```sh
docker build -t echo-requests .
docker run --rm -p 127.0.0.1:8090:8090 -e ECHO_KEY_NAME -e ECHO_KEY echo-requests
```

Publish the port on `127.0.0.1` as shown. The page files requests with the key it was started with, so do not expose it
to a network without putting authentication in front of it (see [Configuration and security](05-configuration-and-security.md#the-web-page)).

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
