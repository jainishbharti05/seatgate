# Security

Please don't open a public issue for a security problem. Use [Report a vulnerability](https://github.com/jainishbharti05/seatgate/security/advisories/new) instead, which only the maintainer can read. Say what someone could do and how to repeat it. If GitHub doesn't show you that form, open an issue that says only that you found a problem, without details, and the maintainer will ask you for them in private.

Only the newest code on `main` gets fixes.

## What is known already

SeatGate is a portfolio project that runs on your own machine. These are not mistakes:

- `make up` uses a public admin password and fixed keys. Everything listens on localhost only.
- The local mailbox shows every sign-in code.
- There is no HTTPS, and one admin account without a second factor.

[PRODUCTION.md](docs/PRODUCTION.md) has the full list of what is missing for real customers, and [ARCHITECTURE.md](docs/ARCHITECTURE.md#security-basics) says what is protected and how.
