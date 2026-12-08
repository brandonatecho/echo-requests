# Updating

The web page tells you when a newer version of Echo Requests is available, and can install it for you.

## What you see

When the page opens and a newer release exists, a panel slides in with the version, the release notes and three choices:

- **Update to X.Y.Z** downloads and installs it (below).
- **Remind me later** closes the panel. It opens again the next time you open the page in a new tab or window.
- **Skip this version** remembers that you don't want that version. You aren't asked about it again, and you are asked
  again when a newer release comes out.

You can always come back to it:

- An **Update available** button appears in the page header for as long as a newer version exists, including one you
  skipped. Clicking it opens the same panel.
- The footer shows the version you are running and a **Check for updates** link that asks GitHub right now.

## What "Update" does

1. Downloads the archive for your operating system and CPU from the release on GitHub.
2. Checks its SHA-256 against `checksums.txt` from the same release, and refuses it if they differ.
3. Unpacks the program and runs it once to make sure it starts and reports the version it should. If not, nothing is
   replaced.
4. Replaces the program file on disk. The running page keeps working with the old version until you restart.
5. Offers **Restart now**. The program restarts itself with the same options, and the page reloads when the new version is
   up. Choose **Later** to keep working and restart whenever you like; the new version starts next time either way.

Nothing the page shows is stored in the program, so a restart loses nothing.

## When it can't update itself

The panel then explains why, links to the release, and leaves the choice to skip or defer. The usual reasons:

| Reason | What to do |
|---|---|
| It runs in a container (Docker, Kubernetes). | Pull or build the new image, as in [Install](01-install.md). A container is replaced, not updated in place. |
| The program's folder isn't writable by the user running it. | Download the archive from the release page and replace the program yourself, as in [Install](01-install.md#1-the-program). |
| It was installed by Homebrew. | Run `brew upgrade`. |
| You opened the page from another machine, or through a proxy. | Installing and restarting are only accepted from the machine the program runs on. Open the page there. |
| The release has no download for your operating system and CPU. | Build it from source. |

## How the download is checked

The checksum protects you from a corrupted or truncated download. It does **not** protect against a release that was
tampered with on GitHub, because anyone who could change the program in a release could change its checksum too. If that
matters to you, verify the release's cosign signature by hand before installing it, as described in
[Install](01-install.md#1-the-program), and turn the in-app updater off.

The program only downloads from GitHub, over HTTPS, from the one repository it was built for.

## Privacy and turning it off

Checking for an update is one anonymous request to `api.github.com` when the program starts, and again every few hours
while it runs (a fresh answer is reused for an hour). GitHub sees your network address and a user agent such as
`echo-requests/0.2.0`. Nothing else is sent: no access key, no package names, nothing from your files.

To stop it, start the program with `--no-update-check`, or set `ECHO_REQUESTS_NO_UPDATE_CHECK` to any value:

```sh
echo-requests serve --no-update-check
ECHO_REQUESTS_NO_UPDATE_CHECK=1 echo-requests serve
```

The footer then says "updates off". A build you made yourself from source (not a release) never checks.

## Where your choice is remembered

The skipped version and the last answer from GitHub are kept in `update.json`, in `echo-requests` inside your user
configuration folder (`~/Library/Application Support` on macOS, `~/.config` on Linux, `%AppData%` on Windows). Delete the
file to be asked about a skipped version again.
