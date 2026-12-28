# 0015. Copy films from TMDB into Postgres

Status: accepted, 2026-12-28

**Compared with the first brief:** not in it. Added with the second set of features.

## Context

Invented films make the site look like a demo. TMDB offers film data and posters for free for non-commercial use. It asks for its logo and a fixed sentence wherever they are shown. Its terms allow keeping the data for at most six months.

TMDB's terms page doesn't let automated readers in. The six months come from two projects that read the terms, one of which cites paragraph 1.C. The logo and the sentence come from TMDB's own FAQ. Read [the terms](https://www.themoviedb.org/api-terms-of-use) before using this for more than a demo.

## Decision

`make import-movies` copies up to 12 films that are in Indian cinemas into Postgres, with one poster each, and gives each 6 invented showtimes in the next 7 days. The website never talks to TMDB. The token is only in `.env`, and only this command reads it.

- **Posters are rows in Postgres**, about 40 KB each. Both api instances can then serve them without a shared disk. The address contains a key that changes with the picture, so browsers can keep it for a week. They are shown whole and in their own colours.
- **The worker deletes** description, language, length, age limit and poster of films that have not been refreshed for 170 days. Name and TMDB number stay, because bookings refer to them.
- **Showtimes depend only on the film and the day of the week.** A second import therefore adds just the missing ones, and running it daily doesn't pile them up. The limit matters because the worker visits every open sale 4 times a second.
- **Ages come from India's film certificates.** A film without one shows no age instead of "Everyone".

## Alternatives

- **Ask TMDB on every visit.** Always current, but the home page would depend on another company's service and its rate limit.
- **Link to the pictures at TMDB.** Less to store, but every visitor's browser would contact TMDB.
- **Posters in the repository.** They belong to the studios, and the repository is public and MIT licensed.

## Consequences

- Everything works without a token. The sample films stay next to imported ones.
- A backup of the database can hold data for longer than six months. There are no backups today.
- The tests use a stand-in written from TMDB's documentation. Whether the real service answers the same shows only when someone runs the import with a token.
