# 0010. Compare Redis locks and Postgres holds in three runs

Status: accepted, 2026-12-27

**Compared with the first brief:** agree, with a third run added.

## Context

If both versions finish with a Postgres unique constraint, neither can oversell, and the comparison only shows speed.

## Decision

Three runs: Postgres holds, Redis locks with the final constraint, and Redis locks without it. Each is also run with a Redis restart and slow payments. The Redis versions are behind a build tag.

## Alternatives

- **Two runs.** Can't show why the constraint matters.
- **Redlock across several Redis servers.** More to set up, and it still depends on timing.

## Consequences

- The README can say what each design costs and what it risks, with numbers.
- If Redis is faster, we publish that. The claim is that Postgres is safe and fast enough, not that it is fastest.
