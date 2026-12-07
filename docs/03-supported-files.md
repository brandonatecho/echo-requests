# Supported files

The file's name decides how it is read. Everything is read locally. Package names and versions go to Echo; the ecosystem's public registry
sees the names of unpinned dependencies (to find their latest version) and the names and versions of dependencies Echo
is missing (to confirm they are published), as explained in [Configuration and security](05-configuration-and-security.md#what-is-sent-where).

| File | Ecosystem | What is read |
|---|---|---|
| `requirements.txt` (and `requirements-dev.txt`, `requirements/*.txt`, constraints files) | PyPI | `name==version` is pinned. `>=`, `~=`, `==1.*`, and a bare name are not. Extras, environment markers and `--hash` options are ignored. |
| `Pipfile.lock`, `poetry.lock` | PyPI | Every locked package at its locked version. Git, URL and directory packages are skipped. |
| `package.json` | npm | `dependencies`, `devDependencies`, `optionalDependencies`. `1.2.3` is pinned; `^1.2`, `~1.2`, `*`, `latest` are not. `npm:real-name@1.2.3` aliases resolve to the real package. |
| `package-lock.json`, `npm-shrinkwrap.json` | npm | Every locked package, including nested ones, at its locked version. |
| `go.mod` | Go | Every `require`, direct and indirect, at its version. |
| `pom.xml` | Maven | `dependencies`, with `${properties}` and `dependencyManagement` versions from the same file resolved. `[4.0,5.0)` ranges are not pinned. |
| `*.csproj`, `*.fsproj`, `Directory.Packages.props` | NuGet | `PackageReference` and `PackageVersion` entries. Ranges like `[2.0,3.0)` are not pinned. |
| `packages.config` | NuGet | Every `package` at its version. |
| CycloneDX JSON SBOM | any of the above | Components with a package URL (`purl`) in npm, PyPI, Maven, Go or NuGet, at the recorded version. Other components (operating system packages and the like) are counted under *Not checked*. |
| A pasted list | any of the above | `source/name=version`, or `source/name` for the latest. |

## Pinned and unpinned

A dependency is **pinned** when the file names one exact version. Everything else is **unpinned** and is checked at the
**latest stable version** on the public registry:

| Ecosystem | Where the latest version comes from |
|---|---|
| npm | registry.npmjs.org |
| PyPI | pypi.org |
| Maven | Maven Central (`maven-metadata.xml`) |
| NuGet | api.nuget.org (newest version without a pre-release suffix) |
| Go | proxy.golang.org |

Only the package name is sent, which is the same request `npm install`, `pip install` and the other tools make. A package
that exists only on a private registry has no public latest version, so it is reported as **Could not check**.

A range is not narrowed to the newest version that satisfies it: `^18.2` is checked at the latest 18.x **or later**, because
that is what "unpinned" means here. Pin the version, or paste `npm/react=18.3.1`, to check a specific one.

## Only public packages can be requested

Echo builds what the public registries publish. Before a missing version is requested, the registry is asked whether it
publishes that exact version (npm and PyPI by version, Maven Central by the POM, NuGet by its version list, the Go proxy
by `.info`). If not, the dependency is reported as **Not on public registry** and is not requested: a private or internal
package, or a version that was never published, would only be refused.

Two spellings matter and are handled for you:

- **Maven `.RELEASE`.** Spring before 5.3 is published as `5.2.9.RELEASE`, not `5.2.9`. If only the suffixed form exists,
  that is what is checked against Echo and requested.
- **Go `v` prefix.** The Go proxy only knows `v1.79.2`, so Go versions are always requested with the `v`.

If the registry can't be reached, the dependency stays **Missing** with a note that it could not be confirmed, rather than
being blocked. Pass `--no-registry-check` (`plan`, `submit` and `serve`) to skip this confirmation, for example when
package names must not leave your network; private packages are then not told apart from public ones.

## What is left out, and why

These are reported under **Not checked** rather than guessed:

- Dependencies installed from a git repository, a URL, a local path or a workspace (there is no registry version).
- `-r other.txt`, `-c constraints.txt` and `-e .` lines in a requirements file. Upload the referenced file as well.
- A Maven version that comes from a parent POM or BOM you didn't upload, or from a property defined elsewhere. The
  dependency is checked at its latest version instead, and the warning says so.
- An MSBuild property used as a NuGet version (`$(SomeVersion)`). Checked at the latest instead.
- Gradle, Cargo, Ruby and other ecosystems: Echo serves libraries for npm, PyPI, Maven, Go and NuGet.

## Limits

One upload can hold up to 40 files and 8 MiB in total, and up to 2,000 dependencies after duplicates are merged. The same
package at the same version from several files is checked once and listed once.
