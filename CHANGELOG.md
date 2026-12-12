# Changelog

All notable changes to **cyrene-subrefine** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- Pipeline compare diff preview, backup/restore endpoints, and template hot-reload.
- Region filter, regex sort, duplicate numbering, UDP decorate, and per-source toggles.
- Embedded SolidJS (`cyrene-ui`) management console with global key pool and node preview.

### Changed
- Eliminated hot-path allocations and parser duplication in `internal/core`.
- Decomposed storage/service layers, unified subscribe delivery and backup redaction, and split WebUI components.
- Hardened auth rate limiting, safe redirect/SSRF handling, and `X-Forwarded-For` parsing.
