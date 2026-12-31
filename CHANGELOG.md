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
- The header shows your username and role beside your picture.
- The header is as wide as the page, with more room between its edges and the logo and account button.
- The account menu shows the released version. `APP_VERSION` and `PACKAGE_JSON` no longer change it.
- The account menu ends with links to GitHub and the release notes, and names you by username only.
- A session ends after 12 hours without use, and 7 days after signing in at the latest. Existing sessions and API tokens keep working.
- Failed sign-ins are limited per account and address. Many of them slow sign-in down before they block it, and they never keep out a browser or address that signed in since the last password change.
- Changing a password or role, or disabling an account, also ends what it had pending: connecting single sign-on and unused runner codes.
- Connecting single sign-on to an account asks for its current password.
- Making an instance admin, setting someone's password, importing accounts and adding, changing or turning on a sign-in provider asks the acting admin for their own current password. API clients send it as `currentPassword`.
- A GraphQL request may contain one operation that takes a password, such as `login`, and 30 fields when it comes from someone not signed in.
- `X-Forwarded-For` is only fully trusted from the addresses in `TRUSTED_PROXIES`.
- An SSO account belongs to the issuer address of its provider. Changing that address, or adding a provider with the short name of an earlier one, asks whether it is still the same provider.
- New usernames may not differ from another in upper and lower case alone, and have at most 100 characters.
- Saved credentials are also wiped from the unused parts of the database file.
- The upgrade dialog names the other containers that restart.
- Bulk upgrades and app intents can select apps that have both an `update` and an `upgrade` operation. They run only `upgrade`.

### Upgrade note

The first start saves a copy of the database in `backups/` beside it. This needs free space for three times the size of `users.db`; if the copy does not fit, Docked does not start and changes nothing. Earlier versions cannot read the upgraded database; restore that copy to go back. A copy from before tokens were encrypted still holds them as plain text.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its address. Without it, failed sign-ins by anyone slow down everyone whose browser is not known yet. No browser is known right after the upgrade, so open Docked once in each browser that is still signed in.

Two things stay as they were:

- Runners and automations of a disabled account keep running. Remove them if they should stop.
- Accounts connected to single sign-on from the environment, without a recorded issuer address, are taken to belong to `OAUTH_ISSUER_URL` at startup. Check that it is the provider they were connected to.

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
