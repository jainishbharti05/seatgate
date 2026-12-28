# What is missing for real customers

The code is written and tested as if real people used it. What follows is left out on purpose, because it needs money, accounts or a decision about how the business works. The most important things come first.

## Before the first customer

- **HTTPS and a domain.** Nothing here ends an HTTPS connection. Put a load balancer or a proxy with a certificate in front, leave `INSECURE_COOKIES` empty, and send `Strict-Transport-Security`. A proxy in front of nginx also has to pass on the visitor's address, because nginx now trusts only the connection itself. Otherwise all visitors share one rate limit.
- **Live payments.** The process refuses live Stripe keys on purpose. Before that changes: try the card form, 3D Secure, a refund and the Content-Security-Policy in the sandbox, and take `http://localhost:8090` out of `deploy/nginx/default.conf`.
- **Refunds that fail later, and disputes.** Stripe can report both days afterwards. Nothing listens for them, so someone would have to watch Stripe's dashboard.
- **A mail service.** The worker can use one, but none was ever connected. The domain needs SPF, DKIM and DMARC records, or codes end up in spam and nobody can sign in.
- **Backups of Postgres**, with a restore that was tried, and a second copy to switch to. Losing the database means losing who has which seat.
- **Alerts that reach someone.** The rules exist, but there is no Alertmanager. Errors in visitors' browsers are not reported anywhere either.

## Before a big sale

- **Admin accounts.** There is one, with a password and no second factor, and whoever scans tickets can also create events.
- **Signing out everywhere.** Sessions are signed cookies that the server doesn't store, so a stolen one works until it ends, after 24 hours at most and 12 for the admin.
- **Protection from floods and bots** in front of nginx. The limits per address stop one impatient person, not thousands of machines. Nothing limits how many live seat maps one address keeps open.
- **More than 4,000 shoppers at once** is unknown. Everyone loads the whole seat map when the page opens, and that is the next thing to become slow, see [LOAD_TESTS.md](LOAD_TESTS.md).
- **Long lists.** The home page loads all titles and all their times at once. That is fine for hundreds, not for tens of thousands.

## Rules to check with someone who knows them

- How long to keep personal data, and how someone gets theirs deleted. Accounts and orders are kept for ever.
- TMDB's film data is free only for non-commercial use.
