# Using the web page

Start it with `echo-requests serve` and open <http://127.0.0.1:8090>. The page has three steps and a **Docs** tab.

## 1. Add your dependencies

Drop one or more files on the upload area, or click it to choose them. You can add files from several projects at once;
each dependency is reported with the file it came from. The [supported files](03-supported-files.md) are
`requirements.txt`, `package.json`, `package-lock.json`, `go.mod`, `pom.xml`, `.csproj`, `packages.config`,
`Pipfile.lock`, `poetry.lock` and CycloneDX SBOMs.

You can also paste a list, one package per line:

```text
npm/axios=1.6.7
maven/org.apache.logging.log4j:log4j-core=2.17.1
pypi/requests
```

`source/name=version` checks that exact version. `source/name` with no version checks the latest. The sources are `npm`,
`pypi`, `maven`, `golang` and `nuget`.

Press **Check against Echo**. A check only reads: nothing is sent to Echo except the lookups.

## 2. Read the answers

Each dependency is checked at one version:

- If the file **pins** a version, that version is checked.
- If it doesn't (no version, or a range such as `^18.2` or `>=2`), the **latest** version from the ecosystem's public
  registry is checked, and the row says `(latest)`.

| Answer | What it means | Requested? |
|---|---|---|
| **Has it, patched** | Echo serves an Echo build of this version that fixes known advisories. | No |
| **Has it** | Echo serves this version. | No |
| **Under review** | The version is in Echo's vetting window. Most reviews complete within 48 hours; it can't be installed until then. | No |
| **Blocked** | Echo blocks this version (flagged malicious). Pick another version; there is no way around it through Echo. | No |
| **Missing** | Echo doesn't carry this package, or carries it without this version, and the public registry publishes that exact version. | **Yes, if you choose** |
| **Not on public registry** | The ecosystem's public registry has no such package or version: a private or internal package, or a version that was never published. Echo only builds public packages, so it would refuse the request. | No |
| **Could not check** | The lookup failed (for example a private package with no public latest version, or Echo was unreachable). It isn't known whether Echo has it. | No |

Rows needing attention come first. A row for a patched build shows the version Echo lists, for example `2.31.0+echo.1`:
Echo serves its build under the plain version, so you install `2.31.0` as usual.

Anything the page couldn't read from a file (a dependency installed from a git URL, a `-r other.txt` line, a version that
comes from a parent POM you didn't upload) is listed under **Not checked**, with the reason, instead of being guessed.

## 3. Request what's missing

If anything is missing, the **Request what's missing** card lists the exact `source/name=version` values it would send.
Press **Request … from Echo** to file them as one artifact request. Then:

- Packages you have already requested are left out, and the card says where each one stands: waiting for Echo's review,
  accepted, in the Echo Store, or **not being added, with Echo's reason**. A request Echo refused is not filed again,
  because asking for the identical value only links back to the old request.
- Versions that are under review, blocked, not on a public registry, or couldn't be checked are never requested.
- The card says who the request is filed for (the owner of the access key). An organization-owned key has no user, and
  the card says so.
- Go versions are sent with their `v` prefix (`v1.79.2`), and a Maven version the registry publishes with a `.RELEASE`
  suffix (Spring before 5.3, for example) is requested under that spelling. A request already filed as `5.2.9.RELEASE`
  counts as filed for `5.2.9`.
- Echo checks every value's format again. If it refuses any, the card says which and why, and the rest are still sent.
- Echo reviews each request; there is no delivery date. Follow them under *Artifact Requests* in the Echo platform, or
  with `echo-requests status` (see [Command line and CI](04-command-line-and-ci.md)).

## Themes

The toggle in the corner switches between light, system (follows your operating system) and dark. The choice is
remembered in your browser.
