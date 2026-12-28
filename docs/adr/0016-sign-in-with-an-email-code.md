# 0016. Sign in with a code sent by email

Status: accepted, 2026-12-28. Replaces [0014](0014-email-only-sign-in.md).

**Compared with the first brief:** not in it. Added with the second set of features.

## Context

With only an email address, anyone could sign in as anyone. That was enough while an account had nothing but a place in line. Orders and tickets come next, and those must be private.

## Decision

Someone who signs in gets an email with six digits and types them in. Then everything goes on as before, with a signed cookie that lasts 24 hours. The first sign-in creates the account.

- **A code works once, for 10 minutes and 5 attempts.** One SQL statement counts the attempt and compares the code, so guesses sent at the same moment are all counted.
- **The browser chooses an id for each code** and sends it again with the digits. Nobody else knows it, so nobody can use up someone's attempts. Asking twice with one id, after a lost answer, sends one email.
- **At most 5 codes an hour go to one address.** That limits unwanted emails, and guessing too: 25 tries an hour at a million possible codes.
- **Only a hash is kept.** It depends on `SESSION_KEY`, because a plain hash of six digits is guessed in less than a second.
- **The answer never says whether an address has an account.**
- **Emails wait in a table in Postgres**, stored in the same transaction as the code. The worker sends them and deletes each one once the mail server has it. A crash or a mail server that is down only delays them. One that is still there when its code ends is deleted.
- **Locally, Mailpit catches all emails** and shows them at <http://localhost:8025>. It costs nothing and needs no account.
- **Load tests skip the code** with `SKIP_SIGN_IN_CODE`, which is set only in `deploy/compose.load.yaml`. The api logs a warning when it is on.

## Alternatives

- **A link instead of a code.** One tap less, but it opens in whatever browser the mail app uses, and the chosen seats are in another one.
- **Passwords.** They need the same emails for resetting, and they get reused and leaked.
- **Sign in with Google or others.** Needs an account there and a setup that everyone who clones this would have to repeat.
- **Send the email from the api.** Simpler, but a slow mail server would hold up requests, and a crash would lose the email.

## Consequences

- The text of an email has the code in it, so the code is readable in Postgres until the email is sent. That is usually less than a second, and at most about 10 minutes.
- If the worker dies between sending an email and deleting it, the email arrives twice. The other order could lose it.
- If the answer to a correct code gets lost, the code is used up and the visitor needs a new one.
- Someone who keeps asking for codes for another person's address can stop that person from getting a new one for an hour. A code that was already sent still works.
- The worker encrypts the connection if the mail server offers it, and never sends a password without encryption. The local server needs neither. Real emails also need a domain that is set up for sending. This was tested against a small server in the tests, not with a real mail service.
- Anyone who can open the local mailbox can sign in as anyone. It is reachable only from the same machine.
