# 0013. Get the numbers without extra cost

Status: accepted, 2026-12-27

**Update, 2026-12-28:** the AWS session is dropped, so that nothing can cost money. All published numbers come from Docker Compose and GitHub Actions. The Terraform is in [deploy/terraform](../../deploy/terraform/README.md), marked as not applied and checked without an AWS account. It leaves out the machine for k6. The rest of this record is the plan as it was, with its prices.

**Compared with the first brief:** changes the hosting plan, to avoid extra cost.

## Context

The project should not cause extra charges, but still needs published metrics.

What the providers offer:

- New AWS customers can choose a [Free plan](https://docs.aws.amazon.com/awsaccountbilling/latest/aboutv2/free-tier-plans.html) with $100 in credits, and up to $100 more for completing activities. AWS says this plan won't incur any charges. It lasts 6 months or until the credits run out, and then the account closes unless upgraded.
- [Accounts that existed before the Free plan aren't eligible](https://aws.amazon.com/free/faqs/) for it or its credits.
- ECS, ECR, RDS, ElastiCache, load balancing and EC2 are on AWS's [Free Tier list](https://docs.aws.amazon.com/accounts/latest/reference/supported-services-sign-up-new.md). That page describes AWS's new sign-up flow, so it needs checking against the account used.
- Standard GitHub Actions machines are [free for public repositories](https://docs.github.com/en/actions/reference/runners/github-hosted-runners), with 4 CPUs and 16 GB.

## Decision

1. **All required results come from Docker Compose and GitHub Actions.** Correctness, latency, the Redis comparison, the failure demo and the video need no cloud account.
2. **AWS is one optional session of about 4 hours**, only if the account has credits. It runs the API and the load test. The web page and real Stripe stay local, so no domain or certificate is needed and no Stripe key leaves the laptop.
3. **Destroy everything the same day.**

The AWS setup is small and in `us-east-1`, where the published example prices apply. The load generator is in the same region, so the distance to it doesn't matter.

| Resource | Size | Price per hour |
| --- | --- | --- |
| Fargate, 2 api tasks | 1 vCPU, 2 GB, ARM | $0.079 |
| Fargate, 1 worker | 0.25 vCPU, 0.5 GB, ARM | $0.010 |
| Application Load Balancer | 1 | $0.0225 plus usage |
| Public IPv4 addresses | about 6 | $0.030 |
| RDS, ElastiCache, EC2 for k6 | `t4g.micro`, `t4g.micro`, `m7i-flex.large` | not checked, assumed under $0.20 in total |

That is roughly $0.30 to $0.35 an hour, so about **$1.50 for a session**, taken from credits. Left running for a month it would be over $200.

There is no NAT gateway, which would cost $0.045 an hour. Tasks sit in public subnets, and security groups allow traffic only from the load balancer.

**Guards:** a budget alert at $5, one tag on every resource, `make aws-down`, and a `make aws-check` that lists anything with the tag still running.

## Alternatives

- **Keep AWS running.** Costs over $200 a month.
- **One small EC2 machine with Docker Compose.** Cheaper, but shows less than Compose on a laptop already does.
- **Skip AWS.** Fine if there are no credits. The Terraform code would still be in the repository, marked as not applied.

## Consequences

- The main latency numbers come from a laptop and are labelled that way. k6 competes with the system for CPU, so they are pessimistic.
- Small RDS and ElastiCache sizes limit throughput on AWS. The numbers describe that setup, not the design's ceiling.
- There is no permanent live demo. The README and video take its place.
- CloudWatch alarms for queue length and booking errors are written in Terraform. Locally, Prometheus rules do the same.
