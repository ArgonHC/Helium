# Security policy

## Supported versions

Helium is in early development. Until version 1.0.0, security fixes are only
provided for the latest release. After 1.0.0, the latest minor release of the
current major version receives security fixes.

## Reporting a vulnerability

Please **do not open a public issue** for security problems.

Report vulnerabilities through GitHub's private vulnerability reporting:
[Report a vulnerability](https://github.com/ArgonHC/Helium/security/advisories/new).

Include, if possible:

- affected version (shown on the sign-in page and under Administration ›
  Overview) and configuration,
- a description of the issue and its impact,
- steps to reproduce or a proof of concept,
- any suggested fix.

We aim to acknowledge reports within 3 working days and to publish a fix
within 30 days for high-severity issues. We credit reporters in the release
notes unless they prefer to stay anonymous.

## Scope

In scope: the Helium server, web app, the Android, iOS and desktop apps in
`clients/`, deployment files (Docker Compose, Caddyfile, coturn
configuration), the scripts in `scripts/` and the federation protocol
between Helium servers.

Out of scope: vulnerabilities in third-party components without a
Helium-specific impact (report them upstream), denial of service through
volumetric traffic, and issues that require a compromised host or
administrator account.

## Security design

The threat model and all security controls (authentication, encryption,
RBAC, rate limits, audit log, container hardening) are documented in
[docs/architecture.md](docs/architecture.md#8-security-architecture).
