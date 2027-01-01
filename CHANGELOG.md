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
- Connecting single sign-on to an account, or disconnecting it, asks for its current password. In the API, `disconnectSSO` takes `currentPassword`.
- When a first single sign-on matches an account here, the unfinished connection stays on the server, tied to the browser that started it, for 10 minutes and one use. An account that is connected to another identity at the same provider is not connected again, and a refusal says what to ask an admin.
- Making an instance admin, setting someone's password, importing accounts and adding, changing or turning on a sign-in provider asks the acting admin for their own current password. API clients send it as `currentPassword`.
- A GraphQL request may contain one operation that takes a password, such as `login`, and 30 fields when it comes from someone not signed in.
- `X-Forwarded-For` is only fully trusted from the addresses in `TRUSTED_PROXIES`.
- An SSO account belongs to the issuer address of its provider. Changing that address asks whether it is still the same provider, and so does saving a provider with the name of the one set in the environment.
- New usernames may not differ from another in upper and lower case alone, and have at most 100 characters.
- Saved credentials are also wiped from the unused parts of the database file.
- The upgrade dialog names the other containers that restart.
- Bulk upgrades and app intents can select apps that have both an `update` and an `upgrade` operation. They run only `upgrade`.
- The form for a sign-in provider follows the order of setting one up, and shows the callback address with a Copy button.
- Testing a sign-in provider also checks its client ID and secret. In the API, `testSSOProvider` takes an `input` and returns `works` and `reason`.
- A sign-in provider no longer asks for a type and a short name: the server makes the name from the one on the button. The API still accepts `providerType` and `name`. Providers that exist keep theirs.
- A new sign-in provider does not create accounts until **Create accounts** is turned on, also in the API when `autoRegister` is left out.
- A sign-in provider whose saved client secret cannot be decrypted says so.
- `openid` is always among the scopes sent to a sign-in provider.
- An instance admin can disconnect someone's single sign-on in **Admin > Users**, which also signs them out.
- Everyone can connect several sign-in providers. **Settings > Account** lists them with the date each was connected and last used, and **Admin > Users** shows the same for each person.
- The sign-in page says when its list of providers could not be loaded, and offers to try again.
- Removing a sign-in provider deletes everyone's connection to it. Adding it again connects nobody. The question says how many people are connected and how many would have no way in.
- An instance admin cannot remove or turn off the provider that is their own only way to sign in.
- Two sign-in providers cannot have the same name on their button. Their buttons are in the order they were added, after the one set in the environment.
- An account connected to one provider can be connected to another with its password. Signing in with someone else's identity says why it is refused.
- In the API, `User.ssoConnections` replaces `User.ssoProvider`, which still returns the first. `disconnectSSO` and `disconnectUserSSO` take `provider`, needed when there are several. `SSOProvider` has `connectedCount`, `strandedCount` and `passwordsWorkWithoutIt`.
- While password sign-in is off, single sign-on can only be disconnected for instance admins, who can still sign in with a password.
- A single sign-on without an ID token from the provider is refused, and so is an answer that names another provider as its sender.
- An API session ends 7 days after its sign-in, however often it is refreshed.
- `X-Forwarded-Host` and `X-Forwarded-Proto` are ignored when they come from a public address that is not in `TRUSTED_PROXIES`.
- Sign-ins, account changes and refusals are in the server log. Runner install keys and single sign-on codes are not.
- An error inside the server says so without details; the server log has them.
- New usernames may not contain control characters. A profile picture is a JPEG, PNG or GIF of at most 512 by 512 pixels.
- The container only hands over Docked's own files at startup, not everything in the data folder. If it cannot, it says so and runs as root, as before.
- Startup names settings that are neither on nor off, such as `HTTPS=ja`.
- The runner installer works on 32-bit ARM.
- The database enforces its foreign keys.
- **Settings > Your data** can import what it exports: repos, batch schedule and preferences. Sources and webhooks have to be added again, because their keys and addresses are not in the file.
- The server log on the Admin page refreshes every 2 seconds.
- An app intent asks before it runs until the run has started, and says why when it does not start.

### Upgrade note

The first start saves a copy of the database in `backups/` beside it. This needs free space for three times the size of `users.db`; if the copy does not fit, Docked does not start and changes nothing. Earlier versions cannot read the upgraded database; restore that copy to go back. A copy from before tokens were encrypted still holds them as plain text.

Behind a reverse proxy, set `TRUSTED_PROXIES` to its address. Without it, failed sign-ins by anyone slow down everyone whose browser is not known yet. No browser is known right after the upgrade, so open Docked once in each browser that is still signed in.

Rows that belong to something deleted long ago are removed during the upgrade; the copy still has them. If a broken link is left that Docked cannot repair, it starts without enforcing foreign keys and logs which table it is.

A reverse proxy that reaches Docked from a public address must be in `TRUSTED_PROXIES`, or single sign-on gets the wrong callback address. Proxies on a private network need no change for this.

The upgrade deletes connections to sign-in providers that were removed earlier. Keep `OAUTH_PROVIDER` set for the first start if people sign in with it, or their connections count as left over too.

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
