# Risks and open questions

## Risks, highest first

| # | Risk | Likelihood | Effect | What we do |
| --- | --- | --- | --- | --- |
| 1 | The schedule has no slack, and Go is new to the author | High | Something is unfinished in week 3 | The core and the first load test are done in week 1, and the cut order is agreed now |
| 2 | Load test latency is misleading because k6 shares a machine with the system | High | Weak or unfair numbers | Label every number with its machine. There is no run with k6 on a machine of its own, because the AWS session is dropped. |
| 3 | The oversell test passes because it is too gentle | Medium | The main claim isn't really proven | A broken version must fail the same test, and k6 counts sales independently of the database |
| 4 | Memory limits the number of k6 users | Medium | Fewer than 5,000 on some machines | Measure 100 first and publish the real number |
| 5 | `fakepay` behaves differently from Stripe | Medium | A payment bug that load tests miss | The same stripe-go code runs against both, plus manual tests on the sandbox |
| 6 | AWS resources are left running | None for now | Over $200 a month | Nothing was ever started. For anyone who does: budget alert, tags, `make aws-down`, `make aws-check` |
| 7 | A Stripe key is committed to a public repository | Low | The key must be replaced | `.gitignore`, a secret scan, test keys only, no keys in CI |
| 8 | Bots with many accounts | Certain in real life | Unfair queue | Each account needs its own email address. That slows them down and is documented as a limit. |

## Open questions, in order of importance

Each has a default, so none blocks the work.

1. **Does the AWS account have credits?** No longer matters, because nothing runs on AWS.
2. **Should there be a limit on seats per account for a whole event?** Now it is 6 per hold, but someone can buy 6, then 6 more. Real sites cap the total. Default: no cap, since it isn't in the feature list. It would take about an hour.
3. **How much memory and how many CPU cores does the laptop have?** It decides the size of the main load test. Default: start at 2,000 users. It has 10 cores and 24 GB, and 2,000 shoppers didn't bring it to its limit.
4. **Which Postgres version?** 18. [RDS has it](https://aws.amazon.com/about-aws/whats-new/2025/11/amazon-rds-postgresql-major-version-18) too.

## Not checked

- Prices for RDS and ElastiCache. The hosting record marks them as an assumption.
- Whether the Terraform in `deploy/terraform` really starts on AWS. Its README lists what was checked.
- A run with 5,000 shoppers, or with k6 on a machine of its own.
- An event with more than 500 seats under load.
