# AWS setup

**This was never applied.** It is written and checked, but SeatGate has not run on AWS, because the project should cost nothing. Expect to fix something on a first real start. [ADR 0013](../../docs/adr/0013-hosting-without-extra-cost.md) has the reasons and the prices.

```mermaid
flowchart LR
    V[One allowed address] --> LB[Load balancer]
    subgraph ECS[ECS Fargate]
        A[2 api tasks, each with a metrics collector]
        W[worker]
        F[fakepay]
    end
    LB --> A
    LB -- /v1/* --> F
    A --> PG[(RDS Postgres 18)]
    W --> PG
    A --> R[(ElastiCache Valkey 8)]
    W --> R
    A --> F
    W --> F
    F -- webhooks --> A
    A -- metrics --> CW[CloudWatch alarms]
```

## What to know

- **API only.** The web page and real Stripe payments stay local, so it needs no domain, no certificate and no Stripe key.
- **Signing in as a shopper does not work yet.** It needs a code by email since 2026-12-28, and there is no mail server here. The worker would need `SMTP_ADDR`, `SMTP_USERNAME`, `SMTP_PASSWORD` and `EMAIL_FROM` of a mail service, and the check below was made before that change.
- **Plain HTTP**, because there is no certificate. The admin password travels unprotected, so `allowed_cidr` accepts at most 256 addresses.
- **No NAT gateway.** Tasks have public addresses, but accept connections only from the load balancer and from each other.
- **Metrics stay private.** The api serves them on `127.0.0.1`, where only the collector in the same task can read them. It sends two of them to CloudWatch, for the alarms on queue length and booking errors. Traces are not collected.
- **Updates replace tasks one at a time** and never start extra ones, because Postgres allows 100 connections and a third and fourth api would come too close. For the same reason a deployment stops the only worker for a moment, and people wait a little longer.
- **Stopping a task.** ECS [takes it out of the load balancer before it sends the signal to stop](https://aws.amazon.com/blogs/containers/graceful-shutdowns-with-ecs/). `SHUTDOWN_DELAY` is a second net: the task works on for 10 seconds while `/healthz` answers 503.
- **Valkey, not Redis**, because ElastiCache stops at Redis 7. It is set to refuse new keys when memory is full. By default it [throws away keys that have an expiry](https://docs.aws.amazon.com/AmazonElastiCache/latest/dg/ParameterGroups.Engine.html), and that would be the line.
- **Secrets** are made up by Terraform and kept in Parameter Store. They are also in `terraform.tfstate` on your machine. Git ignores that file, and you need it for `make aws-down`.

## What was checked

`make test-terraform` runs in CI and needs no AWS account. It checks the format, validates every resource against the AWS provider, and applies the whole setup to a mock that makes up AWS's answers. The tests are in `tests/`.

On 2026-12-28 the containers were also started locally by hand, from the task definitions that the mock gave, with only addresses and secrets replaced:

- They ran against Postgres 18 and Valkey 8 over encrypted connections, as on AWS.
- A purchase went through, from the queue to the confirmed booking, with fakepay's webhooks arriving over the internal name.
- The collector wrote metrics with the names and dimensions that `alarms.tf` uses, with failed bookings among them. It wrote them to its log instead of CloudWatch.

Not checked: anything that only AWS can answer, such as permissions, whether the sizes are enough, the exact price, and `aws.sh` itself.

## If you want to try it

It costs about $0.35 an hour, and over $200 a month if you forget it. You need an AWS account with credentials set up, the AWS CLI, Terraform 1.11 or newer, and Docker.

```bash
make aws-up ALLOWED_CIDR=203.0.113.7/32 BUDGET_EMAIL=you@example.com   # your own address
make aws-down
make aws-check   # lists what is left
```

Terraform shows its plan and asks before each step. The budget sends an email when the account has spent $5 in a month. AWS updates it only a few times a day, so it doesn't replace `make aws-down`.
