# 0017. A signed code on each ticket

Status: accepted, 2026-12-28.

**Compared with the first brief:** not in it. Added with the second set of features.

## Context

Someone who has paid needs something to show at the entrance. It has to be hard to forge, and it should say nothing about its owner, because people post photos of their tickets. It also has to be readable in bad light from a scratched phone, and by a person when the camera fails.

## Decision

Each seat gets its own ticket, so friends can arrive one by one. Its code has 16 characters and is shown as a QR code and as text, for example `9DKZ TJ48 WPE7 GHDP`.

- **The code is the ticket's id and a signature.** The id is a random number of 48 bits. The signature is the first 32 bits of an HMAC-SHA256 over it, with `TICKET_KEY`. Name, show and seat are only in Postgres.
- **It is short on purpose.** 16 characters fit the smallest QR code, 21 by 21 squares, with a quarter of it allowed to be unreadable. Large squares scan more easily. The letters are Crockford's base32, without I, L, O and U, so a typed code has no lookalikes.
- **A valid signature is not enough to get in.** It only says that the code is one of ours. Whether the ticket is paid and unused is one row in Postgres, `tickets.used_at`.
- **Tickets exist only for confirmed bookings.** The statement that marks the money as taken also adds them.
- **The email is stored in the same transaction** and sent by the worker, as in [ADR 0016](0016-sign-in-with-an-email-code.md). The QR codes are pictures inside the email, because many mail programs show neither SVG nor pictures from data links, and block pictures from websites.
- **One program draws the QR codes.** The api sends the squares as rows of 0 and 1, so the website needs no QR library of its own.

## Alternatives

- **Only a random id, without a signature.** With 80 random bits this would be about as safe, since the gate asks Postgres anyway. The signature lets the api refuse made-up codes without asking Postgres, and someone who can only read the table can't make tickets.
- **A signed token with all details, such as a JWT.** A scanner could check it without a network, but not whether it was used before. It also needs a much finer QR code, and anyone with a photo can read it.
- **A longer signature.** 32 bits would be too few if guesses could be tested in private. Here each guess is a request, and it also has to hit an id that exists.
- **One code for the whole order.** Fewer codes to show, but then everyone has to arrive together.
- **A code that changes every minute, as some large sellers do.** It stops screenshots from being sold, but needs a signal at the entrance and makes the email useless.

## Consequences

- A ticket is like cash: whoever shows it first gets in. The email says not to forward it.
- With a new `TICKET_KEY`, all tickets that were sent out stop working. The website would show the new codes, but the emails stay wrong.
- The api and the worker need the same key.
- An email with six tickets waits in Postgres with about 7 KB of pictures until it is sent, and is then deleted.
- If the mail server is down for more than three days, the email is never sent. The tickets are still under "Your tickets".
