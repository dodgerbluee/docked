# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- Settings, Admin and every container have their own address, and all forms open in a modal.
- Saved tokens, webhook addresses and runner keys are encrypted with `encryption_key` in the data folder.
- The image runs as user 10001 and answers `/healthz` as well as `/health`.
- Only an admin can add accounts, unless open sign-up is turned on.
- The account menu shows the released version.

### Upgrade note

The first start saves a copy of the database in `backups/` beside it. Earlier versions cannot read the upgraded database; restore that copy to go back.

### Added

- Comprehensive release process with automated workflows
- GitHub Actions CI/CD pipeline
- Automated changelog generation
- Security scanning integration
- Release artifact generation with checksums

### Changed

- Updated version management to follow SemVer 2.0.0

## [1.0.0] - 2024-01-01

### Added

- Initial release of Docked
- Secure authentication system
- Portainer integration for container management
- Automatic update detection for Docker containers
- Modern React-based UI
- Batch processing system for automated updates
- Discord notification support
- Tracked applications management
- Docker Hub integration
- Unused image detection and cleanup
- Comprehensive logging and monitoring

### Security

- JWT-based authentication
- Password hashing with bcrypt
- Rate limiting for API endpoints
- Input validation and sanitization
- Security headers with Helmet

[Unreleased]: https://github.com/dodgerbluee/docked/compare/v1.0.0...HEAD
[1.0.0]: https://github.com/dodgerbluee/docked/releases/tag/v1.0.0
