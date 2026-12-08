# Troubleshooting

## Symptoms

| Symptom | Cause and fix |
|---|---|
| `set ECHO_KEY_NAME and ECHO_KEY to an Echo Images & Platform access key` | The environment doesn't have the key. See [Configuration and security](05-configuration-and-security.md). |
| `HTTP 401: the access key was rejected` | The key name or secret is wrong, or the key was revoked. Create a new **Images & Platform** key under *Settings → Keys*. The key name is the name you gave it, not your account email. |
| `HTTP 403: the access key's role lacks the permission this needs` | Checking needs `repositories.read`; listing and `status` need `image_requests.read`; requesting needs `image_requests.write`. Ask an admin to adjust the key's role. An organization-wide key can be refused for requests, which act for a user; try a personal key. |
| Everything shows **Could not check** with "the Echo lookup failed" | Echo was unreachable, or the key can't read the catalog. The detail on each row says which. |
| A package shows **Could not check** with "not found on the public registry" | It is unpinned and has no public latest version, usually because it is private. Pin its version (or paste `source/name=version`) to check that version. |
| A package you use is **Missing**, but you think Echo has it | Echo serves libraries per version. It may carry the package but not that version; the row says which. Request the version, or move to one Echo has. |
| **Not on public registry** | The package or that exact version isn't on the ecosystem's public registry: a private or internal package, or a version that was never published (for a Maven version, both `5.2.9` and `5.2.9.RELEASE` were tried). Echo only builds public packages, so it isn't requested. Check the spelling and version; for a private package there is nothing to request. |
| "Already requested", and Echo is not adding it | The earlier request was refused; the card or output gives Echo's reason, for example that the package or version isn't in the public registry. Fix the cause (usually the version) and request the corrected value. Asking again with the identical value only links to the old request. |
| "could not confirm it is on the public registry" | The registry couldn't be reached, so the version stayed requestable. Echo checks the value again when it receives the request and reports a reason if it refuses it. |
| **Under review** | The version is in Echo's vetting window. It becomes installable when review completes, usually within 48 hours. Don't request it. |
| **Blocked** | Echo flagged that version as malicious and won't serve it. Move to a different version. |
| "`-r base.txt` is not followed" under *Not checked* | The requirements file includes another file. Upload that file too. |
| "version comes from a parent POM or BOM that was not uploaded" | Upload the parent `pom.xml` as well, or pin the version. Until then the dependency is checked at its latest version. |
| The page says "the web UI is not built into this binary" | The binary was built without the page. Run `make ui build`, or use the Docker image. The command-line commands work either way. |
| macOS: "Apple could not verify "echo-requests" is free of malware" | The release binary is not notarized yet. After verifying the download ([Install](01-install.md#1-the-program)), clear the quarantine flag with `xattr -d com.apple.quarantine echo-requests`. |
| The update panel says the program "can't update itself here" | It runs in a container, its folder isn't writable, it came from Homebrew, or you opened the page from another machine. The panel gives the reason; see [Updating](08-updating.md#when-it-cant-update-itself). |
| "the download does not match its checksum" or "did not pass its self-check" | The download was corrupted or isn't the right build, and nothing was installed. Try again, or install manually as in [Install](01-install.md#1-the-program). |
| The update panel never appears | Checks are off (`--no-update-check`, or `ECHO_REQUESTS_NO_UPDATE_CHECK`), this is a development build, you skipped that version, or GitHub couldn't be reached. **Check for updates** in the footer says which. |
| `unexpected Host header` or `cross-site request refused` | The page was opened under an address other than the one the program is listening on, or from another site. Open it at `http://127.0.0.1:8090` (or the address you gave `--addr`). |
| "upload at least one file, or paste a list" | Nothing was added. |
| "…is not a supported manifest" | The file name isn't one of the [supported files](03-supported-files.md). Rename it (a requirements file must have `requirements` in its path) or paste its contents as a list. |
| "…more than the 2000 this page checks at once" | Split the upload, or use `echo-requests plan` from a terminal. |
| Echo refused a value ("Refused by Echo's format check") | Echo needs one exact version per library value. The reason is shown next to the value; the other values were still requested. |

## Known limits

- Ranges are checked at the latest version, not at the newest version that satisfies the range.
- Only npm, PyPI, Maven, Go and NuGet libraries are checked. Operating system packages and images are not.
- Maven `parent` and `import`-scoped BOMs, and Gradle files, are not followed.
- Private registries aren't consulted for latest versions.
