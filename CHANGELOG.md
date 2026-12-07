# Changelog

All notable changes to this project are documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).
Entries are managed with [changie](https://changie.dev): add one with `changie new`.


## [v0.1.0] - 2026-12-07
### Added
- Initial release: check the dependencies in requirements.txt, package.json, lockfiles, go.mod, pom.xml, NuGet files and CycloneDX SBOMs against Echo, per version (the pinned version, or the latest from the public registry when unpinned), and request the versions Echo does not have. Web page with built-in guides, command line (plan, submit, list, status, serve, docs) and a Go library
