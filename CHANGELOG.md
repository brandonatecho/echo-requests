# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Entries are managed with [changie](https://changie.dev): add one with `changie new`.


## [v0.2.0] - 2026-12-07
### Added
- Versions Echo is missing are now confirmed on the ecosystem's public registry before they can be requested. A private or internal package, or a version that was never published, is reported as "Not on public registry" and is not requested, because Echo only builds public packages. --no-registry-check skips the confirmation
- The page and the command line say who a request is filed for, and values that were already requested are listed with where they stand, including Echo's reason when it is not adding them, instead of just being left out
### Fixed
- Maven versions the registry publishes with a .RELEASE suffix (Spring before 5.3) are checked and requested under that spelling, and a request filed as 5.2.9.RELEASE counts as filed for 5.2.9; Go versions are always requested with the v prefix

## [v0.1.1] - 2026-12-07
### Changed
- Build and release tooling moved to Node 26 and to current major versions of the GitHub Actions that still ran on the deprecated Node 20 runtime (GoReleaser, pnpm, golangci-lint, checkout, setup-go); the Docker image now builds the web page on node:26 and installs pnpm directly, since Node 25+ no longer bundles corepack
### Fixed
- The release steps in CONTRIBUTING.md now create an annotated tag, so git push --follow-tags pushes it (it skips lightweight tags)

## [v0.1.0] - 2026-12-07
### Added
- Initial release: check the dependencies in requirements.txt, package.json, lockfiles, go.mod, pom.xml, NuGet files and CycloneDX SBOMs against Echo, per version (the pinned version, or the latest from the public registry when unpinned), and request the versions Echo does not have. Web page with built-in guides, command line (plan, submit, list, status, serve, docs) and a Go library
