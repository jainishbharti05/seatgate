# SeatGate design

Status: approved on 2026-12-27 and built by 2026-12-28. The [top-level README](../README.md) has the main numbers and the video.

Read in this order:

1. [ARCHITECTURE.md](ARCHITECTURE.md): components and how a purchase flows
2. [adr/](adr/README.md): 20 decisions, each saying whether it differs from the first brief for the project
3. [WORK_PLAN.md](WORK_PLAN.md): day by day, with acceptance checks
4. [RISKS.md](RISKS.md): risks and open questions
   and [PRODUCTION.md](PRODUCTION.md): what is missing for real customers

Reference:

- [RUNNING.md](RUNNING.md): addresses, the Stripe sandbox, real movies from TMDB
- [DATA_MODEL.md](DATA_MODEL.md): tables and the exact SQL, with why it is safe
- [WAITING_ROOM.md](WAITING_ROOM.md): queue, admission rate, tokens, Redis restarts
- [openapi.yaml](openapi.yaml): the HTTP API
- [FAILURE_MODES.md](FAILURE_MODES.md): what happens when each part breaks
- [TESTING.md](TESTING.md): how the claims are proven
- [LOAD_TESTS.md](LOAD_TESTS.md): measured results
- [REPO_LAYOUT.md](REPO_LAYOUT.md): folders, Go packages, `.env.example`, `.gitignore`
