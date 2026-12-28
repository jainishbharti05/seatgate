# 0014. Sign in with an email and nothing else

Status: replaced by [0016](0016-sign-in-with-an-email-code.md) on 2026-12-28. The part about the admin still holds.

**Compared with the first brief:** fills a gap. The brief needs accounts but doesn't list them.

## Context

One queue entry per account and per-account limits need accounts. Building real sign-in would take time from the parts that matter.

## Decision

Entering an email creates or finds a user and sets a signed session cookie that lasts 24 hours. There is no password and no verification. The admin has a username and a password hash in the configuration, and a session of 12 hours.

## Alternatives

- **Email verification or a login provider.** Raises the cost of fake accounts, but needs an email service or an external setup.
- **Anonymous browser ids.** Clearing cookies would give a new place in line.

## Consequences

- Anyone can sign in as anyone. That is acceptable for a demo with test payments, and the README must say so clearly.
- "One entry per account" shows the mechanism but doesn't stop a determined bot.
