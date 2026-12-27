# Risks and open questions

## Risks, highest first

| # | Risk | Likelihood | Effect | What we do |
| --- | --- | --- | --- | --- |
| 1 | The schedule has no slack, and Go is new to the author | High | Something is unfinished in week 3 | The core and the first load test are done in week 1, and the cut order is agreed now |
| 2 | Load test latency is misleading because k6 shares a machine with the system | High | Weak or unfair numbers | Label every number with its machine. Use the AWS session if there are credits. |
| 3 | The oversell test passes because it is too gentle | Medium | The main claim isn't really proven | A broken version must fail the same test, and k6 counts sales independently of the database |
| 4 | Memory limits the number of k6 users | Medium | Fewer than 5,000 on some machines | Measure 100 first and publish the real number |
| 5 | `fakepay` behaves differently from Stripe | Medium | A payment bug that load tests miss | The same stripe-go code runs against both, plus manual tests on the sandbox |
| 6 | AWS resources are left running | Low | Over $200 a month, or the credits are used up | Budget alert, tags, `make aws-check`, same-day destroy |
| 7 | A Stripe key is committed to a public repository | Low | The key must be replaced | `.gitignore`, a secret scan, test keys only, no keys in CI |
| 8 | Bots with many accounts | Certain in real life | Unfair queue | Documented limit of email-only sign-in |

## Open questions, in order of importance

Each has a default, so none blocks the work.

1. **Does the AWS account have credits?** Default: assume not, and treat the AWS session as optional.
2. **Should there be a limit on seats per account for a whole event?** Now it is 6 per hold, but someone can buy 6, then 6 more. Real sites cap the total. Default: no cap, since it isn't in the feature list. It would take about an hour.
3. **How much memory and how many CPU cores does the laptop have?** It decides the size of the main load test. Default: start at 2,000 users.
4. **Which Postgres version?** Default: 18, if RDS offers it when we get there. The SQL was tested on 16.16 and uses nothing newer.

## Not checked

- Prices for RDS, ElastiCache and the EC2 machine. The hosting record marks them as an assumption.
- Whether `stripe listen` sends events with the API version stripe-go expects. To check on day 5.
- Anything about how the final system performs. The planning tests measured single SQL statements and scripts, not the service.
