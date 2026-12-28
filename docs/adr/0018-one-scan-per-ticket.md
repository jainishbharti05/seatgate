# 0018. One scan per ticket, decided by Postgres

Status: accepted, 2026-12-28.

**Compared with the first brief:** not in it. Added with the second set of features.

## Context

A ticket is a picture, and pictures can be copied. Two people can hold the same code up at two gates in the same second, and only one of them may get in. Also, the network at an entrance is often bad. If the answer to a scan gets lost, the person in front of the gate must not be sent away because their ticket "was already used", by that same scan.

## Decision

- **One conditional `UPDATE` uses the ticket.** It changes the row only if the ticket is unused, paid and for this event. Scans at the same moment wait for each other on the row, and Postgres [checks the condition again](https://www.postgresql.org/docs/current/transaction-iso.html#XACT-READ-COMMITTED) for each one after the wait. So at most one of them changes it.
- **Each scan has an id**, chosen by the page and stored with the ticket. A lost answer is asked for again with the same id, and gets the same answer. nginx can repeat a request too, when an api instance dies.
- **A refusal is an answer, not an error.** The api says 200 with `admitted`, `already_used`, `other_event` or `not_valid`. Any error means that nobody knows yet, and the page says not to let the person in.
- **A ticket for another event stays unused**, and the page says where it belongs.
- **The page reads the QR code with `jsQR`**, on every browser. Chromium has a [reader of its own](https://developer.mozilla.org/docs/Web/API/Barcode_Detection_API), but Safari and Firefox don't. Only the admin pages load the library.
- **A code that stays in front of the camera is one scan.** It counts as shown again once it was out of sight for 1.5 seconds. The last answer fades then, so an old "Let in" is not taken for a new one.

## Alternatives

- **Look first, then mark.** Two gates can both look before either one marks. `make test-gate` runs this version too, and it lets in several people.
- **A signed list of tickets on the device**, for gates without a network. Two devices can't know about each other's scans, so a copy gets in twice.
- **An account for each person at the gate.** Better in real life, but it needs roles. Here the admin scans.

## Consequences

- No network, no entry. The page keeps trying while it sees the ticket.
- If the page is reloaded before a lost answer arrives, the id is gone and the ticket shows as used. The time on the screen then tells that it was moments ago.
- A used ticket can't be made unused again. Someone who goes out for a moment needs a stamp on the hand.
- A ticket can be scanned long before the show. That lets the demo work, and a gate only opens its own event.
- Whatever makes a ticket invalid later, such as cancelling, has to delete or change its row in `tickets` on the condition that `used_at` is `NULL`. Then either the scan or the cancellation wins, never both. Only locking the row is not enough: a scan that waited for the lock would go on, because its row didn't change.
