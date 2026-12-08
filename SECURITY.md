# Security Policy

## Reporting a vulnerability

**Do not report security vulnerabilities through public GitHub issues,
discussions, or pull requests.**

Use GitHub's private vulnerability reporting instead:

1. Open the repository's **Security** tab or go directly to
   [Report a vulnerability](https://github.com/iamteedoh/musicTUI/security/advisories/new).
2. Provide the details requested below.

If private reporting is unavailable, contact the maintainer through the
[iamteedoh GitHub profile](https://github.com/iamteedoh).

## Triage expectations

This is a solo-maintained open-source project handled on a **best-effort**
basis. Valid security reports are prioritized as time permits. There is no paid
bug bounty program.

## What to include

- A clear description of the vulnerability and its potential impact
- Reproduction steps or a minimal proof of concept
- The affected release tag, commit SHA, OS/platform, and component
- A suggested remediation, if known

Never include live bearer tokens, passwords, SSH keys, kubeconfigs, private
hostnames, or unredacted personal data in a report.

## Scope

musicTUI runs entirely on your own machine and talks directly to Spotify,
Google/YouTube, and lyric providers using **your own OAuth applications**. Areas
that are most security-relevant:

- Handling and on-disk storage of OAuth tokens (encrypted at rest under your
  config directory)
- The local OAuth loopback/callback servers used during login and import
- Any place user-supplied credentials (client IDs/secrets) are read or stored

Please **never include real client secrets, tokens, or credentials** in a
report — redact them.

## Supported versions

Security fixes land on `main` and ship in the next tagged release. Please test
against the latest release or `main` before reporting a vulnerability.
